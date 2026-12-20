package engine

import (
	_ "embed"
	"github.com/rxtech-lab/flowcylint/sdk/v1"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

type ignoreRule struct {
	base       string
	pattern    string
	prefix     string
	anchored   bool
	dirOnly    bool
	negated    bool
	insideOnly bool
}

type gitignore struct {
	prefix string
	rules  []ignoreRule
}

//go:embed defaults.gitignore
var defaultIgnores string

func newGitignore(root string) *gitignore {
	g := &gitignore{}
	// Repository patterns, including negations, take precedence.
	g.loadPatterns("", defaultIgnores)
	gitRoot, gitDir := findGitRoot(root)
	if gitRoot == "" {
		g.loadFile("", filepath.Join(root, ".gitignore"))
		return g
	}
	if rel, err := filepath.Rel(gitRoot, root); err == nil && rel != "." {
		g.prefix = filepath.ToSlash(rel)
	}
	if gitDir != "" {
		g.loadFile("", filepath.Join(gitDir, "info", "exclude"))
	}
	g.loadFile("", filepath.Join(gitRoot, ".gitignore"))
	if g.prefix != "" {
		parts := strings.Split(g.prefix, "/")
		for i := range parts {
			base := strings.Join(parts[:i+1], "/")
			g.loadFile(base, filepath.Join(gitRoot, filepath.FromSlash(base), ".gitignore"))
		}
	}
	return g
}

func findGitRoot(start string) (root, gitDir string) {
	dir := start
	for {
		dotGit := filepath.Join(dir, ".git")
		info, err := os.Lstat(dotGit)
		if err == nil {
			if info.IsDir() {
				return dir, dotGit
			}
			if info.Mode().IsRegular() {
				return dir, parseGitDirFile(dir, dotGit)
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
}

func parseGitDirFile(repoRoot, dotGit string) string {
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(repoRoot, target)
	}
	return filepath.Clean(target)
}

func (g *gitignore) loadDir(absDir, relToRoot string) {
	if relToRoot == "" || relToRoot == "." {
		return
	}
	g.loadFile(g.joinOrigin(relToRoot), filepath.Join(absDir, ".gitignore"))
}

func (g *gitignore) loadFile(base, filePath string) {
	info, err := os.Lstat(filePath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		return
	}
	g.loadPatterns(base, string(data))
}

func newGitignoreFS(fsys fs.FS, relRoot string) *gitignore {
	g := &gitignore{}
	g.loadPatterns("", defaultIgnores)
	relRoot = cleanFSPath(relRoot)
	gitRoot, gitDir := findGitRootFS(fsys, relRoot)
	if gitRoot == "" {
		g.loadFileFS(fsys, "", path.Join(relRoot, ".gitignore"))
		return g
	}
	if relRoot != gitRoot {
		if gitRoot == "." {
			g.prefix = relRoot
		} else {
			g.prefix = strings.TrimPrefix(relRoot, gitRoot+"/")
		}
	}
	if gitDir != "" {
		g.loadFileFS(fsys, "", path.Join(gitDir, "info", "exclude"))
	}
	g.loadFileFS(fsys, "", path.Join(gitRoot, ".gitignore"))
	if g.prefix != "" {
		parts := strings.Split(g.prefix, "/")
		for i := range parts {
			base := strings.Join(parts[:i+1], "/")
			g.loadFileFS(fsys, base, path.Join(gitRoot, base, ".gitignore"))
		}
	}
	return g
}

func cleanFSPath(p string) string {
	p = strings.TrimPrefix(path.Clean(filepath.ToSlash(p)), "/")
	if p == "" {
		return "."
	}
	return p
}

func findGitRootFS(fsys fs.FS, start string) (root, gitDir string) {
	dir := start
	for {
		dotGit := path.Join(dir, ".git")
		info, err := fs.Lstat(fsys, dotGit)
		if err == nil {
			if info.IsDir() {
				return dir, dotGit
			}
			if info.Mode().IsRegular() {
				return dir, parseGitDirFileFS(fsys, dir, dotGit)
			}
		}
		if dir == "." {
			return "", ""
		}
		dir = path.Dir(dir)
	}
}

func parseGitDirFileFS(fsys fs.FS, repoRoot, dotGit string) string {
	data, err := fs.ReadFile(fsys, dotGit)
	if err != nil {
		return ""
	}
	line := strings.TrimSpace(string(data))
	if !strings.HasPrefix(line, "gitdir:") {
		return ""
	}
	target := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
	if target == "" || strings.HasPrefix(target, "/") {
		return ""
	}
	cleaned := path.Clean(path.Join(repoRoot, filepath.ToSlash(target)))
	if cleaned == ".." || strings.HasPrefix(cleaned, "../") {
		return ""
	}
	return cleaned
}

func (g *gitignore) loadDirFS(fsys fs.FS, relToRoot string) {
	if relToRoot == "" || relToRoot == "." {
		return
	}
	g.loadFileFS(fsys, g.joinOrigin(relToRoot), path.Join(relToRoot, ".gitignore"))
}

func (g *gitignore) loadFileFS(fsys fs.FS, base, filePath string) {
	info, err := fs.Lstat(fsys, filePath)
	if err != nil || !info.Mode().IsRegular() {
		return
	}
	data, err := fs.ReadFile(fsys, filePath)
	if err != nil {
		return
	}
	g.loadPatterns(base, string(data))
}

func (g *gitignore) loadPatterns(base, patterns string) {
	for _, line := range strings.Split(patterns, "\n") {
		if rule, ok := parseIgnoreLine(base, line); ok {
			g.rules = append(g.rules, rule)
		}
	}
}

func (g *gitignore) joinOrigin(relToRoot string) string {
	if g.prefix == "" {
		return relToRoot
	}
	if relToRoot == "" || relToRoot == "." {
		return g.prefix
	}
	return g.prefix + "/" + relToRoot
}

func (g *gitignore) ignored(relToRoot string, isDir bool) bool {
	if g == nil || len(g.rules) == 0 || relToRoot == "" || relToRoot == "." {
		return false
	}
	full := g.joinOrigin(relToRoot)
	for i := 0; i < len(full); i++ {
		if full[i] == '/' && g.matchSingle(full[:i], true) {
			return true
		}
	}
	return g.matchSingle(full, isDir)
}

func (g *gitignore) matchSingle(full string, isDir bool) bool {
	matched := false
	for _, r := range g.rules {
		sub := full
		if r.base != "" {
			if !strings.HasPrefix(full, r.base+"/") {
				continue
			}
			sub = full[len(r.base)+1:]
		}
		if r.dirOnly && !isDir {
			continue
		}
		if r.matches(sub) {
			matched = !r.negated
		}
	}
	return matched
}

func (r ignoreRule) matches(sub string) bool {
	if !r.anchored {
		return sdk.Match(r.pattern, path.Base(sub))
	}
	if r.insideOnly {
		return sdk.Match(r.pattern, sub) && !sdk.Match(r.prefix, sub)
	}
	return sdk.Match(r.pattern, sub)
}

func parseIgnoreLine(base, line string) (ignoreRule, bool) {
	line = strings.TrimSuffix(line, "\r")
	if line == "" || strings.HasPrefix(line, "#") {
		return ignoreRule{}, false
	}
	line = trimTrailingSpaces(line)
	if line == "" {
		return ignoreRule{}, false
	}
	var r ignoreRule
	r.base = base
	if strings.HasPrefix(line, "!") {
		r.negated = true
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimSuffix(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	if strings.Contains(line, "/") {
		r.anchored = true
		line = strings.TrimPrefix(line, "/")
	}
	if line == "" {
		return ignoreRule{}, false
	}
	if strings.HasSuffix(line, "/**") {
		r.insideOnly = true
		r.prefix = strings.TrimSuffix(line, "/**")
	}
	if !doublestar.ValidatePattern(line) {
		return ignoreRule{}, false
	}
	r.pattern = line
	return r, true
}

func trimTrailingSpaces(s string) string {
	end := len(s)
	for end > 0 && s[end-1] == ' ' {
		slashes := 0
		for i := end - 2; i >= 0 && s[i] == '\\'; i-- {
			slashes++
		}
		if slashes%2 == 1 {
			break
		}
		end--
	}
	return s[:end]
}
