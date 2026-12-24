package engine

import (
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestVFSE2EPluginGoStructurePackagesAndGitignore(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		".gitignore": "ignored/\n",
		"go.mod":     "module example.org/app\n\ngo 1.23\n",
		"service/lib.go": `package service
type Repo interface{ Store() }
type Client struct{}
func (*Client) Store() {}
`,
		"app.go": `package app
import "example.org/app/service"
func Work(c *service.Client) {}
`,
		"ignored/bad.go": `package ignored
import "example.org/app/service"
func IgnoredWork(c *service.Client) {}
`,
		"cyclea/a.go": "package cyclea\nimport _ \"example.org/app/cycleb\"\n",
		"cycleb/b.go": "package cycleb\nimport _ \"example.org/app/cyclea\"\n",
	})

	root := materializeVFS(t, fsys)
	e := newTestEngine(t)
	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"go-structure": {
				"enabled": true,
				"severity": "error",
				"options": {
					"interfacePackages": ["example.org/app/service"],
					"runtimeCycles": true
				}
			}
		}
	}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	paths := findingPathsByRule(rep)["go-structure"]
	if !slices.Contains(paths, "app.go") {
		t.Fatalf("expected interfacePackages finding on app.go, got %+v", rep)
	}
	if !slices.Contains(paths, "cyclea/a.go") && !slices.Contains(paths, "cycleb/b.go") {
		t.Fatalf("expected runtimeCycles finding on cyclea/cycleb, got %+v", rep)
	}
	if slices.Contains(paths, "ignored/bad.go") {
		t.Fatalf("ignored/bad.go should have been excluded by .gitignore: %+v", rep)
	}
}

func TestVFSE2EPluginBoundariesAndGitignore(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 unavailable")
	}
	pySrc := `from typing import Protocol
class API(Protocol):
    def send(self): ...
class Client:
    def send(self): pass
def use_good(api: API): pass
def use_bad(api: Client): pass
`
	fsys := vfsFromMap(map[string]string{
		".gitignore":      "ignored/\n",
		"service.py":      pySrc,
		"ignored/skip.py": pySrc,
		"excluded.py":     pySrc,
	})

	root := materializeVFS(t, fsys)
	e := newTestEngine(t)
	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"boundaries": {
				"enabled": true,
				"severity": "error",
				"options": {
					"functions": ["*"],
					"exclude": ["excluded.py"]
				}
			}
		}
	}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "boundaries", []string{"service.py"})
	if !strings.Contains(rep.Findings[0].Message, "use_bad parameter api depends on concrete type Client") {
		t.Fatalf("unexpected boundaries finding: %+v", rep.Findings[0])
	}
}

func TestVFSE2EPluginNativeWithStubAndGitignore(t *testing.T) {
	bin := t.TempDir()
	installStubBinary(t, bin, "ruff")
	t.Setenv("PATH", bin)
	t.Setenv("FLOWCYLINT_E2E_STUB", "ruff")

	fsys := vfsFromMap(map[string]string{
		".gitignore":      "ignored/\n",
		"pyproject.toml":  "[project]\nname = \"demo\"\n",
		"active.py":       "import os\n",
		"excluded.py":     "import os\n",
		"ignored/skip.py": "import os\n",
	})
	root := materializeVFS(t, fsys)
	e := newTestEngine(t)

	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"native": {
				"enabled": true,
				"severity": "error",
				"options": {
					"languages": ["python"],
					"checks": ["ruff/F401"],
					"exclude": ["excluded.py"]
				}
			}
		}
	}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "native", []string{"active.py"})
	if !strings.Contains(rep.Findings[0].Message, "ruff/F401") {
		t.Fatalf("expected checks filter to keep only ruff/F401, got %+v", rep.Findings)
	}

	// Turning off gitignore exposes ignored/skip.py to the native linter.
	noIgnore := []byte(`{
		"schemaVersion": 1,
		"useGitignore": false,
		"rules": {
			"max-file-lines": {"enabled": false},
			"native": {
				"enabled": true,
				"severity": "error",
				"options": {
					"languages": ["python"],
					"checks": ["ruff/F401"],
					"exclude": ["excluded.py"]
				}
			}
		}
	}`)
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: noIgnore}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "native", []string{"active.py", "ignored/skip.py"})
}

