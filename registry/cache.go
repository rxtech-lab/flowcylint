package registry

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Cache stores one atomic bundle per source, rule and module digest. A small
// pointer file selects the latest normal install for unpinned loads.
type Cache struct{ Dir string }

func (c Cache) resolve(s Source, id, pin string) (string, resolver, error) {
	if c.Dir == "" {
		return "", nil, errors.New("missing registry cache directory")
	}
	if !identifier.MatchString(id) || (pin != "" && !digestPattern.MatchString(pin)) {
		return "", nil, errors.New("invalid rule ID or SHA-256 pin")
	}
	f, err := newFetcher(s)
	if err != nil {
		return "", nil, err
	}
	if s.Location == "official" {
		s = Official()
	}
	// Hash the tuple so no untrusted string is used as a path component.
	data, err := json.Marshal([]string{s.Location, s.Name, strings.TrimRight(s.URL, "/"), s.Repo, id})
	if err != nil {
		return "", nil, err
	}
	return fmt.Sprintf("%x", sha256.Sum256(data)), f, nil
}

func (c Cache) Load(s Source, id string) (Record, error) {
	return c.LoadPinned(s, id, "")
}

// HasPinned is a cheap presence check for search results. Use LoadPinned to
// verify the actual content before executing a module.
func (c Cache) HasPinned(s Source, id, pin string) bool {
	key, _, err := c.resolve(s, id, pin)
	if err != nil || pin == "" {
		return false
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return false
	}
	defer root.Close()
	info, err := root.Lstat(key + "." + strings.ToLower(pin))
	return err == nil && info.Mode().IsRegular() && info.Size() > 0
}

// LoadPinned returns a verified cached rule or an error matching os.ErrNotExist
// for a cache miss. An empty pin selects the current version.
func (c Cache) LoadPinned(s Source, id, pin string) (Record, error) {
	key, _, err := c.resolve(s, id, pin)
	if err != nil {
		return Record{}, err
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return Record{}, err
	}
	defer root.Close()
	if pin == "" {
		current, err := readCache(root, key+".current", 64)
		if err != nil {
			return Record{}, err
		}
		pin = string(current)
		if !digestPattern.MatchString(pin) {
			return Record{}, fmt.Errorf("invalid cache pointer for %q", id)
		}
	}
	pin = strings.ToLower(pin)
	data, err := readCache(root, key+"."+pin, maxIndex+1+maxModule)
	if err != nil {
		return Record{}, err
	}
	meta, module, ok := bytes.Cut(data, []byte{'\n'})
	var r Record
	if !ok || len(meta) > maxIndex || len(module) > maxModule || json.Unmarshal(meta, &r) != nil ||
		r.ID != id || r.SHA256 != pin {
		return Record{}, fmt.Errorf("invalid cache entry for %q", id)
	}
	if err := r.Validate(); err != nil {
		return Record{}, err
	}
	r.Module = module
	if err := r.verifyDigest(); err != nil {
		return Record{}, err
	}
	r.Installed = true
	return r, nil
}

func readCache(root *os.Root, name string, limit int64) ([]byte, error) {
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	// Cache entries are immutable snapshots. Read once into a single buffer
	// instead of repeatedly growing the slice for multi-megabyte modules.
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, errors.New("invalid registry cache file")
	}
	data := make([]byte, info.Size())
	_, err = io.ReadFull(f, data)
	return data, err
}

func (c Cache) Install(ctx context.Context, s Source, id string) (Record, error) {
	return c.InstallPinned(ctx, s, id, "")
}

// InstallPinned refreshes metadata and reuses verified bytes from this source
// when possible. A nonempty pin must match before any cache entry is changed.
func (c Cache) InstallPinned(ctx context.Context, s Source, id, pin string) (Record, error) {
	return c.install(ctx, s, id, pin, "")
}

var releaseVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+([-+][0-9a-zA-Z.+-]+)?$`)

// InstallRelease recovers a pinned official version after the website has
// advanced. Both sources must match the exact digest in the project's policy.
func (c Cache) InstallRelease(ctx context.Context, s Source, id, pin, version string) (Record, error) {
	if s.Location != "official" || pin == "" {
		return Record{}, errors.New("release recovery requires an official rule and SHA-256 pin")
	}
	return c.install(ctx, s, id, pin, version)
}

func (c Cache) install(ctx context.Context, s Source, id, pin, version string) (Record, error) {
	key, fetcher, err := c.resolve(s, id, pin)
	if err != nil {
		return Record{}, err
	}
	// Identical WASM can ship with new options or version metadata. Reuse
	// only the verified module, and repair damaged entries by downloading.
	cached := func(digest string) []byte {
		record, err := c.LoadPinned(s, id, digest)
		if err != nil {
			return nil
		}
		return record.Module
	}
	r, err := fetch(ctx, fetcher, id, pin, cached)
	historical := errors.Is(err, errUnavailable) && releaseVersion.MatchString(version)
	if historical {
		release, e := newGitHubRelease("rxtech-lab/flowcylint:v" + strings.TrimPrefix(version, "v"))
		if e != nil {
			return Record{}, e
		}
		r, err = fetch(ctx, release, id, pin, cached)
	}
	if err != nil {
		return Record{}, err
	}
	meta, err := json.Marshal(r)
	if err != nil {
		return Record{}, err
	}
	if len(meta) > maxIndex {
		return Record{}, errors.New("registry record too large")
	}
	if err := os.MkdirAll(c.Dir, 0700); err != nil {
		return Record{}, err
	}
	root, err := os.OpenRoot(c.Dir)
	if err != nil {
		return Record{}, err
	}
	defer root.Close()
	if err := writeAtomic(ctx, root, key+"."+r.SHA256, append(meta, '\n'), r.Module); err != nil {
		return Record{}, err
	}
	// Recovering an old pin in one workspace must not downgrade unpinned
	// projects which use the same registry.
	if !historical {
		if err := writeAtomic(ctx, root, key+".current", []byte(r.SHA256)); err != nil {
			return Record{}, err
		}
	}
	r.Installed = true
	return r, nil
}

func writeAtomic(ctx context.Context, root *os.Root, name string, parts ...[]byte) error {
	tmp := ".install-" + rand.Text()
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	for _, p := range parts {
		if _, err := f.Write(p); err != nil {
			f.Close()
			return err
		}
	}
	err = f.Sync()
	if closeErr := f.Close(); err != nil {
		return err
	} else if closeErr != nil {
		return closeErr
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return root.Rename(tmp, name)
}
