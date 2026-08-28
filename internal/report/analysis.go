// Package report assembles every measurement into one serialisable analysis
// and renders it as a terminal report, JSON, or a self-contained HTML map.
package report

import (
	"sort"
	"time"

	"github.com/gitscope/gitscope/internal/deps"
	"github.com/gitscope/gitscope/internal/graph"
	"github.com/gitscope/gitscope/internal/health"
	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
	"github.com/gitscope/gitscope/internal/todos"
)

// Meta describes the analysed snapshot.
type Meta struct {
	Name        string    `json:"name"`
	Path        string    `json:"path"`
	Remote      string    `json:"remote,omitempty"`
	Branch      string    `json:"branch,omitempty"`
	Head        string    `json:"head,omitempty"`
	HeadDate    time.Time `json:"headDate,omitempty"`
	GeneratedAt time.Time `json:"generatedAt"`
	DurationMs  int64     `json:"durationMs"`
	Files       int       `json:"files"`
	TotalBytes  int64     `json:"totalBytes"`
}

// Contributor is a JSON-friendly view of an author.
type Contributor struct {
	Name         string   `json:"name"`
	Email        string   `json:"email,omitempty"`
	Commits      int      `json:"commits"`
	Insertions   int      `json:"insertions"`
	Deletions    int      `json:"deletions"`
	First        string   `json:"first"`
	Last         string   `json:"last"`
	ActiveDays   int      `json:"activeDays"`
	FilesTouched int      `json:"filesTouched"`
	Ownership    float64  `json:"ownership"`
	Share        float64  `json:"share"`
	TopDirs      []string `json:"topDirs,omitempty"`
}

// ChurnEntry is a JSON-friendly view of file churn.
type ChurnEntry struct {
	Path        string `json:"path"`
	Commits     int    `json:"commits"`
	Insertions  int    `json:"insertions"`
	Deletions   int    `json:"deletions"`
	Authors     int    `json:"authors"`
	TopAuthor   string `json:"topAuthor"`
	LastTouched string `json:"lastTouched"`
	DaysSince   int    `json:"daysSince"`
}

// ComplexityView summarises where the branching lives.
type ComplexityView struct {
	Total        int                   `json:"total"`
	AvgPerFile   float64               `json:"avgPerFile"`
	AvgDensity   float64               `json:"avgDensity"`
	MaxFile      string                `json:"maxFile"`
	MaxValue     int                   `json:"maxValue"`
	Top          []metrics.FileMetrics `json:"top"`
	Distribution []Bucket              `json:"distribution"`
}

// Bucket is a histogram bin.
type Bucket struct {
	Label string `json:"label"`
	Value int    `json:"value"`
}

// HistoryView is the temporal summary.
type HistoryView struct {
	Commits       int              `json:"commits"`
	Merges        int              `json:"merges"`
	Authors       int              `json:"authors"`
	BusFactor     int              `json:"busFactor"`
	First         time.Time        `json:"first"`
	Last          time.Time        `json:"last"`
	TotalInsert   int              `json:"totalInsertions"`
	TotalDelete   int              `json:"totalDeletions"`
	AvgCommitSize float64          `json:"avgCommitSize"`
	StreakDays    int              `json:"streakDays"`
	Velocity4W    float64          `json:"velocity4w"`
	VelocityPrev  float64          `json:"velocityPrev4w"`
	ByMonth       []history.Bucket `json:"byMonth"`
	ByWeekday     [7]int           `json:"byWeekday"`
	ByHour        [24]int          `json:"byHour"`
	Types         map[string]int   `json:"types"`
	LargestCommit string           `json:"largestCommit"`
	Recent        []CommitView     `json:"recent"`
}

// CommitView is a JSON-friendly commit.
type CommitView struct {
	Hash    string    `json:"hash"`
	Author  string    `json:"author"`
	Date    time.Time `json:"date"`
	Subject string    `json:"subject"`
	Type    string    `json:"type"`
	Files   int       `json:"files"`
	Changes int       `json:"changes"`
}

