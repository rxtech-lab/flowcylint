package engine

import (
	"io/fs"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestVFSE2EGitignorePatternsAndNegations(t *testing.T) {
	long := repeatLines(35)
	fsys := vfsFromMap(map[string]string{
		".gitignore": "" +
			"# comment line\r\n" +
			"\r\n" +
			"*.log   \r\n" +
			"!important.log\n" +
			"/root_only.txt\n" +
			"docs/gen/\n" +
			"out/\n" +
			"!out/keep.txt\n" +
			"cache/**\n" +
			"!cache/keep.txt\n" +
			"dir_only/\n" +
			"a/**/b.txt\n" +
			"\\#hash.txt\n" +
			"\\!bang.txt\n" +
			"trail\\ \n" +
			"sub/only.txt\n",
		"sub/.gitignore": "" +
			"!local.log\n" +
			"*.tmp\n" +
			"/anchored.dat\n",
		"app.log":                long,
		"important.log":          long,
		"local.log":              long,
		"sub/app.log":            long,
		"sub/important.log":      long,
		"sub/local.log":          long,
		"root_only.txt":          long,
		"sub/root_only.txt":      long,
		"docs/gen/api.md":        long,
		"other/docs/gen/api.md":  long,
		"out/keep.txt":           long, // parent dir ignored -> cannot re-include
		"cache/drop.txt":         long,
		"cache/deep/drop.txt":    long,
		"cache/keep.txt":         long, // cache/** allows re-inclusion
		"dir_only":               long, // regular file, not matched by dir_only/
		"nested/dir_only/a.txt":  long,
		"a/b.txt":                long,
		"a/x/y/b.txt":            long,
		"#hash.txt":              long,
		"!bang.txt":              long,
		"trail ":                 long,
		"top.tmp":                long,
		"sub/a.tmp":              long,
		"sub/deep/a.tmp":         long,
		"sub/anchored.dat":       long,
		"sub/deep/anchored.dat":  long,
		"sub/only.txt":           long,
		"other/sub/only.txt":     long,
	})

	e := newTestEngine(t)
	draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":30}}}}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"cache/keep.txt",
		"dir_only",
		"important.log",
		"other/docs/gen/api.md",
		"other/sub/only.txt",
		"sub/deep/anchored.dat",
		"sub/important.log",
		"sub/local.log",
		"sub/root_only.txt",
		"top.tmp",
	}
	assertRulePaths(t, vRep, "max-file-lines", want)
	if vRep.ExitCode != 1 {
		t.Fatalf("expected exitCode=1, got %d", vRep.ExitCode)
	}

	// Verify exact parity between pure virtual FS and materialized OS filesystem.
	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)
}

func TestVFSE2EGitInfoExcludeAndSubdirRoot(t *testing.T) {
	long := repeatLines(35)
	cases := []struct {
		name string
		fsys fstest.MapFS
	}{
		{
			name: "dot-git-dir",
			fsys: vfsFromMap(map[string]string{
				".git/info/exclude":           "secret.txt\n",
				".gitignore":                  "*.gen.go\npkgs/web/generated/\n",
				"pkgs/web/.gitignore":         "!keep.gen.go\n",
				"pkgs/web/secret.txt":         long,
				"pkgs/web/types.gen.go":       long,
				"pkgs/web/keep.gen.go":        long,
				"pkgs/web/generated/code.ts":  long,
				"pkgs/web/app.ts":             long,
				"outside.go":                  long,
			}),
		},
		{
			name: "gitdir-worktree-file",
			fsys: vfsFromMap(map[string]string{
				".git":                               "gitdir: .worktree-meta/main\n",
				".worktree-meta/main/info/exclude":   "secret.txt\n",
				".gitignore":                         "*.gen.go\npkgs/web/generated/\n",
				"pkgs/web/.gitignore":                "!keep.gen.go\n",
				"pkgs/web/secret.txt":                long,
				"pkgs/web/types.gen.go":              long,
				"pkgs/web/keep.gen.go":               long,
				"pkgs/web/generated/code.ts":         long,
				"pkgs/web/app.ts":                    long,
			}),
		},
	}

	e := newTestEngine(t)
	draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":30}}}}`)

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			vRep, err := e.Scan(t.Context(), Query{
				FS:     tc.fsys,
				Params: policy.Params{Root: "pkgs/web", Draft: draft},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertRulePaths(t, vRep, "max-file-lines", []string{"app.ts", "keep.gen.go"})

			diskRoot := materializeVFS(t, tc.fsys)
			dRep, err := e.Scan(t.Context(), Query{
				Params: policy.Params{Root: filepath.Join(diskRoot, "pkgs", "web"), Draft: draft},
			}, nil)
			if err != nil {
				t.Fatal(err)
			}
			assertSameFindings(t, vRep, dRep)
		})
	}
}

