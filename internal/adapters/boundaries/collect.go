// Package boundaries gathers parameter type evidence from compiler and AST providers.
package boundaries

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os/exec"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
)

//go:embed python.py
var python string

//go:embed typescript.cjs
var typescript string

type parameter struct {
	Path, Function, Parameter, Concrete, Issue string
	Range                                      sdk.Range
}
type facts struct {
	Parameters []parameter
	Coverage   []sdk.Coverage
}

func Collect(ctx context.Context, root string, in sdk.Input) (json.RawMessage, error) {
	type group struct{ dir, tool string }
	groups := map[group][]string{}
	var order []group
	for _, file := range in.Files {
		k := group{dir: "."}
		switch path.Ext(file.Path) {
		case ".swift":
			if path.Base(file.Path) == "Package.swift" {
				continue
			}
			// Compile selected sibling files together, never unrelated targets.
			k.tool, k.dir = "swiftc", path.Dir(file.Path)
		case ".py":
			k.tool = "python3"
		case ".ts", ".tsx", ".js", ".jsx", ".mts", ".cts", ".mjs", ".cjs":
			k.tool = "node"
			for _, owner := range in.Roots {
				if (owner.Language == "typescript" || owner.Language == "javascript") && (owner.Path == "." || strings.HasPrefix(file.Path, owner.Path+"/")) {
					k.dir = owner.Path
					break
				}
			}
		default:
			continue
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], strings.TrimPrefix(file.Path, k.dir+"/"))
	}
	var out facts
	for _, k := range order {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		dir := filepath.Join(root, filepath.FromSlash(k.dir))
		names := groups[k]
		sort.Strings(names)
		var got facts
		var err error
		switch k.tool {
		case "swiftc":
			got, err = swift(ctx, dir, names)
		case "python3":
			got, err = script(ctx, dir, names, "python3", "-I", "-S", "-B", "-c", python)
		case "node":
			got, err = script(ctx, dir, names, "node", "-e", typescript)
		}
		if err != nil {
			out.Coverage = append(out.Coverage, sdk.Coverage{Path: k.dir, Status: "unresolved", Message: fmt.Sprintf("%s boundary analysis: %.500s", k.tool, err.Error())})
			continue
		}
		for _, p := range got.Parameters {
			p.Path = path.Join(k.dir, p.Path)
			out.Parameters = append(out.Parameters, p)
		}
		for _, c := range got.Coverage {
			c.Path = path.Join(k.dir, c.Path)
			out.Coverage = append(out.Coverage, c)
		}
	}
	return json.Marshal(out)
}

func script(ctx context.Context, dir string, names []string, tool string, args ...string) (facts, error) {
	var out facts
	src, _ := json.Marshal(names)
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.Dir = dir
	cmd.Stdin = bytes.NewReader(src)
	cmd.WaitDelay = time.Second
	var logs bytes.Buffer
	cmd.Stderr = &logs
	raw, err := cmd.Output()
	if err != nil {
		return out, fmt.Errorf("%w %s", err, logs.String())
	}
	if err = json.Unmarshal(raw, &out); err != nil {
		return out, err
	}
	if len(out.Coverage) != len(names) {
		return out, fmt.Errorf("expected coverage for %d files, got %d", len(names), len(out.Coverage))
	}
	return out, nil
}
