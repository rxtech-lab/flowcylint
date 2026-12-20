// Command flowcyregistry builds a static registry from WASI plugin directories.
// Without arguments it exports the exact guests embedded in this checkout.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/yamlutil"
	"github.com/rxtech-lab/flowcylint/registry"
)

func main() {
	version := flag.String("version", "dev", "registry release version")
	dir := flag.String("out", "website/public/registry", "output directory")
	flag.Parse()
	if err := build(*dir, *version, flag.Args()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func build(dir, version string, paths []string) error {
	var rules []catalog.Rule
	if len(paths) == 0 {
		var err error
		rules, _, err = catalog.Load()
		if err != nil {
			return err
		}
	}
	for _, path := range paths {
		rule, err := readPlugin(path)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		rules = append(rules, rule)
	}
	var records []registry.Record
	seen := map[string]bool{}
	for _, r := range rules {
		if r.ID == "index" {
			return fmt.Errorf("the rule ID index is reserved for the registry index")
		}
		if seen[r.ID] {
			return fmt.Errorf("duplicate rule %q", r.ID)
		}
		seen[r.ID] = true
		record := registry.Record{
			Rule: r, Version: version, SHA256: fmt.Sprintf("%x", sha256.Sum256(r.Module)),
			DownloadURL: "/registry/" + r.ID + ".wasm",
		}
		if err := record.Validate(); err != nil {
			return err
		}
		if err := record.ValidateModule(context.Background()); err != nil {
			return err
		}
		records = append(records, record)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return err
	}
	save := func(name string, value any) error {
		data, err := json.MarshalIndent(value, "", "  ")
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, name), append(data, '\n'), 0644)
	}
	for _, r := range records {
		if err := os.WriteFile(filepath.Join(dir, r.ID+".wasm"), r.Module, 0644); err != nil {
			return err
		}
		if err := save(r.ID+".json", r); err != nil {
			return err
		}
	}
	return save("index.json", records)
}

func readPlugin(dir string) (catalog.Rule, error) {
	var manifest struct {
		catalog.Rule
		ModuleFile string `json:"module"`
		SchemaFile string `json:"optionsSchema"`
	}
	read := func(file string) ([]byte, error) { return os.ReadFile(filepath.Join(dir, file)) }
	yaml, err := read("rule.yaml")
	if err != nil {
		return manifest.Rule, err
	}
	raw, err := yamlutil.ToJSON(yaml)
	if err != nil {
		return manifest.Rule, err
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return manifest.Rule, err
	}
	if manifest.ModuleFile != "rule.wasm" || manifest.SchemaFile != "options.schema.json" {
		return manifest.Rule, fmt.Errorf("expected rule.wasm and options.schema.json")
	}
	schema, err := read(manifest.SchemaFile)
	if err != nil {
		return manifest.Rule, err
	}
	if err := json.Unmarshal(schema, &manifest.Schema); err != nil {
		return manifest.Rule, err
	}
	manifest.Module, err = read(manifest.ModuleFile)
	return manifest.Rule, err
}
