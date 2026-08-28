package report

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/gitscope/gitscope/internal/history"
)

const (
	ansiReset  = "\033[0m"
	ansiBold   = "\033[1m"
	ansiDim    = "\033[2m"
	ansiGreen  = "\033[38;5;114m"
	ansiYellow = "\033[38;5;215m"
	ansiRed    = "\033[38;5;203m"
	ansiBlue   = "\033[38;5;75m"
	ansiPurple = "\033[38;5;141m"
	ansiGrey   = "\033[38;5;245m"
)

var useColor = os.Getenv("NO_COLOR") == "" && isTerminal()

func isTerminal() bool {
	fi, err := os.Stdout.Stat()
	if err != nil {
		return false
	}
	return fi.Mode()&os.ModeCharDevice != 0
}

func c(color, s string) string {
	if !useColor {
		return s
	}
	return color + s + ansiReset
}

// RenderTerminal writes the full human-readable report.
func RenderTerminal(a *Analysis, w io.Writer) {
	if a == nil {
		return
	}
	hr := a.Health

	fmt.Fprintf(w, "\n%s %s\n", c(ansiPurple+ansiBold, "GitScope"), c(ansiBold, a.Meta.Name))
	head := a.Meta.Branch
	if head == "" {
		head = "detached"
	}
	fmt.Fprintf(w, "%s\n", c(ansiGrey, fmt.Sprintf("%s @ %s · %s files · %s lines · analysed in %dms",
		head, shortHash(a.Meta.Head), num(a.Meta.Files), num(a.LOC.Total), a.Meta.DurationMs)))
	if a.Meta.Remote != "" {
		fmt.Fprintf(w, "%s\n", c(ansiGrey, a.Meta.Remote))
	}

	// Health block.
	fmt.Fprintf(w, "\n%s %s  %s\n",
		c(ansiBold, "Repository Health:"),
		c(scoreColor(hr.Score)+ansiBold, fmt.Sprintf("%.0f/100", hr.Score)),
		c(ansiBold, "("+hr.Grade+")"))
	fmt.Fprintf(w, "%s\n\n", c(ansiGrey, hr.Verdict))
	for _, d := range hr.Dimensions {
		label := pad(d.Label, 14)
		fmt.Fprintf(w, "  %s %s %s\n",
			c(ansiBold, label),
			c(scoreColor(d.Score), bar(d.Score, 20)),
			c(ansiDim, fmt.Sprintf("%3d", int(d.Score))))
	}

	// Languages.
	section(w, "Languages")
	langs := a.Languages
	if len(langs) > 8 {
		langs = langs[:8]
	}
	for _, l := range langs {
		pct := l.Pct
		fmt.Fprintf(w, "  %s %s %s\n",
			c(ansiBold, truncate(l.Name, 16)),
			c(scoreColorRaw(l.Color), bar(pct, 24)),
			c(ansiDim, fmt.Sprintf("%5.1f%%  %s", pct, num(l.Code))))
	}

	// Size.
	section(w, "Size")
	kv(w, "Files analysed", num(a.LOC.Files))
	kv(w, "Lines of code", fmt.Sprintf("%s  (%s comments, %s blank)", num(a.LOC.Code), num(a.LOC.Comment), num(a.LOC.Blank)))
	kv(w, "Functions", num(a.LOC.Funcs))
	kv(w, "Avg / largest file", fmt.Sprintf("%.0f / %s lines", a.LOC.AvgFileLOC, num(a.LOC.MaxFileLOC)))
	if a.Tree != nil {
		kv(w, "On disk", humanBytes(a.Meta.TotalBytes))
	}

	// Contributors.
	section(w, "Contributors")
	if len(a.Contributors) == 0 {
		fmt.Fprintf(w, "  %s\n", c(ansiDim, "no commits yet"))
	}
	for i, ct := range a.Contributors {
		if i >= 8 {
			break
		}
		fmt.Fprintf(w, "  %s %s  %s  %s\n",
			c(ansiBold, truncate(ct.Name, 18)),
			c(ansiBlue, barPct(ct.Ownership, 18)),
			c(ansiDim, fmt.Sprintf("%4d commits  +%s -%s", ct.Commits, num(ct.Insertions), num(ct.Deletions))),
			c(ansiGrey, ct.Last))
	}
	if a.History.BusFactor > 0 {
		kv(w, "Bus factor", fmt.Sprintf("%d author(s) hold 80%% of the changes", a.History.BusFactor))
	}

	// Most modified.
	section(w, "Most modified files")
	for i, ch := range a.Churn {
		if i >= 10 {
			break
		}
		fmt.Fprintf(w, "  %s %s  %s\n",
			c(ansiBold, truncateTail(ch.Path, 42)),
			c(ansiYellow, barPct(float64(ch.Commits)/float64(maxInt(1, a.Churn[0].Commits))*100, 14)),
			c(ansiDim, fmt.Sprintf("%3d commits  +%s -%s  %s", ch.Commits, num(ch.Insertions), num(ch.Deletions), ch.LastTouched)))
	}

	// Hotspots.
	section(w, "Hotspots")
	if len(a.Hotspots) == 0 {
		fmt.Fprintf(w, "  %s\n", c(ansiGreen, "no hotspots: churn and complexity are not stacking up"))
	}
	for i, h := range a.Hotspots {
		if i >= 8 {
			break
		}
		fmt.Fprintf(w, "  %s %s  %s\n",
			c(ansiBold, truncateTail(h.Path, 40)),
			c(scoreColor(100-h.Risk), barPct(h.Risk, 14)),
			c(ansiDim, strings.Join(h.Reasons, ", ")))
	}

	// Complexity.
	section(w, "Complexity")
	kv(w, "Total decision points", num(a.Complexity.Total))
	kv(w, "Average per file", fmt.Sprintf("%.1f", a.Complexity.AvgPerFile))
	if a.Complexity.MaxFile != "" {
		kv(w, "Most complex", fmt.Sprintf("%s (%d)", truncateTail(a.Complexity.MaxFile, 40), a.Complexity.MaxValue))
	}
	for _, b := range a.Complexity.Distribution {
		fmt.Fprintf(w, "  %s %s %s\n",
			c(ansiDim, pad(b.Label, 20)),
			c(ansiBlue, barPct(float64(b.Value)/float64(maxInt(1, a.LOC.Files))*100, 16)),
			c(ansiDim, num(b.Value)))
	}

	// Dependencies.
	section(w, "Dependencies")
	if a.Dependencies != nil {
		kv(w, "Internal packages", num(len(a.Dependencies.Nodes)))
		kv(w, "External packages", fmt.Sprintf("%d (%s)", len(a.Dependencies.External), strings.Join(a.Dependencies.Ecosystems, ", ")))
		if len(a.Dependencies.Cycles) > 0 {
			fmt.Fprintf(w, "  %s\n", c(ansiRed, fmt.Sprintf("✗ %d import cycle(s)", len(a.Dependencies.Cycles))))
			for i, cy := range a.Dependencies.Cycles {
				if i >= 3 {
					break
				}
				fmt.Fprintf(w, "    %s\n", c(ansiDim, strings.Join(cy, " → ")+" → "+cy[0]))
			}
		} else {
			fmt.Fprintf(w, "  %s\n", c(ansiGreen, "✓ dependency graph is acyclic"))
		}
		if len(a.Dependencies.MostDepended) > 0 {
			top := a.Dependencies.MostDepended[0]
			kv(w, "Most depended on", fmt.Sprintf("%s (imported by %d)", top.ID, top.FanIn))
		}
	}

	// Debt markers.
	section(w, "TODO / FIXME")
	if a.Todos.Total == 0 {
		fmt.Fprintf(w, "  %s\n", c(ansiGreen, "clean: no debt markers found"))
	} else {
		kinds := make([]string, 0, len(a.Todos.ByKind))
		for k := range a.Todos.ByKind {
			kinds = append(kinds, k)
		}
		sortStrings(kinds)
		for _, k := range kinds {
			fmt.Fprintf(w, "  %s %s %s\n",
				c(ansiBold, pad(k, 12)),
				c(ansiYellow, barPct(float64(a.Todos.ByKind[k])/float64(a.Todos.Total)*100, 16)),
				c(ansiDim, num(a.Todos.ByKind[k])))
		}
		kv(w, "Density", fmt.Sprintf("%.1f markers per 1 000 lines (%.0f%% stale)", a.Todos.Density, float64(a.Todos.Stale)/float64(a.Todos.Total)*100))
		for i, it := range a.Todos.Items {
			if i >= 5 {
				break
			}
			fmt.Fprintf(w, "    %s %s\n", c(ansiGrey, fmt.Sprintf("%s:%d", truncateTail(it.File, 38), it.Line)), c(ansiDim, truncate(it.Text, 60)))
		}
	}

	// History.
	section(w, "Commit history")
	if a.History.Commits > 0 {
		kv(w, "Commits", fmt.Sprintf("%s (%d merges) by %d authors", num(a.History.Commits), a.History.Merges, a.History.Authors))
		kv(w, "Lifespan", fmt.Sprintf("%s → %s", a.History.First.Format("2006-01-02"), a.History.Last.Format("2006-01-02")))
		kv(w, "Changed", fmt.Sprintf("+%s / -%s", num(a.History.TotalInsert), num(a.History.TotalDelete)))
		kv(w, "Velocity", fmt.Sprintf("%.1f commits/week (last 4w) vs %.1f before", a.History.Velocity4W, a.History.VelocityPrev))
		kv(w, "Longest streak", fmt.Sprintf("%d days", a.History.StreakDays))
		renderSparkline(w, a.History.ByMonth)
	}

	fmt.Fprintln(w)
}

