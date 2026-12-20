package main

import (
	"github.com/rxtech-lab/flowcylint/internal/adapters/roots"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLanguageConventions(t *testing.T) {
	fixtures := []struct {
		lang           string
		valid, invalid []string
		want           string
	}{
		{"go", []string{"cmd/", "testdata/", "rules/my-new-rule/", "scan_linux_arm64_test.go"}, []string{"src/my-new-rule/", "BadFile_linux_arm64_test.go", "rules/WrongName/"}, "bad_file_linux_arm64_test.go"},
		{"swift", []string{"Package.swift", "Sources/SDK/", "UI.xcassets/", "zh-Hans.lproj/", "Model+Networking.swift"}, []string{"Other/SDK/", "wrong+networking.swift"}, "Wrong+Networking.swift"},
		{"typescript", []string{"app/[slug]/", "app/[slug]/page.tsx", "Widget.tsx", "shared.d.ts"}, []string{"other/[slug]/", "widget.tsx", "Shared.d.ts"}, "shared.d.ts"},
		{"javascript", []string{"Thing.jsx", "eslint.config.mjs", "log.test.js", "runServer.js"}, []string{"thing.jsx", "Log.test.js", "RunServer.js"}, "runServer.js"},
		{"python", []string{"__main__.py", "__init__.py", "_private.py", "src/namespace_pkg/", "public_doc.py"}, []string{"src/NamespacePackage/", "PublicDoc.py"}, "public_doc.py"},
	}
	for _, tc := range fixtures {
		t.Run(tc.lang, func(t *testing.T) {
			in := sdk.Input{Roots: []sdk.Root{{Path: ".", Language: tc.lang, Targets: []string{"Sources/SDK"}, Preset: map[string]any{"next": true}}}, Options: map[string]any{"folders": "kebab-case"}}
			add := func(names []string) {
				for _, name := range names {
					if strings.HasSuffix(name, "/") {
						in.Dirs = append(in.Dirs, strings.TrimSuffix(name, "/"))
					} else {
						in.Files = append(in.Files, sdk.File{Path: name})
					}
				}
			}
			add(tc.valid)
			if got := check(in); len(got.Findings) != 0 {
				t.Fatal(got)
			}
			add(tc.invalid)
			got := check(in)
			if len(got.Findings) != len(tc.invalid) {
				t.Fatal(got)
			}
			for _, f := range got.Findings {
				if strings.Contains(f.Message, tc.want) {
					return
				}
			}
			t.Fatal(got)
		})
	}
}

func TestOwnershipAndOverrides(t *testing.T) {
	dir := t.TempDir()
	var files []sdk.File
	for name, body := range map[string]string{
		"go.mod":                   "module example.org/repo",
		"mobile/Package.swift":     `.target(name: "SDK"), .testTarget(name: "Custom", path: "Tests/Fancy")`,
		"web/package.json":         `{"dependencies":{"next":"*"},"devDependencies":{"typescript":"*" }}`,
		"web/scripts/package.json": "{}",
		"python/pyproject.toml":    "[project]\nname = \"my-module\"",
	} {
		dest := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(dest), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(dest, []byte(body), 0644); err != nil {
			t.Fatal(err)
		}
		files = append(files, sdk.File{Path: name})
	}
	in := sdk.Input{
		Roots: roots.Discover(dir, files),
		Dirs:  []string{"mobile/Tests/Fancy", "mobile/Sources/SDK", "web/app/[slug]", "web/scripts/app/[slug]", "python/my_module", "mobile/DemoFolder"},
		Options: map[string]any{
			"folders":   "kebab-case",
			"presets":   map[string]any{"swift": map[string]any{"folders": "PascalCase"}},
			"overrides": []any{map[string]any{"path": "mobile/**", "folders": "lowercase"}, map[string]any{"path": "mobile/Demo*", "folders": "snake_case"}},
		},
	}
	for _, pass := range []string{"empty", "mixed"} {
		if pass == "mixed" {
			in.Files = []sdk.File{{Path: "mobile/DemoFolder/build.py"}, {Path: "mobile/DemoFolder/Demo.swift"}}
		}
		got := check(in)
		if len(got.Findings) != 2 || got.Findings[0].Path != "web/scripts/app/[slug]" || !strings.Contains(got.Findings[1].Message, "root mobile, swift, overrides[1]") || !strings.Contains(got.Findings[1].Message, "demo_folder") {
			t.Fatal(pass, got)
		}
	}
}
