package engine

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestRuleExcludeOption(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	longBody := strings.Repeat("x\n", 450)
	writeFile(t, root, "keep.go", longBody)
	writeFile(t, root, "skip_test.go", longBody)
	writeFile(t, root, "generated/auto.go", longBody)
	writeFile(t, root, "docs/guide.md", longBody)
	writeFile(t, root, "plain", longBody)

	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	// Exclude skip_test.go, generated (bare dir), docs/ (dir-only), and plain/ (dir-only must NOT exclude file "plain"),
	// while naming still inspects generated/BadName.go.
	writeFile(t, root, "generated/BadName.go", longBody)
	draft := `{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {
				"enabled": true,
				"severity": "error",
				"options": {
					"maxLines": 400,
					"exclude": ["*_test.go", "generated", "docs/", "plain/"]
				}
			},
			"naming": {
				"enabled": true,
				"severity": "warning",
				"options": {
					"files": "snake_case",
					"include": ["generated/**"]
				}
			}
		}
	}`
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(draft)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var linePaths, namingPaths []string
	for _, f := range rep.Findings {
		switch f.Rule {
		case "max-file-lines":
			linePaths = append(linePaths, f.Path)
		case "naming":
			namingPaths = append(namingPaths, f.Path)
		}
	}
	if len(linePaths) != 2 || linePaths[0] != "keep.go" || linePaths[1] != "plain" {
		t.Fatalf("max-file-lines findings = %v, want [keep.go plain]", linePaths)
	}
	if len(namingPaths) != 1 || namingPaths[0] != "generated/BadName.go" {
		t.Fatalf("naming findings = %v, want [generated/BadName.go]", namingPaths)
	}
}

func TestRuleExcludeDisablesFolderSplitReview(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.org/split\n")
	writeFile(t, root, "lib/a.go", "package lib\nfunc A() int { return 0 }\n")
	for i := range 21 {
		writeFile(t, root, fmt.Sprintf("lib/v%d.go", i), fmt.Sprintf("package lib\nfunc V%d() int { return %d }\n", i, i))
	}
	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	draft := `{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false},"max-folder-files":{"enabled":true,"options":{"maxFiles":20,"include":["lib/*.go"],"exclude":["lib/a.go"]}}}}`
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(draft)}}, nil)
	if err != nil || len(rep.Findings) != 1 {
		t.Fatalf("unexpected scan result: err=%v rep=%+v", err, rep)
	}
	f := rep.Findings[0]
	if !strings.Contains(f.Message, "21 immediate files") || f.CanReviewSplit == nil || *f.CanReviewSplit {
		t.Fatalf("expected 21 files and CanReviewSplit=false, got %+v", f)
	}
}

func TestUseGitignoreWorkspacePerRuleAndCLI(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	longBody := strings.Repeat("x\n", 450)
	writeFile(t, root, ".gitignore", "ignored/\n*.gen.go\n!keep.gen.go\n")
	writeFile(t, root, "ignored/big.go", longBody)
	writeFile(t, root, "ignored/BadName.go", "package ignored\n")
	writeFile(t, root, "types.gen.go", longBody)
	writeFile(t, root, "keep.gen.go", longBody)
	writeFile(t, root, "normal.go", longBody)

	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()

	// Defaults honor the repository, including negations.
	baseDraft := `{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":400}}}}`
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(baseDraft)}}, nil)
	if err != nil || len(rep.Findings) != 2 {
		t.Fatalf("default scan findings = %d (err=%v), want 2: %+v", len(rep.Findings), err, rep.Findings)
	}
	baseDraft = `{"schemaVersion":1,"useGitignore":false}`
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(baseDraft)}}, nil)
	if err != nil || len(rep.Findings) != 4 {
		t.Fatalf("workspace opt-out findings = %d (err=%v), want 4", len(rep.Findings), err)
	}

	// Workspace-level policy useGitignore: true -> only keep.gen.go and normal.go are flagged.
	wsDraft := `{"schemaVersion":1,"useGitignore":true,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":400}}}}`
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(wsDraft)}}, nil)
	if err != nil || len(rep.Findings) != 2 {
		t.Fatalf("workspace useGitignore findings = %+v (err=%v), want 2", rep.Findings, err)
	}
	for _, f := range rep.Findings {
		if f.Path != "keep.gen.go" && f.Path != "normal.go" {
			t.Fatalf("unexpected finding with workspace useGitignore: %s", f.Path)
		}
	}

	// CLI/Query UseGitignore: true with baseDraft -> same 2 findings.
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(baseDraft)}, UseGitignore: true}, nil)
	if err != nil || len(rep.Findings) != 2 {
		t.Fatalf("query UseGitignore findings = %+v (err=%v), want 2", rep.Findings, err)
	}

	// Per-rule useGitignore: true on max-file-lines only; naming has useGitignore: false and still sees ignored/BadName.go.
	perRuleDraft := `{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {
				"enabled": true,
				"options": {"maxLines": 400, "useGitignore": true}
			},
			"naming": {
				"enabled": true,
				"options": {"files": "snake_case", "include": ["ignored/**"], "useGitignore": false}
			}
		}
	}`
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(perRuleDraft)}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	var lineCount, namingCount int
	for _, f := range rep.Findings {
		switch f.Rule {
		case "max-file-lines":
			lineCount++
			if f.Path != "keep.gen.go" && f.Path != "normal.go" {
				t.Fatalf("unexpected max-file-lines finding: %s", f.Path)
			}
		case "naming":
			namingCount++
			if f.Path != "ignored/BadName.go" {
				t.Fatalf("unexpected naming finding: %s", f.Path)
			}
		}
	}
	if lineCount != 2 || namingCount != 1 {
		t.Fatalf("got lineCount=%d namingCount=%d, want 2 and 1: %+v", lineCount, namingCount, rep.Findings)
	}
}

