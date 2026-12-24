package tui

import (
	"context"
	"encoding/json"
	"fmt"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"github.com/rxtech-lab/flowcylint/internal/yamlutil"
	"sort"
	"strings"
	"time"
)

type model struct {
	e              *engine.Engine
	q              engine.Query
	p              policy.Policy
	height, offset int
	results        []string
	index, cursor  int
	editing        string
	value          []rune
	message        string
	busy           context.CancelFunc
	drafts         map[string]policy.Params
}
type done struct {
	report engine.Report
	err    error
}

func Run(e *engine.Engine, q engine.Query) error {
	if q.Scope == "" {
		q.Scope = "project"
	}
	m := &model{height: 24, e: e, q: q, drafts: map[string]policy.Params{}}
	if err := m.reload(); err != nil {
		return err
	}
	program := tea.NewProgram(m)
	m.q.OnProgress = func(p engine.Progress) { program.Send(p) }
	_, err := program.Run()
	return err
}
func (m *model) Init() tea.Cmd { return nil }
func (m *model) reload() error {
	p, err := m.e.Store.Resolve(m.q.Params)
	if err != nil {
		return err
	}
	m.setPolicy(p)
	if m.q.Revision == "" {
		m.q.Revision = p.Revision
	}
	return nil
}
func compact(v any) string { b, _ := json.Marshal(v); return string(b) }
func (m *model) fields() []string {
	var keys []string
	for k := range m.p.Effective[m.id()].Options {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if m.id() == "swiftui-missing-environment" {
		keys = append(keys, "scheme")
	}
	keys = append(keys, "workspace.useGitignore", "afterTurn")
	return append([]string{"enabled", "severity"}, keys...)
}
func (m *model) id() string { return m.p.Catalog[m.index].ID }
func (m *model) document() map[string]any {
	var doc map[string]any
	json.Unmarshal(m.p.Document, &doc)
	return doc
}
func (m *model) change(key string, v any) error {
	doc := m.document()
	if key == "source" {
		var ok bool
		doc, ok = v.(map[string]any)
		if !ok {
			return fmt.Errorf("expected YAML mapping")
		}
	} else if key == "scheme" || key == "afterTurn" || key == "workspace.useGitignore" {
		docKey := key
		if key == "workspace.useGitignore" {
			docKey = "useGitignore"
		}
		if v == nil {
			delete(doc, docKey)
		} else {
			doc[docKey] = v
		}
	} else {
		rules, _ := doc["rules"].(map[string]any)
		if rules == nil {
			rules = map[string]any{}
		}
		r, _ := rules[m.id()].(map[string]any)
		if r == nil {
			r = map[string]any{}
		}
		target := r
		if key != "enabled" && key != "severity" {
			target, _ = r["options"].(map[string]any)
			if target == nil {
				target = map[string]any{}
			}
			r["options"] = target
		}
		if v == nil {
			delete(target, key)
		} else {
			target[key] = v
		}
		if opts, ok := r["options"].(map[string]any); ok && len(opts) == 0 {
			delete(r, "options")
		}
		if len(r) == 0 {
			delete(rules, m.id())
		} else {
			rules[m.id()] = r
		}
		doc["rules"] = rules
	}
	old := m.q.Draft
	m.q.Draft, _ = json.Marshal(doc)
	if err := m.reload(); err != nil {
		m.q.Draft = old
		return err
	}
	m.message = "Draft updated"
	return nil
}
func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch k := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = k.Height
	case engine.Progress:
		m.message = k.String() + "  Esc cancels"
	case done:
		m.busy()
		m.busy = nil
		if k.err != nil {
			m.message = k.err.Error()
			return m, nil
		}
		var b strings.Builder
		m.message = fmt.Sprintf("Preview · exit %d · %s · %d findings", k.report.ExitCode, engine.ScannedFiles(k.report.FilesScanned), len(k.report.Findings))
		for _, v := range k.report.Findings {
			fmt.Fprintf(&b, "%s:%d %s %s %s\n", v.Path, v.Range.Start.Line+1, v.Severity, v.Message, strings.Join(v.Route, " → "))
		}
		for _, c := range k.report.Coverage {
			fmt.Fprintf(&b, "%s %s %s %s\n", c.Status, c.Path, c.Message, strings.Join(c.Route, " → "))
		}
		if b.Len() > 0 {
			m.offset = 0
			m.results = strings.Split(strings.TrimSuffix(b.String(), "\n"), "\n")
		}
	case tea.KeyMsg:
		key := k.String()
		if key == "ctrl+c" {
			if m.busy != nil {
				m.busy()
				return m, nil
			}
			return m, tea.Quit
		}
		if m.busy != nil {
			if key == "esc" {
				m.busy()
			}
			return m, nil
		}
		if len(m.results) > 0 {
			switch key {
			case "q":
				return m, tea.Quit
			case "esc", "enter":
				m.results = nil
				m.message = ""
			case "down", "j":
				m.offset++
			case "up", "k":
				m.offset--
			case "pgdown":
				m.offset += max(1, m.height-4)
			case "pgup":
				m.offset -= max(1, m.height-4)
			}
			m.offset = max(0, min(len(m.results)-1, m.offset))
			return m, nil
		}
		if m.editing != "" {
			switch key {
			case "esc":
				m.editing = ""
			case "backspace":
				if len(m.value) > 0 {
					m.value = m.value[:len(m.value)-1]
				}
			case "ctrl+j":
				m.value = append(m.value, '\n')
			case "ctrl+u":
				m.value = nil
			case "enter":
				var v any
				data, err := yamlutil.ToJSON([]byte(string(m.value)))
				if err == nil {
					err = json.Unmarshal(data, &v)
				}
				if err == nil {
					err = m.change(m.editing, v)
				}
				if err != nil {
					m.message = err.Error()
				} else {
					m.editing = ""
				}
			default:
				m.value = append(m.value, k.Runes...)
			}
			return m, nil
		}
		keys := m.fields()
		field := keys[m.cursor]
		rule := m.p.Effective[m.id()]
		var err error
		switch key {
		case "q":
			return m, tea.Quit
		case "left", "right":
			delta := 1
			if key == "left" {
				delta = -1
			}
			m.index = (m.index + delta + len(m.p.Catalog)) % len(m.p.Catalog)
			m.cursor = 0
		case "down", "j":
			m.cursor = (m.cursor + 1) % len(keys)
		case "up", "k":
			m.cursor = (m.cursor + len(keys) - 1) % len(keys)
		case "g":
			if m.q.ProjectOnly {
				m.message = "Project-only mode"
				break
			}
			old := m.q.Params
			m.drafts[old.Scope] = old
			scope := "project"
			if old.Scope == "project" {
				scope = "global"
			}
			m.q.Params = policy.Params{Root: old.Root, Scope: scope}
			if d, ok := m.drafts[scope]; ok {
				m.q.Params = d
			}
			if err = m.reload(); err != nil {
				m.q.Params = old
			}
		case "i":
			err = m.change(field, nil)
		case "e":
			var source []byte
			source, err = yamlutil.FromJSON(m.p.Document)
			if err == nil {
				m.editing = "source"
				m.value = []rune(strings.TrimSuffix(string(source), "\n"))
			}
		case "enter", " ":
			switch field {
			case "enabled":
				err = m.change(field, m.current(field, rule.Enabled) != true)
			case "afterTurn":
				err = m.change(field, m.current(field, m.p.AfterTurn) != true)
			case "workspace.useGitignore":
				err = m.change(field, m.current(field, m.p.UseGitignore) != true)
			case "scheme":
				m.editing = field
				m.value = []rune(compact(m.current(field, m.p.Scheme)))
			case "severity":
				s := "error"
				if m.current(field, rule.Severity) == "error" {
					s = "warning"
				}
				err = m.change(field, s)
			default:
				current := m.current(field, rule.Options[field])
				if v, ok := current.(bool); ok {
					err = m.change(field, !v)
				} else {
					m.editing = field
					m.value = []rune(compact(current))
				}
			}
		case "p":
			ctx, cancel := context.WithTimeout(context.Background(), 150*time.Second)
			m.busy = cancel
			q := m.q
			m.message = "Scanning…  Esc cancels"
			return m, func() tea.Msg { r, err := m.e.Scan(ctx, q, nil); return done{r, err} }
		case "s":
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if m.q.Draft == nil {
				m.message = "No changes"
				break
			}
			var p policy.Policy
			p, err = m.e.Store.Save(ctx, m.q.Params)
			if err == nil {
				m.setPolicy(p)
				m.q.Draft = nil
				m.q.Revision = p.Revision
				m.message = "Saved"
			}
		case "r":
			m.q.Revision = ""
			err = m.reload()
			if err == nil {
				m.message = "Revision refreshed, draft retained. Check before saving."
			}
		}
		if err != nil {
			m.message = err.Error()
		}
	}
	return m, nil
}
func (m *model) View() string {
	if len(m.results) > 0 {
		return m.preview()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "flowcylint   %s   %d/%d\n\n  %-30s %-10s   Effective (source)\n", m.id(), m.index+1, len(m.p.Catalog), "Setting", m.q.Scope)
	fields := m.fields()
	count := max(1, m.height-10)
	start := max(0, m.cursor-count+1)
	for i := start; i < min(len(fields), start+count); i++ {
		cursor := "  "
		if i == m.cursor {
			cursor = "› "
		}
		fmt.Fprintf(&b, "%s%s\n", cursor, m.row(fields[i]))
	}
	if m.editing != "" {
		fmt.Fprintf(&b, "\n%s YAML  Ctrl+J newline · Ctrl+U clears · Enter accepts · Esc cancels\n%s▏\n", m.editing, string(m.value))
	} else {
		b.WriteString("\n←/→ rule · ↑/↓ field · Enter edit · i inherit · g scope · e YAML\np preview · s save · r refresh revision · q quit\n")
	}
	return b.String() + "\n" + m.message + "\n"
}
