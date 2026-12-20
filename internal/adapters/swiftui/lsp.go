package swiftui

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/rxtech-lab/flowcylint/internal/lsp"
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/swiftfacts"
)

type object = map[string]any
type document struct {
	version int
	hash    [32]byte
}
type session struct {
	*lsp.Process
	next int
	docs map[string]document
}

func startServer(root string) (*session, error) {
	proc, err := lsp.Start(root, "sourcekit-lsp")
	if err != nil {
		return nil, err
	}
	return &session{Process: proc, docs: make(map[string]document)}, nil
}

// One serialized request stream per workspace and build configuration.
// Killing a wedged server unblocks reads and writes, including initialize.
func (c *Client) resolveLSP(ctx context.Context, root, config string, requests []lookup) {
	select {
	case c.lock <- struct{}{}:
	case <-ctx.Done():
		return
	}
	defer func() { <-c.lock }()
	key := root + "\n" + config
	s := c.sessions[key]
	fresh := s == nil
	if fresh {
		var err error
		s, err = startServer(root)
		if err != nil {
			return
		}
		c.sessions[key] = s
	}
	stop := context.AfterFunc(ctx, s.Kill)
	healthy := false
	defer func() {
		if !stop() || !healthy {
			s.Close()
			delete(c.sessions, key)
		}
	}()
	if fresh && !s.initialize(root) {
		return
	}
	for _, item := range requests {
		if ctx.Err() != nil {
			return
		}
		if err := s.define(ctx, root, item); err != nil {
			return
		}
	}
	healthy = true
}

func (s *session) request(method string, params object, result any) error {
	s.next++
	if err := s.Send(object{"id": s.next, "method": method, "params": params}); err != nil {
		return err
	}
	for {
		msg, err := s.Next()
		if err != nil {
			return err
		}
		if string(msg.ID) != strconv.Itoa(s.next) {
			continue
		}
		if len(msg.Error) > 0 {
			return errors.New(string(msg.Error))
		}
		return json.Unmarshal(msg.Result, result)
	}
}

func (s *session) initialize(root string) bool {
	var init struct {
		Capabilities struct{ DefinitionProvider json.RawMessage }
	}
	uri := lsp.FileURI(root, "")
	if err := s.request("initialize", object{
		"processId": os.Getpid(), "rootUri": uri,
		"workspaceFolders": []object{{"uri": uri, "name": filepath.Base(root)}},
		"capabilities":     object{"textDocument": object{"definition": object{"linkSupport": false}}},
	}, &init); err != nil {
		return false
	}
	cap := init.Capabilities.DefinitionProvider
	if !bytes.Equal(cap, []byte("true")) && !bytes.HasPrefix(cap, []byte("{")) {
		return false
	}
	return s.Send(object{"method": "initialized", "params": object{}}) == nil
}

func (s *session) define(ctx context.Context, root string, item lookup) error {
	deadline, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	stop := context.AfterFunc(deadline, s.Kill)
	defer stop()
	path := item.ref.Site.Path
	content, err := os.ReadFile(filepath.Join(root, path))
	if err != nil {
		return err
	}
	uri := lsp.FileURI(root, path)
	doc := s.docs[uri]
	if hash := sha256.Sum256(content); hash != doc.hash {
		doc.version++
		doc.hash = hash
		info := object{"uri": uri, "version": doc.version}
		if doc.version == 1 {
			info["languageId"] = "swift"
			info["text"] = string(content)
			err = s.Send(object{"method": "textDocument/didOpen", "params": object{"textDocument": info}})
		} else {
			err = s.Send(object{"method": "textDocument/didChange", "params": object{
				"textDocument": info, "contentChanges": []object{{"text": string(content)}},
			}})
		}
		if err != nil {
			return err
		}
		s.docs[uri] = doc
	}
	var result json.RawMessage
	if err = s.request("textDocument/definition", object{"textDocument": object{"uri": uri}, "position": item.ref.Site.Range.Start}, &result); err != nil {
		return err
	}
	type location struct {
		URI   string
		Range sdk.Range
	}
	var links []location
	if len(result) > 0 && result[0] == '{' {
		var link location
		err = json.Unmarshal(result, &link)
		links = []location{link}
	} else {
		err = json.Unmarshal(result, &links)
	}
	if err != nil || len(links) != 1 {
		return err
	}
	var target *swiftfacts.Site
	for _, site := range item.candidates {
		if links[0].URI == lsp.FileURI(root, site.Path) && links[0].Range.Start == site.Range.Start {
			if target != nil {
				return nil
			}
			target = &site
		}
	}
	if target != nil {
		item.ref.Source = "sourcekit-lsp"
		item.ref.Target = target
	}
	return nil
}
