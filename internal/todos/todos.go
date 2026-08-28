// Package todos finds the notes developers leave behind and never come back for.
package todos

import (
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/repo"
)

// Item is one marker found in the source.
type Item struct {
	File    string `json:"file"`
	Line    int    `json:"line"`
	Kind    string `json:"kind"`
	Text    string `json:"text"`
	Author  string `json:"author,omitempty"`
	AgeDays int    `json:"ageDays"`
	Stale   bool   `json:"stale"`
}

// Result groups every marker found.
type Result struct {
	Items   []Item         `json:"items"`
	ByKind  map[string]int `json:"byKind"`
	Total   int            `json:"total"`
	Density float64        `json:"density"`
	Stale   int            `json:"stale"`
}

var markerRe = regexp.MustCompile(`\b(TODO|FIXME|HACK|XXX|BUG|OPTIMIZE|DEPRECATED|WARNING|TEMP)\b(?:\(([^)]*)\))?\s*[:(]?\s*(.*)$`)

// Scan looks for debt markers across every readable file.
func Scan(r *repo.Repository, hist *history.History, codeLines int) Result {
	res := Result{ByKind: map[string]int{}, Items: []Item{}}
	now := time.Now()

	for _, f := range r.Files {
		if f.Skipped || f.IsBinary || f.Content == nil || f.IsDoc || f.IsGenerated {
			continue
		}
		lines := strings.Split(string(f.Content), "\n")
		for i, ln := range lines {
			m := markerRe.FindStringSubmatch(ln)
			if m == nil {
				continue
			}
			text := strings.TrimSpace(m[3])
			// Skip headings, table rows and bare occurrences in prose
			// ("**BUG FIXES**", "| TODO | ... |").
			if text == "" || strings.HasPrefix(text, "=") || strings.HasPrefix(text, "|") ||
				strings.HasPrefix(text, "*") {
				continue
			}
			item := Item{
				File: f.Path,
				Line: i + 1,
				Kind: m[1],
				Text: truncate(text, 140),
			}
			if c, ok := hist.ChurnIndex[f.Path]; ok {
				item.Author, _ = c.TopAuthor()
				item.AgeDays = int(now.Sub(c.LastTouched).Hours() / 24)
				item.Stale = item.AgeDays > 180
			}
			res.Items = append(res.Items, item)
			res.ByKind[item.Kind]++
			res.Total++
			if item.Stale {
				res.Stale++
			}
		}
	}
	if codeLines > 0 {
		res.Density = float64(res.Total) / float64(codeLines) * 1000
	}
	sort.Slice(res.Items, func(i, j int) bool {
		if res.Items[i].Stale != res.Items[j].Stale {
			return res.Items[i].Stale
		}
		if res.Items[i].File != res.Items[j].File {
			return res.Items[i].File < res.Items[j].File
		}
		return res.Items[i].Line < res.Items[j].Line
	})
	if len(res.Items) > 400 {
		res.Items = res.Items[:400]
	}
	return res
}

func truncate(s string, n int) string {
	s = strings.TrimSpace(s)
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "…"
}
