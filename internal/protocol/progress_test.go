package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestScanProgressOptIn(t *testing.T) {
	rules, _, err := catalog.Load()
	if err != nil {
		t.Fatal(err)
	}
	e, err := engine.New(t.Context(), policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	root := t.TempDir()
	for i := range 101 {
		if err := os.WriteFile(filepath.Join(root, fmt.Sprintf("%d.txt", i)), nil, 0600); err != nil {
			t.Fatal(err)
		}
	}

	var in, out bytes.Buffer
	for _, name := range []string{"live", "legacy"} {
		params := map[string]any{"root": root, "scanId": name, "projectOnly": true}
		if name == "live" {
			params["progress"] = true
		}
		if err := json.NewEncoder(&in).Encode(map[string]any{"jsonrpc": "2.0", "id": name, "method": "scan", "params": params}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Serve(t.Context(), e, &in, &out, nil); err != nil {
		t.Fatal(err)
	}
	checkScanReplies(t, &out)
}

func checkScanReplies(t *testing.T, out *bytes.Buffer) {
	t.Helper()
	type update struct {
		ScanID, Rule                   string
		Completed, Total, FilesScanned int
	}
	var updates []update
	seen := map[string]bool{}
	decoder := json.NewDecoder(out)
	for decoder.More() {
		var r struct {
			ID, Method string
			Params     update
			Result     struct {
				ScanID       string
				FilesScanned *int
			}
		}
		if err := decoder.Decode(&r); err != nil {
			t.Fatal(err)
		}
		if r.Method == "progress" && !seen["live"] {
			updates = append(updates, r.Params)
			continue
		}
		count := r.Result.FilesScanned
		if seen[r.ID] || r.ID != r.Result.ScanID {
			t.Fatalf("unexpected reply: %+v", r)
		}
		switch r.ID {
		case "legacy":
			if count != nil {
				t.Fatal("legacy response included filesScanned")
			}
		case "live":
			if count == nil || *count != 101 {
				t.Fatal("expected filesScanned to be 101")
			}
		default:
			t.Fatalf("unexpected frame: %+v", r)
		}
		seen[r.ID] = true
	}
	want := []update{
		{"live", "", 0, 1, 0},
		{"live", "", 0, 1, 100},
		{"live", "", 0, 1, 101},
		{"live", "max-file-lines", 0, 1, 101},
		{"live", "", 1, 1, 101},
	}
	if !seen["live"] || !seen["legacy"] || !slices.Equal(updates, want) {
		t.Fatalf("results %v, updates %+v", seen, updates)
	}
}