func TestVFSE2EPluginLSPWithStubAndGitignore(t *testing.T) {
	bin := t.TempDir()
	installStubBinary(t, bin, "gopls")
	t.Setenv("PATH", bin)
	t.Setenv("FLOWCYLINT_E2E_STUB", "lsp")

	fsys := vfsFromMap(map[string]string{
		".gitignore":      "ignored/\n",
		"go.mod":          "module example.org/app\n\ngo 1.23\n",
		"main.go":         "package main\n",
		"excluded.go":     "package main\n",
		"ignored/skip.go": "package ignored\n",
	})
	root := materializeVFS(t, fsys)
	e := newTestEngine(t)

	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"lsp-go": {
				"enabled": true,
				"severity": "error",
				"options": {
					"server": "gopls",
					"minimumSeverity": "warning",
					"checks": ["LSP001"],
					"exclude": ["excluded.go"]
				}
			}
		}
	}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "lsp-go", []string{"main.go"})
	if !strings.Contains(rep.Findings[0].Message, "[gopls/LSP001]") {
		t.Fatalf("unexpected lsp-go finding: %+v", rep.Findings)
	}

	// Disabling gitignore exposes ignored/skip.go to the LSP server as well.
	noIgnore := []byte(`{
		"schemaVersion": 1,
		"useGitignore": false,
		"rules": {
			"max-file-lines": {"enabled": false},
			"lsp-go": {
				"enabled": true,
				"severity": "error",
				"options": {
					"server": "gopls",
					"minimumSeverity": "warning",
					"checks": ["LSP001"],
					"exclude": ["excluded.go"]
				}
			}
		}
	}`)
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: noIgnore}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "lsp-go", []string{"ignored/skip.go", "main.go"})
}

func TestVFSE2EPluginSwiftUIWithStubAndGitignore(t *testing.T) {
	bin := t.TempDir()
	helper := installStubBinary(t, bin, "flowcylint-swift")
	t.Setenv("FLOWCYLINT_E2E_STUB", "swiftui")

	fsys := vfsFromMap(map[string]string{
		".gitignore":               "Ignored/\n",
		"Sources/ActiveView.swift": "struct ActiveView {}\n",
		"Sources/SkipView.swift":   "struct SkipView {}\n",
		"Ignored/HiddenView.swift": "struct HiddenView {}\n",
	})
	root := materializeVFS(t, fsys)
	e := newTestEngine(t)
	e.swift.SetHelper(helper)

	draft := []byte(`{
		"schemaVersion": 1,
		"rules": {
			"max-file-lines": {"enabled": false},
			"swiftui-missing-environment": {
				"enabled": true,
				"severity": "error",
				"options": {
					"exclude": ["Sources/SkipView.swift"]
				}
			}
		}
	}`)
	rep, err := e.Scan(t.Context(), Query{Params: policy.Params{Root: root, Draft: draft}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRulePaths(t, rep, "swiftui-missing-environment", []string{"Sources/ActiveView.swift"})
	if len(rep.Findings[0].Route) == 0 {
		t.Fatalf("expected SwiftUI route in finding: %+v", rep.Findings[0])
	}

	// If every Swift file is ignored, the helper does not even need to exist.
	e.swift.SetHelper(filepath.Join(t.TempDir(), "missing-helper"))
	allIgnored := vfsFromMap(map[string]string{
		".gitignore":               "*.swift\n",
		"Sources/ActiveView.swift": "struct ActiveView {}\n",
	})
	rep, err = e.Scan(t.Context(), Query{Params: policy.Params{Root: materializeVFS(t, allIgnored), Draft: draft}}, nil)
	if err != nil || rep.ExitCode != 0 || len(rep.Findings) != 0 {
		t.Fatalf("expected clean scan when all .swift files are ignored: err=%v rep=%+v", err, rep)
	}
}

func TestVFSE2EProviderRulesReportUnresolvedOnPureVirtualFS(t *testing.T) {
	fsys := vfsFromMap(map[string]string{
		"app.py":     "def run(x): pass\n",
		"main.go":    "package main\n",
		"View.swift": "struct V {}\n",
	})
	e := newTestEngine(t)
	for _, ruleID := range []string{"boundaries", "native", "lsp-go", "dead-code", "swiftui-missing-environment"} {
		t.Run(ruleID, func(t *testing.T) {
			draft := []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false},"` + ruleID + `":{"enabled":true}}}`)
			rep, err := e.Scan(t.Context(), Query{FS: fsys, Params: policy.Params{Draft: draft}}, nil)
			if err != nil {
				t.Fatal(err)
			}
			if rep.ExitCode != 2 || len(rep.Coverage) == 0 || rep.Coverage[0].Status != "unresolved" {
				t.Fatalf("%s on pure VFS: want exit=2 unresolved coverage, got %+v", ruleID, rep)
			}
		})
	}
}
