// Package history reconstructs the commit timeline, authorship and per-file churn.
//
// It shells out to `git log --numstat`: one pass over the object database in C is
// one to two orders of magnitude faster than diffing every commit through a pure-Go
// implementation. We still require the repo to be a real Git repo (opened by
// internal/repo), we just don't reimplement the diff engine.
package history

import (
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	recordSep = "\x1e"
	fieldSep  = "\x1f"
)

// Commit is one entry of the project log.
type Commit struct {
	Hash       string
	AuthorName string
	AuthorMail string
	Date       time.Time
	Subject    string
	Type       string
	Files      int
	Insertions int
	Deletions  int
	IsMerge    bool
}

// Author aggregates everything one person has done.
type Author struct {
	Name       string
	Email      string
	Commits    int
	Insertions int
	Deletions  int
	First      time.Time
	Last       time.Time
	ActiveDays map[string]bool
	Files      map[string]int
	Ownership  float64 // % of total commits
}

// ActiveDayCount is a cached count of distinct commit days.
func (a *Author) ActiveDayCount() int { return len(a.ActiveDays) }

// FileChurn is how much a single path has been hammered over its lifetime.
type FileChurn struct {
	Path        string
	Commits     int
	Insertions  int
	Deletions   int
	Authors     map[string]int
	LastTouched time.Time
	Born        time.Time
}

// Changes is the total churn of a file: lines added plus lines removed.
func (c FileChurn) Changes() int { return c.Insertions + c.Deletions }

// TopAuthor returns who touched this file the most.
func (c FileChurn) TopAuthor() (string, int) {
	best, n := "", 0
	for a, v := range c.Authors {
		if v > n {
			best, n = a, v
		}
	}
	return best, n
}

// History is the full temporal picture.
type History struct {
	Commits        []Commit
	Authors        []Author
	Churn          []FileChurn
	ChurnIndex     map[string]*FileChurn
	ByMonth        []Bucket
	ByWeekday      [7]int
	ByHour         [24]int
	Types          map[string]int
	FirstCommit    time.Time
	LastCommit     time.Time
	TotalInsert    int
	TotalDelete    int
	Merges         int
	BusFactor      int
	AvgCommitSize  float64
	LargestCommit  Commit
	StreakDays     int
	Velocity4W     float64 // commits per week, last 4 weeks
	VelocityPrev4W float64
}

// Bucket is a point in a time series.
type Bucket struct {
	Label string `json:"label"`
	Value int    `json:"value"`
}

var typeRe = regexp.MustCompile(`^(feat|fix|docs|style|refactor|perf|test|build|ci|chore|revert|release)(\([^)]*\))?[!]?:\s*`)

func commitType(subject string) string {
	m := typeRe.FindStringSubmatch(strings.ToLower(subject))
	if m == nil {
		return "other"
	}
	return m[1]
}

// Extract walks the whole log of the repository rooted at path.
func Extract(path string) (*History, error) {
	cmd := exec.Command("git", "-C", path, "log",
		"--numstat", "--no-renames",
		"--pretty=format:"+recordSep+"%H"+fieldSep+"%an"+fieldSep+"%ae"+fieldSep+"%aI"+fieldSep+"%P"+fieldSep+"%s")
	out, err := cmd.Output()
	if err != nil {
		// A repository with zero commits makes git log exit non-zero.
		return &History{Types: map[string]int{}}, nil
	}
	return parse(string(out)), nil
}

