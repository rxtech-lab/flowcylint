package registry

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

const (
	maxIndex  = 4 << 20
	maxModule = 32 << 20
)

var digestPattern = regexp.MustCompile(`^[a-fA-F0-9]{64}$`)

func sameOrigin(base, asset *url.URL) bool {
	return asset.User == nil && base.Scheme == asset.Scheme && strings.EqualFold(base.Host, asset.Host)
}

var client = http.Client{
	Timeout: 30 * time.Second,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		base, next := via[0].URL, req.URL
		if sameOrigin(base, next) {
			return nil
		}
		// GitHub serves release assets via short-lived signed URLs.
		if base.Host == "github.com" && next.Scheme == "https" && next.User == nil &&
			(next.Host == "release-assets.githubusercontent.com" || next.Host == "objects.githubusercontent.com") {
			return nil
		}
		return errors.New("refusing cross-origin registry redirect")
	},
}

func get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	res, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode == http.StatusNotFound {
		return nil, fmt.Errorf("%w: GET %s: %s", errUnavailable, req.URL.Path, res.Status)
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", req.URL.Path, res.Status)
	}
	return readBounded(res.Body, limit)
}

func readBounded(r io.Reader, limit int64) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, limit+1))
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("registry data exceeds %d bytes", limit)
	}
	return data, err
}

// Validate checks registry metadata and compiles the rule's input schema.
// The fetcher validates the download URL and module separately.
func (r *Record) Validate() error {
	r.Installed = false // Only the local cache can set this flag.
	if !identifier.MatchString(r.ID) || strings.TrimSpace(r.Version) == "" || !digestPattern.MatchString(r.SHA256) {
		return fmt.Errorf("invalid registry metadata for %q", r.ID)
	}
	// Preserve the same JSON shape for a plugin with no language filters or
	// requested facts. Browser and native clients expect arrays, including [].
	if r.Languages == nil {
		r.Languages = []string{}
	}
	if r.Facts == nil {
		r.Facts = []string{}
	}
	r.SHA256 = strings.ToLower(r.SHA256)
	return r.Compile()
}

func (r Record) verifyDigest() error {
	if fmt.Sprintf("%x", sha256.Sum256(r.Module)) != r.SHA256 {
		return fmt.Errorf("SHA-256 mismatch for %q", r.ID)
	}
	return nil
}

func fetch(ctx context.Context, f resolver, id, pin string, cached func(string) []byte) (Record, error) {
	r, err := f.lookup(ctx, id)
	if err != nil {
		return Record{}, err
	}
	if pin != "" && !strings.EqualFold(pin, r.SHA256) {
		return Record{}, fmt.Errorf("%w: registry SHA-256 does not match pin for %q", errUnavailable, id)
	}
	if cached != nil {
		if r.Module = cached(r.SHA256); r.Module != nil {
			return r, nil
		}
	}
	data, err := get(ctx, r.DownloadURL, maxModule)
	if err != nil {
		return Record{}, err
	}
	r.Module = data
	if err := r.ValidateModule(ctx); err != nil {
		return Record{}, err
	}
	return r, nil
}

// ValidateModule applies the same size, digest and WASI checks when publishing
// a plugin as when installing it. It never executes guest code.
func (r Record) ValidateModule(ctx context.Context) error {
	if len(r.Module) > maxModule {
		return fmt.Errorf("module for %q exceeds %d bytes", r.ID, maxModule)
	}
	if err := r.verifyDigest(); err != nil {
		return err
	}
	// Validate without instantiating. A WASM start section must never run
	// as a side effect of installing a plugin.
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfigInterpreter().WithMemoryLimitPages(4096))
	defer rt.Close(ctx)
	mod, err := rt.CompileModule(ctx, r.Module)
	if err != nil {
		return fmt.Errorf("invalid WASM for %q: %w", r.ID, err)
	}
	start := mod.ExportedFunctions()["_start"]
	if start == nil || len(start.ParamTypes()) != 0 || len(start.ResultTypes()) != 0 || len(mod.ImportedMemories()) != 0 {
		return fmt.Errorf("expected WASI command for %q", r.ID)
	}
	wasi, err := wasi_snapshot_preview1.NewBuilder(rt).Compile(ctx)
	if err != nil {
		return err
	}
	exports := wasi.ExportedFunctions()
	for _, fn := range mod.ImportedFunctions() {
		module, name, _ := fn.Import()
		host := exports[name]
		if module != wasi_snapshot_preview1.ModuleName || host == nil ||
			!slices.Equal(fn.ParamTypes(), host.ParamTypes()) || !slices.Equal(fn.ResultTypes(), host.ResultTypes()) {
			return fmt.Errorf("unsupported import %q.%q for %q", module, name, r.ID)
		}
	}
	return nil
}