func TestGitignoreEditTriggersFullScan(t *testing.T) {
	if scoped := changes(t.Context(), ".", []string{".gitignore"}, false); scoped != nil {
		t.Fatalf("expected .gitignore change to trigger full scan, got %v", scoped)
	}
	if scoped := changes(t.Context(), ".", []string{"sub/.gitignore"}, false); scoped != nil {
		t.Fatalf("expected nested .gitignore change to trigger full scan, got %v", scoped)
	}
}

func TestGitignoreSymlinkSkipped(t *testing.T) {
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "secret.ignore")
	if err := os.WriteFile(outside, []byte("*.go\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, ".gitignore")); err != nil {
		t.Fatal(err)
	}
	gi := newGitignore(root)
	if gi.ignored("main.go", false) {
		t.Fatal("symlinked .gitignore should not be loaded")
	}
}

func TestDefaultSizeRules(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	for _, path := range []string{
		"Sources/App.swift", "Sources/View.swift", "Sources/package-lock.json",
		"Sources/Localizable.xcstrings", "Sources/go.sum", "Sources/bun.lock",
		"App.xcodeproj/project.pbxproj", "Package.resolved", "output/Report.xcresult/Data/file",
		".toolchains/sdk/a.swift", "undefined/packages/checkouts/lib/a.swift",
		"undefined/packages/checkouts/lib/b.swift", "SourcePackages/checkouts/lib/c.swift",
		"web/assets/app.min.js", "android/.gradle/cache", "app/.mypy_cache/state",
	} {
		writeFile(t, root, path, strings.Repeat("x\n", 401))
	}
	e, err := New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	scan := func(lineOptions string) []string {
		t.Helper()
		draft := `{"schemaVersion":1,"rules":{"max-folder-files":{"enabled":true,"options":{"maxFiles":1}},"max-file-lines":{"options":` + lineOptions + `}}}`
		rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: []byte(draft)}}, nil)
		if err != nil || rep.ExitCode != 1 {
			t.Fatalf("unexpected report: %+v, err=%v", rep, err)
		}
		var findings []string
		for _, f := range rep.Findings {
			findings = append(findings, f.Path)
			if f.Rule == "max-folder-files" && !strings.Contains(f.Message, "2 immediate files") {
				t.Fatalf("incorrect folder count: %+v", f)
			}
		}
		return findings
	}
	// No project ignore file or explicit useGitignore flags.
	if got := scan("{}"); strings.Join(got, ",") != "Sources/App.swift,Sources/View.swift,Sources" {
		t.Fatalf("default findings: %v", got)
	}
	// Overriding file length exclusions must not change the folder count.
	if got := scan(`{"exclude":[]}`); len(got) != 9 {
		t.Fatalf("expected 8 long files and one folder: %v", got)
	}
}
