package main

import (
	"fmt"
	"path"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func main() { sdk.Run(check) }

func check(in sdk.Input) sdk.Output {
	var out sdk.Output
	inspect := func(name string, dir bool) {
		owner := owningRoot(in.Roots, name, dir)
		item := classify(owner, name, dir)
		if item.fixed {
			return
		}
		style, source := resolve(in.Options, owner.Language, item, name, dir)
		want := item.expected(style)
		if want != path.Base(name) {
			out.Findings = append(out.Findings, sdk.Finding{
				Path: name, Message: fmt.Sprintf("Expected %q for %s (root %s, %s, %s = %s)", want, item.role, owner.Path, owner.Language, source, style),
			})
		}
	}
	for _, dir := range in.Dirs {
		if dir != "." {
			inspect(dir, true)
		}
	}
	for _, f := range in.Files {
		inspect(f.Path, false)
	}
	return out
}

// Roots are ordered deepest first by the adapter. An explicit file extension
// breaks ties between manifests that own the same directory. A nested root
// directory itself belongs to its parent.
func owningRoot(roots []sdk.Root, name string, dir bool) sdk.Root {
	selected := sdk.Root{Path: ".", Language: "project"}
	lang := ""
	if !dir {
		switch path.Ext(name) {
		case ".swift":
			lang = "swift"
		case ".go":
			lang = "go"
		case ".py", ".pyi":
			lang = "python"
		case ".js", ".jsx", ".mjs", ".cjs":
			lang = "javascript"
		case ".ts", ".tsx", ".mts", ".cts":
			lang = "typescript"
		}
	}
	for _, r := range roots {
		if r.Path != "." && !strings.HasPrefix(name, r.Path+"/") {
			continue
		}
		if selected.Language != "project" && r.Path != selected.Path {
			break
		}
		if selected.Language == "project" || lang == r.Language {
			selected = r
		}
		if lang == r.Language {
			break
		}
	}
	if (lang == "javascript" || lang == "typescript") && (selected.Language == "javascript" || selected.Language == "typescript") {
		selected.Language = lang
	}
	return selected
}

type kind struct {
	role, stem, suffix, style string
	fixed                     bool
}

func resolve(opts map[string]any, lang string, item kind, name string, dir bool) (style, source string) {
	key := "files"
	if dir {
		key = "folders"
	}
	style, _ = opts[key].(string)
	source = key
	if item.style != "" {
		style = item.style
		source = lang + " convention"
	}
	apply := func(data map[string]any, where string) {
		set := func(k string) {
			if v, ok := data[k].(string); ok {
				style, source = v, where+"."+k
			}
		}
		set(key)
		switch item.role {
		case "component":
			set("components")
		case "test":
			set("tests")
		}
	}
	presets, _ := opts["presets"].(map[string]any)
	preset, _ := presets[lang].(map[string]any)
	apply(preset, "presets."+lang)
	overrides, _ := opts["overrides"].([]any)
	for i, v := range overrides {
		rule := v.(map[string]any)
		pattern := rule["path"].(string)
		if sdk.Match(pattern, name) {
			apply(rule, fmt.Sprintf("overrides[%d] (%s)", i, pattern))
		}
	}
	return
}
