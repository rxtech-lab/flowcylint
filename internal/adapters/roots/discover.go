// Package roots discovers language boundaries from manifests only. Inferring
// a folder's owner from the current set of source extensions would change its
// spelling when its first script is added.
package roots

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"text/scanner"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

func Discover(root string, files []sdk.File) []sdk.Root {
	return DiscoverFS(os.DirFS(root), files)
}

func DiscoverFS(fsys fs.FS, files []sdk.File) []sdk.Root {
	type key struct{ dir, language string }
	found := map[key]*sdk.Root{}
	at := func(dir, language string) *sdk.Root {
		k := key{dir, language}
		if found[k] == nil {
			found[k] = &sdk.Root{Path: dir, Language: language, Preset: map[string]any{}}
		}
		return found[k]
	}
	var pythonPackages []string
	for _, file := range files {
		name := file.Path
		dir := path.Dir(name)
		read := func() string {
			data, _ := fs.ReadFile(fsys, name)
			return string(data)
		}
		switch path.Base(name) {
		case "go.mod":
			at(dir, "go")
		case "Package.swift":
			swiftPackage(at(dir, "swift"), read())
		case "project.pbxproj":
			if strings.HasSuffix(dir, ".xcodeproj") {
				xcode(at(path.Dir(dir), "swift"), read())
			}
		case "tsconfig.json":
			at(dir, "typescript")
		case "jsconfig.json":
			at(dir, "javascript")
		case "package.json":
			r := at(dir, "javascript")
			var p struct{ Dependencies, DevDependencies map[string]string }
			if json.Unmarshal([]byte(read()), &p) == nil {
				for _, m := range []map[string]string{p.Dependencies, p.DevDependencies} {
					if _, ok := m["next"]; ok {
						r.Preset["next"] = true
					}
					if _, ok := m["typescript"]; ok {
						at(dir, "typescript")
					}
				}
			}
		case "setup.py", "setup.cfg", "pyproject.toml", "Pipfile":
			r := at(dir, "python")
			if path.Base(name) == "pyproject.toml" {
				if m := projectName.FindStringSubmatch(read()); m != nil {
					r.Targets = append(r.Targets, strings.ReplaceAll(m[1], "-", "_"))
				}
			}
		case "__init__.py":
			pythonPackages = append(pythonPackages, dir)
		}
	}
	// The next package owns both TS and JS route files, including projects
	// with a local tsconfig. Keep one primary JS/TS root for neutral folders.
	for k, r := range found {
		if ts := found[key{k.dir, "typescript"}]; k.language == "javascript" && ts != nil {
			ts.Preset = r.Preset
			delete(found, k)
		}
	}
	for _, pkg := range pythonPackages {
		owner := ""
		for k := range found {
			if k.language == "python" && (k.dir == "." || pkg == k.dir || strings.HasPrefix(pkg, k.dir+"/")) && (owner == "" || owner == "." || len(k.dir) > len(owner)) {
				owner = k.dir
			}
		}
		if owner != "" && owner != pkg {
			at(owner, "python").Targets = append(at(owner, "python").Targets, strings.TrimPrefix(pkg, owner+"/"))
		}
	}
	var result []sdk.Root
	for _, r := range found {
		sort.Strings(r.Targets)
		result = append(result, *r)
	}
	sort.Slice(result, func(i, j int) bool {
		a, b := result[i], result[j]
		if a.Path == b.Path {
			return a.Language < b.Language
		}
		if a.Path == "." {
			return false
		}
		if b.Path == "." {
			return true
		}
		if len(a.Path) != len(b.Path) {
			return len(a.Path) > len(b.Path)
		}
		return a.Path < b.Path
	})
	return result
}

var (
	projectName = regexp.MustCompile(`(?ms)^\[project\][^\[]*?^name\s*=\s*["']([^"']+)`)
	native      = regexp.MustCompile(`(?s)isa\s*=\s*PBXNativeTarget\s*;.*?\bname\s*=\s*"?([^";]+)`)
)

// Literal SwiftPM target names and custom paths can be separated by nested
// dependency calls. Inspect top-level labels on each target, ignoring comments.
func swiftPackage(r *sdk.Root, source string) {
	var tokens scanner.Scanner
	tokens.Init(strings.NewReader(source))
	tokens.Mode = scanner.ScanIdents | scanner.ScanStrings | scanner.ScanComments | scanner.SkipComments
	tokens.Error = func(*scanner.Scanner, string) {}
	for kind := tokens.Scan(); kind != scanner.EOF; kind = tokens.Scan() {
		if kind != '.' || tokens.Scan() != scanner.Ident {
			continue
		}
		decl := tokens.TokenText()
		switch decl {
		case "target", "testTarget", "executableTarget", "systemLibrary", "macro", "plugin", "binaryTarget":
		default:
			continue
		}
		if tokens.Scan() != '(' {
			continue
		}
		args := map[string]string{}
		depth := 1
		for depth > 0 {
			token := tokens.Scan()
			if token == scanner.EOF {
				return
			}
			switch token {
			case '(', '[', '{':
				depth++
			case ')', ']', '}':
				depth--
			case scanner.Ident:
				label := tokens.TokenText()
				if depth == 1 && (label == "name" || label == "path") && tokens.Scan() == ':' {
					if tokens.Scan() == scanner.String {
						args[label], _ = strconv.Unquote(tokens.TokenText())
					}
				}
			}
		}
		if custom := args["path"]; custom != "" {
			r.Targets = append(r.Targets, path.Clean(custom))
		} else if name := args["name"]; name != "" {
			dir := "Sources"
			switch decl {
			case "testTarget":
				dir = "Tests"
			case "plugin":
				dir = "Plugins"
			}
			r.Targets = append(r.Targets, path.Join(dir, name))
		}
	}
}

func xcode(r *sdk.Root, source string) {
	for _, m := range native.FindAllStringSubmatch(source, -1) {
		r.Targets = append(r.Targets, m[1])
	}
}
