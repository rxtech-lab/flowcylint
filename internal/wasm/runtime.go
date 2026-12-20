// Package wasm executes WASI guests without filesystem or network imports.
package wasm

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"github.com/rxtech-lab/flowcylint/sdk/v1"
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
	// The same ID can refer to different sources or releases in one host.
	key := sha256.Sum256(code)
	m, ok := h.modules.Load(key)
	if !ok {
		compiled, e := h.runtime.CompileModule(ctx, code)
		if e != nil {
			return out, e
		}
		m, ok = h.modules.LoadOrStore(key, compiled)
		if ok {
			compiled.Close(ctx)
		}
	}
	in.Version = 1
	payload, e := json.Marshal(in)
	if e != nil {
		return out, e
	}
	stdout, stderr := outputBuffer{limit: 16 << 20}, outputBuffer{limit: 64 << 10}
	cfg := wazero.NewModuleConfig().WithName("").WithStdin(bytes.NewReader(payload)).WithStdout(&stdout).WithStderr(&stderr)
	instance, e := h.runtime.InstantiateModule(ctx, m.(wazero.CompiledModule), cfg)
	if instance != nil {
		defer instance.Close(context.Background())
	}
	if ctx.Err() != nil {
		return out, ctx.Err()
	}
	if stdout.overflow || stderr.overflow {
		return out, fmt.Errorf("plugin %s exceeded output limits", id)
	}
	if e != nil {
		return out, fmt.Errorf("%w %s", e, stderr.buf.String())
	}
	if err = json.Unmarshal(stdout.buf.Bytes(), &out); err != nil {
		return out, fmt.Errorf("invalid guest output: %w", err)
	}
	return out, nil
}

type outputBuffer struct {
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buf.Len() {
		b.overflow = true
		return 0, errors.New("WASM output limit exceeded")
	}
	return b.buf.Write(p)
}
