package roots

import (
	sdk "github.com/rxtech-lab/flowcylint/sdk/v1"
	"strings"
)

// Owner finds the nearest manifest for this language. TypeScript and
// JavaScript can share a single tsconfig or package.json.
func Owner(roots []sdk.Root, name, lang string) string {
	best := "."
	for _, r := range roots {
		if r.Path == "." || !strings.HasPrefix(name, r.Path+"/") {
			continue
		}
		if r.Language == lang || ((lang == "javascript" || lang == "typescript") && (r.Language == "javascript" || r.Language == "typescript")) {
			if best == "." || len(r.Path) > len(best) {
				best = r.Path
			}
		}
	}
	return best
}
