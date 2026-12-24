package policy

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/registry"
)

type scopedSource struct {
	registry.Source
	Scope string `json:"scope"`
}

func sources(layers []layer) ([]scopedSource, error) {
	result := []scopedSource{{registry.Official(), "official"}}
	seen := map[string]bool{"official": true}
	for _, layer := range layers {
		for _, source := range layer.Fetchers {
			if source.Name == "" || seen[source.Name] || source.Location == "official" {
				return nil, fmt.Errorf("missing, duplicate or reserved fetcher name %q", source.Name)
			}
			if _, err := registry.New(source); err != nil {
				return nil, fmt.Errorf("fetcher %s: %w", source.Name, err)
			}
			seen[source.Name] = true
			result = append(result, scopedSource{source, layer.scope})
		}
	}
	return result, nil
}

func findSource(list []scopedSource, name string) (registry.Source, error) {
	if name == "" {
		name = "official"
	}
	for _, s := range list {
		if s.Name == name {
			return s.Source, nil
		}
	}
	return registry.Source{}, fmt.Errorf("unknown fetcher %q", name)
}

func (s Store) cache() registry.Cache {
	return registry.Cache{Dir: filepath.Join(s.ConfigDir, "flowcylint", "plugins")}
}

// resolvePlugins builds a request-local catalog. Two projects on a shared
// stdio connection can safely use different plugins with the same ID.
func (s Store) resolvePlugins(ctx context.Context, layers []layer) ([]catalog.Rule, error) {
	rules := slices.Clone(s.Catalog)
	index := map[string]int{}
	for i, r := range rules {
		index[r.ID] = i
	}
	type binding struct {
		source       registry.Source
		pin, version string
		draft        bool
	}
	selected := map[string]binding{}
	for i, l := range layers {
		available, err := sources(layers[:i+1])
		if err != nil {
			return nil, err
		}
		for id, cfg := range l.Rules {
			if cfg.Version != "" && cfg.SHA256 == "" {
				return nil, fmt.Errorf("%s: version requires a sha256 pin", id)
			}
			old, inherited := selected[id]
			n, embedded := index[id]
			if cfg.Fetcher == "" && cfg.SHA256 == "" && (inherited || embedded && (l.draft || len(rules[n].Module) > 0)) {
				continue
			}
			source := old.source
			if cfg.Fetcher != "" || !inherited {
				source, err = findSource(available, cfg.Fetcher)
				if err != nil {
					return nil, fmt.Errorf("%s: %w", id, err)
				}
			}
			selected[id] = binding{source, cfg.SHA256, cfg.Version, l.draft && cfg.Fetcher == "" && cfg.SHA256 == ""}
		}
	}
	for _, id := range slices.Sorted(maps.Keys(selected)) {
		b := selected[id]
		n, embedded := index[id]
		record, err := s.cache().LoadPinned(b.source, id, b.pin)
		if errors.Is(err, os.ErrNotExist) {
			// Previewing a half-typed ID should not start a network request.
			if b.draft {
				return nil, fmt.Errorf("unknown rule %q, specify a fetcher to install it", id)
			}
			// A bundled module with the same digest can satisfy an official
			// pin offline even on a new machine.
			if embedded && b.source.Location == "official" && b.pin != "" &&
				strings.EqualFold(b.pin, fmt.Sprintf("%x", sha256.Sum256(rules[n].Module))) {
				continue
			}
			if b.source.Location == "official" && b.version != "" {
				record, err = s.cache().InstallRelease(ctx, b.source, id, b.pin, b.version)
			} else {
				record, err = s.cache().InstallPinned(ctx, b.source, id, b.pin)
			}
		}
		if err != nil {
			return nil, fmt.Errorf("rule %q from %s: %w", id, b.source.Name, err)
		}
		if embedded {
			// Reserved IDs use the runner's input contract and native provider
			// allowlist. A downloaded descriptor cannot select a new executable.
			local := rules[n]
			if local.Diagnostics != nil || slices.Contains([]string{"layout", "max-folder-files", "go-structure", "native", "dead-code", "boundaries", "swiftui-missing-environment"}, id) {
				local.Module = record.Module
				rules[n] = local
			} else {
				rules[n] = record.Rule
			}
		} else {
			for _, fact := range record.Facts {
				switch fact {
				case "files", "dirs", "roots", "file.lines", "file.content":
				default:
					return nil, fmt.Errorf("%s requires unsupported fact %q, update the runner", id, fact)
				}
			}
			rules = append(rules, record.Rule)
		}
	}
	return rules, nil
}

