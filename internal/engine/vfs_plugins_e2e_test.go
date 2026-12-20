package engine

import (
	"fmt"
	"strings"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestVFSE2EPluginMaxFileLines(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		".gitignore": "ignored/\n",
		".flowcycode/lint.yaml": "" +
			"schemaVersion: 1\n" +
			"rules:\n" +
			"  max-file-lines:\n" +
			"    enabled: true\n" +
			"    severity: error\n" +
			"    options:\n" +
			"      maxLines: 20\n" +
			"      exclude:\n" +
			"        - skipped.txt\n" +
			"exceptions:\n" +
			"  - rule: max-file-lines\n" +
			"    path: legacy.txt\n" +
			"    reason: legacy allowance\n",
		"ok.txt":          repeatLines(20),
		"too_long.txt":    repeatLines(21),
		"legacy.txt":      repeatLines(25),
		"skipped.txt":     repeatLines(25),
		"ignored/big.txt": repeatLines(25),
		"binary.bin":      strings.Repeat("\n", 30) + "\x00tail",
	})

	e := newTestEngine(t)
	vRep, err := e.Scan(t.Context(), Query{FS: fsys}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "max-file-lines", []string{"too_long.txt"})
	if vRep.ExitCode != 1 || !strings.Contains(vRep.Findings[0].Message, "21") {
		t.Fatalf("unexpected report: %+v", vRep)
	}

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)
}

func TestVFSE2EPluginMaxFolderFiles(t *testing.T) {
	files := map[string]string{
		".gitignore": "src/*.gen.go\n",
		"src/a.go":   "package src\n",
		"src/b.go":   "package src\n",
		"src/c.go":   "package src\n",
		"src/d.gen.go": "package src\n",
		"src/e.gen.go": "package src\n",
		"src/nested/z.go": "package nested\n",
	}
	fsys := vfsFromMap(files)
	e := newTestEngine(t)

	// With .gitignore active, src has 3 immediate files (within limit 3).
	draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false},"max-folder-files":{"enabled":true,"options":{"maxFiles":3,"include":["src/**"]}}}}`)
	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "max-folder-files", nil)

	// Disabling gitignore brings src to 5 immediate files -> flagged.
	noIgnore := []byte(`{"schemaVersion":1,"useGitignore":false,"rules":{"max-file-lines":{"enabled":false},"max-folder-files":{"enabled":true,"options":{"maxFiles":3,"include":["src/**"]}}}}`)
	vRep, err = e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: noIgnore}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "max-folder-files", []string{"src"})
	if !strings.Contains(vRep.Findings[0].Message, "5 immediate files (limit 3)") {
		t.Fatalf("unexpected finding message: %+v", vRep.Findings[0])
	}

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: noIgnore}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)
}

func TestVFSE2EPluginNamingPolyglotAndGitignore(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		".gitignore":               "ignored_dir/\n*.gen.go\n",
		"go.mod":                   "module example.org/repo\n",
		"pkg/good_name.go":         "package pkg\n",
		"pkg/BadGoFile.go":         "package pkg\n",
		"pkg/BadIgnored.gen.go":    "package pkg\n",
		"ignored_dir/BadName.go":   "package ignored\n",
		"mobile/Package.swift":     `.target(name: "SDK"), .testTarget(name: "Custom", path: "Tests/Fancy")`,
		"mobile/Sources/SDK/App.swift":   "struct App {}\n",
		"mobile/Tests/Fancy/Test.swift":  "struct Test {}\n",
		"mobile/DemoFolder/demo.swift":   "struct Demo {}\n",
		"web/package.json":         `{"dependencies":{"next":"*"},"devDependencies":{"typescript":"*"}}`,
		"web/app/[slug]/page.tsx":  "export default function Page() { return null }\n",
		"web/components/widget.tsx": "export function Widget() { return null }\n",
		"python/pyproject.toml":    "[project]\nname = \"my-module\"\n",
		"python/my_module/good.py": "x = 1\n",
		"python/my_module/BadPy.py": "x = 1\n",
	})

	e := newTestEngine(t)
	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"naming": {
				"enabled": true,
				"severity": "error",
				"options": {
					"folders": "kebab-case",
					"presets": {"swift": {"folders": "PascalCase"}},
					"overrides": [{"path": "mobile/Demo*", "folders": "snake_case"}]
				}
			}
		}
	}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "naming", []string{
		"mobile/DemoFolder",
		"mobile/DemoFolder/demo.swift",
		"pkg/BadGoFile.go",
		"python/my_module/BadPy.py",
		"web/components/widget.tsx",
	})

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)
}

func TestVFSE2EPluginLayoutAndGitignore(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		".gitignore":    "scratch/\n",
		"README.md":     "# Demo\n",
		"src/lib/a.go":  "package lib\n",
		"scratch/x.go":  "package scratch\n",
		"package.json":  `{"name":"demo","scripts":{"test":"vitest"}}`,
		"extra/oops.go": "package extra\n",
	})

	e := newTestEngine(t)
	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"layout": {
				"enabled": true,
				"severity": "error",
				"options": {
					"requiredFiles": ["README.md", "src/**/*.go"],
					"allowedTrees": [".gitignore", "README.md", "package.json", "src"],
					"requiredKeys": [{"path": "package.json", "keys": ["name", "scripts.test", "scripts.build"]}]
				}
			}
		}
	}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// scratch/ is ignored by .gitignore, so only extra/ and missing scripts.build are flagged.
	assertRulePaths(t, vRep, "layout", []string{"extra", "extra/oops.go", "package.json"})

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)

	// Disabling gitignore exposes scratch/ as a disallowed tree too.
	noIgnore := []byte(`{
		"schemaVersion": 1,
		"useGitignore": false,
		"rules": {
			"max-file-lines": {"enabled": false},
			"layout": {
				"enabled": true,
				"severity": "error",
				"options": {
					"requiredFiles": ["README.md", "src/**/*.go"],
					"allowedTrees": [".gitignore", "README.md", "package.json", "src"],
					"requiredKeys": [{"path": "package.json", "keys": ["name", "scripts.test"]}]
				}
			}
		}
	}`)
	vRep, err = e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: noIgnore}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, vRep, "layout", []string{"extra", "extra/oops.go", "scratch", "scratch/x.go"})
}

func TestVFSE2EPluginGoStructureASTAndGitignore(t *testing.T) {
	badGo := `package cart
