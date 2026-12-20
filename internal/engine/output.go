package engine

import (
	"fmt"
	"io/fs"
	"strings"

	"github.com/rxtech-lab/flowcylint/sdk/v1"
)

// Reports can become clickable paths in an editor. A guest cannot nominate
// files outside the workspace or grant itself the host's refactoring actions.
func validateOutput(output sdk.Output) error {
	check := func(path string, r sdk.Range) error {
		if !fs.ValidPath(path) || strings.ContainsAny(path, "\\\x00\r\n") ||
			(len(path) >= 2 && path[1] == ':') {
			return fmt.Errorf("invalid plugin output path %q", path)
		}
		for _, p := range []sdk.Position{r.Start, r.End} {
			if p.Line < 0 || p.Character < 0 || p.Line > 1<<31-1 || p.Character > 1<<31-1 {
				return fmt.Errorf("invalid plugin source position for %q", path)
			}
		}
		return nil
	}
	for i, f := range output.Findings {
		if err := check(f.Path, f.Range); err != nil {
			return err
		}
		output.Findings[i].CanReviewSplit = nil
	}
	for _, c := range output.Coverage {
		if err := check(c.Path, c.Range); err != nil {
			return err
		}
	}
	return nil
}
