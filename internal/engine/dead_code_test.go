package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/policy"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestDeadCodeAcrossLanguages(t *testing.T) {
	servers := map[string]string{
		"src/main.go":    "gopls",
		"src/App.swift":  "sourcekit-lsp",
		"src/View.tsx":   "typescript-language-server",
		"src/widget.jsx": "vtsls",
		"src/app.py":     "ruff",
	}
	files := map[string]string{
		".gitignore":      "src/ignored.go\n",
		"src/ignored.go":  "package ignored",
		"src/excluded.py": "import os",
		"outside.ts":      "const x = 1",
	}
	bin := t.TempDir()
	var paths []string
	for path, server := range servers {
		installStubBinary(t, bin, server)
		files[path] = "example"
		paths = append(paths, path)
	}
	t.Setenv("PATH", bin)
	t.Setenv("FLOWCYLINT_E2E_STUB", "lsp")
	root := materializeVFS(t, vfsFromMap(files))
	e := newTestEngine(t)
	// Only the server selection is inherited from each disabled LSP rule.
	draft := []byte(`{"schemaVersion": 1, "rules": {
		"lsp-javascript": {"enabled": false, "options": {"server": "vtsls", "minimumSeverity": "error"}},
		"lsp-python": {"enabled": false, "options": {"server": "ruff", "checks": ["F401"], "exclude": ["src/**"]}},
		"dead-code": {"enabled": true, "options": {"include": ["src/**"], "exclude": ["src/excluded.py"]}}
	}}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil || rep.ExitCode != 0 || len(rep.Findings) != len(paths) {
		t.Fatalf("dead-code scan: err=%v rep=%+v", err, rep)
	}
	assertRulePaths(t, rep, "dead-code", paths)
	wantRange := sdk.Range{Start: sdk.Position{Character: 1}, End: sdk.Position{Character: 3}}
	for _, f := range rep.Findings {
		if f.Severity != "warning" || f.Message != "["+servers[f.Path]+"/LSP002] stub hint" || f.Range != wantRange {
			t.Errorf("unexpected dead-code finding: %+v", f)
		}
	}
}

func TestDeadCodeLanguageSelectionAndMissingServer(t *testing.T) {
	bin := t.TempDir()
	installStubBinary(t, bin, "gopls")
	t.Setenv("PATH", bin)
	t.Setenv("FLOWCYLINT_E2E_STUB", "lsp")
	root := materializeVFS(t, vfsFromMap(map[string]string{
		"main.go": "package main", "app.py": "import os",
	}))
	e := newTestEngine(t)
	off, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root}}, nil)
	if err != nil || off.ExitCode != 0 || len(off.Findings) != 0 {
		t.Fatalf("dead-code should be opt-in: err=%v rep=%+v", err, off)
	}
	scan := func(languages string, exit int) Report {
		t.Helper()
		draft := []byte(`{"schemaVersion": 1, "rules": {
			"dead-code": {"enabled": true, "severity": "error", "options": {"languages": [` + languages + `]}}
		}}`)
		rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
		if err != nil || rep.ExitCode != exit {
			t.Fatalf("languages %s: want exit %d, err=%v rep=%+v", languages, exit, err, rep)
		}
		return rep
	}
	assertRulePaths(t, scan(`"swift"`, 0), "dead-code", nil)
	assertRulePaths(t, scan(`"go"`, 1), "dead-code", []string{"main.go"})
	rep := scan(`"python", "go"`, 2)
	assertRulePaths(t, rep, "dead-code", []string{"main.go"})
	if !slices.ContainsFunc(rep.Coverage, func(c sdk.Coverage) bool {
		return c.Rule == "dead-code" && c.Status == "unresolved" && strings.Contains(c.Message, "pyright-langserver")
	}) {
		t.Fatalf("expected unresolved Python coverage: %+v", rep.Coverage)
	}
}
