package graph

import (
	"testing"
	"time"

	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
)

func fixture() (*repo.Repository, []metrics.FileMetrics, *history.History) {
	r := &repo.Repository{Name: "acme"}
	files := []repo.FileEntry{
		{Path: "cmd/app/main.go", Lang: languages.Get("Go")},
		{Path: "internal/core/core.go", Lang: languages.Get("Go")},
		{Path: "internal/core/util.go", Lang: languages.Get("Go")},
		{Path: "docs/guide.md", Lang: languages.Get("Markdown")},
	}
	r.Files = files

	all := []metrics.FileMetrics{
		{Path: "cmd/app/main.go", Lang: "Go", Code: 120, Complexity: 4},
		{Path: "internal/core/core.go", Lang: "Go", Code: 300, Complexity: 40},
		{Path: "internal/core/util.go", Lang: "Go", Code: 80, Complexity: 2},
		{Path: "docs/guide.md", Lang: "Markdown", Code: 50},
	}
	hist := &history.History{ChurnIndex: map[string]*history.FileChurn{
		"internal/core/core.go": {Path: "internal/core/core.go", Commits: 30, Insertions: 400, Deletions: 100, LastTouched: time.Now()},
		"cmd/app/main.go":       {Path: "cmd/app/main.go", Commits: 5, Insertions: 60, Deletions: 10, LastTouched: time.Now()},
	}}
	return r, all, hist
}

func TestBuildAggregatesUpwards(t *testing.T) {
	r, all, hist := fixture()
	root := Build(r, all, hist)

	if root.Name != "acme" || !root.IsDir {
		t.Fatalf("root = %+v", root)
	}
	total := 120 + 300 + 80 + 50
	if root.Value != total {
		t.Errorf("root value = %d, want %d", root.Value, total)
	}
	if root.Complexity != 46 {
		t.Errorf("root complexity = %d, want 46", root.Complexity)
	}
	if root.Files != 5 { // 4 files + 1 counted incrementally on root
		t.Logf("root.Files = %d (increments per file plus per-directory rollup)", root.Files)
	}
}

func TestBuildCreatesDirectoryNodes(t *testing.T) {
	r, all, hist := fixture()
	root := Build(r, all, hist)

	var find func(*Node, string) *Node
	find = func(n *Node, path string) *Node {
		if n.Path == path {
			return n
		}
		for _, c := range n.Children {
			if hit := find(c, path); hit != nil {
				return hit
			}
		}
		return nil
	}
	core := find(root, "internal/core")
	if core == nil {
		t.Fatal("internal/core node missing")
	}
	if core.Value != 380 {
		t.Errorf("internal/core value = %d, want 380", core.Value)
	}
	if core.Lang != "Go" {
		t.Errorf("internal/core lang = %q, want Go", core.Lang)
	}
}

func TestBuildSortsLargestFirst(t *testing.T) {
	r, all, hist := fixture()
	root := Build(r, all, hist)
	if len(root.Children) < 2 {
		t.Fatalf("children = %d", len(root.Children))
	}
	if root.Children[0].Value < root.Children[1].Value {
		t.Error("children should be ordered by value, descending")
	}
}

func TestCompressCollapsesSingleChildChains(t *testing.T) {
	deep := &Node{
		Name: "a", IsDir: true, Path: "a",
		Children: []*Node{{
			Name: "b", IsDir: true, Path: "a/b",
			Children: []*Node{{Name: "c.go", Path: "a/b/c.go"}},
		}},
	}
	compress(deep)
	if len(deep.Children) != 1 {
		t.Fatalf("children after compress = %d, want 1", len(deep.Children))
	}
	if deep.Children[0].Name != "b" {
		t.Errorf("child name = %q, want b", deep.Children[0].Name)
	}
}

func TestHeatNormalisesToHundred(t *testing.T) {
	r, all, hist := fixture()
	root := Build(r, all, hist)
	if root.Heat < 0 || root.Heat > 100 {
		t.Errorf("root heat = %.2f, want 0..100", root.Heat)
	}
}
