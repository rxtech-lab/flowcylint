package policy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	catalog "flowcylint"
	"flowcylint/sdk/v1"
	"fmt"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/gofrs/flock"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

type Settings struct {
	Enabled  bool              `json:"enabled"`
	Severity string            `json:"severity"`
	Options  map[string]any    `json:"options"`
	Sources  map[string]string `json:"sources"`
}
type Params struct {
	Root        string          `json:"root"`
	FS          fs.FS           `json:"-"`
	Scope       string          `json:"scope"`
	ProjectOnly bool            `json:"projectOnly"`
	Draft       json.RawMessage `json:"draft,omitempty"`
	Revision    string          `json:"revision"`
}
type Override struct {
	Enabled  *bool          `json:"enabled,omitempty"`
	Severity string         `json:"severity,omitempty"`
	Options  map[string]any `json:"options,omitempty"`
}
type Filter struct {
	Rule     string `json:"rule"`
	Path     string `json:"path"`
	Severity string `json:"severity,omitempty"`
	Message  string `json:"message,omitempty"`
	Reason   string `json:"reason,omitempty"`
}
type Document struct {
	SchemaVersion int                 `json:"schemaVersion"`
	Rules         map[string]Override `json:"rules,omitempty"`
	AfterTurn     *bool               `json:"afterTurn,omitempty"`
	Scheme        *string             `json:"scheme,omitempty"`
	UseGitignore  *bool               `json:"useGitignore,omitempty"`
	Exclude       []string            `json:"exclude,omitempty"`
	Overrides     []Filter            `json:"overrides,omitempty"`
	Baseline      []Filter            `json:"baseline,omitempty"`
	Exceptions    []Filter            `json:"exceptions,omitempty"`
}
type Policy struct {
	Sources   map[string]string   `json:"sources"`
	Catalog   []catalog.Rule      `json:"catalog"`
	Document  json.RawMessage     `json:"document"`
	Effective map[string]Settings `json:"effective"`
	Revision  string              `json:"revision"`
	AfterTurn    bool                `json:"afterTurn"`
	Scheme       string              `json:"scheme"`
	UseGitignore bool                `json:"useGitignore"`
	Exclude      []string            `json:"exclude"`
	file      string
	layers    []Document
}
type Store struct {
	Catalog   []catalog.Rule
	ConfigDir string
}

