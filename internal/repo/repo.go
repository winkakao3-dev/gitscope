// Package repo opens a Git repository and produces the immutable snapshot that
// every other analyser consumes.
package repo

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/gitscope/gitscope/internal/languages"
	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// FileEntry is a single tracked file, classified and (when small enough) loaded.
type FileEntry struct {
	Path        string
	Size        int64
	Lang        languages.Language
	Content     []byte
	IsBinary    bool
	IsGenerated bool
	IsTest      bool
	IsDoc       bool
	IsConfig    bool
	Skipped     bool // too large to load, or binary
	LineEndings string
}

// Repository is the snapshot under analysis.
type Repository struct {
	Path      string
	Name      string
	RemoteURL string
	Branch    string
	HeadHash  string
	HeadDate  time.Time
	Files     []FileEntry
	TotalSize int64
	Age       time.Duration

	raw *git.Repository
}

// Directories that never contain first-party source worth counting.
var skipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, "bower_components": true,
	"dist": true, "build": true, "out": true, ".next": true, ".nuxt": true, ".svelte-kit": true,
	"coverage": true, "__pycache__": true, ".venv": true, "venv": true, "env": true,
	"target": true, "bin": true, "obj": true, ".gradle": true, "Pods": true,
	".terraform": true, ".dart_tool": true, ".pub-cache": true, ".cache": true,
	".pytest_cache": true, ".mypy_cache": true, ".tox": true, ".idea": true,
	".vscode": true, "third_party": true, "site-packages": true, ".yarn": true,
	".pnpm-store": true, "Carthage": true, ".git-rewrite": true, "tmp": true,
}

// Files that are machine-written even when tracked.
var generatedPatterns = []string{
	".min.js", ".min.css", ".bundle.js", ".chunk.js", ".pb.go", "_pb2.py",
	".pb.cc", ".pb.h", ".generated.", "_generated.go", ".designer.cs",
	".g.dart", ".freezed.dart", ".map", ".lock", ".snap", "_test.pb.go",
	"go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "poetry.lock",
	"Pipfile.lock", "composer.lock", "Cargo.lock", "Gemfile.lock",
}

var generatedDirs = []string{"generated/", "gen/", ".openapi-generator/", "codegen/", "migrations/"}

const maxLoadSize = 512 * 1024

// Open resolves a path to a Git repository and loads its tracked files from HEAD.
func Open(path string) (*Repository, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	info, err := os.Stat(abs)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		abs = filepath.Dir(abs)
	}

	raw, err := git.PlainOpenWithOptions(abs, &git.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return nil, err
	}

	rep := &Repository{Path: abs, Name: filepath.Base(abs), raw: raw}

	if origin, err := raw.Remote("origin"); err == nil && len(origin.Config().URLs) > 0 {
		rep.RemoteURL = origin.Config().URLs[0]
	}

	if head, err := raw.Head(); err == nil {
		rep.HeadHash = head.Hash().String()
		rep.Branch = head.Name().Short()
		if c, err := raw.CommitObject(head.Hash()); err == nil {
			rep.HeadDate = c.Author.When
			rep.Age = time.Since(c.Author.When)
		}
	}

	if err := rep.loadFiles(); err != nil {
		return nil, err
	}
	return rep, nil
}

func (r *Repository) loadFiles() error {
	head, err := r.raw.Head()
	if err != nil {
		// Empty repository: no commits yet. Nothing to analyse but not an error.
		return nil
	}
	commit, err := r.raw.CommitObject(head.Hash())
	if err != nil {
		return err
	}
	tree, err := commit.Tree()
	if err != nil {
		return err
	}

	iter := tree.Files()
	err = iter.ForEach(func(f *object.File) error {
		rel := f.Name
		if shouldSkipPath(rel) {
			return nil
		}
		entry := FileEntry{
			Path:        rel,
			Size:        f.Blob.Size,
			Lang:        languages.ForPath(rel),
			IsGenerated: isGenerated(rel),
			IsTest:      isTest(rel),
			IsDoc:       isDoc(rel),
			IsConfig:    isConfig(rel),
		}
		if entry.Size > maxLoadSize || looksBinaryByExt(rel) {
			entry.Skipped = true
			entry.IsBinary = looksBinaryByExt(rel)
			r.Files = append(r.Files, entry)
			r.TotalSize += entry.Size
			return nil
		}
		content, err := f.Contents()
		if err != nil {
			entry.Skipped = true
		} else {
			entry.Content = []byte(content)
			if isBinaryContent(entry.Content) {
				entry.IsBinary = true
				entry.Skipped = true
				entry.Content = nil
			}
		}
		r.Files = append(r.Files, entry)
		r.TotalSize += entry.Size
		return nil
	})
	if err != nil {
		return err
	}
	sort.Slice(r.Files, func(i, j int) bool { return r.Files[i].Path < r.Files[j].Path })
	return nil
}