// renderSparkline draws commit activity over time as a one-line chart.
func renderSparkline(w io.Writer, months []history.Bucket) {
	if len(months) == 0 {
		return
	}
	show := months
	if len(show) > 52 {
		show = show[len(show)-52:]
	}
	max := 0
	for _, b := range show {
		if b.Value > max {
			max = b.Value
		}
	}
	if max == 0 {
		return
	}
	blocks := []string{"▁", "▂", "▃", "▄", "▅", "▆", "▇", "█"}
	var sb strings.Builder
	for _, b := range show {
		idx := int(float64(b.Value) / float64(max) * 7)
		if idx > 7 {
			idx = 7
		}
		sb.WriteString(blocks[idx])
	}
	fmt.Fprintf(w, "  %s %s\n", c(ansiDim, fmt.Sprintf("%-20s", "Activity")), c(ansiBlue, sb.String()))
	first, last := show[0].Label, show[len(show)-1].Label
	gap := len(show) - len(first) - len(last)
	if gap < 1 {
		gap = 1
	}
	fmt.Fprintf(w, "  %s%s%s\n", c(ansiGrey, first), strings.Repeat(" ", gap), c(ansiGrey, last))
}

func section(w io.Writer, title string) {
	fmt.Fprintf(w, "\n%s\n", c(ansiPurple+ansiBold, strings.ToUpper(title)))
}

