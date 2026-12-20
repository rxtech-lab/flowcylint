package policy

import (
	"context"
	"encoding/json"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
)

func TestLayersAndConflicts(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := Store{rules, t.TempDir()}
	q := Params{Root: t.TempDir(), Scope: "global", Draft: json.RawMessage(`{"schemaVersion":1,"afterTurn":true,"rules":{"swiftui-missing-environment":{"enabled":true,"options":{"useLsp":false}}}}`)}
	id := "swiftui-missing-environment"
	view, e := s.Resolve(q)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = os.Stat(s.path(q.Root, q.Scope)); !os.IsNotExist(e) {
		t.Fatal("preview wrote a file")
	}
	if v := view.Effective[id]; !v.Enabled || v.Options["useLsp"] != false || v.Sources["enabled"] != "global" {
		t.Fatal(v)
	}
	q.Revision = view.Revision
	if _, e = s.Save(context.Background(), q); e != nil {
		t.Fatal(e)
	}
	q.Scope = "project"
	q.Draft = json.RawMessage(`{"schemaVersion":1,"rules":{"swiftui-missing-environment":{"enabled":false}}}`)
	view, e = s.Resolve(q)
	if e != nil {
		t.Fatal(e)
	}
	if v := view.Effective[id]; v.Enabled || v.Sources["enabled"] != "project" || v.Options["useLsp"] != false || !view.AfterTurn {
		t.Fatal(v)
	}
	var wins atomic.Int32
	var group sync.WaitGroup
	for range 4 {
		group.Go(func() {
			if _, err := s.Save(context.Background(), q); err == nil {
				wins.Add(1)
			}
		})
	}
	group.Wait()
	if wins.Load() != 1 {
		t.Fatalf("%d revisions won", wins.Load())
	}
	q.Draft = json.RawMessage(`{"schemaVersion":1,"rules":{}}`)
	if _, e = s.Save(context.Background(), q); e == nil {
		t.Fatal("accepted stale revision")
	}
	view, e = s.Resolve(q)
	if e != nil || !view.Effective[id].Enabled {
		t.Fatal(e, view.Effective[id])
	}
	q.ProjectOnly = true
	view, e = s.Resolve(q)
	if e != nil || view.Effective[id].Enabled || view.Effective[id].Options["useLsp"] != true || view.AfterTurn {
		t.Fatal(e, view.Effective[id])
	}
	for _, bad := range []string{`{"schemaVersion":2}`, `{"schemaVersion":1,"rules":{"bad":{}}}`, `{"schemaVersion":1,"rules":{"swiftui-missing-environment":{"options":{"useLsp":1}}}}`, `{"schemaVersion":1,"rules":{"max-file-lines":{"options":{"maxLines":0}}}}`} {
		q.Draft = []byte(bad)
		if _, e = s.Resolve(q); e == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, e = os.Stat(filepath.Join(q.Root, ".flowcycode", "lint.yaml")); e != nil {
		t.Fatal(e)
	}
}
func TestSeverityAndExemptions(t *testing.T) {
	rules, _, _ := catalog.Load()
	s := Store{rules, t.TempDir()}
	p, err := s.Resolve(Params{Root: t.TempDir(), Draft: []byte(`{"schemaVersion":1,"overrides":[{"rule":"naming","path":"src/**","severity":"error"}],"baseline":[{"rule":"naming","path":"src/a","message":"old"}],"exceptions":[{"rule":"naming","path":"tests/**","reason":"fixtures"}]}`)})
	if err != nil {
		t.Fatal(err)
	}
	f := sdk.Finding{Path: "src/a", Rule: "naming", Message: "old"}
	if p.Accept(&f) {
		t.Fatal("baseline ignored")
	}
	f.Message = "new"
	if !p.Accept(&f) || f.Severity != "error" {
		t.Fatal(f)
	}
	f.Path = "tests/file"
	if p.Accept(&f) {
		t.Fatal("exception ignored")
	}
}

func TestInvalidGlobInRuleOptions(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := Store{rules, t.TempDir()}
	for _, rule := range []string{
		`"naming":{"options":{"overrides":[{"path":"[bad"}]}}`,
		`"go-structure":{"options":{"settingsLoaders":["broken["]}}`,
		`"layout":{"options":{"allowedTrees":["[]"]}}`,
		`"max-file-lines":{"options":{"include":[""]}}`,
		`"max-file-lines":{"options":{"exclude":[""]}}`,
		`"max-file-lines":{"options":{"exclude":["[bad"]}}`,
		`"swiftui-missing-environment":{"options":{"exclude":["[bad"]}}`,
		`"max-file-lines":{"options":{"useGitignore":"yes"}}`,
	} {
		if _, err := s.Resolve(Params{Root: t.TempDir(), Draft: []byte(`{"schemaVersion":1,"rules":{` + rule + `}}`)}); err == nil {
			t.Fatal("accepted invalid option", rule)
		}
	}
}

func TestRuleExcludeAndGitignorePolicy(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	s := Store{rules, t.TempDir()}
	root := t.TempDir()
	view, err := s.Resolve(Params{Root: root})
	if err != nil {
		t.Fatal(err)
	}
	if view.UseGitignore || view.Sources["useGitignore"] != "catalog" {
		t.Fatalf("unexpected default useGitignore: %v (%s)", view.UseGitignore, view.Sources["useGitignore"])
	}
	for _, r := range rules {
		eff := view.Effective[r.ID]
		if _, ok := eff.Options["exclude"].([]any); !ok {
			t.Fatalf("%s missing default exclude option", r.ID)
		}
		if eff.Options["useGitignore"] != true {
			t.Fatalf("%s missing default useGitignore option", r.ID)
		}
	}
	globalDraft := json.RawMessage(`{"schemaVersion":1,"useGitignore":true,"rules":{"max-file-lines":{"options":{"exclude":["generated/**"],"useGitignore":true}}}}`)
	gView, err := s.Resolve(Params{Root: root, Scope: "global", Draft: globalDraft})
	if err != nil {
		t.Fatal(err)
	}
	if !gView.UseGitignore || gView.Sources["useGitignore"] != "global" {
		t.Fatalf("unexpected global useGitignore: %v (%s)", gView.UseGitignore, gView.Sources["useGitignore"])
	}
	if _, err = s.Save(context.Background(), Params{Root: root, Scope: "global", Draft: globalDraft, Revision: gView.Revision}); err != nil {
		t.Fatal(err)
	}
	pView, err := s.Resolve(Params{Root: root, Scope: "project", Draft: json.RawMessage(`{"schemaVersion":1,"useGitignore":false,"rules":{"max-file-lines":{"options":{"exclude":["vendor/**"]}}}}`)})
	if err != nil {
		t.Fatal(err)
	}
	if pView.UseGitignore || pView.Sources["useGitignore"] != "project" {
		t.Fatalf("project override did not disable useGitignore: %v (%s)", pView.UseGitignore, pView.Sources["useGitignore"])
	}
	mfl := pView.Effective["max-file-lines"]
	if mfl.Options["useGitignore"] != true || mfl.Sources["options.useGitignore"] != "global" {
		t.Fatalf("rule useGitignore not inherited from global: %+v", mfl)
	}
	excl, _ := mfl.Options["exclude"].([]any)
	if len(excl) != 1 || excl[0] != "vendor/**" || mfl.Sources["options.exclude"] != "project" {
		t.Fatalf("rule exclude not overridden by project: %+v", mfl)
	}
}
