// Package native runs the linter chosen by source language in the nearest
// owning project, preserving that project's existing linter configuration.
package native

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/rxtech-lab/flowcylint/internal/adapters/roots"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

type provider struct{ root, tool string }
type group struct {
	provider
	paths []string
}

func targets(input sdk.Input) []group {
	enabled := map[string]bool{}
	langs, _ := input.Options["languages"].([]any)
	for _, v := range langs {
		enabled[v.(string)] = true
	}
	byRoot := map[provider][]string{}
	for _, f := range input.Files {
		var lang, tool string
		switch path.Ext(f.Path) {
		case ".go":
			lang, tool = "go", "golangci-lint"
		case ".swift":
			lang, tool = "swift", "swiftlint"
		case ".js", ".jsx", ".mjs", ".cjs":
			lang, tool = "javascript", "eslint"
		case ".ts", ".tsx", ".mts", ".cts":
			lang, tool = "typescript", "eslint"
		case ".py", ".pyi":
			lang, tool = "python", "ruff"
		default:
			continue
		}
		if len(enabled) > 0 && !enabled[lang] {
			continue
		}
		key := provider{roots.Owner(input.Roots, f.Path, lang), tool}
		byRoot[key] = append(byRoot[key], f.Path)
	}
	var result []group
	for k, v := range byRoot {
		result = append(result, group{k, v})
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].root == result[j].root {
			return result[i].tool < result[j].tool
		}
		return result[i].root < result[j].root
	})
	return result
}

func Collect(ctx context.Context, root string, input sdk.Input) (json.RawMessage, error) {
	var facts sdk.Output
	base, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, err
	}
	for _, g := range targets(input) {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		findings, err := g.run(ctx, base)
		facts.Findings = append(facts.Findings, findings...)
		if err != nil {
			facts.Coverage = append(facts.Coverage, sdk.Coverage{Path: g.root, Status: "unresolved", Message: fmt.Sprintf("%s: %v", g.tool, err)})
		} else {
			facts.Coverage = append(facts.Coverage, sdk.Coverage{Path: g.root, Status: "verified", Message: g.tool + " completed using the native configuration"})
		}
	}
	return json.Marshal(facts)
}

func (g group) run(ctx context.Context, base string) ([]sdk.Finding, error) {
	dir := filepath.Join(base, filepath.FromSlash(g.root))
	bin, err := exec.LookPath(g.tool)
	if err != nil {
		return nil, fmt.Errorf("install %s on PATH: %w", g.tool, err)
	}
	var result []sdk.Finding
	var incomplete error
	selected := map[string]bool{}
	var paths []string
	for _, name := range g.paths {
		selected[name] = true
		paths = append(paths, "./"+strings.TrimPrefix(name, g.root+"/"))
	}
	var args []string
	switch g.tool {
	case "golangci-lint":
		// A project may set issues.fix. Previews and checks must stay read-only.
		args = []string{"run", "--fix=false", "--output.json.path=stdout", "--output.text.path=stderr", "--issues-exit-code=0", "--show-stats=false", "--path-mode=abs", "--max-issues-per-linter=0", "--max-same-issues=0", "--modules-download-mode=readonly", "./..."}
		paths = nil // use package-aware loading, then filter to selected files
	case "swiftlint":
		args = []string{"lint", "--force-exclude", "--no-cache", "--quiet", "--reporter", "json"}
	case "eslint":
		args = []string{"--format", "json", "--"}
	case "ruff":
		args = []string{"check", "--output-format", "json", "--no-cache", "--no-fix", "--force-exclude", "--"}
	}
	// Avoid command-line length limits. Package-based providers run once.
	for {
		n, size := 0, 0
		for n < len(paths) && (n == 0 || size+len(paths[n]) < 12000) {
			size += len(paths[n]) + 3
			n++
		}
		cmd := exec.CommandContext(ctx, bin, append(args, paths[:n]...)...)
		cmd.Dir = dir
		cmd.WaitDelay = 2 * time.Second
		if g.tool == "golangci-lint" {
			// golangci-lint caches absolute source paths and may replay a
			// diagnostic from a different checkout of the same module.
			cache, err := os.MkdirTemp("", "flowcylint-golangci-")
			if err != nil {
				return result, err
			}
			defer os.RemoveAll(cache)
			cmd.Env = append(cmd.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOLANGCI_LINT_CACHE="+cache)
		}
		var logs bytes.Buffer
		cmd.Stderr = &logs
		raw, runErr := cmd.Output()
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		diagnostics, parseErr := decode(g.tool, raw)
		if runErr != nil {
			var exit *exec.ExitError
			expected := errors.As(runErr, &exit) && ((g.tool == "swiftlint" && exit.ExitCode() == 2) || ((g.tool == "eslint" || g.tool == "ruff") && exit.ExitCode() == 1))
			if !expected || parseErr != nil || len(diagnostics) == 0 {
				return result, fmt.Errorf("%w %.1200s", runErr, strings.TrimSpace(logs.String()))
			}
		}
		if parseErr != nil {
			return result, parseErr
		}
		for _, d := range diagnostics {
			name := d.file
			if !filepath.IsAbs(name) {
				name = filepath.Join(dir, name)
			}
			relative, err := filepath.Rel(base, name)
			if err != nil || !selected[filepath.ToSlash(relative)] {
				continue
			}
			if d.code == "" && g.tool == "eslint" && strings.Contains(d.message, "matching ignore pattern") {
				continue
			}
			if d.code == "" {
				incomplete = errors.Join(incomplete, fmt.Errorf("%s: %s", relative, d.message))
				continue
			}
			span, err := d.span(g.tool, name)
			if err != nil {
				incomplete = errors.Join(incomplete, err)
				continue
			}
			result = append(result, sdk.Finding{Path: filepath.ToSlash(relative), Rule: g.tool + "/" + d.code, Message: d.message, Range: span})
		}
		paths = paths[n:]
		if len(paths) == 0 {
			break
		}
	}
	return result, incomplete
}
