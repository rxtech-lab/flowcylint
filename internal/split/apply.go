package split

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func Apply(ctx context.Context, root, folder string, limit int, revision string) error {
	if revision == "" {
		return ErrStale
	}
	r, err := os.OpenRoot(root)
	if err != nil {
		return err
	}
	defer r.Close()
	s, p, err := prepare(ctx, r, folder, limit, revision)
	if err != nil {
		return err
	}
	// Builds can take seconds. Refresh the entire snapshot after validation.
	var fresh snapshot
	if err := fresh.capture(ctx, r, folder); err != nil {
		return err
	}
	if fresh.digest != s.digest {
		return ErrStale
	}
	return commit(ctx, r, s, p)
}

func create(r *os.Root, name string, data file) error {
	f, err := r.OpenFile(filepath.FromSlash(name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, data.mode)
	if err != nil {
		return err
	}
	_, writeErr := f.WriteString(data.contents)
	err = errors.Join(writeErr, f.Sync(), f.Close())
	if err != nil {
		err = errors.Join(err, r.Remove(filepath.FromSlash(name)))
	}
	return err
}
func removeIfSame(r *os.Root, name, want string) error {
	relative := filepath.FromSlash(name)
	info, err := r.Lstat(relative)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrStale
	}
	data, err := r.ReadFile(relative)
	if err != nil {
		return err
	}
	if string(data) != want {
		return fmt.Errorf("%w: %s", ErrStale, name)
	}
	return r.Remove(relative)
}

func commit(ctx context.Context, r *os.Root, s snapshot, p Proposal) (err error) {
	dir := filepath.Dir(filepath.FromSlash(p.Moves[0].To))
	if err = r.Mkdir(dir, 0755); err != nil {
		return err
	}
	var created []Edit
	var removed []string
	defer func() {
		if err == nil {
			return
		}
		var rollback error
		for _, name := range removed {
			rollback = errors.Join(rollback, create(r, name, s.files[name]))
		}
		// If a concurrent edit prevents restoration, retain all generated copies.
		if rollback == nil {
			for _, e := range created {
				rollback = errors.Join(rollback, removeIfSame(r, e.Path, e.After))
			}
			rollback = errors.Join(rollback, r.Remove(dir))
		}
		if rollback != nil {
			err = errors.Join(err, fmt.Errorf("split recovery requires review: %w", rollback))
		}
	}()
	for i, e := range p.Edits {
		if err = ctx.Err(); err != nil {
			return err
		}
		mode := os.FileMode(0644)
		if i < len(p.Moves) {
			mode = s.files[p.Moves[i].From].mode
		}
		if err = create(r, e.Path, file{e.After, mode}); err != nil {
			return err
		}
		created = append(created, e)
	}
	for _, m := range p.Moves {
		if err = ctx.Err(); err != nil {
			return err
		}
		if err = removeIfSame(r, m.From, s.files[m.From].contents); err != nil {
			return err
		}
		removed = append(removed, m.From)
	}
	return nil
}
