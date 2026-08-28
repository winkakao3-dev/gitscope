package metrics

import (
	"sort"
	"time"

	"github.com/gitscope/gitscope/internal/history"
)

// Hotspot is a file where change frequency and intrinsic complexity collide.
// Those are the files that break in production and the ones nobody wants to touch.
type Hotspot struct {
	Path        string    `json:"path"`
	Lang        string    `json:"lang"`
	Commits     int       `json:"commits"`
	Changes     int       `json:"changes"`
	Complexity  int       `json:"complexity"`
	Code        int       `json:"code"`
	Authors     int       `json:"authors"`
	TopAuthor   string    `json:"topAuthor"`
	LastTouched time.Time `json:"lastTouched"`
	Risk        float64   `json:"risk"`
	Reasons     []string  `json:"reasons"`
	BusFactor   int       `json:"busFactor"`
}

// ComputeHotspots ranks files by how likely they are to hurt.
// risk = 0.55 * normalised churn + 0.45 * normalised complexity.
func ComputeHotspots(all []FileMetrics, hist *history.History, limit int) []Hotspot {
	if limit <= 0 {
		limit = 15
	}
	maxChanges, maxComplexity := 1, 1
	for _, f := range all {
		if c, ok := hist.ChurnIndex[f.Path]; ok && c.Changes() > maxChanges {
			maxChanges = c.Changes()
		}
		if f.Complexity > maxComplexity {
			maxComplexity = f.Complexity
		}
	}

	out := make([]Hotspot, 0, len(all))
	for _, f := range all {
		if f.Complexity == 0 && f.Code < 50 {
			continue
		}
		c, ok := hist.ChurnIndex[f.Path]
		if !ok {
			continue
		}
		churnNorm := float64(c.Changes()) / float64(maxChanges) * 100
		cplxNorm := float64(f.Complexity) / float64(maxComplexity) * 100
		risk := 0.55*churnNorm + 0.45*cplxNorm

		h := Hotspot{
			Path:        f.Path,
			Lang:        f.Lang,
			Commits:     c.Commits,
			Changes:     c.Changes(),
			Complexity:  f.Complexity,
			Code:        f.Code,
			Authors:     len(c.Authors),
			LastTouched: c.LastTouched,
			Risk:        risk,
			BusFactor:   len(c.Authors),
		}
		h.TopAuthor, _ = c.TopAuthor()

		if float64(c.Commits) >= float64(len(hist.Commits))*0.02 && c.Commits > 5 {
			h.Reasons = append(h.Reasons, "changes constantly")
		}
		if cplxNorm > 25 {
			h.Reasons = append(h.Reasons, "high complexity")
		}
		if f.Code > 600 {
			h.Reasons = append(h.Reasons, "very large file")
		}
		if len(c.Authors) == 1 && c.Commits > 3 {
			h.Reasons = append(h.Reasons, "single-author knowledge silo")
		} else if len(c.Authors) >= 5 {
			h.Reasons = append(h.Reasons, "too many cooks")
		}
		if time.Since(c.LastTouched) > 365*24*time.Hour {
			h.Reasons = append(h.Reasons, "stale: untouched for over a year")
		}
		if len(h.Reasons) == 0 {
			continue
		}
		out = append(out, h)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Risk > out[j].Risk })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// StaleComplexFiles returns complex files nobody has touched in a long time:
// dangerous because the knowledge about them has already evaporated.
func StaleComplexFiles(all []FileMetrics, hist *history.History, limit int) []Hotspot {
	out := make([]Hotspot, 0)
	cutoff := time.Now().AddDate(-1, 0, 0)
	for _, f := range all {
		if f.Complexity < 40 && f.Code < 400 {
			continue
		}
		c, ok := hist.ChurnIndex[f.Path]
		if !ok || c.LastTouched.After(cutoff) {
			continue
		}
		out = append(out, Hotspot{
			Path: f.Path, Lang: f.Lang, Complexity: f.Complexity, Code: f.Code,
			Commits: c.Commits, Authors: len(c.Authors), LastTouched: c.LastTouched,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Complexity > out[j].Complexity })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
