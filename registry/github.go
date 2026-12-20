package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type githubReleaseFetcher struct{ base string }

var releaseRepo = regexp.MustCompile(`^([a-zA-Z0-9-]+/[a-zA-Z0-9_-][a-zA-Z0-9_.-]*):([a-zA-Z0-9_][a-zA-Z0-9._+-]*)$`)

func newGitHubRelease(repo string) (*githubReleaseFetcher, error) {
	parts := releaseRepo.FindStringSubmatch(repo)
	if parts == nil || len(repo) > 512 {
		return nil, errors.New("expected release repo owner/repository:tag")
	}
	return &githubReleaseFetcher{base: "https://github.com/" + parts[1] + "/releases/download/" + parts[2] + "/"}, nil
}

func (f *githubReleaseFetcher) index(ctx context.Context) ([]Record, error) {
	data, err := get(ctx, f.base+"flowcylint-registry.json", maxIndex)
	if err != nil {
		return nil, err
	}
	var records []Record
	if err := json.Unmarshal(data, &records); err != nil || records == nil {
		return nil, errors.New("invalid GitHub release index")
	}
	seen := map[string]bool{}
	for i := range records {
		r := &records[i]
		if err := r.Validate(); err != nil {
			return nil, err
		}
		if seen[r.ID] {
			return nil, fmt.Errorf("duplicate rule %q in release", r.ID)
		}
		seen[r.ID] = true
		// A release always uses its own assets, even if this index was
		// generated for a website that publishes the same plugins.
		r.DownloadURL = f.base + r.ID + ".wasm"
	}
	return records, nil
}

func (f *githubReleaseFetcher) Search(ctx context.Context, query string, page, size int) (Page, error) {
	if err := checkPage(page, size); err != nil {
		return Page{}, err
	}
	records, err := f.index(ctx)
	if err != nil {
		return Page{}, err
	}
	query = strings.ToLower(strings.TrimSpace(query))
	p := Page{Page: page, PageSize: size, Items: []Record{}}
	for _, r := range records {
		title, _ := r.Schema["title"].(string)
		values := append([]string{r.ID, title, r.Description}, r.Languages...)
		for _, field := range append(values, r.Facts...) {
			if !strings.Contains(strings.ToLower(field), query) {
				continue
			}
			if p.Total/size == page-1 {
				p.Items = append(p.Items, r)
			}
			p.Total++
			break
		}
	}
	return p, nil
}

func (f *githubReleaseFetcher) Fetch(ctx context.Context, id string) (Record, error) {
	return fetch(ctx, f, id, "", nil)
}

func (f *githubReleaseFetcher) lookup(ctx context.Context, id string) (Record, error) {
	if !identifier.MatchString(id) {
		return Record{}, fmt.Errorf("invalid rule ID %q", id)
	}
	records, err := f.index(ctx)
	if err != nil {
		return Record{}, err
	}
	for _, r := range records {
		if r.ID == id {
			return r, nil
		}
	}
	return Record{}, fmt.Errorf("%w: %q not found in release", errUnavailable, id)
}