import settings "os"
import _ "os/exec"
//nolint
type Pricing struct{}
func discount(a, b int) int {
	_ = settings.Getenv("DISCOUNT")
	if a > 0 {
		if b > 0 {
			return 20
		}
	}
	return 0
}
`
	fsys := vfsFromMap(map[string]string{
		".gitignore":       "ignored/\n",
		"go.mod":           "module example.org/app\n\ngo 1.23\n",
		"cart.go":          badGo,
		"ignored/other.go": badGo,
		"internal/config/loader.go": `package config
import "os"
// Load reads configuration.
func Load() string { return os.Getenv("HOME") }
`,
	})

	e := newTestEngine(t)
	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"go-structure": {
				"enabled": true,
				"severity": "error",
				"options": {
					"magicNumbers": true,
					"primaryType": true,
					"publicComments": true,
					"unexplainedSuppressions": true,
					"settingsLoaders": ["internal/config/**"],
					"forbiddenImports": ["os/exec"],
					"maxParameters": 1,
					"maxNesting": 1
				}
			}
		}
	}`)

	vRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(vRep.Findings) != 8 {
		t.Fatalf("expected 8 go-structure findings on cart.go only, got %d: %+v", len(vRep.Findings), vRep.Findings)
	}
	for _, f := range vRep.Findings {
		if f.Path != "cart.go" {
			t.Fatalf("expected ignored/other.go to be skipped, got finding on %s: %+v", f.Path, f)
		}
	}

	diskRoot := materializeVFS(t, fsys)
	dRep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: diskRoot, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertSameFindings(t, vRep, dRep)

	// Requesting package-level Go analysis on a pure virtual FS reports unresolved coverage cleanly.
	pkgDraft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false},"go-structure":{"enabled":true,"options":{"runtimeCycles":true}}}}`)
	uRep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: pkgDraft}}, nil)
	if err != nil || uRep.ExitCode != 2 || len(uRep.Coverage) == 0 {
		t.Fatalf("expected unresolved coverage for runtimeCycles on pure VFS, got err=%v rep=%+v", err, uRep)
	}
	_ = fmt.Sprint(uRep.Coverage[0].Message)
}
