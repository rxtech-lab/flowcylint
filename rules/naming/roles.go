package main

import (
	"path"
	"slices"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func classify(r sdk.Root, name string, dir bool) kind {
	rel := strings.TrimPrefix(name, r.Path+"/")
	base := path.Base(name)
	item := kind{role: "folder", stem: base}
	if !dir {
		item.role = "file"
		item.suffix = path.Ext(base)
		item.stem = strings.TrimSuffix(base, item.suffix)
	}
	if strings.HasPrefix(base, ".") {
		return kind{fixed: true}
	}
	switch r.Language {
	case "go":
		switch {
		case dir && path.Dir(rel) == "rules":
			item.role, item.style = "rule ID", "kebab-case"
		case dir && (rel == "cmd" || base == "testdata"):
			item.fixed = true
		case dir:
			item.role, item.style = "Go package", "lowercase"
		case base == "go.mod" || base == "go.sum" || base == "go.work" || base == "go.work.sum":
			item.fixed = true
		case item.suffix == ".go":
			item.role, item.style = "Go source", "snake_case"
			if item.peel("_test") {
				item.role = "test"
			}
			item.peelPlatform()
		}
	case "swift":
		switch {
		case dir && slices.Contains(r.Targets, rel):
			item.fixed = true
		case dir && (strings.HasSuffix(base, ".xcassets") || strings.HasSuffix(base, ".lproj") || strings.HasSuffix(base, ".xcodeproj") || strings.HasSuffix(base, ".xcworkspace")):
			item.fixed = true
		case strings.Contains(rel, ".xcassets/") || strings.Contains(rel, ".xcodeproj/"):
			item.fixed = true
		case base == "Package.swift" || base == "Package.resolved":
			item.fixed = true
		case !dir && item.suffix == ".swift":
			item.role, item.style = "Swift source", "PascalCase"
			if strings.Contains(item.stem, "+") {
				item.role = "Swift extension"
			}
		}
	case "python":
		switch {
		case dir && packageFolder(r, rel):
			item.role, item.style = "Python package", "snake_case"
		case !dir && (base == "__init__.py" || base == "__main__.py" || base == "pyproject.toml"):
			item.fixed = true
		case item.suffix == ".py" || item.suffix == ".pyi":
			item.role, item.style = "Python module", "snake_case"
			if strings.HasPrefix(base, "test_") || strings.HasSuffix(item.stem, "_test") {
				item.role = "test"
			}
		}
	case "typescript", "javascript":
		if r.Preset["next"] == true && nextSpecial(rel, dir) {
			return kind{fixed: true}
		}
		if !dir {
			item.script()
		}
	}
	return item
}

func (item *kind) peel(suffix string) bool {
	if !strings.HasSuffix(item.stem, suffix) {
		return false
	}
	item.stem = strings.TrimSuffix(item.stem, suffix)
	item.suffix = suffix + item.suffix
	return true
}

func (item *kind) peelPlatform() {
	for _, suffixes := range []string{
		"386 amd64 arm arm64 loong64 mips mipsle mips64 mips64le ppc64 ppc64le riscv64 s390x wasm",
		"aix android darwin dragonfly freebsd illumos ios js linux netbsd openbsd plan9 solaris wasip1 windows",
	} {
		for _, suffix := range strings.Fields(suffixes) {
			if item.peel("_" + suffix) {
				break
			}
		}
	}
}

func packageFolder(r sdk.Root, rel string) bool {
	if strings.HasPrefix(rel, "src/") {
		return true
	}
	for _, name := range r.Targets {
		if rel == name || strings.HasPrefix(rel, name+"/") {
			return true
		}
	}
	return false
}

func (item *kind) script() {
	switch item.stem + item.suffix {
	case "package.json", "package-lock.json", "tsconfig.json", "jsconfig.json":
		item.fixed = true
		return
	}
	switch item.suffix {
	case ".ts", ".mts", ".cts", ".js", ".mjs", ".cjs":
		item.role, item.style = "module", "camelCase"
	case ".tsx", ".jsx":
		item.role, item.style = "component", "PascalCase"
	default:
		return
	}
	if (item.suffix == ".ts" || item.suffix == ".mts" || item.suffix == ".cts") && item.peel(".d") {
		item.role = "declaration"
		return
	}
	if item.peel(".test") || item.peel(".spec") {
		item.role = "test"
		return
	}
	if item.peel(".config") {
		item.role, item.style = "tool", "lowercase"
	}
}

func nextSpecial(rel string, dir bool) bool {
	rel = strings.TrimPrefix(rel, "src/")
	if !strings.HasPrefix(rel, "app/") && !strings.HasPrefix(rel, "pages/") {
		return false
	}
	stem := path.Base(rel)
	if !dir {
		switch path.Ext(stem) {
		case ".ts", ".js", ".tsx", ".jsx":
			stem = strings.TrimSuffix(stem, path.Ext(stem))
		default:
			return false
		}
		if strings.HasPrefix(rel, "app/") {
			switch stem {
			case "layout", "page", "default", "route", "template", "loading", "error", "global-error", "not-found", "unauthorized", "forbidden", "sitemap", "robots", "manifest", "icon", "apple-icon", "opengraph-image", "twitter-image":
				return true
			}
		} else {
			switch stem {
			case "_app", "_document", "_error", "index", "404", "500":
				return true
			}
		}
	}
	return (strings.HasPrefix(stem, "[") && strings.HasSuffix(stem, "]")) ||
		(dir && strings.HasPrefix(rel, "app/") && ((strings.HasPrefix(stem, "(") && strings.HasSuffix(stem, ")")) || strings.HasPrefix(stem, "@")))
}
