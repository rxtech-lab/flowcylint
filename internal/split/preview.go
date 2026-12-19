// Package split proposes a conservative subset of folder reorganizations.
// A proposal describes all changes. Apply accepts a revision, never client-
// supplied file contents or destinations.
package split

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

type Move struct {
	From string `json:"from"`
	To   string `json:"to"`
}
type Edit struct {
	Path   string `json:"path"`
	Before string `json:"before"`
	After  string `json:"after"`
}
type Proposal struct {
	Moves    []Move `json:"moves"`
	Edits    []Edit `json:"edits"`
	Revision string `json:"revision"`
}

type file struct {
	contents string
	mode     fs.FileMode
}
type snapshot struct {
	files  map[string]file
	names  []string
	module string
	digest string
}

var ErrStale = errors.New("the working tree or proposal changed, refresh the split preview")

func Preview(ctx context.Context, root, folder string, limit int) (Proposal, error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return Proposal{}, err
	}
	defer r.Close()
	_, plan, err := prepare(ctx, r, folder, limit, "")
	return plan, err
}

func prepare(ctx context.Context, r *os.Root, folder string, limit int, want string) (snapshot, Proposal, error) {
	var s snapshot
	if !fs.ValidPath(folder) || strings.ContainsAny(folder, "\\:") || limit < 1 {
		return s, Proposal{}, errors.New("expected a local folder and positive file limit")
	}
	if err := s.capture(ctx, r, folder); err != nil {
		return s, Proposal{}, err
	}
	p, err := propose(s, folder, limit)
	if err != nil {
		if want != "" {
			return s, Proposal{}, fmt.Errorf("%w: %v", ErrStale, err)
		}
		return s, Proposal{}, err
	}
	encoded, _ := json.Marshal(p)
	p.Revision = fmt.Sprintf("%x", sha256.Sum256(fmt.Appendf(nil, "%s:%d:%s", s.digest, limit, encoded)))
	if want != "" && p.Revision != want {
		return s, Proposal{}, ErrStale
	}
	if err := s.validate(ctx, p); err != nil {
		return s, Proposal{}, err
	}
	return s, p, nil
}

func (s *snapshot) findModule(r *os.Root, folder string) error {
	for dir := folder; ; dir = path.Dir(dir) {
		if name := path.Base(dir); dir != "." && (strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "testdata" || name == "vendor") {
			return errors.New("the Go build excludes this directory")
		}
		if info, err := r.Lstat(filepath.FromSlash(dir)); err != nil || !info.IsDir() {
			return fmt.Errorf("not a local directory: %s", dir)
		}
		if s.module == "" {
			if info, err := r.Lstat(filepath.FromSlash(path.Join(dir, "go.mod"))); err == nil && info.Mode().IsRegular() {
				s.module = dir
			}
		}
		if dir == "." {
			break
		}
	}
	if s.module == "" {
		return errors.New("review is available only within a Go module")
	}
	return nil
}

func (s *snapshot) capture(ctx context.Context, r *os.Root, folder string) error {
	if err := s.findModule(r, folder); err != nil {
		return err
	}
	h := sha256.New()
	s.files = map[string]file{}
	var size int64
	err := fs.WalkDir(r.FS(), s.module, func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if strings.EqualFold(name, path.Join(folder, "helpers")) || strings.EqualFold(name, path.Join(folder, "flowcy_helpers.go")) {
			return fmt.Errorf("%w: %s already exists", ErrStale, name)
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".hg", ".svn", "node_modules", ".build":
				return fs.SkipDir
			}
			fmt.Fprintf(h, "directory %q\n", name)
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported link or special file: %s", name)
		}
		size += info.Size()
		if size > 128<<20 {
			return errors.New("module exceeds the 128 MiB review limit")
		}
		data, err := r.ReadFile(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		s.files[name] = file{string(data), info.Mode().Perm()}
		s.names = append(s.names, name)
		fmt.Fprintf(h, "file %q %o %x\n", name, info.Mode(), sha256.Sum256(data))
		return nil
	})
	s.digest = fmt.Sprintf("%x", h.Sum(nil))
	return err
}

var moduleName = regexp.MustCompile(`(?m)^module\s+([a-zA-Z0-9._/~+-]+)\s*$`)
var replacement = regexp.MustCompile(`(?m)^\s*replace\b`)

func propose(s snapshot, folder string, limit int) (Proposal, error) {
	return enumerate(s.module, s.names, folder, limit, func(name string) (string, error) { return s.files[name].contents, nil })
}

func enumerate(moduleDir string, files []string, folder string, limit int, read func(string) (string, error)) (Proposal, error) {
	module, err := read(path.Join(moduleDir, "go.mod"))
	if err != nil {
		return Proposal{}, err
	}
	match := moduleName.FindStringSubmatch(module)
	if match == nil || replacement.MatchString(module) {
		return Proposal{}, errors.New("review requires a named Go module without replace directives")
	}
	names := []string{}
	for _, name := range files {
		if path.Dir(name) == folder {
			names = append(names, name)
		}
	}
	if len(names) <= limit {
		return Proposal{}, errors.New("the folder does not exceed the limit")
	}
	count := len(names) - limit + 1 // leave room for the forwarding declarations
	if count > limit {
		return Proposal{}, errors.New("a single helpers subpackage cannot meet this limit")
	}
	sort.Strings(names)
	dir := strings.TrimPrefix(strings.TrimPrefix(folder, moduleDir), "/")
	return extract(read, names, folder, path.Join(match[1], dir, "helpers"), count)
}

func (s snapshot) validate(ctx context.Context, p Proposal) error {
	temp, err := os.MkdirTemp("", "flowcylint-split-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	var moves = map[string]bool{}
	for _, m := range p.Moves {
		moves[m.From] = true
	}
	write := func(name, content string) error {
		dest := filepath.Join(temp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0700); err != nil {
			return err
		}
		return os.WriteFile(dest, []byte(content), 0600)
	}
	for _, name := range s.names {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !moves[name] {
			if err := write(name, s.files[name].contents); err != nil {
				return err
			}
		}
	}
	for _, e := range p.Edits {
		if err := write(e.Path, e.After); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	// No test binaries, package scripts, network access or cgo are needed.
	cmd := exec.CommandContext(ctx, "go", "build", "-mod=readonly", "-buildvcs=false", "./...")
	cmd.Dir = filepath.Join(temp, filepath.FromSlash(s.module))
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=", "GOENV=off", "GOPROXY=off", "GOSUMDB=off", "GOTOOLCHAIN=local", "CGO_ENABLED=0", "GOEXPERIMENT=")
	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("isolated Go build failed: %w\n%.2048s", err, output)
	}
	return nil
}