// Source returns files that count towards code metrics: text, not generated, not skipped.
func (r *Repository) Source() []FileEntry {
	out := make([]FileEntry, 0, len(r.Files))
	for _, f := range r.Files {
		if f.Skipped || f.IsBinary || f.IsGenerated {
			continue
		}
		out = append(out, f)
	}
	return out
}

func shouldSkipPath(p string) bool {
	lower := strings.ToLower(p)
	parts := strings.Split(lower, "/")
	for _, part := range parts[:len(parts)-1] {
		if skipDirs[part] {
			return true
		}
	}
	return false
}

func isGenerated(p string) bool {
	lower := strings.ToLower(p)
	for _, g := range generatedDirs {
		if strings.Contains(lower, g) {
			return true
		}
	}
	base := filepath.Base(lower)
	for _, pat := range generatedPatterns {
		if strings.HasSuffix(base, pat) || base == pat {
			return true
		}
	}
	return false
}

func isTest(p string) bool {
	lower := strings.ToLower(p)
	base := filepath.Base(lower)
	dirs := strings.Split(lower, "/")
	for _, d := range dirs[:len(dirs)-1] {
		switch d {
		case "test", "tests", "spec", "specs", "__tests__", "e2e", "testing":
			return true
		}
	}
	switch {
	case strings.HasSuffix(base, "_test.go"),
		strings.HasSuffix(base, "_test.py"),
		strings.HasPrefix(base, "test_"),
		strings.Contains(base, ".test."),
		strings.Contains(base, ".spec."),
		strings.HasSuffix(base, "_spec.rb"),
		strings.HasPrefix(base, "test") && strings.HasSuffix(base, ".java"),
		strings.HasSuffix(base, "test.java"),
		strings.HasSuffix(base, "tests.java"),
		strings.HasSuffix(base, "_test.dart"),
		strings.HasSuffix(base, ".test.ts"),
		strings.HasSuffix(base, ".test.js"):
		return true
	}
	return false
}

func isDoc(p string) bool {
	lower := strings.ToLower(p)
	base := filepath.Base(lower)
	if strings.HasPrefix(base, "readme") || strings.HasPrefix(base, "contributing") ||
		strings.HasPrefix(base, "changelog") || strings.HasPrefix(base, "license") ||
		strings.HasPrefix(base, "architecture") || strings.HasPrefix(base, "design") {
		return true
	}
	if strings.HasPrefix(lower, "docs/") || strings.HasPrefix(lower, "doc/") ||
		strings.Contains(lower, "/docs/") {
		return true
	}
	ext := filepath.Ext(lower)
	return ext == ".md" || ext == ".rst" || ext == ".adoc" || ext == ".txt"
}

func isConfig(p string) bool {
	lower := strings.ToLower(p)
	base := filepath.Base(lower)
	switch base {
	case "dockerfile", "containerfile", "makefile", "gnumakefile", ".gitignore",
		".editorconfig", ".dockerignore", ".env.example", "procfile":
		return true
	}
	ext := filepath.Ext(lower)
	switch ext {
	case ".yml", ".yaml", ".toml", ".ini", ".cfg", ".conf", ".properties", ".env", ".tf", ".tfvars":
		return true
	}
	return strings.HasPrefix(lower, ".github/") || strings.HasPrefix(lower, "config/")
}

var binaryExts = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".bmp": true, ".ico": true,
	".svg": false, ".webp": true, ".avif": true, ".heic": true, ".tiff": true,
	".mp3": true, ".mp4": true, ".wav": true, ".ogg": true, ".mov": true, ".avi": true,
	".pdf": true, ".zip": true, ".tar": true, ".gz": true, ".bz2": true, ".7z": true,
	".rar": true, ".xz": true, ".jar": true, ".war": true, ".class": true, ".o": true,
	".a": true, ".so": true, ".dylib": true, ".dll": true, ".exe": true, ".bin": true,
	".pyc": true, ".pyo": true, ".wasm": true, ".ttf": true, ".otf": true, ".woff": true,
	".woff2": true, ".eot": true, ".db": true, ".sqlite": true, ".sqlite3": true,
	".parquet": true, ".pickle": true, ".pkl": true, ".node": true, ".dat": true,
}

func looksBinaryByExt(p string) bool {
	return binaryExts[strings.ToLower(filepath.Ext(p))]
}

func isBinaryContent(b []byte) bool {
	if len(b) == 0 {
		return false
	}
	probe := b
	if len(probe) > 8000 {
		probe = probe[:8000]
	}
	if bytes.IndexByte(probe, 0) >= 0 {
		return true
	}
	// Heuristic: a text file has a printable/whitespace ratio above ~85 %.
	printable := 0
	for _, c := range probe {
		if c == '\n' || c == '\r' || c == '\t' || (c >= 0x20 && c < 0x7f) || c >= 0x80 {
			printable++
		}
	}
	return float64(printable)/float64(len(probe)) < 0.85
}
