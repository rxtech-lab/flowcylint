package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"time"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func registryCommand(ctx context.Context, store policy.Store, args []string, enc *json.Encoder) (int, error) {
	const usage = "usage: flowcylint registry sources | add | remove | search | install [flags]"
	if len(args) == 0 {
		return 2, errors.New(usage)
	}
	var q policy.Params
	var p policy.RegistryParams
	f := flag.NewFlagSet("registry "+args[0], flag.ContinueOnError)
	f.StringVar(&q.Root, "root", ".", "workspace directory")
	f.StringVar(&q.Scope, "scope", "project", "global or project settings")
	f.BoolVar(&q.ProjectOnly, "project-only", false, "ignore personal settings")
	switch args[0] {
	case "sources":
	case "add", "remove":
		f.StringVar(&p.Name, "name", "", "fetcher name")
		if args[0] == "add" {
			f.StringVar(&p.Location, "location", "", "registry or release")
			f.StringVar(&p.URL, "url", "", "registry base URL")
			f.StringVar(&p.Repo, "repo", "", "GitHub owner/repository:tag")
		}
	case "search", "install":
		f.StringVar(&p.Fetcher, "fetcher", "official", "fetcher name")
		if args[0] == "search" {
			f.StringVar(&p.Query, "query", "", "filter by rule or language")
			f.IntVar(&p.Page, "page", 1, "page number")
			f.IntVar(&p.PageSize, "page-size", 20, "rules per page (1 to 100)")
		} else {
			f.StringVar(&p.Rule, "rule", "", "rule ID")
			f.StringVar(&p.SHA256, "sha256", "", "expected WASM digest")
		}
	case "--help", "-h":
		fmt.Println(usage)
		return 0, nil
	default:
		return 2, errors.New(usage)
	}
	if err := f.Parse(args[1:]); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0, nil
		}
		return 2, err
	}
	if f.NArg() > 0 {
		return 2, fmt.Errorf("unexpected argument %q", f.Arg(0))
	}
	if args[0] == "search" && (p.Page < 1 || p.PageSize < 1) {
		return 2, errors.New("page and page-size must be positive")
	}
	ctx, cancel := context.WithTimeout(ctx, 150*time.Second)
	defer cancel()
	result, err := store.Registry(ctx, args[0], q, p)
	if err != nil {
		return 2, err
	}
	return 0, enc.Encode(result)
}
