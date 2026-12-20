package code

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/gofacts"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path"
	"strconv"
	"strings"
	"unicode/utf16"
)

func documented(group *ast.CommentGroup) bool {
	for _, line := range strings.Split(group.Text(), "\n") {
		if text := strings.TrimSpace(line); text != "" && !strings.HasPrefix(text, "nolint") {
			return true
		}
	}
	return false
}

func Collect(ctx context.Context, root string, in sdk.Input) (json.RawMessage, error) {
	return collect(ctx, root, os.DirFS(root), in)
}

func CollectFS(ctx context.Context, fsys fs.FS, in sdk.Input) (json.RawMessage, error) {
	return collect(ctx, "", fsys, in)
}

func collect(ctx context.Context, root string, fsys fs.FS, in sdk.Input) (json.RawMessage, error) {
	var facts gofacts.Facts
	var builds map[string]*buildInfo
	if root != "" {
		builds = toolEvidence(ctx, root, in, &facts)
	} else {
		boundaries, _ := in.Options["interfacePackages"].([]any)
		if len(boundaries) > 0 || in.Options["runtimeCycles"] == true {
			facts.Issues = append(facts.Issues, sdk.Coverage{Path: ".", Status: "unresolved", Message: "Go package evidence requires an OS directory root"})
		}
	}
	for _, file := range in.Files {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if !strings.HasSuffix(file.Path, ".go") {
			continue
		}
		src, err := fs.ReadFile(fsys, file.Path)
		set := token.NewFileSet()
		var f *ast.File
		if err == nil {
			f, err = parser.ParseFile(set, file.Path, src, parser.ParseComments)
		}
		if err != nil {
			facts.Issues = append(facts.Issues, sdk.Coverage{Path: file.Path, Status: "unresolved", Message: err.Error()})
			continue
		}
		if ast.IsGenerated(f) {
			continue
		}
		pos := func(p token.Pos) sdk.Position {
			v := set.PositionFor(p, false)
			return sdk.Position{Line: v.Line - 1, Character: len(utf16.Encode([]rune(string(src[v.Offset-v.Column+1 : v.Offset]))))}
		}
		add := func(node ast.Node, k, name string, n int) {
			facts.Items = append(facts.Items, gofacts.Fact{Path: file.Path, Range: sdk.Range{Start: pos(node.Pos()), End: pos(node.End())}, Kind: k, Name: name, Count: n})
		}
		add(f.Name, "maxDeclarations", "declarations", len(f.Decls))
		aliases := map[string]string{}
		for _, imp := range f.Imports {
			name, _ := strconv.Unquote(imp.Path.Value)
			alias := builds[file.Path].importName(name, path.Base(name))
			if imp.Name != nil {
				alias = imp.Name.Name
			}
			aliases[alias] = name
			add(imp, "forbiddenImports", name, 0)
		}
		// Inspect the entire file, including package initializers and closures.
		if loaders, _ := in.Options["settingsLoaders"].([]any); len(loaders) > 0 {
			ast.Inspect(f, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || (sel.Sel.Name != "Getenv" && sel.Sel.Name != "LookupEnv") {
					return true
				}
				if x, ok := sel.X.(*ast.Ident); ok && x.Obj == nil && aliases[x.Name] == "os" {
					add(sel, "settingsLoaders", "Read settings through a designated loader", 0)
				}
				return true
			})
		}
		for _, g := range f.Comments {
			for _, c := range g.List {
				if strings.HasPrefix(c.Text, "//nolint") {
					if _, explanation, ok := strings.Cut(c.Text[2:], "//"); ok && strings.TrimSpace(explanation) != "" {
						continue
					}
					add(c, "unexplainedSuppressions", "Explain this suppression", 0)
				}
			}
		}
		for _, d := range f.Decls {
			switch decl := d.(type) {
			case *ast.GenDecl:
				for _, s := range decl.Specs {
					if t, ok := s.(*ast.TypeSpec); ok {
						if t.Name.IsExported() && !documented(decl.Doc) && !documented(t.Doc) {
							add(t.Name, "publicComments", "Document "+t.Name.Name, 0)
						}
						if t.Name.IsExported() {
							add(t.Name, "primaryType", t.Name.Name, 0)
						}
					}
					if v, ok := s.(*ast.ValueSpec); ok && !documented(decl.Doc) && !documented(v.Doc) {
						for _, n := range v.Names {
							if n.IsExported() {
								add(n, "publicComments", "Document "+n.Name, 0)
							}
						}
					}
				}
			case *ast.FuncDecl:
				if decl.Name.IsExported() && !documented(decl.Doc) {
					add(decl.Name, "publicComments", "Document "+decl.Name.Name, 0)
				}
				if decl.Body == nil {
					continue
				}
				lines := pos(decl.End()).Line - pos(decl.Pos()).Line + 1
				add(decl.Name, "maxFunctionLines", "function lines", lines)
				add(decl.Name, "maxParameters", "parameters", decl.Type.Params.NumFields())
				start, end := set.Position(decl.Body.Pos()).Offset, set.Position(decl.Body.End()).Offset
				if start >= 0 && end <= len(src) && end >= start {
					add(decl.Name, "duplicateLines", fmt.Sprintf("%x", sha256.Sum256(src[start:end])), lines)
				}
				if !constructor(decl) && !strings.HasSuffix(file.Path, "_test.go") {
					for _, param := range decl.Type.Params.List {
						builds[file.Path].parameter(param.Type, aliases, add)
					}
				}
				var stack []ast.Node
				depth, peak, branches := 0, 0, 0
				ast.Inspect(decl.Body, func(n ast.Node) bool {
					if n == nil {
						if _, ok := stack[len(stack)-1].(*ast.BlockStmt); ok {
							depth--
						}
						stack = stack[:len(stack)-1]
						return true
					}
					switch v := n.(type) {
					case *ast.BlockStmt:
						depth++
						peak = max(peak, depth-1)
					case *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.CaseClause, *ast.CommClause:
						branches++
					case *ast.BasicLit:
						if v.Kind != token.INT && v.Kind != token.FLOAT || v.Value == "0" || v.Value == "1" {
							break
						}
						skip := false
						for _, anc := range stack {
							switch z := anc.(type) {
							case *ast.GenDecl, *ast.ArrayType, *ast.IndexExpr, *ast.SliceExpr:
								skip = true
							case *ast.BinaryExpr:
								switch z.Op {
								case token.EQL, token.NEQ, token.GTR, token.LSS, token.GEQ, token.LEQ:
									skip = true
								}
							}
						}
						if !skip {
							add(v, "magicNumbers", "Explain numeric literal "+v.Value, 0)
						}
					}
					stack = append(stack, n)
					return true
				})
				add(decl.Name, "maxNesting", "nesting depth", peak)
				add(decl.Name, "maxBranches", "branches", branches)
			}
		}
	}
	return json.Marshal(facts)
}
