package native

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func TestOwnersAndLanguageSelection(t *testing.T) {
	in := sdk.Input{
		Files:   []sdk.File{{Path: "a.go"}, {Path: "lib/b.go"}, {Path: "lib/internal/c.go"}, {Path: "site/a.ts"}, {Path: "site/b.js"}, {Path: "site/test.py"}},
		Roots:   []sdk.Root{{Path: ".", Language: "go"}, {Path: "lib", Language: "go"}, {Path: "lib/internal", Language: "go"}, {Path: "site", Language: "typescript"}},
		Options: map[string]any{"languages": []any{"go", "typescript", "javascript"}},
	}
	got := targets(in)
	if len(got) != 4 || got[2].root != "lib/internal" || got[3].tool != "eslint" || len(got[3].paths) != 2 {
		t.Fatal(got)
	}
}
func TestMissingProvider(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	raw, err := Collect(t.Context(), t.TempDir(), sdk.Input{Files: []sdk.File{{Path: "foo.py"}}})
	if err != nil {
		t.Fatal(err)
	}
	var out sdk.Output
	if err = json.Unmarshal(raw, &out); err != nil || len(out.Coverage) != 1 || out.Coverage[0].Status != "unresolved" || !strings.Contains(out.Coverage[0].Message, "ruff") {
		t.Fatal(out, err)
	}
}

func TestProviders(t *testing.T) {
	for _, tc := range []struct{ provider, file, config, settings, bad, good, key string }{
		{"golangci-lint", "demo.go", "go.mod", "module example.org/fixture\n\ngo 1.23\n", "package demo\nfunc F(a int) int { a=a; return a }\n", "package demo\nfunc F(a int) int { return a }\n", "govet"},
		{"swiftlint", "Demo.swift", ".swiftlint.yml", "only_rules:\n  - trailing_whitespace\n", "let smile = \"😀\"  \n", "let smile = \"😀\"\n", "trailing_whitespace"},
		{"ruff", "demo.py", "ruff.toml", "[lint]\nselect = [\"F401\"]\n", "import math\n", "import math\nprint(math.pi)\n", "F401"},
		{"eslint", "demo.js", "eslint.config.mjs", "export default [{ files: ['**/*.js'], rules:{'no-debugger':'error'}}]\n", "debugger\n", "const answer = 42\n", "no-debugger"},
		{"eslint", "demo.ts", "eslint.config.mjs", "export default [{ files: ['**/*.ts'], rules:{'no-debugger':'error'}}]\n", "debugger\n", "const answer = 42\n", "no-debugger"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			if _, err := exec.LookPath(tc.provider); err != nil {
				t.Skipf("%s missing", tc.provider)
			}
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, tc.config), []byte(tc.settings), 0644); err != nil {
				t.Fatal(err)
			}
			inspect := func(value string) sdk.Output {
				if err := os.WriteFile(filepath.Join(root, tc.file), []byte(value), 0644); err != nil {
					t.Fatal(err)
				}
				raw, err := Collect(t.Context(), root, sdk.Input{Files: []sdk.File{{Path: tc.file}}})
				if err != nil {
					t.Fatal(err)
				}
				var got sdk.Output
				if err := json.Unmarshal(raw, &got); err != nil {
					t.Fatal(err)
				}
				if len(got.Coverage) != 1 || got.Coverage[0].Status != "verified" {
					t.Fatal(string(raw))
				}
				return got
			}
			bad := inspect(tc.bad)
			if len(bad.Findings) == 0 || bad.Findings[0].Rule != tc.provider+"/"+tc.key || bad.Findings[0].Path != tc.file {
				t.Fatal(bad)
			}
			if tc.provider == "swiftlint" && bad.Findings[0].Range.Start.Character != 16 {
				t.Fatal(bad)
			}
			if got := inspect(tc.good); len(got.Findings) != 0 {
				t.Fatal(got)
			}
		})
	}
}
func TestNativeColumns(t *testing.T) {
	name := filepath.Join(t.TempDir(), "sample")
	if err := os.WriteFile(name, []byte("abc\n😀éab\n"), 0644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		tool   string
		column int
	}{{"golangci-lint", 7}, {"ruff", 3}, {"eslint", 4}, {"swiftlint", 4}} {
		d := diagnostic{start: location{2, tc.column}}
		span, err := d.span(tc.tool, name)
		if err != nil || span.Start.Line != 1 || span.Start.Character != 3 || span.Start != span.End {
			t.Fatal(tc, span, err)
		}
	}
}

func TestESLintParseFailurePreservesOtherFindings(t *testing.T) {
	if _, err := exec.LookPath("eslint"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	for file, body := range map[string]string{"eslint.config.mjs": "export default [{rules:{'no-debugger':'error'}}]", "a.js": "const = 2", "b.js": "debugger"} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := Collect(t.Context(), dir, sdk.Input{Files: []sdk.File{{Path: "a.js"}, {Path: "b.js"}}})
	if err != nil {
		t.Fatal(err)
	}
	var got sdk.Output
	if json.Unmarshal(raw, &got) != nil || len(got.Coverage) != 1 || got.Coverage[0].Status != "unresolved" || len(got.Findings) != 1 || got.Findings[0].Path != "b.js" {
		t.Fatal(string(raw))
	}
}

func TestGoProjectFixesStayDisabled(t *testing.T) {
	if _, err := exec.LookPath("golangci-lint"); err != nil {
		t.Skip(err)
	}
	dir := t.TempDir()
	const src = "package demo\nfunc F(a int) int { return a }\n"
	for file, body := range map[string]string{
		"go.mod":        "module example.org/fixture\n\ngo 1.23\n",
		".golangci.yml": "version: \"2\"\nissues:\n  fix: true\nformatters:\n  enable: [gofmt]\n",
		"demo.go":       src,
	} {
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
	}
	raw, err := Collect(t.Context(), dir, sdk.Input{Files: []sdk.File{{Path: "demo.go"}}})
	if err != nil {
		t.Fatal(err)
	}
	if after, err := os.ReadFile(filepath.Join(dir, "demo.go")); err != nil || string(after) != src {
		t.Fatalf("read-only check changed source: %q, %v", after, err)
	}
	var out sdk.Output
	if json.Unmarshal(raw, &out) != nil || len(out.Findings) != 1 || out.Findings[0].Rule != "golangci-lint/gofmt" {
		t.Fatal(string(raw))
	}
}
