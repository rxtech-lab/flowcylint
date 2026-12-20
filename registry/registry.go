// Package registry fetches FlowcyLint WASI plugins from the official registry,
// compatible registries and versioned GitHub releases.
package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"

	catalog "github.com/rxtech-lab/flowcylint"
)

// Source names an official, registry (URL) or release (owner/repo:tag) fetcher.
type Source struct {
	Name     string `json:"name" yaml:"name"`
	Location string `json:"location" yaml:"location"`
	URL      string `json:"url,omitempty" yaml:"url,omitempty"`
	Repo     string `json:"repo,omitempty" yaml:"repo,omitempty"`
}

// Record is a registry entry. Only Fetch and cache operations populate Module.
type Record struct {
	catalog.Rule
	Version     string `json:"version"`
	SHA256      string `json:"sha256"`
	DownloadURL string `json:"downloadUrl"`
	Installed   bool   `json:"installed"`
}

// Page reports a one-based page and the total count across all pages.
type Page struct {
	Items    []Record `json:"items"`
	Total    int      `json:"total"`
	Page     int      `json:"page"`
	PageSize int      `json:"pageSize"`
}

// Fetcher searches metadata and fetches a single validated plugin by exact ID.
// Pages are one-based. Search does not download modules or consult a cache.
type Fetcher interface {
	Search(ctx context.Context, query string, page, pageSize int) (Page, error)
	Fetch(ctx context.Context, id string) (Record, error)
}

// Check a pin against metadata before requesting the potentially large WASM.
type resolver interface {
	Fetcher
	lookup(ctx context.Context, id string) (Record, error)
}

var errUnavailable = errors.New("rule unavailable")

// Official returns the default registry, honoring FLOWCYLINT_REGISTRY.
func Official() Source {
	base := os.Getenv("FLOWCYLINT_REGISTRY")
	if base == "" {
		base = "https://lint.flowcy.dev"
	}
	return Source{Name: "official", Location: "official", URL: base}
}

var identifier = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)

// New validates a source and constructs a fetcher without making a request.
func New(s Source) (Fetcher, error) {
	return newFetcher(s)
}

func newFetcher(s Source) (resolver, error) {
	if s.Name != "" && !identifier.MatchString(s.Name) {
		return nil, fmt.Errorf("invalid fetcher name %q", s.Name)
	}
	if s.Name == "official" && s.Location != "official" {
		return nil, errors.New("the official fetcher name is reserved")
	}
	switch s.Location {
	case "release":
		if s.URL != "" {
			return nil, errors.New("a GitHub release requires repo, not url")
		}
		f, err := newGitHubRelease(s.Repo)
		if err != nil {
			return nil, err
		}
		return f, nil
	case "official", "registry":
		if s.Repo != "" {
			return nil, errors.New("registry fetchers do not accept repo")
		}
		if s.Location == "official" {
			base := Official().URL
			if s.URL != "" && s.URL != base {
				return nil, errors.New("use a registry fetcher for a custom URL")
			}
			s.URL = base
		}
		u, err := url.Parse(s.URL)
		if err != nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
			return nil, errors.New("expected a registry base URL without credentials, query or fragment")
		}
		local := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
		if u.Scheme != "https" && !(local && u.Scheme == "http") {
			return nil, errors.New("use HTTPS for the registry, or HTTP on localhost")
		}
		u.Path = strings.TrimRight(u.Path, "/") + "/"
		u.RawPath = ""
		f := &registryFetcher{base: u}
		if s.Location == "official" {
			return &officialRegistryFetcher{f}, nil
		}
		return f, nil
	default:
		return nil, fmt.Errorf("unknown fetcher location %q", s.Location)
	}
}

type registryFetcher struct{ base *url.URL }
type officialRegistryFetcher struct{ *registryFetcher }

func checkPage(page, size int) error {
	if page < 1 || page > 2147483647 || size < 1 || size > 100 {
		return errors.New("page must be a positive 32-bit integer and pageSize must be between 1 and 100")
	}
	return nil
}

func (f *registryFetcher) Search(ctx context.Context, query string, page, size int) (Page, error) {
	return f.list(ctx, query, "", page, size)
}

func (f *registryFetcher) list(ctx context.Context, query, id string, page, size int) (Page, error) {
	if err := checkPage(page, size); err != nil {
		return Page{}, err
	}
	u := f.base.JoinPath("api/rules")
	params := url.Values{"page": {strconv.Itoa(page)}, "pageSize": {strconv.Itoa(size)}}
	if query != "" {
		params.Set("q", query)
	}
	if id != "" {
		params.Set("id", id)
	}
	u.RawQuery = params.Encode()
	data, err := get(ctx, u.String(), maxIndex)
	if err != nil {
		return Page{}, err
	}
	var p Page
	if err := json.Unmarshal(data, &p); err != nil {
		return Page{}, fmt.Errorf("invalid registry response: %w", err)
	}
	if p.Items == nil || p.Page != page || p.PageSize != size || len(p.Items) > size || p.Total < len(p.Items) {
		return Page{}, errors.New("invalid registry pagination")
	}
	seen := map[string]bool{}
	for i := range p.Items {
		r := &p.Items[i]
		if err := r.Validate(); err != nil {
			return Page{}, err
		}
		if seen[r.ID] {
			return Page{}, fmt.Errorf("duplicate rule %q in registry", r.ID)
		}
		seen[r.ID] = true
		asset, err := f.base.Parse(r.DownloadURL)
		if err != nil || r.DownloadURL == "" || !sameOrigin(f.base, asset) || asset.Fragment != "" {
			return Page{}, fmt.Errorf("invalid registry download URL for %q", r.ID)
		}
		r.DownloadURL = asset.String()
	}
	return p, nil
}

func (f *registryFetcher) Fetch(ctx context.Context, id string) (Record, error) {
	return fetch(ctx, f, id, "", nil)
}

func (f *registryFetcher) lookup(ctx context.Context, id string) (Record, error) {
	if !identifier.MatchString(id) {
		return Record{}, fmt.Errorf("invalid rule ID %q", id)
	}
	p, err := f.list(ctx, "", id, 1, 1)
	if err != nil {
		return Record{}, err
	}
	if p.Total == 0 {
		return Record{}, fmt.Errorf("%w: %q not found in registry", errUnavailable, id)
	}
	if p.Total != 1 || len(p.Items) != 1 || p.Items[0].ID != id {
		return Record{}, fmt.Errorf("expected an exact registry match for %q", id)
	}
	return p.Items[0], nil
}
