package engine

import (
	"encoding/json"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	catalog "github.com/rxtech-lab/flowcylint"
	wire "github.com/rxtech-lab/flowcylint/internal/lsp"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

// TestMain lets the test binary serve as a self-contained stub for subprocess
// providers (native linters, LSP servers, and the SwiftUI helper) during E2E scans.
func TestMain(m *testing.M) {
	switch os.Getenv("FLOWCYLINT_E2E_STUB") {
	case "":
		os.Exit(m.Run())
	case "ruff":
		runRuffStub(os.Args[1:])
	case "lsp":
		runLSPStub()
	case "swiftui":
		runSwiftUIStub()
	default:
		os.Exit(2)
	}
}

func runRuffStub(args []string) {
	var files []string
	afterSep := false
	for _, arg := range args {
		if afterSep {
			files = append(files, arg)
			continue
		}
		if arg == "--" {
			afterSep = true
		}
	}
	type loc struct {
		Row    int `json:"row"`
		Column int `json:"column"`
	}
	type item struct {
		Code        string `json:"code"`
		Message     string `json:"message"`
		Filename    string `json:"filename"`
		Location    loc    `json:"location"`
		EndLocation loc    `json:"end_location"`
	}
	var out []item
	for _, file := range files {
		out = append(out,
			item{Code: "F401", Message: "unused import", Filename: file, Location: loc{1, 1}, EndLocation: loc{1, 6}},
			item{Code: "E501", Message: "line too long", Filename: file, Location: loc{1, 1}, EndLocation: loc{1, 6}},
		)
	}
	_ = json.NewEncoder(os.Stdout).Encode(out)
	if len(out) > 0 {
		os.Exit(1)
	}
	os.Exit(0)
}

func runLSPStub() {
	w := wire.New(os.Stdout, os.Stdin)
	send := func(body map[string]any) {
		if w.Send(body) != nil {
			os.Exit(1)
		}
	}
	opened := map[string]bool{}
	var unnecessary bool
	for {
		data, err := w.Read()
		if err != nil {
			os.Exit(0)
		}
		var msg struct {
			ID     json.RawMessage
			Method string
			Params struct {
				TextDocument struct{ URI string }
				Capabilities struct {
					TextDocument struct {
						PublishDiagnostics struct {
							TagSupport struct{ ValueSet []int }
						}
					}
				}
			}
		}
		if json.Unmarshal(data, &msg) != nil {
			os.Exit(2)
		}
		switch msg.Method {
		case "initialize":
			unnecessary = slices.Contains(msg.Params.Capabilities.TextDocument.PublishDiagnostics.TagSupport.ValueSet, 1)
			send(map[string]any{
				"id": msg.ID,
				"result": map[string]any{
					"capabilities": map[string]any{
						"diagnosticProvider": map[string]any{"identifier": "e2e-stub"},
					},
				},
			})
		case "textDocument/didOpen":
			opened[msg.Params.TextDocument.URI] = true
		case "textDocument/diagnostic":
			if !opened[msg.Params.TextDocument.URI] {
				os.Exit(3)
			}
			items := []map[string]any{
				{"severity": 1, "code": "LSP001", "message": "type mismatch", "range": sdk.Range{End: sdk.Position{Character: 3}}},
				{"severity": 2, "code": "LSP003", "message": "deprecated API", "tags": []int{2}},
			}
			// The hint has no recognizable code or wording. The client must
			// advertise and preserve DiagnosticTag.Unnecessary to identify it.
			if unnecessary {
				items = append(items, map[string]any{
					"severity": 4, "code": "LSP002", "message": "stub hint", "tags": []int{1},
					"range": sdk.Range{Start: sdk.Position{Character: 1}, End: sdk.Position{Character: 3}},
				})
			}
			send(map[string]any{"id": msg.ID, "result": map[string]any{"kind": "full", "items": items}})
		}
	}
}

func runSwiftUIStub() {
	raw, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(1)
	}
	var req struct {
		Files []string `json:"files"`
	}
	if json.Unmarshal(raw, &req) != nil {
		os.Exit(2)
	}
	g := swiftfacts.Graph{Version: 1}
	clean := strings.NewReplacer("/", "_", ".", "_")
	for _, file := range req.Files {
		id := clean.Replace(file)
		model := swiftfacts.Reference{
			Name: "Model_" + id,
			Site: swiftfacts.Site{Path: file, Module: "App"},
		}
		view := swiftfacts.Reference{
			Name: "View_" + id,
			Site: swiftfacts.Site{Path: file, Module: "App"},
		}
		g.Models = append(g.Models, model)
		g.Views = append(g.Views, swiftfacts.View{
			Declaration: view,
			Reads:       []swiftfacts.Read{{Model: model, Property: "state", Site: swiftfacts.Site{Path: file, Module: "App"}}},
		})
		g.Roots = append(g.Roots, swiftfacts.Root{
			Name:  "Root_" + id,
			Edges: []swiftfacts.Edge{{View: view}},
		})
	}
	_ = json.NewEncoder(os.Stdout).Encode(g)
	os.Exit(0)
}

