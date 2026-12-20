package protocol

import (
	"context"
	"encoding/json"
	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// _start contains an unconditional backward branch with no host calls.
var spin = []byte{0, 97, 115, 109, 1, 0, 0, 0, 1, 4, 1, 96, 0, 0, 3, 2, 1, 0, 7, 10, 1, 6, 95, 115, 116, 97, 114, 116, 0, 0, 10, 9, 1, 7, 0, 3, 64, 12, 0, 11, 11}

func TestOneSlotDeadlineAndReuse(t *testing.T) {
	for _, first := range []bool{true, false} {
		rules, _, err := catalog.Load()
		if err != nil {
			t.Fatal(err)
		}
		rules[1].Module = spin
		if first {
			rules[1], rules[0] = rules[0], rules[1]
		}
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		root := t.TempDir()
		e, err := engine.New(ctx, policy.Store{Catalog: rules, ConfigDir: t.TempDir()}, 1)
		if err != nil {
			t.Fatal(err)
		}
		reader, send := io.Pipe()
		replies, writer := io.Pipe()
		finished := make(chan error, 1)
		go func() { finished <- Serve(ctx, e, reader, writer, nil) }()
		decoder := json.NewDecoder(replies)
		for i, n := range []int{400, 401, 402} {
			err = os.WriteFile(filepath.Join(root, "fresh.txt"), []byte(strings.Repeat("\n", n)), 0600)
			if err != nil {
				t.Fatal(err)
			}
			params := map[string]any{"root": root, "scanId": "same", "projectOnly": true}
			if n == 401 {
				params["timeoutMs"] = 120
				params["draft"] = map[string]any{"schemaVersion": 1, "rules": map[string]any{"max-folder-files": map[string]bool{"enabled": true}}}
			}
			if err = json.NewEncoder(send).Encode(map[string]any{"jsonrpc": "2.0", "method": "scan", "id": i, "params": params}); err != nil {
				t.Fatal(err)
			}
			var r struct {
				ID     *int
				Result engine.Report
				Error  any
				Method string
			}
			for {
				if err = decoder.Decode(&r); err != nil {
					t.Fatal(err)
				}
				if r.ID != nil {
					break
				}
			}
			report := r.Result
			if r.Error != nil || *r.ID != i || report.ScanID != "same" || report.ExitCode != []int{0, 2, 1}[i] {
				t.Fatal(r)
			}
			if n > 400 && (len(report.Findings) != 1 || !strings.Contains(report.Findings[0].Message, []string{"", "401", "402"}[i])) {
				t.Fatal(report)
			}
			if n == 401 && (len(report.Coverage) != 1 || !strings.Contains(report.Coverage[0].Message, "deadline")) {
				t.Fatal(report)
			}
		}
		send.Close()
		if err = <-finished; err != nil {
			t.Fatal(err)
		}
		e.Close()
		cancel()
	}
}
