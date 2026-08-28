package metrics

import (
	"strings"
	"testing"

	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/repo"
)

const goSample = `package main

// greet says hello.
func greet(name string) string {
	if name == "" {
		return "hello, stranger"
	}
	for i := 0; i < 3; i++ {
		name = name + "!"
	}
	return name
}

/*
	block comment
	spanning lines
*/

func unused() {}
`

func entry(path, content string) repo.FileEntry {
	return repo.FileEntry{
		Path:    path,
		Lang:    languages.ForPath(path),
		Content: []byte(content),
		IsTest:  strings.HasSuffix(path, "_test.go") || strings.Contains(path, ".test."),
	}
}

func TestAnalyzeFileCountsLines(t *testing.T) {
	m := AnalyzeFile(entry("main.go", goSample))

	if m.Total == 0 {
		t.Fatal("expected lines to be counted")
	}
	if m.Code+m.Comment+m.Blank != m.Total {
		t.Errorf("code(%d) + comment(%d) + blank(%d) != total(%d)",
			m.Code, m.Comment, m.Blank, m.Total)
	}
	// One line comment plus a four-line block comment.
	if m.Comment != 5 {
		t.Errorf("comment lines = %d, want 5", m.Comment)
	}
	if m.Blank != 3 {
		t.Errorf("blank lines = %d, want 3", m.Blank)
	}
	if m.Lang != "Go" {
		t.Errorf("lang = %q, want Go", m.Lang)
	}
}

func TestAnalyzeFileComplexity(t *testing.T) {
	m := AnalyzeFile(entry("main.go", goSample))
	// if(1) + for(1) = 2 decision points.
	if m.Complexity != 2 {
		t.Errorf("complexity = %d, want 2", m.Complexity)
	}
	if m.Funcs != 2 {
		t.Errorf("funcs = %d, want 2", m.Funcs)
	}
	if m.MaxNesting != 2 {
		t.Errorf("maxNesting = %d, want 2", m.MaxNesting)
	}
}

func TestAnalyzeFileLongestFunction(t *testing.T) {
	m := AnalyzeFile(entry("main.go", goSample))
	if m.LongestFunc != 9 {
		t.Errorf("longestFunc = %d, want 9", m.LongestFunc)
	}
}

func TestAnalyzeFileSkipsEmptyContent(t *testing.T) {
	m := AnalyzeFile(repo.FileEntry{Path: "empty.go", Lang: languages.Get("Go")})
	if m.Total != 0 || m.Code != 0 {
		t.Errorf("expected zeroed metrics for unreadable file, got %+v", m)
	}
}

func TestCountBranchesIgnoresStrings(t *testing.T) {
	lang := languages.Get("Go")
	got := countBranches(`if msg == "if this && that" {`, lang)
	if got != 1 {
		t.Errorf("countBranches = %d, want 1 (only the real if)", got)
	}
}

func TestCountTernarySkipsOptionalChaining(t *testing.T) {
	if n := countTernary("a?.b ?? c ? d : e"); n != 1 {
		t.Errorf("countTernary = %d, want 1", n)
	}
}

func TestAnalyseAndSummarise(t *testing.T) {
	files := []repo.FileEntry{
		entry("a.go", goSample),
		entry("b.go", "package b\n"),
		entry("a_test.go", "package a\n\nfunc TestX() {}\n"),
	}
	all := Analyze(files, 2)
	if len(all) != 3 {
		t.Fatalf("analyzed %d files, want 3", len(all))
	}
	s := Summarise(all)
	if s.Files != 3 || s.Code == 0 {
		t.Errorf("unexpected summary: %+v", s)
	}

	var tests int
	for _, f := range all {
		if f.IsTest {
			tests++
		}
	}
	if tests != 1 {
		t.Errorf("isTest = %d, want 1", tests)
	}
}

func TestByLanguageShares(t *testing.T) {
	all := Analyze([]repo.FileEntry{
		entry("a.go", goSample),
		entry("b.py", "def x():\n    pass\n"),
	}, 2)
	stats := ByLanguage(all, map[string]int64{"Go": 100, "Python": 100})
	if len(stats) != 2 {
		t.Fatalf("langs = %d, want 2", len(stats))
	}
	total := 0.0
	for _, s := range stats {
		total += s.Pct
	}
	if total < 99.9 || total > 100.1 {
		t.Errorf("percentages sum to %.2f, want 100", total)
	}
}

func TestCommentRatioAndDensity(t *testing.T) {
	f := FileMetrics{Code: 90, Comment: 10, Complexity: 5}
	if r := f.CommentRatio(); r != 10 {
		t.Errorf("commentRatio = %.1f, want 10", r)
	}
	if d := f.Density(); d > 5.56 || d < 5.55 {
		t.Errorf("density = %.2f, want ~5.56", d)
	}
	if (FileMetrics{}).Density() != 0 {
		t.Error("empty file should have zero density")
	}
}
