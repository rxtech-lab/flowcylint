// Package yamlutil bridges YAML rule and policy files with the JSON Schema and
// RPC representations used by the runner. It accepts one document per file.
package yamlutil

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

func ToJSON(data []byte) ([]byte, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	var doc yaml.Node
	if err := decoder.Decode(&doc); err != nil {
		if err == io.EOF {
			return nil, errors.New("expected a YAML document")
		}
		return nil, err
	}
	if err := decoder.Decode(new(yaml.Node)); err != io.EOF {
		if err != nil {
			return nil, err
		}
		return nil, errors.New("expected only one YAML document")
	}

	if err := check(&doc); err != nil {
		return nil, err
	}
	var v any
	if err := doc.Decode(&v); err != nil {
		return nil, err
	}
	return json.Marshal(v)
}

// Keep values compatible with JSON Schema. In particular, date-like strings
// must not silently turn into RFC 3339 timestamps.
func check(n *yaml.Node) error {
	if n.Kind == yaml.ScalarNode {
		switch n.ShortTag() {
		case "!!timestamp":
			n.Tag = "!!str"
		case "!!str", "!!bool", "!!null", "!!int", "!!float", "!!merge":
		default:
			return fmt.Errorf("line %d: unsupported YAML tag %s", n.Line, n.Tag)
		}
	}
	for i, child := range n.Content {
		if err := check(child); err != nil {
			return err
		}
		if n.Kind == yaml.MappingNode && i%2 == 0 && child.ShortTag() != "!!str" && child.ShortTag() != "!!merge" {
			return fmt.Errorf("line %d: expected a string key", child.Line)
		}
	}
	return nil
}

func FromJSON(data []byte) ([]byte, error) {
	var value any
	if err := json.Unmarshal(data, &value); err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
