package code

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/gofacts"
)

type packageError struct {
	Err         string
	ImportStack []string
}
type listedPackage struct {
	Dir, Name, ImportPath, Export string
	GoFiles, CgoFiles             []string
	Error                         *packageError
	DepsErrors                    []packageError
}

type buildInfo struct {
	packages map[string]listedPackage
	types    types.Importer
}

func toolEvidence(ctx context.Context, root string, in sdk.Input, facts *gofacts.Facts) map[string]*buildInfo {
	boundaries, _ := in.Options["interfacePackages"].([]any)
	cycles := in.Options["runtimeCycles"] == true
	if len(boundaries) == 0 && !cycles {
		return nil
	}
	if actual, err := filepath.EvalSymlinks(root); err == nil {
		root = actual
	}
	builds := map[string]*buildInfo{}
	selected := map[string]bool{}
	for _, f := range in.Files {
		if strings.HasSuffix(f.Path, ".go") && !strings.HasSuffix(f.Path, "_test.go") {
			selected[f.Path] = true
		}
	}
	if len(selected) == 0 {
		return nil
	}
	issue := func(name, msg string) {
		facts.Issues = append(facts.Issues, sdk.Coverage{Path: name, Status: "unresolved", Message: msg})
	}
	hasOwner := false
	for _, r := range in.Roots {
		if r.Language != "go" {
			continue
		}
		relevant := false
		for p := range selected {
			if r.Path == "." || strings.HasPrefix(p, r.Path+"/") {
				relevant = true
				break
			}
		}
		if !relevant {
			continue
		}
		hasOwner = true
		info, err := loadPackages(ctx, filepath.Join(root, filepath.FromSlash(r.Path)), len(boundaries) > 0)
		if err != nil {
			issue(r.Path, "Go package evidence unavailable: "+err.Error())
			continue
		}
		var records []string
		for name := range info.packages {
			records = append(records, name)
		}
		slices.Sort(records)
		for _, name := range records {
			pkg := info.packages[name]
			if pkg.Dir == "" && pkg.Error != nil && pkg.ImportPath == "./..." {
				issue(r.Path, pkg.Error.Err)
				continue
			}
			var site string
			for _, filename := range append(pkg.GoFiles, pkg.CgoFiles...) {
				relative, err := filepath.Rel(root, filepath.Join(pkg.Dir, filename))
				if err != nil {
					continue
				}
				path := filepath.ToSlash(relative)
				if !selected[path] {
					continue
				}
				builds[path] = info
				if site == "" {
					site = path
				}
			}
			if site != "" && pkg.Error == nil {
				for _, e := range pkg.DepsErrors {
					if e.Err != "import cycle not allowed" || !cycles {
						issue(site, "Go dependency unavailable: "+e.Err)
						break
					}
				}
			}
			if pkg.Error == nil || site == "" {
				continue
			}
			if pkg.Error.Err == "import cycle not allowed" && cycles {
				facts.Items = append(facts.Items, gofacts.Fact{Path: site, Kind: "runtimeCycles", Name: "Go import cycle: " + strings.Join(pkg.Error.ImportStack, " → ")})
			} else {
				issue(site, "Go package unavailable: "+pkg.Error.Err)
			}
		}
	}
	if !hasOwner {
		issue(".", "Go type and import analysis requires a go.mod root")
	}
	return builds
}

// Reuse the active Go build context. The export data supplies actual
// interface and method sets, including aliases and embedded methods.
func loadPackages(ctx context.Context, dir string, withTypes bool) (*buildInfo, error) {
	args := []string{"list", "-e", "-deps", "-mod=readonly", "-json=Dir,Name,ImportPath,Export,GoFiles,CgoFiles,Error,DepsErrors"}
	if withTypes {
		args = append(args, "-export")
	}
	cmd := exec.CommandContext(ctx, "go", append(args, "./...")...)
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "GOTOOLCHAIN=local", "GOPROXY=off", "GOFLAGS=")
	cmd.WaitDelay = time.Second
	data, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	info := &buildInfo{packages: map[string]listedPackage{}}
	dec := json.NewDecoder(bytes.NewReader(data))
	for {
		var pkg listedPackage
		err := dec.Decode(&pkg)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		info.packages[pkg.ImportPath] = pkg
	}
	if len(info.packages) == 0 {
		return nil, errors.New("go list reported no packages")
	}
	info.types = importer.ForCompiler(token.NewFileSet(), "gc", func(name string) (io.ReadCloser, error) {
		exp := info.packages[name].Export
		if exp == "" {
			return nil, fmt.Errorf("no export data for %s", name)
		}
		return os.Open(exp)
	})
	return info, nil
}

func (b *buildInfo) importName(name, fallback string) string {
	if b != nil && b.packages[name].Name != "" {
		return b.packages[name].Name
	}
	return fallback
}

func constructor(fn *ast.FuncDecl) bool {
	if fn.Recv != nil || fn.Type.Results == nil || !strings.HasPrefix(fn.Name.Name, "New") {
		return false
	}
	suffix := strings.TrimPrefix(fn.Name.Name, "New")
	first, _ := utf8.DecodeRuneInString(suffix)
	return suffix == "" || unicode.IsUpper(first)
}

func (b *buildInfo) parameter(typ ast.Expr, aliases map[string]string, add func(ast.Node, string, string, int)) {
	if b == nil {
		return
	}
	for {
		switch p := typ.(type) {
		case *ast.StarExpr:
			typ = p.X
		case *ast.Ellipsis:
			typ = p.Elt
		case *ast.IndexExpr:
			typ = p.X
		case *ast.IndexListExpr:
			typ = p.X
		case *ast.ParenExpr:
			typ = p.X
		default:
			goto resolved
		}
	}
resolved:
	sel, ok := typ.(*ast.SelectorExpr)
	if !ok {
		return
	}
	ident, ok := sel.X.(*ast.Ident)
	if !ok || ident.Obj != nil {
		return
	}
	dep := aliases[ident.Name]
	if dep == "" {
		return
	}
	pkg, err := b.types.Import(dep)
	if err != nil {
		add(sel, "interfacePackages", dep, 0)
		return
	}
	object, ok := pkg.Scope().Lookup(sel.Sel.Name).(*types.TypeName)
	if !ok {
		add(sel, "interfacePackages", dep, 0)
		return
	}
	t := types.Unalias(object.Type())
	if _, ok := t.Underlying().(*types.Interface); ok {
		return
	}
	// Data values with no behavior are not service dependencies.
	if types.NewMethodSet(t).Len() == 0 && types.NewMethodSet(types.NewPointer(t)).Len() == 0 {
		return
	}
	add(sel, "interfacePackages", dep, 1)
}
