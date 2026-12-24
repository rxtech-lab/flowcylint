package lsp

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	catalog "github.com/rxtech-lab/flowcylint"
	wire "github.com/rxtech-lab/flowcylint/internal/lsp"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/lspfacts"
)

// Use the test binary as a real framed stdio server. Each file contains
// its expected language ID. Reject documents opened by the wrong rule.
func TestMain(m *testing.M) {
	mode := os.Getenv("FLOWCYLINT_DIAGNOSTIC_STUB")
	if mode == "" {
		os.Exit(m.Run())
	}
	w := wire.New(os.Stdout, os.Stdin)
	send := func(body object) {
		if w.Send(body) != nil {
			os.Exit(1)
		}
	}
	opened := map[string]bool{}
	for {
		data, err := w.Read()
		if err != nil {
			os.Exit(0)
		}
		var msg struct {
			ID     json.RawMessage
			Method string
			Params struct {
				TextDocument struct{ URI, LanguageID, Text string }
				Identifier   string
				RootURI      string
				Capabilities struct {
					TextDocument struct {
						PublishDiagnostics struct {
							CodeDescriptionSupport bool
							TagSupport             struct{ ValueSet []int }
						}
					}
				}
			}
		}
		if json.Unmarshal(data, &msg) != nil {
			os.Exit(2)
		}
		doc := msg.Params.TextDocument
		items := []object{{
			"severity": 1, "code": 6133, "message": "declared but never read",
			"range": sdk.Range{End: sdk.Position{Character: 2}}, "source": "analyzer", "tags": []int{1},
		}}
		switch msg.Method {
		case "initialize":
			if mode == "stall" {
				time.Sleep(time.Minute)
			}
			if !strings.HasSuffix(msg.Params.RootURI, "/nested") {
				os.Exit(3)
			}
			publish := msg.Params.Capabilities.TextDocument.PublishDiagnostics
			if !publish.CodeDescriptionSupport || !slices.Contains(publish.TagSupport.ValueSet, 1) || !slices.Contains(publish.TagSupport.ValueSet, 2) {
				os.Exit(6)
			}
			caps := object{}
			if mode == "pull" {
				caps["diagnosticProvider"] = object{"identifier": "sample"}
			}
			send(object{"id": msg.ID, "result": object{"capabilities": caps}})
		case "initialized":
			send(object{"id": "config", "method": "workspace/configuration", "params": object{"items": []object{{}}}})
		case "textDocument/didOpen":
			if doc.LanguageID != doc.Text || doc.Text == "" {
				os.Exit(4)
			}
			opened[doc.URI] = true
			if mode == "push" {
				publish := func(uri string, version int, diagnostics []object) {
					send(object{"method": "textDocument/publishDiagnostics", "params": object{"uri": uri, "version": version, "diagnostics": diagnostics}})
				}
				publish(doc.URI, 1, []object{})
				publish(doc.URI, 1, items)
				publish(doc.URI, 0, []object{})
				publish(doc.URI+".ignored", 1, items)
			}
		case "textDocument/diagnostic":
			if !opened[doc.URI] || msg.Params.Identifier != "sample" {
				os.Exit(5)
			}
			send(object{"id": msg.ID, "result": object{"kind": "full", "items": items}})
		}
	}
}

func TestLanguageRouting(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fixture uses symlinks to the test executable")
	}
	catalogRules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, root := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	if err = os.Mkdir(filepath.Join(root, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	samples := map[string]string{"a.go": "go", "a.swift": "swift", "a b.tsx": "typescriptreact", "a.jsx": "javascriptreact", "a.pyi": "python"}
	var in sdk.Input
	for name, lang := range samples {
		file := "nested/" + name
		if err = os.WriteFile(filepath.Join(root, file), []byte(lang), 0600); err != nil {
			t.Fatal(err)
		}
		in.Files = append(in.Files, sdk.File{Path: file})
	}
	seen := map[string]bool{}
	languages := map[string]bool{}
	for _, r := range catalogRules {
		if r.Diagnostics == nil {
			continue
		}
		d := r.Diagnostics
		server := d.Servers[len(d.Servers)-1].Name
		if !seen[server] {
			if err = os.Symlink(binary, filepath.Join(bin, server)); err != nil {
				t.Fatal(err)
			}
			seen[server] = true
		}
		languages[d.Language] = true
		in.Roots = []sdk.Root{{Path: "nested", Language: d.Language}}
		in.Options = map[string]any{"server": server}
		t.Run(r.ID, func(t *testing.T) {
			t.Setenv("FLOWCYLINT_DIAGNOSTIC_STUB", "pull")
			if d.Language == "typescript" {
				t.Setenv("FLOWCYLINT_DIAGNOSTIC_STUB", "push")
			}
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			data, err := Collect(ctx, root, in, d)
			var out sdk.Output
			if err != nil || json.Unmarshal(data, &out) != nil || len(out.Coverage) != 1 || out.Coverage[0].Status != "verified" || len(out.Findings) != 1 {
				t.Fatal(err, string(data))
			}
			f := out.Findings[0]
			if !strings.HasPrefix(samples[filepath.Base(f.Path)], d.Language) || f.Rule != "6133" || f.Severity != "error" || f.Range.End.Character != 2 {
				t.Fatal(f)
			}
			var facts lspfacts.Report
			if err := json.Unmarshal(data, &facts); err != nil || len(facts.Findings) != 1 {
				t.Fatal(err, string(data))
			}
			got := facts.Findings[0]
			if got.Server != server || got.Source != "analyzer" || !slices.Equal(got.Tags, []int{1}) {
				t.Fatal(got)
			}
		})
	}
	if len(languages) != 5 {
		t.Fatalf("unexpected languages: %v", languages)
	}
}

func TestUnavailableAndCancelledServer(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	in := sdk.Input{Options: map[string]any{"server": "gopls"}, Files: []sdk.File{{Path: "x.go"}}}
	spec := catalog.Diagnostics{Language: "go", Documents: map[string]string{".go": "go"}, Servers: []catalog.Server{{Name: "gopls"}}}
	data, err := Collect(t.Context(), dir, in, &spec)
	if err != nil || !strings.Contains(string(data), "unresolved") || !strings.Contains(string(data), "gopls") {
		t.Fatal(err, string(data))
	}
	if runtime.GOOS == "windows" {
		return
	}
	t.Setenv("FLOWCYLINT_DIAGNOSTIC_STUB", "stall")
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(bin, filepath.Join(dir, "gopls")); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancel()
	start := time.Now()
	data, err = Collect(ctx, dir, in, &spec)
	if err != nil || time.Since(start) > 3*time.Second || !strings.Contains(string(data), "deadline exceeded") {
		t.Fatal(err, string(data))
	}
}
