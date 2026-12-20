package swiftui

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/rxtech-lab/flowcylint/internal/lsp"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

// Stand in for SourceKit-LSP with a framed, stateful child. The client has
// to both negotiate capability and open the document before a definition.
func TestMain(m *testing.M) {
	if os.Getenv("FLOWCY_TEST_SERVER") != "1" {
		os.Exit(m.Run())
	}
	log, _ := os.OpenFile("requests", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0600)
	s := lsp.New(os.Stdout, os.Stdin)
	opened := false
	for {
		b, err := s.Read()
		if err != nil {
			os.Exit(0)
		}
		var message struct {
			ID     int
			Method string
		}
		if err = json.Unmarshal(b, &message); err != nil {
			os.Exit(1)
		}
		fmt.Fprintln(log, message.Method)
		var result any
		switch message.Method {
		case "initialize":
			if os.Getenv("FLOWCY_TEST_STALL") == "1" {
				time.Sleep(time.Minute)
			}
			result = object{"capabilities": object{"definitionProvider": true}}
		case "textDocument/didOpen":
			opened = true
			continue
		case "textDocument/definition":
			if !opened {
				os.Exit(2)
			}
			cwd, _ := os.Getwd()
			result = []object{{"uri": lsp.FileURI(cwd, "Other.swift"), "range": sdk.Range{}}}
		default:
			continue
		}
		if s.Send(object{"id": message.ID, "result": result}) != nil {
			os.Exit(3)
		}
	}
}

func server(t *testing.T) (*Client, string) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("test fixture uses a shell helper")
	}
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(binary, filepath.Join(root, "sourcekit-lsp")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("FLOWCY_TEST_SERVER", "1")
	c := New()
	t.Cleanup(c.Close)
	c.helper = filepath.Join(root, "flowcylint-swift")
	if err = os.WriteFile(c.helper, []byte("#!/bin/sh\n/bin/cat graph.json\n"), 0700); err != nil {
		t.Fatal(err)
	}
	other := swiftfacts.Reference{Name: "Foreign", Site: swiftfacts.Site{Path: "Other.swift", Module: "Other"}}
	use := swiftfacts.Reference{Name: "Foreign", Site: swiftfacts.Site{Path: "App.swift", Module: "App"}}
	graph := swiftfacts.Graph{Version: 1, Views: []swiftfacts.View{{Declaration: other}},
		Roots: []swiftfacts.Root{{Name: "Settings", Edges: []swiftfacts.Edge{{View: use}}}}}
	b, err := json.Marshal(graph)
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{"graph.json": b, "App.swift": []byte("Foreign()"), "Other.swift": []byte("struct Foreign: View {}")} {
		if err = os.WriteFile(filepath.Join(root, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return c, root
}

func TestColdAndWarmOptOut(t *testing.T) {
	c, root := server(t)
	scan := func(lsp bool) {
		t.Helper()
		b, err := c.Collect(t.Context(), root, "Sample", []string{"App.swift", "Other.swift"}, lsp)
		if err != nil || bytes.Contains(b, []byte("sourcekit-lsp")) != lsp || bytes.Contains(b, []byte("target")) != lsp {
			t.Fatalf("%v: %s", err, b)
		}
	}
	scan(false)
	scan(true)
	scan(false)
	if err := os.WriteFile(filepath.Join(root, "App.swift"), []byte("Foreign()\n"), 0600); err != nil {
		t.Fatal(err)
	}
	scan(true)
	data, err := os.ReadFile(filepath.Join(root, "requests"))
	if err != nil || strings.TrimSpace(string(data)) != "initialize\ninitialized\ntextDocument/didOpen\ntextDocument/definition\ntextDocument/didChange\ntextDocument/definition" {
		t.Fatalf("unexpected server requests: %s %v", data, err)
	}
}

func TestServerCancellationReapsAndRecovers(t *testing.T) {
	c, root := server(t)
	t.Setenv("FLOWCY_TEST_STALL", "1")
	ctx, cancel := context.WithTimeout(t.Context(), 250*time.Millisecond)
	defer cancel()
	_, err := c.Collect(ctx, root, "Sample", []string{"App.swift"}, true)
	if err == nil || len(c.sessions) != 0 {
		t.Fatalf("uncanceled session: %v", err)
	}
	t.Setenv("FLOWCY_TEST_STALL", "0")
	b, err := c.Collect(t.Context(), root, "Sample", []string{"App.swift"}, true)
	if err != nil || !bytes.Contains(b, []byte("sourcekit-lsp")) {
		t.Fatalf("cannot recover: %v %s", err, b)
	}
}

func TestNoHelper(t *testing.T) {
	c := New()
	c.helper = filepath.Join(t.TempDir(), "absent")
	_, err := c.Collect(t.Context(), t.TempDir(), "", []string{"Fixture.swift"}, false)
	if err == nil || !strings.Contains(err.Error(), "flowcylint-swift") {
		t.Fatal(err)
	}
}

func TestQualifiedViewRequiresForeignDefinition(t *testing.T) {
	local := swiftfacts.Reference{Name: "SettingsView", Site: swiftfacts.Site{Path: "Local.swift", Module: "App"}}
	foreign := swiftfacts.Reference{Name: "Shared.SettingsView", Site: swiftfacts.Site{Path: "Scene.swift", Module: "App"}}
	graph := swiftfacts.Graph{Views: []swiftfacts.View{{Declaration: local}},
		Roots: []swiftfacts.Root{{Edges: []swiftfacts.Edge{{View: foreign}}}}}
	pending := resolveLocal(&graph)
	if len(pending) != 1 || graph.Roots[0].Edges[0].View.Target != nil {
		t.Fatal("qualified view matched a local homonym")
	}
}
