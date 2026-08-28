package report

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/gitscope/gitscope/internal/deps"
	"github.com/gitscope/gitscope/internal/graph"
	"github.com/gitscope/gitscope/internal/health"
	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
	"github.com/gitscope/gitscope/internal/todos"
)

func sampleAnalysis() *Analysis {
	r := &repo.Repository{
		Name: "acme", Path: "/tmp/acme", Branch: "main", HeadHash: "abcdef1234567890",
		RemoteURL: "https://github.com/acme/acme.git", HeadDate: time.Now(), TotalSize: 2048,
		Files: []repo.FileEntry{
			{Path: "main.go", Lang: languages.Get("Go"), Size: 512},
			{Path: "main_test.go", Lang: languages.Get("Go"), Size: 256, IsTest: true},
			{Path: "README.md", Lang: languages.Get("Markdown"), Size: 128},
		},
	}
	all := []metrics.FileMetrics{
		{Path: "main.go", Lang: "Go", Total: 120, Code: 90, Comment: 10, Blank: 20, Complexity: 6, Funcs: 3},
		{Path: "main_test.go", Lang: "Go", Total: 60, Code: 50, Complexity: 2, Funcs: 2, IsTest: true},
		{Path: "README.md", Lang: "Markdown", Total: 30, Code: 30},
	}
	hist := &history.History{
		Commits:     []history.Commit{{Hash: "abcdef1234567890", AuthorName: "Ada", Subject: "feat: init", Type: "feat"}},
		Authors:     []history.Author{{Name: "Ada", Email: "ada@x.com", Commits: 1, Insertions: 10, ActiveDays: map[string]bool{"2024-01-01": true}, Files: map[string]int{"main.go": 1}}},
		Churn:       []history.FileChurn{{Path: "main.go", Commits: 1, Insertions: 10, Authors: map[string]int{"Ada": 1}, LastTouched: time.Now()}},
		ChurnIndex:  map[string]*history.FileChurn{"main.go": {Path: "main.go", Commits: 1, Insertions: 10, Authors: map[string]int{"Ada": 1}, LastTouched: time.Now()}},
		Types:       map[string]int{"feat": 1},
		FirstCommit: time.Now().AddDate(0, -1, 0),
		LastCommit:  time.Now(),
		TotalInsert: 10,
		BusFactor:   1,
		ByMonth:     []history.Bucket{{Label: "2024-01", Value: 1}},
	}
	hist.Authors[0].Ownership = 100
	g := &deps.Graph{
		Nodes:      map[string]*deps.Node{"": {ID: ""}},
		External:   []deps.External{{Name: "cobra", Ecosystem: "go", Version: "v1.8.0", Direct: true}},
		Ecosystems: []string{"go"},
	}
	td := todos.Result{ByKind: map[string]int{"TODO": 2}, Total: 2, Items: []todos.Item{{File: "main.go", Line: 4, Kind: "TODO", Text: "refactor"}}}
	hr := health.Evaluate(health.Input{
		Repo: r, Files: all, Summary: metrics.Summarise(all),
		Hist: hist, Deps: g, Todos: td, Tree: &graph.Node{Name: "acme", IsDir: true},
	})
	tree := graph.Build(r, all, hist)
	return Build(r, all, hist, g, td, hr, tree, 42*time.Millisecond)
}

func TestBuildAggregatesEverything(t *testing.T) {
	a := sampleAnalysis()
	if a.Meta.Name != "acme" || a.Meta.Files != 3 {
		t.Errorf("meta = %+v", a.Meta)
	}
	if a.LOC.Code != 170 {
		t.Errorf("LOC.code = %d, want 170", a.LOC.Code)
	}
	if len(a.Languages) == 0 {
		t.Error("languages missing")
	}
	if len(a.Contributors) != 1 || a.Contributors[0].Name != "Ada" {
		t.Errorf("contributors = %+v", a.Contributors)
	}
	if len(a.LargestFiles) == 0 || a.LargestFiles[0].Path != "main.go" {
		t.Errorf("largestFiles = %+v", a.LargestFiles)
	}
	if a.Complexity.Total != 8 {
		t.Errorf("complexity.total = %d, want 8", a.Complexity.Total)
	}
	if len(a.History.Recent) != 1 {
		t.Errorf("recent commits = %d, want 1", len(a.History.Recent))
	}
	if a.Tree == nil || a.Tree.Name != "acme" {
		t.Errorf("tree = %+v", a.Tree)
	}
	if a.Meta.DurationMs != 42 {
		t.Errorf("durationMs = %d, want 42", a.Meta.DurationMs)
	}
}

func TestRenderJSONIsValid(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderJSON(sampleAnalysis(), &buf); err != nil {
		t.Fatalf("RenderJSON: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(buf.Bytes(), &out); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	for _, key := range []string{"meta", "languages", "loc", "contributors", "hotspots",
		"complexity", "dependencies", "todos", "history", "health", "tree"} {
		if _, ok := out[key]; !ok {
			t.Errorf("JSON missing key %q", key)
		}
	}
}

func TestRenderHTMLInjectsPayload(t *testing.T) {
	var buf bytes.Buffer
	if err := RenderHTML(sampleAnalysis(), &buf); err != nil {
		t.Fatalf("RenderHTML: %v", err)
	}
	html := buf.String()
	if strings.Contains(html, dataToken) {
		t.Error("the data placeholder was not replaced")
	}
	if !strings.Contains(html, `"name":"acme"`) && !strings.Contains(html, `"name": "acme"`) {
		t.Error("payload not injected into the template")
	}
	if !strings.Contains(html, "</html>") {
		t.Error("template is truncated")
	}
	if strings.Contains(html, "</script>") && strings.Contains(html, `"</script>"`) {
		t.Error("payload may break out of the script tag")
	}
}

func TestRenderTerminalDoesNotPanic(t *testing.T) {
	var buf bytes.Buffer
	RenderTerminal(sampleAnalysis(), &buf)
	out := buf.String()
	for _, want := range []string{"GitScope", "acme", "Repository Health", "LANGUAGES", "TODO"} {
		if !strings.Contains(out, want) {
			t.Errorf("terminal output missing %q", want)
		}
	}
	RenderTerminal(nil, &buf) // must be a no-op, not a panic
}

func TestFormattingHelpers(t *testing.T) {
	if got := num(1234567); got != "1,234,567" {
		t.Errorf("num = %q", got)
	}
	if got := num(42); got != "42" {
		t.Errorf("num = %q", got)
	}
	if got := humanBytes(2048); got != "2.0 KiB" {
		t.Errorf("humanBytes = %q", got)
	}
	if got := bar(50, 10); got != "█████░░░░░" {
		t.Errorf("bar = %q", got)
	}
	if got := shortHash("abcdef1234567890"); got != "abcdef12" {
		t.Errorf("shortHash = %q", got)
	}
}

func TestRoundOne(t *testing.T) {
	if got := round1(3.14159); got != 3.1 {
		t.Errorf("round1 = %v", got)
	}
	if got := round1(0); got != 0 {
		t.Errorf("round1(0) = %v", got)
	}
}
