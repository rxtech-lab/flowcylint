package yamlutil

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	data := []byte(`schemaVersion: 1
include: ["**/*.go", "01", 2026-12-19, "false", yes]
rules:
  naming:
    enabled: true
    options:
      limit: 400
`)
	got, err := ToJSON(data)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"include":["**/*.go","01","2026-12-19","false","yes"],"rules":{"naming":{"enabled":true,"options":{"limit":400}}},"schemaVersion":1}`
	if string(got) != want {
		t.Fatalf("decoded %s", got)
	}
	encoded, err := FromJSON(got)
	if err != nil || json.Valid(encoded) || !strings.Contains(string(encoded), "schemaVersion: 1") {
		t.Fatalf("invalid YAML %s, %v", encoded, err)
	}
	restored, err := ToJSON(encoded)
	if err != nil || !bytes.Equal(got, restored) {
		t.Fatalf("YAML round trip yielded %s, %v", restored, err)
	}
}

func TestMalformedYAML(t *testing.T) {
	for _, src := range []string{
		"nothing: [", "", "---\n{}\n---\n{}", "foo: true\nfoo: false", "nested: {a: 1, a: 2}",
		"bad: {1: 2}", "bad: !!binary SGVsbG8=", "bad: .inf", "bad: *undefined",
	} {
		if got, err := ToJSON([]byte(src)); err == nil {
			t.Errorf("accepted %q as %s", src, got)
		}
	}
	if _, err := FromJSON([]byte("{} {}")); err == nil {
		t.Fatal("accepted trailing JSON")
	}
}
