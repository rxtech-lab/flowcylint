package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/adapters/boundaries"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func inspect(t *testing.T, name, source string) sdk.Input {
	t.Helper()
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, name), []byte(source), 0644); err != nil {
		t.Fatal(err)
	}
	in := sdk.Input{Files: []sdk.File{{Path: name}}, Options: map[string]any{"functions": []any{"*"}, "exemptFunctions": []any{"make*"}}}
	raw, err := boundaries.Collect(t.Context(), root, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Facts = raw
	return in
}

func TestBoundaries(t *testing.T) {
	for _, tc := range []struct{ tool, name, source string }{
		{"swiftc", "Service.swift", `protocol API {func send()}
class Client: API {func send() {}}
struct Data {let id: Int}
func useGood(api: any API, data: Data) {}
func useBad(api: Client) {}
func makeView(api: Client) {}
`},
		{"python3", "service.py", `from typing import Protocol
from abc import ABC
class API(Protocol):
    def send(self): ...
class Abstract(ABC):
    def send(self): ...
class Data:
    id: int
class Client:
    def send(self): pass
def useGood(api: API, data: Data, other: Abstract): pass
def useBad(api: Client): pass
def makeView(api: Client): pass
`},
		{"node", "service.ts", `class Client { send() {} }
interface API { send():void }
class Data { id = 1 }
function useGood(api: API, data: Data, another: { send():void }, active:boolean, mode:"dark"|"light") {}
function useBad(api: Client) {}
function makeView(api: Client) {}
`},
		{"node", "service.js", `class Client { send() {} }
/** @param {{send: () => void}} api */
function useGood(api) {}
/** @param {Client} api */
function useBad(api) {}
/** @param {Client} api */
function makeView(api) {}
function unknown(api) {}
`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := exec.LookPath(tc.tool); err != nil {
				t.Skip(err)
			}
			if tc.tool == "node" {
				cmd := exec.Command("node", "-e", "require('typescript')")
				cmd.Dir = t.TempDir()
				if cmd.Run() != nil {
					t.Skip("typescript missing from NODE_PATH")
				}
			}
			in := inspect(t, tc.name, tc.source)
			out := check(in)
			if len(out.Findings) != 1 || !strings.Contains(out.Findings[0].Message, "useBad parameter api depends on concrete type Client") || out.Findings[0].Range.Start == out.Findings[0].Range.End {
				t.Fatal(out, string(in.Facts))
			}
			unresolved := 0
			for _, c := range out.Coverage {
				if c.Status == "unresolved" {
					unresolved++
				}
			}
			if (tc.name == "service.js" && unresolved != 1) || (tc.name != "service.js" && unresolved != 0) {
				t.Fatal(out)
			}
			in.Options["functions"] = []any{"useGood"}
			out = check(in)
			if len(out.Findings) != 0 || len(out.Coverage) != 1 || out.Coverage[0].Status != "verified" {
				t.Fatal(out)
			}
		})
	}
}

func TestMissingBoundaryProvider(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	out := check(inspect(t, "app.py", "def run(api): pass"))
	if len(out.Findings) != 0 || len(out.Coverage) != 1 || out.Coverage[0].Status != "unresolved" {
		t.Fatal(out)
	}
}

func TestSwiftSiblingDeclarations(t *testing.T) {
	if _, err := exec.LookPath("swiftc"); err != nil {
		t.Skip(err)
	}
	root := t.TempDir()
	in := sdk.Input{Options: map[string]any{"functions": []any{"handle"}}}
	for name, src := range map[string]string{
		"API.swift":    "protocol API { func send() }\nfinal class Client: API { func send() {} }",
		"Caller.swift": "func handle(good: any API, bad: Client) {}",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(src), 0644); err != nil {
			t.Fatal(err)
		}
		in.Files = append(in.Files, sdk.File{Path: name})
	}
	raw, err := boundaries.Collect(t.Context(), root, in)
	if err != nil {
		t.Fatal(err)
	}
	in.Facts = raw
	got := check(in)
	if len(got.Coverage) != 2 || len(got.Findings) != 1 || got.Findings[0].Path != "Caller.swift" || !strings.Contains(got.Findings[0].Message, "parameter bad") {
		t.Fatal(got)
	}
}
