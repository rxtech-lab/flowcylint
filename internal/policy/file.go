package policy

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rxtech-lab/flowcylint/internal/yamlutil"
)

func (s Store) path(root, scope string) string {
	if scope == "global" {
		return filepath.Join(s.ConfigDir, "flowcylint", "config.yaml")
	}
	return filepath.Join(root, ".flowcycode", "lint.yaml")
}

type policyFile struct {
	path     string
	revision string
	data     []byte
}

// Keep the existing format on save. Ambiguous layers must be resolved by the
// user, otherwise editing an apparently active file could have no effect.
func read(defaultPath string) (policyFile, error) {
	var f policyFile
	base := strings.TrimSuffix(defaultPath, ".yaml")
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		path := base + ext
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return f, err
		}
		if !info.Mode().IsRegular() {
			return f, fmt.Errorf("expected a regular policy file at %s", path)
		}
		if f.path != "" {
			return f, fmt.Errorf("conflicting policy files: keep only one of %s and %s", f.path, path)
		}
		f.path = path
	}
	if f.path == "" {
		return policyFile{defaultPath, "absent", []byte(`{"schemaVersion":1,"rules":{}}`)}, nil
	}
	data, err := os.ReadFile(f.path)
	if err != nil {
		return f, err
	}
	// Include the extension and the original bytes so renames and even
	// comment-only edits invalidate an open draft.
	ext := filepath.Ext(f.path)
	f.revision = fmt.Sprintf("%s:%x", ext, sha256.Sum256(data))
	if ext != ".json" {
		data, err = yamlutil.ToJSON(data)
		if err != nil {
			return f, fmt.Errorf("%s: %w", f.path, err)
		}
	}
	f.data = data
	return f, nil
}

func readFS(fsys fs.FS, defaultPath string) (policyFile, error) {
	var f policyFile
	base := strings.TrimSuffix(defaultPath, ".yaml")
	for _, ext := range []string{".yaml", ".yml", ".json"} {
		name := base + ext
		info, err := fs.Lstat(fsys, name)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return f, err
		}
		if !info.Mode().IsRegular() {
			return f, fmt.Errorf("expected a regular policy file at %s", name)
		}
		if f.path != "" {
			return f, fmt.Errorf("conflicting policy files: keep only one of %s and %s", f.path, name)
		}
		f.path = name
	}
	if f.path == "" {
		return policyFile{defaultPath, "absent", []byte(`{"schemaVersion":1,"rules":{}}`)}, nil
	}
	data, err := fs.ReadFile(fsys, f.path)
	if err != nil {
		return f, err
	}
	ext := path.Ext(f.path)
	f.revision = fmt.Sprintf("%s:%x", ext, sha256.Sum256(data))
	if ext != ".json" {
		data, err = yamlutil.ToJSON(data)
		if err != nil {
			return f, fmt.Errorf("%s: %w", f.path, err)
		}
	}
	f.data = data
	return f, nil
}

func marshal(path string, data []byte) ([]byte, error) {
	if filepath.Ext(path) != ".json" {
		return yamlutil.FromJSON(data)
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, data, "", "  "); err != nil {
		return nil, err
	}
	buf.WriteByte('\n')
	return buf.Bytes(), nil
}
