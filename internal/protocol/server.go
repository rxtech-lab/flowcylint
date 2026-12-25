// Package protocol implements line-delimited JSON-RPC 2.0. The reader owns
// registration, so cancel can never overtake the scan it targets.
package protocol

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/rxtech-lab/flowcylint/internal/engine"
	"github.com/rxtech-lab/flowcylint/internal/policy"
	"github.com/rxtech-lab/flowcylint/internal/split"
	"github.com/rxtech-lab/flowcylint/internal/yamlutil"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"io"
	"strings"
	"sync"
	"time"
)

type request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  struct {
		engine.Query
		policy.RegistryParams
		Progress bool   `json:"progress"`
		Source   string `json:"source"`
		Path     string `json:"path"`
		Limit    int    `json:"limit"`
	} `json:"params"`
}
type response struct {
	Version string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  any             `json:"params,omitempty"`
	Result  any             `json:"result,omitempty"`
	Error   any             `json:"error,omitempty"`
}

func serveScan(ctx context.Context, e *engine.Engine, q engine.Query, progress bool, send func(response)) (any, error) {
	if progress {
		q.OnProgress = func(update engine.Progress) {
			send(response{Method: "progress", Params: map[string]any{
				"scanId": q.ScanID, "completed": update.Completed, "total": update.Total,
				"filesScanned": update.FilesScanned, "rule": update.Rule,
			}})
		}
	}
	report, err := e.Scan(ctx, q, func(f sdk.Finding) {
		send(response{Method: "finding", Params: map[string]any{"scanId": q.ScanID, "finding": f}})
	})
	if !progress || err != nil {
		return report, err
	}
	// Preserve the original report shape for clients that did not opt in.
	return struct {
		engine.Report
		FilesScanned int `json:"filesScanned"`
	}{report, report.FilesScanned}, nil
}

func Serve(ctx context.Context, e *engine.Engine, in io.Reader, out io.Writer, version any) error {
	var writes, syncScans sync.Mutex
	var running sync.WaitGroup
	scans := map[string]context.CancelFunc{}
	enc := json.NewEncoder(out)
	send := func(r response) {
		writes.Lock()
		defer writes.Unlock()
		r.Version = "2.0"
		_ = enc.Encode(r)
	}
	fail := func(id json.RawMessage, code int, msg string) {
		send(response{ID: id, Error: map[string]any{"code": code, "message": msg}})
	}
	input := bufio.NewScanner(in)
	input.Buffer(make([]byte, 4096), 16<<20)
	for input.Scan() {
		var r request
		if err := json.Unmarshal(input.Bytes(), &r); err != nil {
			fail(json.RawMessage("null"), -32700, err.Error())
			continue
		}
		if r.JSONRPC != "2.0" || r.Method == "" {
			fail(r.ID, -32600, "invalid JSON-RPC request")
			continue
		}
		p := r.Params
		if r.Method == "cancel" {
			syncScans.Lock()
			if cancel := scans[p.ScanID]; cancel != nil {
				cancel()
			}
			syncScans.Unlock()
			if len(r.ID) > 0 {
				send(response{ID: r.ID, Result: struct{}{}})
			}
			continue
		}
		reqCtx, cancel := context.WithTimeout(ctx, 170*time.Second)
		if r.Method == "scan" {
			syncScans.Lock()
			if p.ScanID == "" || scans[p.ScanID] != nil {
				syncScans.Unlock()
				cancel()
				fail(r.ID, -32602, "scanId is required and must be unique")
				continue
			}
			scans[p.ScanID] = cancel
			syncScans.Unlock()
		}
		running.Add(1)
		go func() {
			defer running.Done()
			defer cancel()
			var result any
			var err error
			switch r.Method {
			case "version":
				result = version
			case "schema":
				result = e.Store.Catalog
			case "policy", "validate", "effective":
				result, err = e.Store.ResolveContext(reqCtx, p.Params)
			case "registry/search", "registry/sources", "registry/add", "registry/remove", "registry/install":
				result, err = e.Store.Registry(reqCtx, strings.TrimPrefix(r.Method, "registry/"), p.Params, p.RegistryParams)
			case "policy/format":
				var data []byte
				data, err = yamlutil.FromJSON(p.Draft)
				result = string(data)
			case "policy/parse":
				var data []byte
				data, err = yamlutil.ToJSON([]byte(p.Source))
				if err == nil && (len(data) == 0 || data[0] != '{') {
					err = errors.New("expected a YAML mapping")
				}
				result = json.RawMessage(data)
			case "save":
				result, err = e.Store.Save(reqCtx, p.Params)
			case "scan":
				result, err = serveScan(reqCtx, e, p.Query, p.Progress, send)
				syncScans.Lock()
				delete(scans, p.ScanID)
				syncScans.Unlock()
			case "split/preview":
				result, err = split.Preview(reqCtx, p.Root, p.Path, p.Limit)
			case "split/apply":
				err = split.Apply(reqCtx, p.Root, p.Path, p.Limit, p.Revision)
				result = struct{}{}
			default:
				fail(r.ID, -32601, "unknown method")
				return
			}
			if err != nil {
				fail(r.ID, -32000, err.Error())
				return
			}
			send(response{ID: r.ID, Result: result})
		}()
	}
	running.Wait()
	if err := input.Err(); err != nil && !errors.Is(err, io.EOF) {
		return fmt.Errorf("request stream: %w", err)
	}
	return nil
}
