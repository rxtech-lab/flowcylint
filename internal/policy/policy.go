package policy

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/bmatcuk/doublestar/v4"
	"github.com/gofrs/flock"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/registry"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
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
	Version  string         `json:"version,omitempty"`
	Fetcher  string         `json:"fetcher,omitempty"`
	SHA256   string         `json:"sha256,omitempty"`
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
	Fetchers      []registry.Source   `json:"fetchers,omitempty"`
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
	Sources      map[string]string   `json:"sources"`
	Catalog      []catalog.Rule      `json:"catalog"`
	Document     json.RawMessage     `json:"document"`
	Effective    map[string]Settings `json:"effective"`
	Revision     string              `json:"revision"`
	AfterTurn    bool                `json:"afterTurn"`
	Scheme       string              `json:"scheme"`
	UseGitignore bool                `json:"useGitignore"`
	Exclude      []string            `json:"exclude"`
	file         string
	layers       []Document
}
type Store struct {
	Catalog   []catalog.Rule
	ConfigDir string
}

func New(rules []catalog.Rule) (Store, error) {
	dir, err := os.UserConfigDir()
	return Store{rules, dir}, err
}
func (s Store) Resolve(q Params) (Policy, error) {
	return s.ResolveContext(context.Background(), q)
}

func (s Store) ResolveContext(ctx context.Context, q Params) (p Policy, err error) {
	layers, err := s.readLayers(q, false)
	if err != nil {
		return p, err
	}
	p.Catalog, err = s.resolvePlugins(ctx, layers)
	if err != nil {
		return p, err
	}
	p.Sources = map[string]string{"afterTurn": "catalog", "scheme": "catalog", "useGitignore": "catalog"}
	p.Effective = map[string]Settings{}
	for _, r := range p.Catalog {
		v := Settings{r.DefaultEnabled, r.DefaultSeverity, r.Defaults(), map[string]string{"enabled": "catalog", "severity": "catalog"}}
		for k := range v.Options {
			v.Sources["options."+k] = "catalog"
		}
		p.Effective[r.ID] = v
	}
	for _, layer := range layers {
		if layer.selected {
			p.Document, p.Revision, p.file = layer.data, layer.revision, layer.path
		}
		if err = p.merge(layer.scope, layer.Document); err != nil {
			return p, fmt.Errorf("%s: %w", layer.scope, err)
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

type layer struct {
	policyFile
	Document
	scope           string
	selected, draft bool
}

// Read and decode both layers before selecting plugins. Registry commands can
// inspect or repair sources without first fetching a missing rule.
func (s Store) readLayers(q Params, sourcesOnly bool) ([]layer, error) {
	if q.Scope == "" {
		q.Scope = "project"
	}
	if q.Scope != "global" && q.Scope != "project" || q.ProjectOnly && q.Scope == "global" {
		return nil, errors.New("invalid policy scope")
	}
	var result []layer
	for _, scope := range []string{"global", "project"} {
		if q.ProjectOnly && scope == "global" || sourcesOnly && q.Scope == "global" && scope == "project" {
			continue
		}
		l := layer{scope: scope, selected: q.Scope == scope}
		var err error
		if scope == "project" && q.FS != nil {
			l.policyFile, err = readFS(q.FS, filepath.ToSlash(s.path(".", "project")))
		} else {
			l.policyFile, err = read(s.path(q.Root, scope))
		}
		if err != nil {
			return nil, err
		}
		if l.selected && len(q.Draft) > 0 {
			l.data, l.draft = q.Draft, true
		}
		dec := json.NewDecoder(bytes.NewReader(l.data))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&l.Document); err != nil {
			return nil, fmt.Errorf("%s: %w", scope, err)
		}
		if dec.Decode(new(any)) != io.EOF || l.SchemaVersion != 1 {
			return nil, errors.New("expected one schemaVersion 1 document")
		}
		result = append(result, l)
	}
	return result, nil
}

func (p *Policy) merge(scope string, d Document) error {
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
		// A project may supply required options for a plugin introduced there.
		if scope == "global" {
			if _, ok := d.Rules[r.ID]; !ok {
				continue
			}
		}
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
	if _, e := s.ResolveContext(ctx, q); e != nil {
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
	p, err := s.ResolveContext(ctx, q)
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
	return s.ResolveContext(ctx, q)
}
