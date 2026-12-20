// The browser runs this WASI command before invoking the chosen guest. It
// prepares the same inventory, ignore filters and language facts as the CLI.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"testing/fstest"

	catalog "github.com/rxtech-lab/flowcylint"
	"github.com/rxtech-lab/flowcylint/internal/engine"
)

type request struct {
	Rule    catalog.Rule      `json:"rule"`
	Files   map[string]string `json:"files"`
	Options map[string]any    `json:"options"`
}

func run() error {
	var req request
	if err := json.NewDecoder(os.Stdin).Decode(&req); err != nil {
		return err
	}
	files := fstest.MapFS{}
	for name, content := range req.Files {
		if !fs.ValidPath(name) || name == "." {
			return fmt.Errorf("invalid file path %q", name)
		}
		files[name] = &fstest.MapFile{Data: []byte(content)}
	}
	input, err := engine.PrepareFS(context.Background(), files, req.Rule, req.Options)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(input)
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