func newTestEngine(t *testing.T) *Engine {
	t.Helper()
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(e.Close)
	return e
}

func vfsFromMap(files map[string]string) fstest.MapFS {
	m := make(fstest.MapFS, len(files))
	for name, body := range files {
		m[name] = &fstest.MapFile{Data: []byte(body), Mode: 0o644}
	}
	return m
}

func materializeVFS(t *testing.T, fsys fstest.MapFS) string {
	t.Helper()
	root := t.TempDir()
	var keys []string
	for k := range fsys {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, rel := range keys {
		entry := fsys[rel]
		full := filepath.Join(root, filepath.FromSlash(rel))
		if entry.Mode&fs.ModeDir != 0 {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if entry.Mode&fs.ModeSymlink != 0 {
			if err := os.Symlink(string(entry.Data), full); err != nil {
				t.Fatal(err)
			}
			continue
		}
		mode := entry.Mode.Perm()
		if mode == 0 {
			mode = 0o644
		}
		if err := os.WriteFile(full, entry.Data, mode); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func installStubBinary(t *testing.T, binDir, name string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("stub binary uses symlink to test executable")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(binDir, name)
	if err := os.Symlink(exe, dest); err != nil {
		t.Fatal(err)
	}
	return dest
}

func findingPathsByRule(rep Report) map[string][]string {
	got := map[string][]string{}
	for _, f := range rep.Findings {
		got[f.Rule] = append(got[f.Rule], f.Path)
	}
	for rule := range got {
		slices.Sort(got[rule])
	}
	return got
}

func assertRulePaths(t *testing.T, rep Report, rule string, want []string) {
	t.Helper()
	got := findingPathsByRule(rep)[rule]
	wantSorted := slices.Clone(want)
	slices.Sort(wantSorted)
	if !slices.Equal(got, wantSorted) {
		t.Fatalf("%s findings = %v, want %v (all findings: %+v, coverage: %+v)", rule, got, wantSorted, rep.Findings, rep.Coverage)
	}
}

func assertSameFindings(t *testing.T, virtualRep, diskRep Report) {
	t.Helper()
	if virtualRep.ExitCode != diskRep.ExitCode {
		t.Fatalf("virtual exit=%d != disk exit=%d\nvirtual=%+v\ndisk=%+v", virtualRep.ExitCode, diskRep.ExitCode, virtualRep, diskRep)
	}
	vf, df := findingPathsByRule(virtualRep), findingPathsByRule(diskRep)
	if len(vf) != len(df) {
		t.Fatalf("virtual rules=%v != disk rules=%v", vf, df)
	}
	for rule, paths := range vf {
		if !slices.Equal(paths, df[rule]) {
			t.Fatalf("rule %s: virtual=%v != disk=%v", rule, paths, df[rule])
		}
	}
}

func repeatLines(n int) string {
	return strings.Repeat("x\n", n)
}
