package todos

import (
	"strings"
	"testing"
	"time"

	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/repo"
)

func fixture(files map[string]string, isDoc map[string]bool) *repo.Repository {
	r := &repo.Repository{Path: "."}
	for path, content := range files {
		r.Files = append(r.Files, repo.FileEntry{
			Path:    path,
			Lang:    languages.ForPath(path),
			Content: []byte(content),
			IsDoc:   isDoc[path],
		})
	}
	return r
}

func TestScanFindsMarkers(t *testing.T) {
	r := fixture(map[string]string{
		"main.go": "package main\n\n// TODO: extract this into a helper\nfunc main() {}\n\n// FIXME(bob): panics on nil\n",
	}, nil)

	res := Scan(r, &history.History{ChurnIndex: map[string]*history.FileChurn{}}, 100)
	if res.Total != 2 {
		t.Fatalf("total = %d, want 2", res.Total)
	}
	if res.ByKind["TODO"] != 1 || res.ByKind["FIXME"] != 1 {
		t.Errorf("byKind = %v, want one of each", res.ByKind)
	}
	if res.Items[0].Line != 3 {
		t.Errorf("first marker line = %d, want 3", res.Items[0].Line)
	}
	if !strings.Contains(res.Items[1].Text, "panics on nil") {
		t.Errorf("marker text = %q", res.Items[1].Text)
	}
}

func TestScanIgnoresProseAndChangelogs(t *testing.T) {
	r := fixture(map[string]string{
		"CHANGELOG.md": "## Bugfixes\n\n- TODO FIXES everywhere\n",
		"README.md":    "# Docs\n\nTODO: write me\n",
		"app.go":       "package app\n\n// HACK: temporary shim\n",
	}, map[string]bool{"CHANGELOG.md": true, "README.md": true})

	res := Scan(r, &history.History{ChurnIndex: map[string]*history.FileChurn{}}, 100)
	if res.Total != 1 {
		t.Fatalf("total = %d, want 1 (only the .go file)", res.Total)
	}
	if res.ByKind["HACK"] != 1 {
		t.Errorf("byKind = %v, want a single HACK", res.ByKind)
	}
}

func TestScanMarksStaleByLastTouch(t *testing.T) {
	r := fixture(map[string]string{"a.go": "// TODO: old thing\n"}, nil)
	old := time.Now().AddDate(-2, 0, 0)
	hist := &history.History{ChurnIndex: map[string]*history.FileChurn{
		"a.go": {Path: "a.go", LastTouched: old, Authors: map[string]int{"ada": 1}},
	}}

	res := Scan(r, hist, 10)
	if len(res.Items) != 1 || !res.Items[0].Stale {
		t.Fatalf("expected a stale marker, got %+v", res.Items)
	}
	if res.Items[0].Author != "ada" {
		t.Errorf("author = %q, want ada", res.Items[0].Author)
	}
	if res.Stale != 1 {
		t.Errorf("stale count = %d, want 1", res.Stale)
	}
}

func TestDensityIsPerThousandLines(t *testing.T) {
	r := fixture(map[string]string{"a.go": "// TODO: one\n// TODO: two\n"}, nil)
	res := Scan(r, &history.History{ChurnIndex: map[string]*history.FileChurn{}}, 500)
	if res.Density != 4 {
		t.Errorf("density = %.2f, want 4 (2 markers / 500 lines * 1000)", res.Density)
	}
}

func TestTruncate(t *testing.T) {
	if got := truncate("short", 10); got != "short" {
		t.Errorf("truncate = %q", got)
	}
	long := ""
	for i := 0; i < 300; i++ {
		long += "x"
	}
	if got := truncate(long, 150); len([]rune(got)) != 151 {
		t.Errorf("truncate length = %d, want 151", len([]rune(got)))
	}
}