func kv(w io.Writer, k, v string) {
	fmt.Fprintf(w, "  %s %s\n", c(ansiDim, pad(k, 20)), v)
}

func bar(pct float64, width int) string {
	filled := int(pct / 100 * float64(width))
	if filled > width {
		filled = width
	}
	if filled < 0 {
		filled = 0
	}
	return strings.Repeat("█", filled) + strings.Repeat("░", width-filled)
}

func barPct(pct float64, width int) string { return bar(pct, width) }

func scoreColor(score float64) string {
	switch {
	case score >= 80:
		return ansiGreen
	case score >= 60:
		return ansiYellow
	default:
		return ansiRed
	}
}

func scoreColorRaw(hex string) string { return truecolor(hex) }

// truecolor maps a hex colour to a 24-bit ANSI escape.
func truecolor(hex string) string {
	if !useColor || len(hex) != 7 || hex[0] != '#' {
		return ""
	}
	var r, g, b int
	fmt.Sscanf(hex, "#%02x%02x%02x", &r, &g, &b)
	return fmt.Sprintf("\033[38;2;%d;%d;%dm", r, g, b)
}

func num(n int) string {
	s := fmt.Sprintf("%d", n)
	if len(s) <= 3 {
		return s
	}
	var out []byte
	for i, ch := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, ch)
	}
	return string(out)
}

func humanBytes(b int64) string {
	const unit = 1024
	if b < unit {
		return fmt.Sprintf("%d B", b)
	}
	div, exp := int64(unit), 0
	for n := b / unit; n >= unit; n /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(b)/float64(div), "KMGTPE"[exp])
}

func shortHash(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}

// isWide reports whether a rune occupies two terminal columns (CJK, fullwidth).
func isWide(r rune) bool {
	return (r >= 0x1100 && r <= 0x115F) ||
		(r >= 0x2E80 && r <= 0xA4CF && r != 0x303F) ||
		(r >= 0xAC00 && r <= 0xD7A3) ||
		(r >= 0xF900 && r <= 0xFAFF) ||
		(r >= 0xFE30 && r <= 0xFE6F) ||
		(r >= 0xFF00 && r <= 0xFF60) ||
		(r >= 0xFFE0 && r <= 0xFFE6) ||
		(r >= 0x20000 && r <= 0x3FFFD)
}

// width is the number of terminal columns a string occupies.
func width(s string) int {
	n := 0
	for _, r := range s {
		n++
		if isWide(r) {
			n++
		}
	}
	return n
}

// pad left-aligns s in n columns, aware of double-width runes.
func pad(s string, n int) string {
	w := width(s)
	if w >= n {
		return s
	}
	return s + strings.Repeat(" ", n-w)
}

// truncate fits s into n columns, padding or cutting the tail.
func truncate(s string, n int) string {
	if width(s) <= n {
		return pad(s, n)
	}
	out := ""
	w := 0
	for _, r := range s {
		rw := 1
		if isWide(r) {
			rw = 2
		}
		if w+rw > n-1 {
			break
		}
		out += string(r)
		w += rw
	}
	return out + "…"
}

// truncateTail keeps the end of a path, which is the informative part.
func truncateTail(s string, n int) string {
	if width(s) <= n {
		return pad(s, n)
	}
	runes := []rune(s)
	out := ""
	w := 0
	for i := len(runes) - 1; i >= 0; i-- {
		rw := 1
		if isWide(runes[i]) {
			rw = 2
		}
		if w+rw > n-1 {
			break
		}
		out = string(runes[i]) + out
		w += rw
	}
	return "…" + out
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func sortStrings(s []string) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j] < s[j-1]; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}
