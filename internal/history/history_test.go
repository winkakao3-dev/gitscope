package history

import (
	"strings"
	"testing"
	"time"
)

// logSample mimics `git log --numstat --no-renames --pretty=format:...`
var logSample = "\x1e" + strings.Join([]string{
	"aaa111", "Ada Lovelace", "ada@example.com", "2024-01-02T10:00:00+00:00", "parent1", "feat: add engine",
}, "\x1f") + "\n\n10\t2\tengine.go\n5\t0\tREADME.md\n\n" +
	"\x1e" + strings.Join([]string{
	"bbb222", "Grace Hopper", "grace@example.com", "2024-01-03T14:30:00+00:00", "parent2", "fix: overflow in loop",
}, "\x1f") + "\n\n3\t1\tengine.go\n-\t-\tlogo.png\n\n"

func TestParseCommits(t *testing.T) {
	h := parse(logSample)
	if len(h.Commits) != 2 {
		t.Fatalf("commits = %d, want 2", len(h.Commits))
	}
	first := h.Commits[0]
	if first.Hash != "aaa111" || first.AuthorName != "Ada Lovelace" {
		t.Errorf("unexpected commit: %+v", first)
	}
	if first.Insertions != 15 || first.Deletions != 2 || first.Files != 2 {
		t.Errorf("stats = +%d -%d over %d files, want +15 -2 over 2",
			first.Insertions, first.Deletions, first.Files)
	}
	if first.Type != "feat" {
		t.Errorf("type = %q, want feat", first.Type)
	}
	if h.TotalInsert != 18 || h.TotalDelete != 3 {
		t.Errorf("totals = +%d -%d, want +18 -3", h.TotalInsert, h.TotalDelete)
	}
}

func TestParseIgnoresBinaryChurn(t *testing.T) {
	h := parse(logSample)
	logo, ok := h.ChurnIndex["logo.png"]
	if !ok {
		t.Fatal("binary file should still appear in the churn index")
	}
	if logo.Insertions != 0 || logo.Deletions != 0 {
		t.Errorf("binary churn should be zero, got +%d -%d", logo.Insertions, logo.Deletions)
	}
	if logo.Commits != 1 {
		t.Errorf("logo.png commits = %d, want 1", logo.Commits)
	}
}

func TestParseAuthorsAndOwnership(t *testing.T) {
	h := parse(logSample)
	if len(h.Authors) != 2 {
		t.Fatalf("authors = %d, want 2", len(h.Authors))
	}
	if h.Authors[0].Name != "Ada Lovelace" && h.Authors[1].Name != "Ada Lovelace" {
		t.Error("Ada missing from authors")
	}
	total := 0.0
	for _, a := range h.Authors {
		total += a.Ownership
	}
	if total < 99.9 || total > 100.1 {
		t.Errorf("ownership sums to %.2f, want 100", total)
	}
}

func TestParseChurnRanking(t *testing.T) {
	h := parse(logSample)
	if len(h.Churn) == 0 {
		t.Fatal("no churn entries")
	}
	if h.Churn[0].Path != "engine.go" {
		t.Errorf("most churned = %q, want engine.go", h.Churn[0].Path)
	}
	if got := h.Churn[0].Changes(); got != 16 {
		t.Errorf("changes = %d, want 16", got)
	}
	if name, _ := h.Churn[0].TopAuthor(); name != "Ada Lovelace" && name != "Grace Hopper" {
		t.Errorf("topAuthor = %q", name)
	}
}

func TestParseTimeline(t *testing.T) {
	h := parse(logSample)
	if len(h.ByMonth) != 1 || h.ByMonth[0].Label != "2024-01" {
		t.Errorf("byMonth = %+v, want a single 2024-01 bucket", h.ByMonth)
	}
	if h.ByWeekday[time.Weekday(2)] != 1 { // 2024-01-02 is a Tuesday
		t.Errorf("byWeekday = %v", h.ByWeekday)
	}
	if h.ByHour[10] != 1 || h.ByHour[14] != 1 {
		t.Errorf("byHour[10]=%d byHour[14]=%d, want 1 and 1", h.ByHour[10], h.ByHour[14])
	}
}

func TestCommitTypes(t *testing.T) {
	cases := map[string]string{
		"feat: thing":            "feat",
		"fix(api): crash":        "fix",
		"chore(deps)!: bump":     "chore",
		"refactor!: rewrite":     "refactor",
		"Merge branch 'main'":    "other",
		"random words in a line": "other",
	}
	for subject, want := range cases {
		if got := commitType(subject); got != want {
			t.Errorf("commitType(%q) = %q, want %q", subject, got, want)
		}
	}
}

func TestBusFactor(t *testing.T) {
	authors := []Author{
		{Name: "solo", Insertions: 900, Deletions: 0},
		{Name: "helper", Insertions: 100, Deletions: 0},
	}
	if got := busFactor(authors, 1000); got != 1 {
		t.Errorf("busFactor = %d, want 1", got)
	}
	if got := busFactor(authors, 0); got != 0 {
		t.Errorf("busFactor with no changes = %d, want 0", got)
	}
}

func TestLongestStreak(t *testing.T) {
	days := map[string]bool{"2024-01-01": true, "2024-01-02": true, "2024-01-03": true, "2024-01-09": true}
	if got := longestStreak(days); got != 3 {
		t.Errorf("longestStreak = %d, want 3", got)
	}
	if got := longestStreak(map[string]bool{}); got != 0 {
		t.Errorf("longestStreak of empty = %d, want 0", got)
	}
}

func TestParseEmptyLog(t *testing.T) {
	h := parse("")
	if len(h.Commits) != 0 || h.Types == nil {
		t.Errorf("empty log should produce an empty history, got %+v", h)
	}
}
