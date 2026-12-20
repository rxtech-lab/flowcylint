package registry

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
)

// (module (func (export "_start"))) with a one-byte custom section payload.
func guest(version byte) []byte {
	return []byte{
		0, 97, 115, 109, 1, 0, 0, 0,
		1, 4, 1, 96, 0, 0,
		3, 2, 1, 0,
		7, 10, 1, 6, '_', 's', 't', 'a', 'r', 't', 0, 0,
		10, 4, 1, 2, 0, 11,
		0, 2, 0, version,
	}
}

func example(id string, data []byte) Record {
	return Record{
		Rule: catalog.Rule{
			ID: id, InterfaceVersion: 1, DefaultSeverity: "error",
			Languages: []string{"javascript"}, Schema: map[string]any{"type": "object"},
		},
		Version: "dev", SHA256: fmt.Sprintf("%x", sha256.Sum256(data)), DownloadURL: "assets/" + id + ".wasm",
		Installed: true, // A server cannot assert that a rule is installed.
	}
}

func TestRegistrySearchAndFetch(t *testing.T) {
	r := example("js", guest(1))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		switch req.URL.Path {
		case "/custom/api/rules":
			if q.Get("id") == "js" && q.Get("pageSize") == "1" && q.Get("page") == "1" {
				json.NewEncoder(w).Encode(Page{[]Record{r}, 1, 1, 1})
			} else if q.Get("q") == "test & js" && q.Get("page") == "2" && q.Get("pageSize") == "5" {
				json.NewEncoder(w).Encode(Page{[]Record{r}, 6, 2, 5})
			} else {
				t.Errorf("unexpected query: %v", q)
			}
		case "/custom/assets/js.wasm":
			w.Write(guest(1))
		default:
			t.Errorf("unexpected path: %s", req.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("FLOWCYLINT_REGISTRY", server.URL+"/custom")
	for _, source := range []Source{Official(), {Location: "registry", URL: server.URL + "/custom/"}} {
		f, err := New(source)
		if err != nil {
			t.Fatal(err)
		}
		p, err := f.Search(t.Context(), "test & js", 2, 5)
		if err != nil || p.Total != 6 || len(p.Items) != 1 || p.Items[0].Installed || len(p.Items[0].Module) != 0 {
			t.Fatalf("search: %+v, %v", p, err)
		}
		got, err := f.Fetch(t.Context(), "js")
		if err != nil || !bytes.Equal(got.Module, guest(1)) || got.Validator == nil || got.Installed {
			t.Fatalf("fetch: %+v, %v", got, err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := f.Fetch(ctx, "js"); !errors.Is(err, context.Canceled) {
			t.Fatalf("cancellation: %v", err)
		}
		if _, err := f.Search(t.Context(), "", 1, 101); err == nil {
			t.Fatal("accepted invalid page size")
		}
		if _, err := f.Fetch(t.Context(), "../js"); err == nil {
			t.Fatal("accepted unsafe rule id")
		}
	}
}

func TestRelease(t *testing.T) {
	f, err := New(Source{Location: "release", Repo: "rxtech-lab/flowcylint:v1.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	release := f.(*githubReleaseFetcher)
	if release.base != "https://github.com/rxtech-lab/flowcylint/releases/download/v1.0.0/" {
		t.Fatal(release.base)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/flowcylint-registry.json":
			json.NewEncoder(w).Encode([]Record{example("first", guest(1)), example("js", guest(2))})
		case "/js.wasm":
			w.Write(guest(2))
		default:
			t.Errorf("unexpected release asset %q", req.URL.Path)
		}
	}))
	defer server.Close()
	release.base = server.URL + "/"
	p, err := f.Search(t.Context(), " JavaScript ", 2, 1)
	if err != nil || p.Total != 2 || len(p.Items) != 1 || p.Items[0].ID != "js" {
		t.Fatalf("search: %+v, %v", p, err)
	}
	if _, err := f.Fetch(t.Context(), "unknown"); err == nil {
		t.Fatal("fetched unknown rule")
	}
	r, err := f.Fetch(t.Context(), "js")
	if err != nil || !bytes.Equal(r.Module, guest(2)) {
		t.Fatalf("release asset: %+v, %v", r, err)
	}
}

func TestRejectInvalidSources(t *testing.T) {
	for _, s := range []Source{
		{Location: "official", URL: "https://invalid.example"},
		{Name: "official", Location: "registry", URL: "https://invalid.example"},
		{Location: "registry", URL: "http://example.com"},
		{Location: "registry", URL: "https://user:password@example.com"},
		{Location: "registry", URL: "file:///tmp/rules"},
		{Location: "registry", URL: "https://example.com?query=x"},
		{Location: "release", Repo: "owner/repository"},
		{Location: "release", Repo: "other/../owner/repository:v1"},
		{Location: "release", Repo: "owner/repository:../v1"},
		{Location: "git"},
	} {
		if _, err := New(s); err == nil {
			t.Errorf("accepted invalid source %+v", s)
		}
	}
}

func TestRejectInvalidDownloads(t *testing.T) {
	for _, name := range []string{"wrong-id", "schema", "digest", "url", "redirect", "invalid-wasm", "missing-start", "version"} {
		t.Run(name, func(t *testing.T) {
			data := guest(1)
			switch name {
			case "invalid-wasm":
				data = []byte("not a wasm module")
			case "missing-start":
				data = data[:8]
			}
			r := example("js", data)
			switch name {
			case "wrong-id":
				r.ID = "different"
			case "schema":
				r.Schema["$ref"] = "file:///unavailable"
			case "digest":
				r.SHA256 = strings.Repeat("0", 64)
			case "url":
				r.DownloadURL = "//example.invalid/unsafe.wasm"
			case "version":
				r.InterfaceVersion = 2
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
				if req.URL.Path == "/api/rules" {
					json.NewEncoder(w).Encode(Page{[]Record{r}, 1, 1, 1})
				} else if name == "redirect" {
					http.Redirect(w, req, "https://example.invalid/unsafe.wasm", http.StatusFound)
				} else {
					w.Write(data)
				}
			}))
			defer server.Close()
			s := Source{Location: "registry", URL: server.URL}
			if _, err := (Cache{t.TempDir()}).Install(t.Context(), s, "js"); err == nil {
				t.Fatalf("installed invalid download: %s", name)
			}
		})
	}
	if _, err := readBounded(strings.NewReader("oversized"), 2); err == nil {
		t.Fatal("accepted oversized content")
	}
}

func TestCachePinningAndCorruption(t *testing.T) {
	c := Cache{t.TempDir()}
	ctx := t.Context()
	versions := make(chan byte, 3)
	versions <- 1
	versions <- 2
	versions <- 3
	close(versions)
	var version byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.URL.Path == "/api/rules" {
			version = <-versions
			json.NewEncoder(w).Encode(Page{[]Record{example("js", guest(version))}, 1, 1, 1})
			return
		}
		w.Write(guest(version))
	}))
	defer server.Close()
	s := Source{Name: "team", Location: "registry", URL: server.URL}
	if _, err := c.Load(s, "js"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache miss: %v", err)
	}
	if c.HasPinned(s, "js", example("js", guest(1)).SHA256) {
		t.Fatal("new cache has a pin")
	}
	first, err := c.Install(ctx, s, "js")
	if err != nil || !first.Installed {
		t.Fatalf("install: %v", err)
	}
	second, err := c.InstallPinned(ctx, s, "js", example("js", guest(2)).SHA256)
	if err != nil || first.SHA256 == second.SHA256 {
		t.Fatalf("update: %v", err)
	}
	if !c.HasPinned(s, "js", first.SHA256) || !c.HasPinned(s, "js", second.SHA256) {
		t.Fatal("both installed versions should be visible to a registry search")
	}
	if _, err := c.InstallPinned(ctx, s, "js", first.SHA256); err == nil {
		t.Fatal("accepted mismatched pin")
	}
	server.Close()
	old, err := c.LoadPinned(s, "js", first.SHA256)
	if err != nil || !old.Installed || !bytes.Equal(old.Module, guest(1)) {
		t.Fatalf("old version: %v", err)
	}
	current, err := c.Load(s, "js")
	if err != nil || !current.Installed || !bytes.Equal(current.Module, guest(2)) {
		t.Fatalf("current version: %v", err)
	}
	other := s
	other.URL += "/other"
	if _, err := c.Load(other, "js"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cache not isolated by source: %v", err)
	}
	key, _, err := c.resolve(s, "js", "")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(c.Dir, key+"."+second.SHA256)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	data[len(data)-1] ^= 1
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Load(s, "js"); err == nil || !strings.Contains(err.Error(), "SHA-256") {
		t.Fatalf("corruption not detected: %v", err)
	}
}

