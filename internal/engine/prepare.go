package engine

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/adapters/code"
	"github.com/rxtech-lab/flowcylint/internal/adapters/roots"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
)

// PrepareFS uses the same inventory, path filtering and portable collectors as
// Scan. A browser supplies a memory filesystem and executes the WASI module
// separately, without compiling a second WebAssembly runtime into the page.
func PrepareFS(ctx context.Context, fsys fs.FS, rule catalog.Rule, options map[string]any) (sdk.Input, error) {
	var empty sdk.Input
	if err := rule.Compile(); err != nil {
		return empty, err
	}
	resolved := rule.Defaults()
	maps.Copy(resolved, options)
	if err := rule.Validator.Validate(resolved); err != nil {
		return empty, fmt.Errorf("%s options: %w", rule.ID, err)
	}
	var gi *gitignore
	if resolved["useGitignore"] == true {
		gi = newGitignoreFS(fsys, ".")
	}
	all, issues := inventoryFS(ctx, fsys, nil, gi, gi != nil, inventoryOptions{countLines: slices.Contains(rule.Facts, "file.lines")})
	if len(issues) > 0 {
		return empty, fmt.Errorf("%s: %s", issues[0].Path, issues[0].Message)
	}
	all.Roots = roots.DiscoverFS(fsys, all.Files)
	input, err := selectFiles(all, resolved, nil)
	if err != nil {
		return empty, err
	}
	if slices.Contains(rule.Facts, "file.content") {
		if err := loadContent(ctx, fsys, input.Files); err != nil {
			return empty, err
		}
	}
	switch rule.ID {
	case "layout":
		input.Facts, err = code.ConfigurationFS(ctx, fsys, input)
	case "go-structure":
		input.Facts, err = code.CollectFS(ctx, fsys, input)
	case "boundaries", "native", "swiftui-missing-environment":
		err = fmt.Errorf("%s requires local tools", rule.ID)
	default:
		if rule.ID == "dead-code" || strings.HasPrefix(rule.ID, "lsp-") {
			err = fmt.Errorf("%s requires a local language server", rule.ID)
		}
	}
	return input, err
}

func selectFiles(all sdk.Input, options map[string]any, gi *gitignore) (sdk.Input, error) {
	input := sdk.Input{Version: 1, Roots: all.Roots, Options: options}
	var exclude []string
	if pats, ok := options["exclude"].([]any); ok {
		for _, v := range pats {
			pat, ok := v.(string)
			if !ok {
				return input, fmt.Errorf("exclude entries must be strings")
			}
			exclude = append(exclude, pat)
		}
	}
	ruleGitignore := options["useGitignore"] == true && gi != nil
	keep := func(name string, isDir bool) bool {
		if pats, ok := options["include"].([]any); ok {
			matched := false
			for _, v := range pats {
				if pattern, ok := v.(string); ok && sdk.Match(pattern, name) {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		}
		if name != "." {
			for _, pat := range exclude {
				if matchExcludePattern(pat, name, isDir) {
					return false
				}
			}
			if ruleGitignore && gi.ignored(name, isDir) {
				return false
			}
		}
		return true
	}
	for _, f := range all.Files {
		if keep(f.Path, false) {
			input.Files = append(input.Files, f)
		}
	}
	for _, dir := range all.Dirs {
		if keep(dir, true) {
			input.Dirs = append(input.Dirs, dir)
		}
	}
	return input, nil
}

// Read text only after applying every path filter. Bound total guest input
// and report incomplete scans rather than silently truncating a file.
func loadContent(ctx context.Context, fsys fs.FS, files []sdk.File) error {
	var remaining int64 = 16 << 20
	for i, f := range files {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, err := fsys.Open(f.Path)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(r, remaining+1))
		r.Close()
		if err != nil {
			return err
		}
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			continue
		}
		remaining -= int64(len(data))
		if remaining < 0 {
			return fmt.Errorf("file.content exceeds 16 MiB at %s, narrow the include patterns", f.Path)
		}
		files[i].Content = string(data)
	}
	return nil
}
