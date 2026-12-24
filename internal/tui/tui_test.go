package tui

import (
	tea "github.com/charmbracelet/bubbletea"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"testing"
)

func TestEditAndInherit(t *testing.T) {
	rules, _, _ := catalog.Load()
	m := &model{q: engine.Query{Params: policy.Params{Root: t.TempDir(), Scope: "global"}}, e: &engine.Engine{Store: policy.Store{Catalog: rules, ConfigDir: t.TempDir()}}, drafts: map[string]policy.Params{}}
	for i, r := range rules {
		if r.ID == "swiftui-missing-environment" {
			m.index = i
		}
	}
	if err := m.reload(); err != nil {
		t.Fatal(err)
	}
	key := func(k string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	key("enter")
	key("s")
	key("g")
	key("enter")
	if m.p.Effective[m.id()].Enabled {
		t.Fatal(m.View())
	}
	key("i")
	if !m.p.Effective[m.id()].Enabled || m.p.Effective[m.id()].Sources["enabled"] != "global" {
		t.Fatal(m.View())
	}
	for m.fields()[m.cursor] != "useLsp" {
		key("down")
	}
	key("enter")
	if m.p.Effective[m.id()].Options["useLsp"] != false {
		t.Fatal(m.View())
	}
	for m.fields()[m.cursor] != "useGitignore" {
		key("down")
	}
	key("enter")
	if m.p.Effective[m.id()].Options["useGitignore"] != false {
		t.Fatal(m.View())
	}
	for m.fields()[m.cursor] != "workspace.useGitignore" {
		key("down")
	}
	key("enter")
	if !m.p.UseGitignore || m.p.Sources["useGitignore"] != "project" {
		t.Fatal(m.View())
	}
	key("i")
	if m.p.UseGitignore || m.p.Sources["useGitignore"] != "catalog" {
		t.Fatal(m.View())
	}
}

func TestMaskedGlobalOverrideAndPreview(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store := policy.Store{Catalog: rules, ConfigDir: t.TempDir()}
	params := policy.Params{Root: root, Scope: "project", Revision: "absent", Draft: []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false}}}`)}
	if _, err = store.Save(t.Context(), params); err != nil {
		t.Fatal(err)
	}
	m := &model{height: 20, q: engine.Query{Params: policy.Params{Root: root, Scope: "global"}}, e: &engine.Engine{Store: store}, drafts: map[string]policy.Params{}}
	if err = m.reload(); err != nil {
		t.Fatal(err)
	}
	key := func(k string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}) }
	key("enter")
	if m.selection("enabled") != true || m.p.Effective[m.id()].Enabled {
		t.Fatal(m.View())
	}
	key("enter")
	if m.selection("enabled") != false {
		t.Fatal(m.View())
	}
	key("i")
	if m.selection("enabled") != nil {
		t.Fatal(m.View())
	}
	key("up")
	key("enter")
	if !m.p.AfterTurn || m.p.Sources["afterTurn"] != "global" {
		t.Fatal(m.View())
	}
	key("s")
	key("g")
	key("i")
	if m.p.Sources["afterTurn"] != "global" {
		t.Fatal(m.View())
	}
	m.results = []string{"one", "two", "three"}
	key("pgdown")
	if m.offset != 2 {
		t.Fatal(m.View())
	}
	key("esc")
	if m.results != nil {
		t.Fatal(m.View())
	}
}

func TestPreviewProgress(t *testing.T) {
	m := &model{busy: func() {}}
	m.Update(engine.Progress{Completed: 1, Total: 2, FilesScanned: 237, Rule: "naming"})
	if m.message != " 50% · 1/2 rules · 237 files scanned · naming  Esc cancels" {
		t.Fatal(m.message)
	}
	m.Update(done{report: engine.Report{FilesScanned: 237}})
	if m.busy != nil || m.message != "Preview · exit 0 · 237 files scanned · 0 findings" {
		t.Fatal(m.message)
	}
}
