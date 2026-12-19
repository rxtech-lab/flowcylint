// Package lsp handles the framed JSON-RPC stream used by language servers.
// Only the reader handles incoming requests. Writes are serialized with it.
package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

type Object = map[string]any

func FileURI(root, path string) string {
	file, _ := filepath.Abs(filepath.Join(root, path))
	name := filepath.ToSlash(file)
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	return (&url.URL{Scheme: "file", Path: name}).String()
}

type Wire struct {
	input io.Writer
	out   *bufio.Reader
	mu    sync.Mutex
}

func New(input io.Writer, out io.Reader) *Wire {
	return &Wire{input: input, out: bufio.NewReader(out)}
}

type Process struct {
	*Wire
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser
}

func Start(root, name string, args ...string) (*Process, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = root
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return nil, fmt.Errorf("start %s (check PATH): %w", name, err)
	}
	return &Process{New(in, out), cmd, in, out}, nil
}

func (p *Process) Kill() {
	p.stdout.Close()
	_ = p.cmd.Process.Kill()
}
func (p *Process) Close() {
	p.stdin.Close()
	p.Kill()
	_ = p.cmd.Wait()
}

func (w *Wire) Send(body Object) error {
	body["jsonrpc"] = "2.0"
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	_, err = fmt.Fprintf(w.input, "Content-Length: %d\r\n\r\n%s", len(b), b)
	return err
}

func (w *Wire) Read() ([]byte, error) {
	length := -1
	for {
		line, err := w.out.ReadSlice('\n')
		if err != nil {
			return nil, err
		}
		if bytes.Equal(line, []byte("\r\n")) {
			break
		}
		k, v, _ := strings.Cut(string(line), ":")
		if strings.EqualFold(k, "Content-Length") {
			length, err = strconv.Atoi(strings.TrimSpace(v))
			if err != nil {
				return nil, err
			}
		}
	}
	if length < 0 || length > 32<<20 {
		return nil, errors.New("invalid LSP frame")
	}
	body := make([]byte, length)
	_, err := io.ReadFull(w.out, body)
	return body, err
}

type Message struct {
	ID, Result, Error, Params json.RawMessage
	Method                    string
}

// Respond to the server's read-only initialization requests. Never accept
// workspace edits or execute commands on behalf of a server.
func (w *Wire) Next() (Message, error) {
	for {
		var m Message
		b, err := w.Read()
		if err != nil {
			return m, err
		}
		if err = json.Unmarshal(b, &m); err != nil {
			return m, err
		}
		if len(m.ID) == 0 || m.Method == "" {
			return m, nil
		}
		reply := Object{"id": m.ID, "result": nil}
		switch m.Method {
		case "workspace/configuration":
			var config struct{ Items []json.RawMessage }
			if err = json.Unmarshal(m.Params, &config); err != nil {
				return m, err
			}
			reply["result"] = make([]any, len(config.Items))
		case "window/workDoneProgress/create", "workspace/diagnostic/refresh", "client/registerCapability", "client/unregisterCapability":
		default:
			delete(reply, "result")
			reply["error"] = Object{"code": -32601, "message": "Unsupported client method"}
		}
		if err = w.Send(reply); err != nil {
			return m, err
		}
	}
}

// Pump reads while the caller opens files, preventing a server's diagnostic
// stream from blocking its reads on the other end of the pipe.
func (p *Process) Pump(ctx context.Context, receive func(Message)) error {
	for {
		msg, err := p.Next()
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		receive(msg)
	}
}
