package health

import (
	"testing"
	"time"

	"github.com/gitscope/gitscope/internal/deps"
	"github.com/gitscope/gitscope/internal/graph"
	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
	"github.com/gitscope/gitscope/internal/todos"
)

func baseInput() Input {
	return Input{
		Repo:  &repo.Repository{Name: "acme"},
		Hist:  &history.History{},
		Deps:  &deps.Graph{Nodes: map[string]*deps.Node{}},
		Todos: todos.Result{ByKind: map[string]int{}},
		Tree:  &graph.Node{Name: "acme", IsDir: true},
	}
}

func TestEvaluateStaysInRange(t *testing.T) {
	r := Evaluate(baseInput())
	if r.Score < 0 || r.Score > 100 {
		t.Fatalf("score = %.1f, want 0..100", r.Score)
	}
	if r.Grade == "" || r.Verdict == "" {
		t.Error("grade and verdict must be set")
	}
	if len(r.Dimensions) != 4 {
		t.Fatalf("dimensions = %d, want 4", len(r.Dimensions))
	}
}

func TestScoresAreWeightedConsistently(t *testing.T) {
	r := Evaluate(baseInput())
	want := 0.0
	for _, d := range r.Dimensions {
		want += d.Score * d.Weight
	}
	if diff := r.Score - want; diff > 0.15 || diff < -0.15 {
		t.Errorf("composite %.1f does not match weighted sum %.1f", r.Score, want)
	}
}

func TestGradeBoundaries(t *testing.T) {
	cases := map[float64]string{
		96: "A+", 90: "A", 80: "B", 70: "C", 60: "D", 30: "F",
	}
	for score, want := range cases {
		if got := grade(score); got != want {
			t.Errorf("grade(%.0f) = %q, want %q", score, got, want)
		}
	}
}

func TestCyclesPenaliseArchitecture(t *testing.T) {
	clean := baseInput()
	dirty := baseInput()
	dirty.Deps.Cycles = [][]string{{"a", "b", "a"}}

	cleanArch := dim(clean, "architecture").Score
	dirtyArch := dim(dirty, "architecture").Score
	if dirtyArch >= cleanArch {
		t.Errorf("cycles should lower architecture: %v vs %v", dirtyArch, cleanArch)
	}
	found := false
	for _, f := range dim(dirty, "architecture").Findings {
		if f.Impact < 0 && contains(f.Message, "cycle") {
			found = true
		}
	}
	if !found {
		t.Error("expected an explicit cycle finding")
	}
}

func TestMissingReadmePenalisesDocumentation(t *testing.T) {
	with := baseInput()
	with.Repo.Files = []repo.FileEntry{{Path: "README.md", Size: 4000, Content: []byte("# acme\n")}}
	without := baseInput()

	if dim(with, "documentation").Score <= dim(without, "documentation").Score {
		t.Error("a README should improve the documentation score")
	}
}

func TestLockfileImprovesDependencies(t *testing.T) {
	locked := baseInput()
	locked.Deps.External = []deps.External{{Name: "cobra", Ecosystem: "go"}}
	locked.Repo.Files = []repo.FileEntry{{Path: "go.mod"}, {Path: "go.sum"}}
	withDeps := Evaluate(locked)

	unlocked := baseInput()
	unlocked.Deps.External = []deps.External{{Name: "cobra", Ecosystem: "go"}}
	unlocked.Repo.Files = []repo.FileEntry{{Path: "go.mod"}}
	withoutLock := Evaluate(unlocked)

	if dimScore(withDeps, "dependencies") <= dimScore(withoutLock, "dependencies") {
		t.Error("a committed lockfile should improve the dependency score")
	}
}

func TestTestingRewardsTestCoverage(t *testing.T) {
	in := baseInput()
	in.Files = []metrics.FileMetrics{
		{Path: "a.go", Code: 1000},
		{Path: "b.go", Code: 1000},
		{Path: "a_test.go", Code: 500, IsTest: true},
		{Path: "b_test.go", Code: 500, IsTest: true},
	}
	in.Summary = metrics.Summary{Files: 4, Code: 3000, AvgFileLOC: 750}
	in.Repo.Files = []repo.FileEntry{{Path: ".github/workflows/ci.yml"}}
	in.Deps.Nodes = map[string]*deps.Node{"": {ID: ""}}

	covered := Evaluate(in)

	bare := baseInput()
	bare.Files = []metrics.FileMetrics{{Path: "a.go", Code: 1000}, {Path: "b.go", Code: 1000}}
	bare.Summary = metrics.Summary{Files: 2, Code: 2000, AvgFileLOC: 1000}
	bare.Deps.Nodes = map[string]*deps.Node{"": {ID: ""}}
	uncovered := Evaluate(bare)

	if dimScore(covered, "testing") <= dimScore(uncovered, "testing") {
		t.Error("tests and CI should raise the testing score")
	}
}

func TestGiantFilesPenaliseArchitecture(t *testing.T) {
	in := baseInput()
	in.Files = []metrics.FileMetrics{{Path: "god.go", Code: 4000}}
	in.Summary = metrics.Summary{Files: 1, Code: 4000, AvgFileLOC: 4000}
	got := dim(in, "architecture").Score
	if got > 70 {
		t.Errorf("a 4 000-line file should hurt: architecture = %v", got)
	}
}

func TestBusFactorSurfacesAsARisk(t *testing.T) {
	in := baseInput()
	in.Hist = &history.History{
		Commits:     make([]history.Commit, 200),
		TotalInsert: 1000,
		Authors: []history.Author{
			{Name: "solo", Commits: 190, Insertions: 950, Ownership: 95},
			{Name: "sidekick", Commits: 10, Insertions: 50, Ownership: 5},
		},
		BusFactor:   1,
		LastCommit:  time.Now(),
		FirstCommit: time.Now().AddDate(-1, 0, 0),
	}
	r := Evaluate(in)
	if len(r.Risks) == 0 {
		t.Error("a single-maintainer repository should surface a risk")
	}
}

func dim(in Input, key string) Dimension {
	for _, d := range Evaluate(in).Dimensions {
		if d.Key == key {
			return d
		}
	}
	return Dimension{}
}

func dimScore(r Report, key string) float64 {
	for _, d := range r.Dimensions {
		if d.Key == key {
			return d.Score
		}
	}
	return -1
}

func contains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