// Analysis is the complete result of a run.
type Analysis struct {
	Meta         Meta                  `json:"meta"`
	Languages    []metrics.LangStat    `json:"languages"`
	LOC          metrics.Summary       `json:"loc"`
	Contributors []Contributor         `json:"contributors"`
	Churn        []ChurnEntry          `json:"churn"`
	Hotspots     []metrics.Hotspot     `json:"hotspots"`
	StaleComplex []metrics.Hotspot     `json:"staleComplex"`
	Complexity   ComplexityView        `json:"complexity"`
	Dependencies *deps.Graph           `json:"dependencies"`
	Todos        todos.Result          `json:"todos"`
	History      HistoryView           `json:"history"`
	Health       health.Report         `json:"health"`
	Tree         *graph.Node           `json:"tree"`
	LargestFiles []metrics.FileMetrics `json:"largestFiles"`
}

// Build folds every analyser output into the final analysis object.
func Build(r *repo.Repository, all []metrics.FileMetrics, hist *history.History,
	g *deps.Graph, td todos.Result, hr health.Report, tree *graph.Node,
	duration time.Duration) *Analysis {

	a := &Analysis{
		Languages:    metrics.ByLanguage(all, langBytes(r)),
		LOC:          metrics.Summarise(all),
		Hotspots:     metrics.ComputeHotspots(all, hist, 15),
		StaleComplex: metrics.StaleComplexFiles(all, hist, 8),
		Dependencies: g,
		Todos:        td,
		Health:       hr,
		Tree:         tree,
		Meta: Meta{
			Name:        r.Name,
			Path:        r.Path,
			Remote:      r.RemoteURL,
			Branch:      r.Branch,
			Head:        r.HeadHash,
			HeadDate:    r.HeadDate,
			GeneratedAt: time.Now(),
			DurationMs:  duration.Milliseconds(),
			Files:       len(r.Files),
			TotalBytes:  r.TotalSize,
		},
	}
	sort.Slice(a.Languages, func(i, j int) bool { return a.Languages[i].Code > a.Languages[j].Code })

	a.Contributors = contributors(hist)
	a.Churn = churnEntries(hist)
	a.Complexity = complexityView(all)
	a.History = historyView(hist)

	largest := append([]metrics.FileMetrics{}, all...)
	sort.Slice(largest, func(i, j int) bool { return largest[i].Code > largest[j].Code })
	if len(largest) > 15 {
		largest = largest[:15]
	}
	a.LargestFiles = largest
	return a
}

func langBytes(r *repo.Repository) map[string]int64 {
	out := map[string]int64{}
	for _, f := range r.Files {
		out[f.Lang.Name] += f.Size
	}
	return out
}

func contributors(h *history.History) []Contributor {
	total := 0
	for _, a := range h.Authors {
		total += a.Insertions + a.Deletions
	}
	out := make([]Contributor, 0, len(h.Authors))
	for _, a := range h.Authors {
		c := Contributor{
			Name:         a.Name,
			Email:        a.Email,
			Commits:      a.Commits,
			Insertions:   a.Insertions,
			Deletions:    a.Deletions,
			First:        a.First.Format("2006-01-02"),
			Last:         a.Last.Format("2006-01-02"),
			ActiveDays:   len(a.ActiveDays),
			FilesTouched: len(a.Files),
			Ownership:    round1(a.Ownership),
		}
		if total > 0 {
			c.Share = round1(float64(a.Insertions+a.Deletions) / float64(total) * 100)
		}
		c.TopDirs = topDirs(a.Files, 3)
		out = append(out, c)
	}
	if len(out) > 25 {
		out = out[:25]
	}
	return out
}

func topDirs(files map[string]int, n int) []string {
	dirs := map[string]int{}
	for f, c := range files {
		parts := splitPath(f)
		if len(parts) < 2 {
			continue
		}
		dirs[parts[0]] += c
	}
	type kv struct {
		k string
		v int
	}
	var list []kv
	for k, v := range dirs {
		list = append(list, kv{k, v})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].v != list[j].v {
			return list[i].v > list[j].v
		}
		return list[i].k < list[j].k
	})
	var out []string
	for i, e := range list {
		if i >= n {
			break
		}
		out = append(out, e.k)
	}
	return out
}