func New(rules []catalog.Rule) (Store, error) {
	dir, err := os.UserConfigDir()
	return Store{rules, dir}, err
}
func (s Store) Resolve(q Params) (p Policy, err error) {
	if q.Scope == "" {
		q.Scope = "project"
	}
	if q.Scope != "global" && q.Scope != "project" || q.ProjectOnly && q.Scope == "global" {
		return p, errors.New("invalid policy scope")
	}
	p.Catalog = s.Catalog
	p.Sources = map[string]string{"afterTurn": "catalog", "scheme": "catalog", "useGitignore": "catalog"}
	p.Effective = map[string]Settings{}
	for _, r := range s.Catalog {
		v := Settings{r.DefaultEnabled, r.DefaultSeverity, map[string]any{}, map[string]string{"enabled": "catalog", "severity": "catalog"}}
		props, _ := r.Schema["properties"].(map[string]any)
		for k, prop := range props {
			def, _ := prop.(map[string]any)
			if x, ok := def["default"]; ok {
				v.Options[k] = x
				v.Sources["options."+k] = "catalog"
			}
		}
		p.Effective[r.ID] = v
	}
	for _, scope := range []string{"global", "project"} {
		if q.ProjectOnly && scope == "global" {
			continue
		}
		var (
			file policyFile
			e    error
		)
		if scope == "project" && q.FS != nil {
			file, e = readFS(q.FS, filepath.ToSlash(s.path(".", "project")))
		} else {
			file, e = read(s.path(q.Root, scope))
		}
		if e != nil {
			return p, e
		}
		data := file.data
		if scope == q.Scope {
			if len(q.Draft) > 0 {
				data = q.Draft
			}
			p.Document, p.Revision, p.file = data, file.revision, file.path
		}
		if err = p.merge(scope, data); err != nil {
			return p, fmt.Errorf("%s: %w", scope, err)
		}
	}
	// An explicit workspace opt-out replaces the rule defaults, while
	// preserving individual rules that explicitly opt in.
	if !p.UseGitignore && p.Sources["useGitignore"] != "catalog" {
		for _, cfg := range p.Effective {
			if cfg.Sources["options.useGitignore"] == "catalog" {
				cfg.Options["useGitignore"] = false
				cfg.Sources["options.useGitignore"] = p.Sources["useGitignore"]
			}
		}
	}
	return p, nil
}
func (p *Policy) merge(scope string, data []byte) error {
	var d Document
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		return err
	}
	if dec.Decode(new(any)) != io.EOF || d.SchemaVersion != 1 {
		return errors.New("expected one schemaVersion 1 document")
	}
	if d.AfterTurn != nil {
		p.AfterTurn = *d.AfterTurn
		p.Sources["afterTurn"] = scope
	}
	if d.Scheme != nil {
		p.Scheme = *d.Scheme
		p.Sources["scheme"] = scope
	}
	if d.UseGitignore != nil {
		p.UseGitignore = *d.UseGitignore
		p.Sources["useGitignore"] = scope
	}
	for _, pattern := range d.Exclude {
		if !doublestar.ValidatePattern(pattern) {
			return fmt.Errorf("invalid exclusion %q", pattern)
		}
	}
	p.Exclude = append(p.Exclude, d.Exclude...)
	for i, group := range [][]Filter{d.Overrides, d.Baseline, d.Exceptions} {
		for _, f := range group {
			if _, ok := p.Effective[f.Rule]; !ok || f.Path == "" || !doublestar.ValidatePattern(f.Path) {
				return fmt.Errorf("invalid rule or path for %q", f.Rule)
			}
			if i == 0 && f.Severity != "error" && f.Severity != "warning" || i == 1 && f.Message == "" || i == 2 && f.Reason == "" {
				return fmt.Errorf("require severity for overrides, message for baseline and reason for exceptions (%s)", f.Rule)
			}
		}
	}
	for id, o := range d.Rules {
		v, ok := p.Effective[id]
		if !ok {
			return fmt.Errorf("unknown rule %q", id)
		}
		if o.Enabled != nil {
			v.Enabled = *o.Enabled
			v.Sources["enabled"] = scope
		}
		if o.Severity != "" {
			if o.Severity != "error" && o.Severity != "warning" {
				return fmt.Errorf("invalid severity for %s", id)
			}
			v.Severity = o.Severity
			v.Sources["severity"] = scope
		}
		for k, x := range o.Options {
			v.Options[k] = x
			v.Sources["options."+k] = scope
		}
		p.Effective[id] = v
	}
	for _, r := range p.Catalog {
		opts := p.Effective[r.ID].Options
		if err := r.Validator.Validate(opts); err != nil {
			return fmt.Errorf("%s options: %w", r.ID, err)
		}
		for _, name := range []string{"include", "exclude", "allowedTrees", "requiredFiles", "forbiddenImports", "interfacePackages", "settingsLoaders", "functions", "exemptFunctions", "overrides"} {
			patterns, _ := opts[name].([]any)
			for _, item := range patterns {
				if obj, ok := item.(map[string]any); ok {
					item = obj["path"]
				}
				if pat, ok := item.(string); !ok || pat == "" || !doublestar.ValidatePattern(pat) {
					return fmt.Errorf("%s: invalid %s pattern %q", r.ID, name, item)
				}
			}
		}
	}
	p.layers = append(p.layers, d)
	return nil
}
func (p Policy) Accept(f *sdk.Finding) bool {
	matches := func(o Filter) bool {
		return o.Rule == f.Rule && sdk.Match(o.Path, f.Path) && (o.Message == "" || f.Message == o.Message)
	}
	for _, d := range p.layers {
		for _, o := range d.Overrides {
			if matches(o) {
				f.Severity = o.Severity
			}
		}
		for _, group := range [][]Filter{d.Baseline, d.Exceptions} {
			for _, o := range group {
				if matches(o) {
					return false
				}
			}
		}
	}
	return true
}
func (s Store) Save(ctx context.Context, q Params) (Policy, error) {
	var empty Policy
	if len(q.Draft) == 0 || q.Revision == "" {
		return empty, errors.New("save requires draft and revision")
	}
	if _, e := s.Resolve(q); e != nil {
		return empty, e
	}
	// Use one lock per scope even when two clients disagree on the format.
	path := s.path(q.Root, q.Scope)
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return empty, err
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() {
		return empty, errors.New("policy directory must not be a symlink")
	}
	lock := flock.New(path + ".lock")
	ok, err := lock.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil {
		return empty, err
	}
	if !ok {
		return empty, errors.New("policy is locked")
	}
	defer lock.Unlock()
	p, err := s.Resolve(q)
	if err != nil {
		return empty, err
	}
	if q.Revision != p.Revision {
		return empty, errors.New("conflict: settings changed on disk, refresh before saving")
	}
	data, err := marshal(p.file, p.Document)
	if err != nil {
		return empty, err
	}
	f, err := os.CreateTemp(dir, ".lint-*.lock.tmp")
	if err != nil {
		return empty, err
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(data); err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return empty, err
	}
	if closeErr != nil {
		return empty, closeErr
	}
	if err = ctx.Err(); err != nil {
		return empty, err
	}
	if err = os.Rename(f.Name(), p.file); err != nil {
		return empty, err
	}
	q.Draft = nil
	return s.Resolve(q)
}
