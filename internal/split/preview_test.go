package split

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeTest(t *testing.T, root, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}
func fixture(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "lib"), 0755); err != nil {
		t.Fatal(err)
	}
	writeTest(t, dir, "go.mod", "module example.org/split\n\ngo 1.23\n")
	writeTest(t, dir, "main.go", "package main\nimport \"example.org/split/lib\"\nfunc main(){println(lib.Value0(1))}\n")
	for i := 0; i < 21; i++ {
		writeTest(t, dir, fmt.Sprintf("lib/value%02d.go", i), fmt.Sprintf("package lib\nfunc Value%d(n int) int { return n + %d }\n", i, i))
	}
	return dir
}
func TestReviewAndApply(t *testing.T) {
	root := fixture(t)
	ctx := t.Context()
	p, err := Preview(ctx, root, "lib", 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Moves) != 2 || len(p.Edits) != 3 || !strings.Contains(p.Edits[2].After, `"example.org/split/lib/helpers"`) {
		t.Fatal(p)
	}
	if files, err := os.ReadDir(filepath.Join(root, "lib")); err != nil || len(files) != 21 {
		t.Fatal(files, err)
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := Apply(cancelCtx, root, "lib", 20, p.Revision); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := Apply(ctx, root, "lib", 20, p.Revision); err != nil {
		t.Fatal(err)
	}
	if files, err := os.ReadDir(filepath.Join(root, "lib")); err != nil || len(files) != 21 {
		t.Fatal(files, err)
	} // 20 files + helpers
	cmd := exec.Command("go", "build", "-buildvcs=false", "./...")
	cmd.Dir = root
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOTOOLCHAIN=local", "GOPROXY=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatal(err, string(out))
	}
	if err := Apply(ctx, root, "lib", 20, p.Revision); !errors.Is(err, ErrStale) {
		t.Fatalf("expected stale after application: %v", err)
	}
}
func TestStaleOrCollision(t *testing.T) {
	for _, variant := range []string{"case collision", "working edit", "changed limit"} {
		t.Run(variant, func(t *testing.T) {
			root := fixture(t)
			p, err := Preview(t.Context(), root, "lib", 20)
			if err != nil {
				t.Fatal(err)
			}
			limit := 20
			switch variant {
			case "case collision":
				if err := os.Mkdir(filepath.Join(root, "lib/Helpers"), 0755); err != nil {
					t.Fatal(err)
				}
			case "working edit":
				writeTest(t, root, "main.go", "package main\nfunc main() {}\n")
			case "changed limit":
				limit = 19
			}
			if err := Apply(t.Context(), root, "lib", limit, p.Revision); !errors.Is(err, ErrStale) {
				t.Fatalf("expected stale: %v", err)
			}
			for _, m := range p.Moves {
				if _, err := os.Stat(filepath.Join(root, m.From)); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
func TestValidationUsesUntrackedAndWorkingEdits(t *testing.T) {
	root := fixture(t)
	writeTest(t, root, "additional.go", "package main\nfunc broken(){notDefined()}\n")
	if _, err := Preview(t.Context(), root, "lib", 20); err == nil || !strings.Contains(err.Error(), "notDefined") {
		t.Fatal(err)
	}
	if _, err := Preview(t.Context(), root, "../lib", 20); err == nil {
		t.Fatal("accepted parent")
	}
}
func TestRollbackAfterFirstRemoval(t *testing.T) {
	root := fixture(t)
	r, err := os.OpenRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	var s snapshot
	if err := s.capture(t.Context(), r, "lib"); err != nil {
		t.Fatal(err)
	}
	p, err := propose(s, "lib", 20)
	if err != nil {
		t.Fatal(err)
	}
	writeTest(t, root, p.Moves[1].From, "concurrent edit")
	if err = commit(t.Context(), r, s, p); !errors.Is(err, ErrStale) {
		t.Fatal(err)
	}
	for i, m := range p.Moves {
		data, err := os.ReadFile(filepath.Join(root, m.From))
		if err != nil || (i == 0 && string(data) != s.files[m.From].contents) || (i == 1 && string(data) != "concurrent edit") {
			t.Fatal(err, string(data))
		}
	}
	for _, e := range p.Edits {
		if _, err := os.Stat(filepath.Join(root, e.Path)); !os.IsNotExist(err) {
			t.Fatal("unexpected generated content", e.Path)
		}
	}
}

func TestCanReviewIsReadOnlyAndNeedsNoGoCommand(t *testing.T) {
	root := fixture(t)
	ctx := t.Context()
	t.Setenv("PATH", t.TempDir())
	if !CanReview(ctx, root, "lib", 20) {
		t.Fatal("expected eligible source files")
	}
	if entries, err := os.ReadDir(filepath.Join(root, "lib")); err != nil || len(entries) != 21 {
		t.Fatal(entries, err)
	}
	if CanReview(ctx, root, "lib", 21) || CanReview(ctx, root, "../lib", 20) || CanReview(ctx, root, "lib", 5) {
		t.Fatal("accepted an invalid split")
	}
	cancelled, cancel := context.WithCancel(ctx)
	cancel()
	if CanReview(cancelled, root, "lib", 20) {
		t.Fatal("ignored cancellation")
	}
	writeTest(t, root, "lib/Flowcy_Helpers.go", "package lib")
	if CanReview(ctx, root, "lib", 20) {
		t.Fatal("missed collision")
	}
}
func TestCanReviewDeclinesNonCandidates(t *testing.T) {
	root := fixture(t)
	for i := 0; i < 21; i++ {
		writeTest(t, root, fmt.Sprintf("lib/value%02d.go", i), fmt.Sprintf("package lib\nfunc deferred%d() { _ = recover /* preserve call depth */ () }", i))
	}
	if CanReview(t.Context(), root, "lib", 20) {
		t.Fatal("suggested moving calls to recover")
	}
}

func TestCanReviewFilesRequiresCompleteInventory(t *testing.T) {
	root := fixture(t)
	ctx := t.Context()
	eligible := map[string]bool{"go.mod": true, "main.go": true}
	for i := range 21 {
		eligible[fmt.Sprintf("lib/value%02d.go", i)] = true
	}
	if !CanReviewFiles(ctx, root, "lib", 20, eligible) {
		t.Fatal("declined a complete inventory")
	}
	delete(eligible, "lib/value00.go")
	if CanReviewFiles(ctx, root, "lib", 20, eligible) || CanReviewFiles(ctx, root, "lib", 20, nil) {
		t.Fatal("offered a split with missing files")
	}
	eligible["lib/value00.go"] = true
	eligible["lib/value20.go"] = false
	if CanReviewFiles(ctx, root, "lib", 20, eligible) {
		t.Fatal("offered a split with an excluded file")
	}
	eligible["lib/value20.go"] = true
	writeTest(t, root, "lib/new.txt", "changed since scan")
	if CanReviewFiles(ctx, root, "lib", 20, eligible) || !CanReview(ctx, root, "lib", 20) {
		t.Fatal("missed a newly created file")
	}
}