func parse(raw string) *History {
	h := &History{
		Types:      map[string]int{},
		ChurnIndex: map[string]*FileChurn{},
		ByMonth:    []Bucket{},
	}
	authorIdx := map[string]*Author{}
	months := map[string]int{}
	days := map[string]bool{}

	records := strings.Split(raw, recordSep)
	for _, rec := range records {
		if strings.TrimSpace(rec) == "" {
			continue
		}
		lines := strings.Split(rec, "\n")
		fields := strings.Split(lines[0], fieldSep)
		if len(fields) < 6 {
			continue
		}
		when, err := time.Parse(time.RFC3339, fields[3])
		if err != nil {
			continue
		}
		c := Commit{
			Hash:       fields[0],
			AuthorName: fields[1],
			AuthorMail: strings.ToLower(fields[2]),
			Date:       when,
			Subject:    strings.TrimSpace(fields[5]),
			Type:       commitType(fields[5]),
			IsMerge:    len(strings.Fields(fields[4])) > 1,
		}
		h.Types[c.Type]++

		for _, ln := range lines[1:] {
			ln = strings.TrimRight(ln, "\r")
			if ln == "" {
				continue
			}
			parts := strings.Split(ln, "\t")
			if len(parts) < 3 {
				continue
			}
			add, del := 0, 0
			if parts[0] != "-" {
				add, _ = strconv.Atoi(parts[0])
			}
			if parts[1] != "-" {
				del, _ = strconv.Atoi(parts[1])
			}
			fp := parts[2]
			c.Files++
			c.Insertions += add
			c.Deletions += del

			fc, ok := h.ChurnIndex[fp]
			if !ok {
				fc = &FileChurn{Path: fp, Authors: map[string]int{}, Born: when}
				h.ChurnIndex[fp] = fc
			}
			fc.Commits++
			fc.Insertions += add
			fc.Deletions += del
			fc.Authors[c.AuthorName]++
			if when.After(fc.LastTouched) {
				fc.LastTouched = when
			}
			if when.Before(fc.Born) {
				fc.Born = when
			}
		}

		h.Commits = append(h.Commits, c)
		h.TotalInsert += c.Insertions
		h.TotalDelete += c.Deletions
		if c.IsMerge {
			h.Merges++
		}
		if c.Insertions+c.Deletions > h.LargestCommit.Insertions+h.LargestCommit.Deletions {
			h.LargestCommit = c
		}

		a, ok := authorIdx[c.AuthorMail]
		if !ok {
			a = &Author{
				Name: c.AuthorName, Email: c.AuthorMail,
				First: when, Last: when,
				ActiveDays: map[string]bool{}, Files: map[string]int{},
			}
			authorIdx[c.AuthorMail] = a
		}
		a.Commits++
		a.Insertions += c.Insertions
		a.Deletions += c.Deletions
		if when.Before(a.First) {
			a.First = when
		}
		if when.After(a.Last) {
			a.Last = when
		}
		a.ActiveDays[when.Format("2006-01-02")] = true
		for _, ln := range lines[1:] {
			parts := strings.Split(ln, "\t")
			if len(parts) >= 3 {
				a.Files[parts[2]]++
			}
		}

		if h.FirstCommit.IsZero() || when.Before(h.FirstCommit) {
			h.FirstCommit = when
		}
		if when.After(h.LastCommit) {
			h.LastCommit = when
		}
		months[when.Format("2006-01")]++
		days[when.Format("2006-01-02")] = true
		h.ByWeekday[int(when.Weekday())]++
		h.ByHour[when.Hour()]++
	}

	for _, a := range authorIdx {
		h.Authors = append(h.Authors, *a)
	}
	sort.Slice(h.Authors, func(i, j int) bool {
		if h.Authors[i].Commits != h.Authors[j].Commits {
			return h.Authors[i].Commits > h.Authors[j].Commits
		}
		return h.Authors[i].Name < h.Authors[j].Name
	})
	if total := len(h.Commits); total > 0 {
		for i := range h.Authors {
			h.Authors[i].Ownership = float64(h.Authors[i].Commits) / float64(total) * 100
		}
	}

	for _, fc := range h.ChurnIndex {
		h.Churn = append(h.Churn, *fc)
	}
	sort.Slice(h.Churn, func(i, j int) bool {
		if h.Churn[i].Commits != h.Churn[j].Commits {
			return h.Churn[i].Commits > h.Churn[j].Commits
		}
		return h.Churn[i].Changes() > h.Churn[j].Changes()
	})

	// Continuous monthly series from first to last commit.
	if !h.FirstCommit.IsZero() {
		cur := time.Date(h.FirstCommit.Year(), h.FirstCommit.Month(), 1, 0, 0, 0, 0, time.UTC)
		end := time.Date(h.LastCommit.Year(), h.LastCommit.Month(), 1, 0, 0, 0, 0, time.UTC)
		for !cur.After(end) {
			key := cur.Format("2006-01")
			h.ByMonth = append(h.ByMonth, Bucket{Label: key, Value: months[key]})
			cur = cur.AddDate(0, 1, 0)
		}
	}

	if len(h.Commits) > 0 {
		h.AvgCommitSize = float64(h.TotalInsert+h.TotalDelete) / float64(len(h.Commits))
	}
	h.BusFactor = busFactor(h.Authors, h.TotalInsert+h.TotalDelete)
	h.StreakDays = longestStreak(days)
	h.Velocity4W, h.VelocityPrev4W = velocities(h.Commits, h.LastCommit)
	return h
}

// busFactor counts how many authors are needed to account for 80 % of the changes.
func busFactor(authors []Author, total int) int {
	if total == 0 {
		return 0
	}
	sorted := make([]Author, len(authors))
	copy(sorted, authors)
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Insertions+sorted[i].Deletions > sorted[j].Insertions+sorted[j].Deletions
	})
	acc, n := 0, 0
	for _, a := range sorted {
		acc += a.Insertions + a.Deletions
		n++
		if float64(acc)/float64(total) >= 0.8 {
			break
		}
	}
	return n
}

func longestStreak(days map[string]bool) int {
	if len(days) == 0 {
		return 0
	}
	keys := make([]string, 0, len(days))
	for k := range days {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	best, run := 1, 1
	for i := 1; i < len(keys); i++ {
		prev, _ := time.Parse("2006-01-02", keys[i-1])
		cur, _ := time.Parse("2006-01-02", keys[i])
		if cur.Sub(prev) == 24*time.Hour {
			run++
			if run > best {
				best = run
			}
		} else {
			run = 1
		}
	}
	return best
}

// velocities returns commits per week for the last 4 weeks and the 4 before that.
func velocities(commits []Commit, now time.Time) (float64, float64) {
	if now.IsZero() {
		now = time.Now()
	}
	recent, prev := 0, 0
	for _, c := range commits {
		d := now.Sub(c.Date)
		switch {
		case d <= 28*24*time.Hour:
			recent++
		case d <= 56*24*time.Hour:
			prev++
		}
	}
	return float64(recent) / 4, float64(prev) / 4
}
