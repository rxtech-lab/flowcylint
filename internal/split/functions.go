package split

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/format"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var platformFile = regexp.MustCompile(`_(?:aix|android|darwin|dragonfly|freebsd|hurd|illumos|ios|js|linux|netbsd|openbsd|plan9|solaris|wasip1|windows|386|amd64|arm|arm64|loong64|mips(?:64)?(?:le)?|ppc64(?:le)?|riscv64|s390x|wasm)\.go$`)

// Keep a function at its original import path for existing callers.
// Candidates are deliberately narrow. The isolated build checks unresolved
// package references, duplicate names and the generated import.
func extract(read func(string) (string, error), names []string, folder, importPath string, count int) (Proposal, error) {
	var p Proposal
	var wrappers strings.Builder
	var pkg string
	// A new package can silently rebind names even if it builds. For example,
	// len may refer to a sibling function in the original package.
	shadowed := map[string]bool{}
	used := map[string]bool{}
	for _, name := range names {
		base := path.Base(name)
		if !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") || strings.HasPrefix(base, ".") || strings.HasPrefix(base, "_") {
			continue
		}
		before, err := read(name)
		if err != nil {
			return Proposal{}, err
		}
		fset := token.NewFileSet()
		f, err := parser.ParseFile(fset, name, before, parser.ParseComments)
		if err != nil {
			return Proposal{}, err
		}
		for id := range f.Scope.Objects {
			if types.Universe.Lookup(id) != nil {
				shadowed[id] = true
			}
		}
		if len(p.Moves) == count || platformFile.MatchString(base) {
			continue
		}
		packageName, after, body, ok := candidate(before, fset, f)
		if !ok || (pkg != "" && pkg != packageName) {
			continue
		}
		if pkg == "" {
			pkg = packageName
			fmt.Fprintf(&wrappers, "package %s\n\nimport flowcyhelpers %q\n", pkg, importPath)
		}
		target := path.Join(folder, "helpers", base)
		p.Moves = append(p.Moves, Move{name, target})
		p.Edits = append(p.Edits, Edit{target, before, after})
		wrappers.WriteString(body)
		for _, id := range f.Unresolved {
			used[id.Name] = true
		}
	}
	for name := range used {
		if shadowed[name] {
			return Proposal{}, fmt.Errorf("cannot safely move references to shadowed builtin %s", name)
		}
	}
	if len(p.Moves) != count {
		return Proposal{}, errors.New("not enough independent function files for a verified split")
	}
	body, err := format.Source([]byte(wrappers.String()))
	if err != nil {
		return Proposal{}, err
	}
	p.Edits = append(p.Edits, Edit{Path: path.Join(folder, "flowcy_helpers.go"), After: string(body)})
	return p, nil
}

func candidate(source string, fset *token.FileSet, f *ast.File) (pkg, after, wrappers string, ok bool) {
	if strings.Contains(source, "//go:") || strings.Contains(source, "// +build") {
		return
	}
	if ast.IsGenerated(f) || len(f.Decls) == 0 {
		return
	}
	// A wrapper changes the call depth and can break a direct recover.
	// Never move references to another file. Exporting foo as Foo could
	// turn its call to a sibling Foo into unbounded recursion.
	for _, id := range f.Unresolved {
		if id.Name == "recover" || types.Universe.Lookup(id.Name) == nil {
			return
		}
	}
	pkg = f.Name.Name
	f.Name.Name = "helpers"
	var body strings.Builder
	for _, decl := range f.Decls {
		fn, isFn := decl.(*ast.FuncDecl)
		if !isFn || fn.Recv != nil || fn.Type.TypeParams != nil || fn.Body == nil {
			return
		}
		original := fn.Name.Name
		// Same-file calls are resolved by the parser and absent from
		// f.Unresolved. Renaming a custom len to Len would silently
		// bind any remaining calls to the predeclared len.
		if original == "init" || original == "main" || original == "_" || types.Universe.Lookup(original) != nil {
			return
		}
		first, width := utf8.DecodeRuneInString(original)
		exported := string(unicode.ToUpper(first)) + original[width:]
		if !ast.IsExported(exported) {
			return
		}
		// Forward only ordinary named arguments.
		var args []string
		for _, field := range fn.Type.Params.List {
			if len(field.Names) == 0 {
				return
			}
			for _, id := range field.Names {
				if id.Name == "_" || id.Name == "flowcyhelpers" {
					return
				}
				arg := id.Name
				if _, spread := field.Type.(*ast.Ellipsis); spread {
					arg += "..."
				}
				args = append(args, arg)
			}
		}
		start := fset.Position(fn.Pos()).Offset
		if fn.Doc != nil {
			start = fset.Position(fn.Doc.Pos()).Offset
		}
		end := fset.Position(fn.Body.Pos()).Offset
		body.WriteString("\n")
		body.WriteString(source[start:end])
		body.WriteString("{ ")
		if fn.Type.Results != nil && len(fn.Type.Results.List) > 0 {
			body.WriteString("return ")
		}
		fmt.Fprintf(&body, "flowcyhelpers.%s(%s) }\n", exported, strings.Join(args, ","))
		fn.Name.Name = exported
	}
	var out bytes.Buffer
	if format.Node(&out, fset, f) != nil {
		return
	}
	return pkg, out.String(), body.String(), true
}
