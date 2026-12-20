package code

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"strings"

	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"github.com/rxtech-lab/flowcylint/sdk/v1/gofacts"
)

// Configuration inspects only files already selected by the host. The
// portable guest receives key presence, never configuration values.
func Configuration(ctx context.Context, root string, in sdk.Input) (json.RawMessage, error) {
	return ConfigurationFS(ctx, os.DirFS(root), in)
}

func ConfigurationFS(ctx context.Context, fsys fs.FS, in sdk.Input) (json.RawMessage, error) {
	requirements, _ := in.Options["requiredKeys"].([]any)
	if len(requirements) == 0 {
		return nil, nil
	}
	selected := map[string]bool{}
	for _, f := range in.Files {
		selected[f.Path] = true
	}
	var facts gofacts.Facts
	for _, value := range requirements {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		item := value.(map[string]any)
		name := item["path"].(string)
		if !selected[name] {
			facts.Items = append(facts.Items, gofacts.Fact{Path: name, Kind: "missingFile"})
			continue
		}
		var object map[string]any
		data, err := fs.ReadFile(fsys, name)
		if err == nil {
			err = json.Unmarshal(data, &object)
		}
		if err != nil || object == nil {
			facts.Issues = append(facts.Issues, sdk.Coverage{Path: name, Status: "unresolved", Message: fmt.Sprintf("Cannot inspect JSON object in %s", name)})
			continue
		}
		for _, key := range item["keys"].([]any) {
			current := any(object)
			for _, field := range strings.Split(key.(string), ".") {
				fields, _ := current.(map[string]any)
				child, ok := fields[field]
				if !ok {
					facts.Items = append(facts.Items, gofacts.Fact{Path: name, Kind: "missingKey", Name: key.(string)})
					break
				}
				current = child
			}
		}
	}
	return json.Marshal(facts)
}
