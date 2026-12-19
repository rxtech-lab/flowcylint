// Package wasm executes the embedded guests without filesystem or network imports.
package wasm

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"flowcylint/sdk/v1"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/imports/wasi_snapshot_preview1"
)

type Host struct {
	runtime wazero.Runtime
	modules sync.Map
	slots   chan struct{}
}

func New(ctx context.Context, slots int) (*Host, error) {
	r := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithCloseOnContextDone(true).WithMemoryLimitPages(4096))
	if _, err := wasi_snapshot_preview1.Instantiate(ctx, r); err != nil {
		r.Close(ctx)
		return nil, err
	}
	return &Host{runtime: r, slots: make(chan struct{}, slots)}, nil
}
func (h *Host) Close() { h.runtime.Close(context.Background()) }
func (h *Host) Call(ctx context.Context, id string, code []byte, in sdk.Input) (out sdk.Output, err error) {
	if len(code) == 0 {
		return out, errors.New("missing embedded guest, rebuild with make guests")
	}
	select {
	case h.slots <- struct{}{}:
		defer func() { <-h.slots }()
	case <-ctx.Done():
		return out, ctx.Err()
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	m, ok := h.modules.Load(id)
	if !ok {
		compiled, e := h.runtime.CompileModule(ctx, code)
		if e != nil {
			return out, e
		}
		m, ok = h.modules.LoadOrStore(id, compiled)
		if ok {
			compiled.Close(ctx)
		}
	}
	in.Version = 1
	payload, e := json.Marshal(in)
	if e != nil {
		return out, e
	}
	var stdout, stderr bytes.Buffer
	cfg := wazero.NewModuleConfig().WithName("").WithStdin(bytes.NewReader(payload)).WithStdout(&stdout).WithStderr(&stderr)
	instance, e := h.runtime.InstantiateModule(ctx, m.(wazero.CompiledModule), cfg)
	if instance != nil {
		defer instance.Close(context.Background())
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if e != nil {
		return out, fmt.Errorf("%w %s", e, stderr.String())
	}
	if err = json.Unmarshal(stdout.Bytes(), &out); err != nil {
		return out, fmt.Errorf("invalid guest output: %w", err)
	}
	return out, nil
}