// RegistryParams is shared by the CLI and RxCode's JSON-RPC transport.
type RegistryParams struct {
	Fetcher  string `json:"fetcher"`
	Name     string `json:"name"`
	Location string `json:"location"`
	URL      string `json:"url"`
	Repo     string `json:"repo"`
	Rule     string `json:"rule"`
	SHA256   string `json:"sha256"`
	Query    string `json:"query"`
	Page     int    `json:"page"`
	PageSize int    `json:"pageSize"`
}

func (s Store) Registry(ctx context.Context, op string, q Params, args RegistryParams) (any, error) {
	if len(q.Draft) != 0 || q.FS != nil {
		return nil, errors.New("registry commands require a saved policy")
	}
	layers, err := s.readLayers(q, true)
	if err != nil {
		return nil, err
	}
	list, err := sources(layers)
	if err != nil {
		return nil, err
	}
	if op == "sources" {
		return list, nil
	}
	target := &layers[len(layers)-1]
	if op != "search" && q.Revision != "" && q.Revision != target.revision {
		return nil, errors.New("conflict: settings changed on disk, refresh before saving")
	}
	q.Revision = target.revision
	var installed registry.Record
	switch op {
	case "search", "install":
		src, err := findSource(list, args.Fetcher)
		if err != nil {
			return nil, err
		}
		if op == "search" {
			f, err := registry.New(src)
			if err != nil {
				return nil, err
			}
			if args.Page == 0 {
				args.Page = 1
			}
			if args.PageSize == 0 {
				args.PageSize = 20
			}
			page, err := f.Search(ctx, args.Query, args.Page, args.PageSize)
			if err != nil {
				return nil, err
			}
			for i, item := range page.Items {
				page.Items[i].Installed = s.cache().HasPinned(src, item.ID, item.SHA256)
			}
			return page, nil
		}
		installed, err = s.cache().InstallPinned(ctx, src, args.Rule, args.SHA256)
		if err != nil {
			return nil, err
		}
		if target.Rules == nil {
			target.Rules = map[string]Override{}
		}
		override := target.Rules[args.Rule]
		enabled := true
		override.Enabled, override.Fetcher, override.SHA256 = &enabled, src.Name, installed.SHA256
		override.Version = installed.Version
		target.Rules[args.Rule] = override
	case "add":
		target.Fetchers = append(target.Fetchers, registry.Source{Name: args.Name, Location: args.Location, URL: args.URL, Repo: args.Repo})
	case "remove":
		n := slices.IndexFunc(target.Fetchers, func(source registry.Source) bool { return source.Name == args.Name })
		if n == -1 {
			return nil, fmt.Errorf("fetcher %q is not declared in this scope", args.Name)
		}
		target.Fetchers = slices.Delete(target.Fetchers, n, n+1)
	default:
		return nil, fmt.Errorf("unknown registry command %q", op)
	}
	list, err = sources(layers)
	if err != nil {
		return nil, err
	}
	q.Draft, err = json.Marshal(target.Document)
	if err != nil {
		return nil, err
	}
	if _, err = s.Save(ctx, q); err != nil {
		return nil, err
	}
	if op == "install" {
		return installed, nil
	}
	return list, nil
}
