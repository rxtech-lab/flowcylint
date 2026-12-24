package engine

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/rxtech-lab/flowcylint/internal/policy"
)

func TestScanProgress(t *testing.T) {
	e := newTestEngine(t)
	q := Query{Params: policy.Params{Root: t.TempDir(), Draft: []byte(`{"schemaVersion":1,"rules":{"naming":{"enabled":true}}}`)}}
	var updates []Progress
	q.OnProgress = func(p Progress) { updates = append(updates, p) }
	if _, err := e.Scan(t.Context(), q, nil); err != nil {
		t.Fatal(err)
	}
	want := []Progress{
		{Total: 2},
		{Total: 2, Rule: "max-file-lines"},
		{Total: 2, Completed: 1, Rule: "naming"},
		{Total: 2, Completed: 2},
	}
	if !slices.Equal(updates, want) {
		t.Fatalf("progress = %v, want %v", updates, want)
	}

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	updates = nil
	q.OnProgress = func(p Progress) {
		updates = append(updates, p)
		if p.Rule != "" {
			cancel()
		}
	}
	if _, err := e.Scan(ctx, q, nil); err != nil || !slices.Equal(updates, want[:2]) {
		t.Fatalf("cancelled progress = %v, err = %v", updates, err)
	}

	updates = nil
	q.Draft = []byte(`{"schemaVersion":1,"rules":{"max-file-lines":{"enabled":false}}}`)
	if _, err := e.Scan(t.Context(), q, nil); err != nil || len(updates) != 1 || updates[0].String() != "No enabled rules" {
		t.Fatalf("disabled progress = %v, err = %v", updates, err)
	}
}

func TestFileProgressBatches(t *testing.T) {
	e := newTestEngine(t)
	for _, n := range []int{1, 200, 237} {
		files := map[string]string{"vendor/ignored.go": "", "skip.txt": ""}
		for i := range n {
			files[fmt.Sprintf("src/file%d.txt", i)] = "hello"
		}
		fsys := vfsFromMap(files)
		for _, q := range []Query{
			{Params: policy.Params{Root: "."}, FS: fsys},
			{Params: policy.Params{Root: materializeVFS(t, fsys)}},
		} {
			q.Draft = []byte(`{"schemaVersion":1,"exclude":["skip.txt"],"rules":{"naming":{"enabled":true}}}`)
			var counts []int
			q.OnProgress = func(p Progress) { counts = append(counts, p.FilesScanned) }
			report, err := e.Scan(t.Context(), q, nil)
			if err != nil || report.FilesScanned != n {
				t.Fatalf("files scanned = %d, want %d, err = %v", report.FilesScanned, n, err)
			}
			// Inventory starts at zero, reports full batches and any remainder.
			// Both rule starts and the final event retain the exact same count.
			want := []int{0}
			for batch := 100; batch < n; batch += 100 {
				want = append(want, batch)
			}
			want = append(want, n, n, n, n)
			if !slices.Equal(counts, want) {
				t.Fatalf("virtual=%t: file counts = %v, want %v", q.FS != nil, counts, want)
			}
		}
	}
}
