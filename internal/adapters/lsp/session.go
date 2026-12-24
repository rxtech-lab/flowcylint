package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	catalog "github.com/rxtech-lab/flowcylint"
	wire "github.com/rxtech-lab/flowcylint/internal/lsp"
)

type object = wire.Object

type capabilities struct {
	PositionEncoding   string
	DiagnosticProvider *struct{ Identifier string }
}

func initialize(p *wire.Process, dir, server string) (capabilities, error) {
	var result struct{ Capabilities *capabilities }
	uri := wire.FileURI(dir, "")
	params := object{
		"processId": os.Getpid(), "rootUri": uri,
		"workspaceFolders": []object{{"uri": uri, "name": filepath.Base(dir)}},
		"capabilities": object{
			"general":   object{"positionEncodings": []string{"utf-16"}},
			"workspace": object{"configuration": true, "workspaceFolders": true},
			"textDocument": object{
				"diagnostic": object{},
				"publishDiagnostics": object{
					"versionSupport":         true,
					"codeDescriptionSupport": true,
					"tagSupport":             object{"valueSet": []int{1, 2}}, // Unnecessary, Deprecated
				},
			},
		},
	}
	if server == "gopls" {
		// Request type checks and analyzers in one pass. Otherwise gopls can
		// publish an empty first result and defer unusedfunc past our quiet window.
		params["initializationOptions"] = object{"diagnosticsDelay": "0s"}
	}
	if err := p.Send(object{"id": 1, "method": "initialize", "params": params}); err != nil {
		return capabilities{}, err
	}
	for {
		m, err := p.Next()
		if err != nil {
			return capabilities{}, fmt.Errorf("initialize: %w", err)
		}
		if string(m.ID) != "1" {
			continue
		}
		if len(m.Error) > 0 {
			return capabilities{}, fmt.Errorf("initialize: %s", m.Error)
		}
		if err = json.Unmarshal(m.Result, &result); err != nil || result.Capabilities == nil {
			return capabilities{}, errors.New("invalid initialize response")
		}
		c := *result.Capabilities
		if c.PositionEncoding != "" && c.PositionEncoding != "utf-16" {
			return c, fmt.Errorf("unsupported position encoding %s", c.PositionEncoding)
		}
		return c, p.Send(object{"method": "initialized", "params": object{}})
	}
}

func open(p *wire.Process, root string, docs []document, c capabilities) error {
	// Open the whole group first so cross-file references see a single snapshot.
	for _, doc := range docs {
		data, err := os.ReadFile(filepath.Join(root, doc.path))
		if err != nil {
			return err
		}
		if !utf8.Valid(data) {
			return fmt.Errorf("invalid UTF-8 in %s", doc.path)
		}
		item := object{"uri": doc.uri, "version": 1, "languageId": doc.language, "text": string(data)}
		if err = p.Send(object{"method": "textDocument/didOpen", "params": object{"textDocument": item}}); err != nil {
			return err
		}
	}
	if provider := c.DiagnosticProvider; provider != nil {
		for i, doc := range docs {
			params := object{"textDocument": object{"uri": doc.uri}}
			if provider.Identifier != "" {
				params["identifier"] = provider.Identifier
			}
			if err := p.Send(object{"id": 2 + i, "method": "textDocument/diagnostic", "params": params}); err != nil {
				return err
			}
		}
	}
	return nil
}

func run(ctx context.Context, server catalog.Server, root, dir string, docs []document, results map[string][]diagnostic) (err error) {
	if err = ctx.Err(); err != nil {
		return err
	}
	p, err := wire.Start(dir, server.Name, server.Args...)
	if err != nil {
		return err
	}
	defer p.Close()
	stop := context.AfterFunc(ctx, p.Kill)
	defer func() {
		stop()
		if ctx.Err() != nil {
			err = ctx.Err()
		}
	}()
	c, err := initialize(p, dir, server.Name)
	if err != nil {
		return err
	}
	incoming := make(chan wire.Message)
	failed := make(chan error, 2)
	reading, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		failed <- p.Pump(reading, func(m wire.Message) {
			select {
			case incoming <- m:
			case <-reading.Done():
			}
		})
	}()
	go func() {
		if err := open(p, root, docs, c); err != nil {
			failed <- err
		}
	}()
	// Servers may escape the same file URI differently. Only accept reports
	// for the files we opened, including when a server scans its whole project.
	selected := map[string]string{}
	for _, doc := range docs {
		u, _ := url.Parse(doc.uri)
		selected[documentKey(u)] = doc.uri
	}
	var quiet <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-failed:
			return err
		case <-quiet:
			return nil
		case m := <-incoming:
			if c.DiagnosticProvider != nil {
				if m.Method != "" {
					continue
				}
				id, err := strconv.Atoi(string(m.ID))
				if err != nil || id < 2 || id-2 >= len(docs) {
					continue
				}
				doc := docs[id-2]
				if len(m.Error) > 0 {
					return fmt.Errorf("%s: %s", doc.path, m.Error)
				}
				var r struct {
					Kind  string
					Items []diagnostic
				}
				if json.Unmarshal(m.Result, &r) != nil || r.Kind != "full" || r.Items == nil {
					return fmt.Errorf("incomplete diagnostic report for %s", doc.path)
				}
				results[doc.uri] = r.Items
				if len(results) == len(docs) {
					return nil
				}
			} else if m.Method == "textDocument/publishDiagnostics" {
				var r struct {
					URI         string
					Version     *int
					Diagnostics []diagnostic
				}
				if json.Unmarshal(m.Params, &r) != nil || r.Diagnostics == nil {
					return errors.New("invalid published diagnostics")
				}
				if r.Version != nil && *r.Version != 1 {
					continue
				}
				u, err := url.Parse(r.URI)
				if err != nil || u.Scheme != "file" || u.Host != "" {
					continue
				}
				uri, ok := selected[documentKey(u)]
				if !ok {
					continue
				}
				// Push servers replace each document's diagnostics and may
				// publish syntax and semantic results in separate passes.
				results[uri] = r.Diagnostics
				if len(results) == len(docs) {
					quiet = time.After(600 * time.Millisecond)
				}
			}
		}
	}
}

// File URIs may encode a Windows volume with either drive-letter case.
func documentKey(u *url.URL) string {
	if runtime.GOOS == "windows" && len(u.Path) > 2 && u.Path[0] == '/' && u.Path[2] == ':' {
		return strings.ToUpper(u.Path[:2]) + u.Path[2:]
	}
	return u.Path
}
