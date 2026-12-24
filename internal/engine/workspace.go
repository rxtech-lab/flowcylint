package engine

import (
	"bytes"
	"context"
	"fmt"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
)

func lines(r io.Reader, buf []byte) (int, error) {
	n := 0
	last := byte('\n')
	for {
		k, err := r.Read(buf)
		if k > 0 {
			if bytes.IndexByte(buf[:k], 0) >= 0 {
				return 0, nil
			}
			n += bytes.Count(buf[:k], []byte{'\n'})
			last = buf[k-1]
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, err
		}
	}
	if last != '\n' {
		n++
	}
	return n, nil
}
func matchExcludePattern(pat, name string, isDir bool) bool {
	dirOnly := strings.HasSuffix(pat, "/")
	if dirOnly {
		pat = strings.TrimSuffix(pat, "/")
		if pat == "" {
			return false
		}
	}
	if (!dirOnly || isDir) && sdk.Match(pat, name) {
		return true
	}
	for dir := path.Dir(name); dir != "." && dir != "/"; dir = path.Dir(dir) {
		if sdk.Match(pat, dir) {
			return true
		}
	}
	return false
}
func ignored(name string, dir bool, exclude []string) bool {
	if dir {
		switch path.Base(name) {
		case ".git", ".svn", ".hg", "node_modules", "vendor", "Pods", "Carthage", ".build", ".swiftpm", "DerivedData", "__pycache__", ".venv", "venv", ".next", "dist", "build", "target", ".cache", ".ruff_cache", ".pytest_cache":
			return true
		}
	}
	switch name {
	case ".flowcycode/lint.json.lock", ".flowcycode/lint.yaml.lock", ".flowcycode/lint.yml.lock":
		return true
	}
	if strings.HasSuffix(name, ".lock.tmp") || strings.HasSuffix(name, ".wasm") || name == "bin/flowcylint" || name == "bin/flowcylint-swift" {
		return true
	}
	for _, pat := range exclude {
		if matchExcludePattern(pat, name, dir) {
			return true
		}
	}
	return false
}

const fileProgressBatch = 100

type inventoryOptions struct {
	countLines bool
	onBatch    func(int)
}

func (opts inventoryOptions) addFile(in *sdk.Input, file sdk.File) {
	in.Files = append(in.Files, file)
	if opts.onBatch != nil && len(in.Files)%fileProgressBatch == 0 {
		opts.onBatch(len(in.Files))
	}
}

func inventory(ctx context.Context, root string, exclude []string, gi *gitignore, applyGitignore bool, opts inventoryOptions) (in sdk.Input, issues []sdk.Coverage) {
	buf := make([]byte, 64*1024)
	problem := func(name string, err error) {
		issues = append(issues, sdk.Coverage{Path: name, Rule: "workspace", Status: "unresolved", Message: err.Error()})
	}
	err := filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		rel, _ := filepath.Rel(root, file)
		name := filepath.ToSlash(rel)
		if err != nil {
			problem(name, err)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if name != "." && (ignored(name, d.IsDir(), exclude) || (applyGitignore && gi.ignored(name, d.IsDir()))) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if gi != nil {
				gi.loadDir(file, name)
			}
			in.Dirs = append(in.Dirs, name)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		record := sdk.File{Path: name}
		if opts.countLines {
			f, e := os.Open(file)
			if e == nil {
				record.Lines, e = lines(f, buf)
				f.Close()
			}
			if e != nil {
				problem(name, e)
			}
		}
		opts.addFile(&in, record)
		return nil
	})
	if err != nil {
		problem(".", err)
	}
	return
}

func inventoryFS(ctx context.Context, fsys fs.FS, exclude []string, gi *gitignore, applyGitignore bool, opts inventoryOptions) (in sdk.Input, issues []sdk.Coverage) {
	buf := make([]byte, 64*1024)
	problem := func(name string, err error) {
		issues = append(issues, sdk.Coverage{Path: name, Rule: "workspace", Status: "unresolved", Message: err.Error()})
	}
	err := fs.WalkDir(fsys, ".", func(name string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			problem(name, err)
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			return nil
		}
		if name != "." && (ignored(name, d.IsDir(), exclude) || (applyGitignore && gi.ignored(name, d.IsDir()))) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if gi != nil {
				gi.loadDirFS(fsys, name)
			}
			in.Dirs = append(in.Dirs, name)
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		record := sdk.File{Path: name}
		if opts.countLines {
			f, e := fsys.Open(name)
			if e == nil {
				record.Lines, e = lines(f, buf)
				f.Close()
			}
			if e != nil {
				problem(name, e)
			}
		}
		opts.addFile(&in, record)
		return nil
	})
	if err != nil {
		problem(".", err)
	}
	return
}

// Git's NUL format keeps both sides of renames intact, including spaces.
// If no usable index exists we conservatively rescan the working tree.
func changes(ctx context.Context, root string, paths []string, changed bool) map[string]bool {
	if !changed && len(paths) == 0 {
		return nil
	}
	if changed {
		cmd := exec.CommandContext(ctx, "git", "--no-optional-locks", "-c", "core.fsmonitor=false", "status", "--porcelain=v1", "-z", "--untracked-files=all", "--", ".")
		cmd.Dir = root
		b, e := cmd.Output()
		if e != nil {
			return nil
		}
		prefix := exec.CommandContext(ctx, "git", "rev-parse", "--show-prefix")
		prefix.Dir = root
		p, e := prefix.Output()
		if e != nil {
			return nil
		}
		entries := strings.Split(string(b), "\x00")
		for i := 0; i < len(entries); i++ {
			entry := entries[i]
			if len(entry) < 4 {
				continue
			}
			paths = append(paths, strings.TrimPrefix(entry[3:], strings.TrimSuffix(string(p), "\n")))
			if strings.ContainsAny(entry[:2], "RC") && i+1 < len(entries) {
				i++
				paths = append(paths, strings.TrimPrefix(entries[i], strings.TrimSuffix(string(p), "\n")))
			}
		}
	}
	names := map[string]bool{}
	for _, name := range paths {
		name = filepath.ToSlash(filepath.Clean(name))
		switch path.Base(name) {
		case "go.mod", "go.work", "go.sum", "Package.swift", "Package.resolved", "project.pbxproj", "package.json", "tsconfig.json", "jsconfig.json", "pyproject.toml", "setup.cfg", "setup.py", "Pipfile", "__init__.py", "lint.json", "lint.yaml", "lint.yml", ".gitignore":
			return nil
		}
		if name == "." {
			return nil
		}
		names[name] = true
		names[path.Dir(name)] = true
	}
	return names
}
func validateRoot(root string) error {
	info, err := os.Stat(root)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a directory", root)
	}
	return nil
}
