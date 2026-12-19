// Package catalog owns the single set of embedded guests used in all distributions.
package catalog

import (
	"crypto/sha256"
	"embed"
	"encoding/json"
	"flowcylint/internal/yamlutil"
	"fmt"
	"github.com/santhosh-tekuri/jsonschema/v6"
	"strings"
)

//go:embed catalog.txt rules/*/rule.* rules/*/options.schema.json
var files embed.FS

type Server struct {
	Name string   `json:"name"`
	Args []string `json:"args,omitempty"`
}
type Diagnostics struct {
	Language  string            `json:"language"`
	Title     string            `json:"title"`
	Documents map[string]string `json:"documents"`
	Servers   []Server          `json:"servers"`
}

type Rule struct {
	Diagnostics      *Diagnostics       `json:"-"`
	ID               string             `json:"id"`
	InterfaceVersion int                `json:"interfaceVersion"`
	Languages        []string           `json:"languages"`
	DefaultSeverity  string             `json:"defaultSeverity"`
	DefaultEnabled   bool               `json:"defaultEnabled"`
	Facts            []string           `json:"facts"`
	LSP              map[string]any     `json:"lsp,omitempty"`
	Schema           map[string]any     `json:"schema"`
	Validator        *jsonschema.Schema `json:"-"`
	Module           []byte             `json:"-"`
}

func Load() ([]Rule, string, error) {
	ids, err := files.ReadFile("catalog.txt")
	if err != nil {
		return nil, "", err
	}
	var rules []Rule
	seen := map[string]bool{}
	digest := sha256.New()
	for _, id := range strings.Fields(string(ids)) {
		var manifest struct {
			Rule
			ModuleFile string        `json:"module"`
			SchemaFile string        `json:"optionsSchema"`
			Variants   []Diagnostics `json:"diagnostics"`
		}
		dir := "rules/" + id + "/"
		b, err := files.ReadFile(dir + "rule.yaml")
		if err != nil {
			return nil, "", err
		}
		digest.Write(b)
		raw, err := yamlutil.ToJSON(b)
		if err != nil {
			return nil, "", fmt.Errorf("%s: %w", id, err)
		}
		if err = json.Unmarshal(raw, &manifest); err != nil {
			return nil, "", fmt.Errorf("%s: %w", id, err)
		}
		if manifest.ID != id || manifest.InterfaceVersion != 1 || manifest.ModuleFile != "rule.wasm" || manifest.SchemaFile != "options.schema.json" {
			return nil, "", fmt.Errorf("incompatible manifest %s", id)
		}
		schema, err := files.ReadFile(dir + manifest.SchemaFile)
		if err != nil {
			return nil, "", err
		}
		digest.Write(schema)
		manifest.Module, _ = files.ReadFile(dir + manifest.ModuleFile)
		digest.Write(manifest.Module)
		for i := 0; i < max(1, len(manifest.Variants)); i++ {
			r := manifest.Rule
			if err = json.Unmarshal(schema, &r.Schema); err != nil {
				return nil, "", fmt.Errorf("%s: %w", id, err)
			}
			if len(manifest.Variants) > 0 {
				d := &manifest.Variants[i]
				if err = r.specialize(d); err != nil {
					return nil, "", fmt.Errorf("%s: %w", id, err)
				}
			}
			if seen[r.ID] {
				return nil, "", fmt.Errorf("duplicate rule %s", r.ID)
			}
			seen[r.ID] = true
			compiler := jsonschema.NewCompiler()
			url := "https://flowcy.dev/rules/" + r.ID + "/options.schema.json"
			if err = compiler.AddResource(url, r.Schema); err != nil {
				return nil, "", err
			}
			if r.Validator, err = compiler.Compile(url); err != nil {
				return nil, "", fmt.Errorf("%s: %w", r.ID, err)
			}
			rules = append(rules, r)
		}
	}
	return rules, fmt.Sprintf("%x", digest.Sum(nil)), nil
}

// A single embedded guest implements all the language-specific LSP rules.
// Keep the provider picker and the launch allowlist tied to the same manifest.
func (r *Rule) specialize(d *Diagnostics) error {
	if len(d.Servers) == 0 || d.Language == "" || len(d.Documents) == 0 {
		return fmt.Errorf("incomplete LSP variant %q", d.Language)
	}
	r.Diagnostics = d
	r.ID += "-" + d.Language
	r.Languages = []string{d.Language}
	r.Schema["title"] = d.Title
	props, _ := r.Schema["properties"].(map[string]any)
	field, _ := props["server"].(map[string]any)
	if field == nil {
		return fmt.Errorf("missing server field")
	}
	var names []any
	for _, s := range d.Servers {
		if s.Name == "" || strings.ContainsAny(s.Name, "/\\") {
			return fmt.Errorf("invalid server name %q", s.Name)
		}
		names = append(names, s.Name)
	}
	field["enum"], field["default"] = names, names[0]
	r.LSP = map[string]any{"provider": names[0], "providerOption": "server", "capabilities": []any{"diagnosticProvider", "publishDiagnostics"}}
	return nil
}
