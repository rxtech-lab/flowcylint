package tui

import (
	"fmt"
	"strings"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

// A project override can mask the current global value. Toggle the layer
// being edited, falling back to the effective value only when inherited.
func (m *model) selection(key string) any {
	doc := m.document()
	if key == "afterTurn" || key == "scheme" {
		return doc[key]
	}
	if key == "workspace.useGitignore" {
		return doc["useGitignore"]
	}
	rules, _ := doc["rules"].(map[string]any)
	rule, _ := rules[m.id()].(map[string]any)
	if key == "enabled" || key == "severity" {
		return rule[key]
	}
	options, _ := rule["options"].(map[string]any)
	return options[key]
}

func (m *model) current(key string, fallback any) any {
	if v := m.selection(key); v != nil {
		return v
	}
	return fallback
}

func (m *model) row(key string) string {
	r := m.p.Effective[m.id()]
	label := key
	effective, source := r.Options[key], r.Sources["options."+key]
	switch key {
	case "enabled":
		label, effective, source = "Status", r.Enabled, r.Sources[key]
	case "severity":
		label, effective, source = "Severity", r.Severity, r.Sources[key]
	case "afterTurn":
		label, effective, source = "Lint after successful turn", m.p.AfterTurn, m.p.Sources[key]
	case "workspace.useGitignore":
		label, effective, source = "Use .gitignore (workspace)", m.p.UseGitignore, m.p.Sources["useGitignore"]
	case "scheme":
		label, effective, source = "Xcode scheme", m.p.Scheme, m.p.Sources[key]
	default:
		props, _ := m.p.Catalog[m.index].Schema["properties"].(map[string]any)
		prop, _ := props[key].(map[string]any)
		if title, ok := prop["title"].(string); ok {
			label = title
		}
	}
	format := func(v any) string {
		if key == "enabled" {
			if v == true {
				return "Enabled"
			}
			return "Disabled"
		}
		if key == "scheme" && v == "" {
			return "Automatic"
		}
		return compact(v)
	}
	choice := "Inherit"
	if v := m.selection(key); v != nil {
		choice = format(v)
	}
	return fmt.Sprintf("%-30s %-10s   %s (%s)", label, choice, format(effective), source)
}

// Preview results have their own scroll position, independent of rule fields.
func (m *model) preview() string {
	rows := max(1, m.height-4)
	end := min(len(m.results), m.offset+rows)
	return fmt.Sprintf("%s  ·  %d–%d of %d\n\n%s\n\n↑/↓ scroll · PgUp/PgDown page · Esc back · q quit",
		m.message, m.offset+1, end, len(m.results), strings.Join(m.results[m.offset:end], "\n"))
}

// Editing YAML can remove the selected plugin or change its option list.
func (m *model) setPolicy(p policy.Policy) {
	var id string
	if m.index < len(m.p.Catalog) {
		id = m.id()
	}
	m.p = p
	m.index = min(m.index, len(p.Catalog)-1)
	for i, rule := range p.Catalog {
		if rule.ID == id {
			m.index = i
			break
		}
	}
	m.cursor = min(m.cursor, len(m.fields())-1)
}