type releaseTransport struct{ server *url.URL }

func (rt releaseTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.URL.Host == "github.com" {
		req = req.Clone(req.Context())
		req.URL.Scheme, req.URL.Host = rt.server.Scheme, rt.server.Host
	}
	return http.DefaultTransport.RoundTrip(req)
}

func TestOfficialReleaseFallback(t *testing.T) {
	old, current := example("js", guest(1)), example("js", guest(2))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		switch req.URL.Path {
		case "/api/rules":
			json.NewEncoder(w).Encode(Page{[]Record{current}, 1, 1, 1})
		case "/rxtech-lab/flowcylint/releases/download/v1.0.0/flowcylint-registry.json":
			json.NewEncoder(w).Encode([]Record{old})
		case "/rxtech-lab/flowcylint/releases/download/v1.0.0/js.wasm":
			w.Write(guest(1))
		case "/assets/js.wasm":
			w.Write(guest(2))
		default:
			t.Errorf("unexpected fallback request %q", req.URL.Path)
		}
	}))
	defer server.Close()
	t.Setenv("FLOWCYLINT_REGISTRY", server.URL)
	transport := client.Transport
	defer func() { client.Transport = transport }()
	target, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client.Transport = releaseTransport{target}
	c := Cache{t.TempDir()}
	s := Official()
	if _, err := c.InstallRelease(t.Context(), s, "js", current.SHA256, "v2.0.0"); err != nil {
		t.Fatalf("current should use website: %v", err)
	}
	if _, err := c.InstallRelease(t.Context(), s, "js", old.SHA256, "1.0.0"); err != nil {
		t.Fatalf("older version should recover via release: %v", err)
	}
	if _, err := c.InstallRelease(t.Context(), s, "js", strings.Repeat("1", 64), "v1.0.0"); err == nil {
		t.Fatal("release recovery must also verify the pin")
	}
	if _, err := c.InstallRelease(t.Context(), s, "js", "", "v1.0.0"); err == nil {
		t.Fatal("accepted empty pin")
	}
	if _, err := c.InstallRelease(t.Context(), s, "js", old.SHA256, "../v1.0.0"); err == nil {
		t.Fatal("accepted unsafe release version")
	}
	got, err := c.LoadPinned(s, "js", old.SHA256)
	if err != nil || !bytes.Equal(got.Module, guest(1)) {
		t.Fatalf("old version missing from official cache: %v", err)
	}
	if got, err := c.Load(s, "js"); err != nil || got.SHA256 != current.SHA256 {
		t.Fatalf("release recovery downgraded the current rule: %v", err)
	}
}
