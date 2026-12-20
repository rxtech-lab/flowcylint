package engine

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func writeFile(t *testing.T, root, rel, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestGitignorePatterns(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".gitignore", ""+
		"# comment line\r\n"+
		"\r\n"+
		"*.log   \r\n"+
		"!important.log\n"+
		"/root-only.txt\n"+
		"docs/gen/\n"+
		"out/\n"+
		"!out/keep.txt\n"+
		"cache/**\n"+
		"!cache/keep.txt\n"+
		"dir-only/\n"+
		"a/**/b.txt\n"+
		"\\#hash.txt\n"+
		"\\!bang.txt\n"+
		"trail\\ \n"+
		"sub/only.txt\n")
	writeFile(t, root, "sub/.gitignore", ""+
		"!local.log\n"+
		"*.tmp\n"+
		"/anchored.dat\n")

	gi := newGitignore(root)
	gi.loadDir(filepath.Join(root, "sub"), "sub")

	cases := []struct {
		path  string
		isDir bool
		want  bool
	}{
		{"app.log", false, true},
		{"sub/app.log", false, true},
		{"important.log", false, false},
		{"sub/important.log", false, false},
		{"sub/local.log", false, false},
		{"local.log", false, true},
		{"root-only.txt", false, true},
		{"sub/root-only.txt", false, false},
		{"docs/gen", true, true},
		{"docs/gen/api.md", false, true},
		{"other/docs/gen/api.md", false, false},
		// Parent dir ignored cannot be re-included.
		{"out", true, true},
		{"out/keep.txt", false, true},
		// Trailing /** ignores contents without ignoring the directory itself.
		{"cache", true, false},
		{"cache/drop.txt", false, true},
		{"cache/deep/drop.txt", false, true},
		{"cache/keep.txt", false, false},
		// Directory-only rule does not match regular files.
		{"dir-only", false, false},
		{"dir-only", true, true},
		{"dir-only/file.go", false, true},
		{"nested/dir-only/file.go", false, true},
		// Double-star in middle.
		{"a/b.txt", false, true},
		{"a/x/y/b.txt", false, true},
		// Escaped characters.
		{"#hash.txt", false, true},
		{"!bang.txt", false, true},
		{"trail ", false, true},
		// Nested .gitignore rules.
		{"top.tmp", false, false},
		{"sub/a.tmp", false, true},
		{"sub/deep/a.tmp", false, true},
		{"sub/anchored.dat", false, true},
		{"sub/deep/anchored.dat", false, false},
		{"sub/only.txt", false, true},
		{"other/sub/only.txt", false, false},
	}
	for _, tc := range cases {
		if got := gi.ignored(tc.path, tc.isDir); got != tc.want {
			t.Errorf("ignored(%q, dir=%v) = %v, want %v", tc.path, tc.isDir, got, tc.want)
		}
	}
}

func TestGitignoreInfoExcludeAndSubdirRoot(t *testing.T) {
	repo := t.TempDir()
	writeFile(t, repo, ".git/info/exclude", "secret.txt\n")
	writeFile(t, repo, ".gitignore", "*.gen.go\npkgs/web/generated/\n")
	writeFile(t, repo, "pkgs/web/.gitignore", "!keep.gen.go\n")

	subRoot := filepath.Join(repo, "pkgs", "web")
	gi := newGitignore(subRoot)

	if !gi.ignored("secret.txt", false) {
		t.Fatal("expected .git/info/exclude to apply in subdirectory root")
	}
	if !gi.ignored("types.gen.go", false) {
		t.Fatal("expected parent .gitignore to apply in subdirectory root")
	}
	if gi.ignored("keep.gen.go", false) {
		t.Fatal("expected child .gitignore negation to override parent .gitignore")
	}
	if !gi.ignored("generated/code.ts", false) {
		t.Fatal("expected anchored parent rule to match inside subdirectory root")
	}
	if gi.ignored("app.ts", false) {
		t.Fatal("unexpectedly ignored app.ts")
	}
}

func TestGitignoreMatchesGitCheckIgnore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	repo := t.TempDir()
	cmd := exec.Command("git", "init", "-q")
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init failed: %v %s", err, out)
	}
	writeFile(t, repo, ".gitignore", ""+
		"*.log\n"+
		"!keep.log\n"+
		"/top.txt\n"+
		"build/\n"+
		"!build/keep.txt\n"+
		"cache/**\n"+
		"!cache/keep.txt\n"+
		"a/**/z.txt\n")
	writeFile(t, repo, "sub/.gitignore", "*.bak\n!sub.log\n")

	files := []string{
		"a.log", "keep.log", "top.txt", "sub/top.txt",
		"build/keep.txt", "cache/drop.txt", "cache/keep.txt",
		"a/z.txt", "a/b/c/z.txt", "sub/file.bak", "file.bak", "sub/sub.log", "sub/other.log",
	}
	for _, f := range files {
		writeFile(t, repo, f, "x\n")
	}

	gi := newGitignore(repo)
	gi.loadDir(filepath.Join(repo, "sub"), "sub")

	for _, f := range files {
		check := exec.Command("git", "check-ignore", "-q", f)
		check.Dir = repo
		gitIgnored := check.Run() == nil
		got := gi.ignored(f, false)
		if got != gitIgnored {
			t.Errorf("%s: gitignore.ignored=%v, git check-ignore=%v", f, got, gitIgnored)
		}
	}
}

func TestBundledIgnoresRespectRepositoryNegations(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, ".gitignore", "!keep.min.js\n!SourcePackages/\n")
	gi := newGitignore(root)
	for path, ignored := range map[string]bool{
		"site/app.min.js": true, "site/keep.min.js": false,
		"SourcePackages/Local.swift": false, "packages/core/main.swift": false,
		"checkouts/handler.go": false, "undefined/packages/checkouts/lib/file.swift": true,
	} {
		if gi.ignored(path, false) != ignored {
			t.Errorf("ignored(%q) should be %v", path, ignored)
		}
	}
}