func TestVFSE2EBundledDefaultsAndHardcodedIgnores(t *testing.T) {
	long := repeatLines(35)
	fsys := vfsFromMap(map[string]string{
		// Repo negations override bundled defaults.gitignore patterns.
		".gitignore": "!web/keep.min.js\n!SourcePackages/\n",
		// Bundled defaults.gitignore entries:
		"web/app.min.js":                               long,
		"web/keep.min.js":                              long,
		"SourcePackages/Local.swift":                   long,
		"undefined/packages/checkouts/lib/dep.swift":   long,
		"android/.gradle/cache.txt":                    long,
		"app/.mypy_cache/state.json":                   long,
		"out/Report.xcresult/Data/blob.txt":            long,
		// Hardcoded workspace ignores (not re-includable by .gitignore):
		"node_modules/pkg/index.js":                    long,
		"vendor/dep/dep.go":                            long,
		"dist/bundle.js":                               long,
		"build/output.js":                              long,
		"rules/demo/rule.wasm":                         long,
		".flowcycode/lint.yaml.lock":                       long,
		// Normal active source file:
		"src/main.go":                                  long,
	})

	e := newTestEngine(t)
	draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":30}}}}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "max-file-lines", []string{
		"SourcePackages/Local.swift",
		"src/main.go",
		"web/keep.min.js",
	})

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)
}

func TestVFSE2EIgnorePrecedencePolicyFileAndMixedRules(t *testing.T) {
	long := repeatLines(35)
	fsys := vfsFromMap(map[string]string{
		".gitignore": "ignored/\n*.gen.go\n!keep.gen.go\n",
		".flowcycode/lint.yaml": "" +
			"schemaVersion: 1\n" +
			"exclude:\n" +
			"  - workspace_skip/**\n" +
			"rules:\n" +
			"  max-file-lines:\n" +
			"    enabled: true\n" +
			"    severity: error\n" +
			"    options:\n" +
			"      maxLines: 30\n" +
			"      useGitignore: true\n" +
			"      exclude:\n" +
			"        - '*_test.go'\n" +
			"        - generated\n" +
			"        - plain/\n" +
			"  naming:\n" +
			"    enabled: true\n" +
			"    severity: warning\n" +
			"    options:\n" +
			"      files: snake_case\n" +
			"      include:\n" +
			"        - 'ignored/**'\n" +
			"        - 'generated/**'\n" +
			"      useGitignore: false\n",
		"workspace_skip/huge.go":  long,
		"ignored/big.go":          long,
		"ignored/BadName.go":      "package ignored\n",
		"generated/BadGen.go":     long,
		"types.gen.go":            long,
		"keep.gen.go":             long,
		"app_test.go":             long,
		"plain":                   long, // plain/ is dir-only, so file "plain" stays checked
		"normal.go":               long,
	})

	e := newTestEngine(t)

	// Project policy is read directly from .flowcycode/lint.yaml inside the virtual FS.
	vRep, err := e.Scan(t.Context(), Query{FS: fsys}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "max-file-lines", []string{"keep.gen.go", "normal.go", "plain"})
	assertRulePaths(t, vRep, "naming", []string{"generated/BadGen.go", "ignored/BadName.go"})

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)

	// Workspace opt-out via draft disables gitignore for rules using default useGitignore.
	optOut := []byte(`{"schemaVersion":1,"useGitignore":false,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":30}}}}`)
	rep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: optOut}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "max-file-lines", []string{
		"app_test.go", "generated/BadGen.go", "ignored/big.go", "keep.gen.go",
		"normal.go", "plain", "types.gen.go", "workspace_skip/huge.go",
	})

	// CLI/Query UseGitignore: true re-enables gitignore even when policy sets useGitignore: false.
	rep, err = e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: optOut}, UseGitignore: true}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "max-file-lines", []string{
		"app_test.go", "generated/BadGen.go", "keep.gen.go",
		"normal.go", "plain", "workspace_skip/huge.go",
	})
}

func TestVFSE2ESymlinkedGitignoreAndSourceFilesSkipped(t *testing.T) {
	long := repeatLines(35)
	fsys := fstest.MapFS{
		".gitignore":   &fstest.MapFile{Data: []byte("real.ignore"), Mode: fs.ModeSymlink | 0o777},
		"real.ignore":  &fstest.MapFile{Data: []byte("*.go\n"), Mode: 0o644},
		"main.go":      &fstest.MapFile{Data: []byte(long), Mode: 0o644},
		"link_main.go": &fstest.MapFile{Data: []byte("main.go"), Mode: fs.ModeSymlink | 0o777},
	}

	e := newTestEngine(t)
	draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":true,"options":{"maxLines":30}}}}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Symlinked .gitignore must NOT ignore main.go; symlinked link_main.go must NOT be scanned.
	assertRulePaths(t, vRep, "max-file-lines", []string{"main.go"})

	if runtime.GOOS != "windows" {
		diskRoot := materializeVFS(t, fsys)
		dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
		if err != nil {
			t.Fatal(err)
		}
		assertSameFindings(t, vRep, dRep)
	}
}

func TestVFSE2EConflictingPolicyFilesRejected(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		".flowcycode/lint.yaml": "schemaVersion: 1\n",
		".flowcycode/lint.json": `{"schemaVersion":1}`,
		"main.go":           "package main\n",
	})
	e := newTestEngine(t)
	_, err := e.Scan(t.Context(), Query{FS: fsys}, nil)
	if err == nil || !strings.Contains(err.Error(), "conflicting policy files") {
		t.Fatalf("expected conflicting policy files error, got %v", err)
	}
}
