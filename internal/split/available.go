package split

import (
	"context"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// CanReview enumerates the same edits as Preview using only the immediate
// listing and the sources needed for a proposal. No build or writes occur.
// Preview still needs a full snapshot and a successful isolated build.
func CanReview(ctx context.Context, root, folder string, limit int) bool {
	return canReview(ctx, root, folder, limit, nil)
}

// CanReviewFiles requires every immediate file to have been counted by the
// scan. Otherwise a proposal could move an excluded or newly created source.
func CanReviewFiles(ctx context.Context, root, folder string, limit int, eligible map[string]bool) bool {
	return len(eligible) > limit && canReview(ctx, root, folder, limit, eligible)
}

func canReview(ctx context.Context, root, folder string, limit int, eligible map[string]bool) bool {
	if ctx.Err() != nil || !fs.ValidPath(folder) || strings.ContainsAny(folder, "\\:") || limit < 1 {
		return false
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return false
	}
	defer r.Close()
	var s snapshot
	if s.findModule(r, folder) != nil {
		return false
	}
	entries, err := fs.ReadDir(r.FS(), folder)
	if err != nil {
		return false
	}
	var files []string
	for _, d := range entries {
		if ctx.Err() != nil || strings.EqualFold(d.Name(), "helpers") || strings.EqualFold(d.Name(), "flowcy_helpers.go") {
			return false
		}
		if d.IsDir() {
			continue
		}
		name := path.Join(folder, d.Name())
		if !d.Type().IsRegular() || (eligible != nil && !eligible[name]) {
			return false
		}
		files = append(files, name)
	}
	// Keep the preflight bounded even for unusually large source files.
	budget := int64(8 << 20)
	_, err = enumerate(s.module, files, folder, limit, func(name string) (string, error) {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		f, err := r.Open(filepath.FromSlash(name))
		if err != nil {
			return "", err
		}
		defer f.Close()
		data, err := io.ReadAll(io.LimitReader(f, budget+1))
		budget -= int64(len(data))
		if budget < 0 {
			return "", io.ErrShortBuffer
		}
		return string(data), err
	})
	return err == nil && ctx.Err() == nil
}