func splitPath(p string) []string {
	var out []string
	cur := ""
	for _, c := range p {
		if c == '/' {
			if cur != "" {
				out = append(out, cur)
			}
			cur = ""
			continue
		}
		cur += string(c)
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func churnEntries(h *history.History) []ChurnEntry {
	out := make([]ChurnEntry, 0, 25)
	for i, c := range h.Churn {
		if i >= 25 {
			break
		}
		top, _ := c.TopAuthor()
		out = append(out, ChurnEntry{
			Path:        c.Path,
			Commits:     c.Commits,
			Insertions:  c.Insertions,
			Deletions:   c.Deletions,
			Authors:     len(c.Authors),
			TopAuthor:   top,
			LastTouched: c.LastTouched.Format("2006-01-02"),
			DaysSince:   int(time.Since(c.LastTouched).Hours() / 24),
		})
	}
	return out
}

func complexityView(all []metrics.FileMetrics) ComplexityView {
	v := ComplexityView{}
	bins := []struct {
		label string
		min   int
		max   int
	}{
		{"trivial (0-10)", 0, 10},
		{"simple (11-30)", 11, 30},
		{"moderate (31-60)", 31, 60},
		{"complex (61-120)", 61, 120},
		{"very complex (121+)", 121, 1 << 30},
	}
	counts := make([]int, len(bins))
	density := 0.0
	for _, f := range all {
		v.Total += f.Complexity
		density += f.Density()
		if f.Complexity > v.MaxValue {
			v.MaxValue, v.MaxFile = f.Complexity, f.Path
		}
		for i, b := range bins {
			if f.Complexity >= b.min && f.Complexity <= b.max {
				counts[i]++
				break
			}
		}
	}
	if len(all) > 0 {
		v.AvgPerFile = float64(v.Total) / float64(len(all))
		v.AvgDensity = density / float64(len(all))
	}
	for i, b := range bins {
		v.Distribution = append(v.Distribution, Bucket{Label: b.label, Value: counts[i]})
	}

	top := append([]metrics.FileMetrics{}, all...)
	sort.Slice(top, func(i, j int) bool { return top[i].Complexity > top[j].Complexity })
	if len(top) > 15 {
		top = top[:15]
	}
	v.Top = top
	return v
}

func historyView(h *history.History) HistoryView {
	v := HistoryView{
		Commits:       len(h.Commits),
		Merges:        h.Merges,
		Authors:       len(h.Authors),
		BusFactor:     h.BusFactor,
		First:         h.FirstCommit,
		Last:          h.LastCommit,
		TotalInsert:   h.TotalInsert,
		TotalDelete:   h.TotalDelete,
		AvgCommitSize: h.AvgCommitSize,
		StreakDays:    h.StreakDays,
		Velocity4W:    round1(h.Velocity4W),
		VelocityPrev:  round1(h.VelocityPrev4W),
		ByMonth:       h.ByMonth,
		ByWeekday:     h.ByWeekday,
		ByHour:        h.ByHour,
		Types:         h.Types,
	}
	if h.LargestCommit.Hash != "" {
		v.LargestCommit = h.LargestCommit.Subject + " (" + h.LargestCommit.Hash[:8] + ")"
	}
	for i, c := range h.Commits {
		if i >= 12 {
			break
		}
		v.Recent = append(v.Recent, CommitView{
			Hash:    c.Hash[:8],
			Author:  c.AuthorName,
			Date:    c.Date,
			Subject: c.Subject,
			Type:    c.Type,
			Files:   c.Files,
			Changes: c.Insertions + c.Deletions,
		})
	}
	return v
}

func round1(v float64) float64 {
	return float64(int(v*10+0.5)) / 10
}
