// Package health turns raw measurements into a 0-100 verdict with evidence.
//
// Every score starts at 100 and loses (or occasionally gains) points through
// findings. Each finding carries the evidence that produced it, so the number
// can always be argued with.
package health

import (
	"fmt"
	"math"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/gitscope/gitscope/internal/deps"
	"github.com/gitscope/gitscope/internal/graph"
	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
	"github.com/gitscope/gitscope/internal/todos"
)

// Finding is a single piece of evidence behind a score.
type Finding struct {
	Impact  int    `json:"impact"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

// Dimension is one bar of the report.
type Dimension struct {
	Key      string    `json:"key"`
	Label    string    `json:"label"`
	Score    float64   `json:"score"`
	Weight   float64   `json:"weight"`
	Summary  string    `json:"summary"`
	Findings []Finding `json:"findings"`
}

// Report is the health verdict.
type Report struct {
	Score      float64     `json:"score"`
	Grade      string      `json:"grade"`
	Verdict    string      `json:"verdict"`
	Dimensions []Dimension `json:"dimensions"`
	Highlights []string    `json:"highlights"`
	Risks      []string    `json:"risks"`
}

// Input is everything the scorer needs.
type Input struct {
	Repo    *repo.Repository
	Files   []metrics.FileMetrics
	Summary metrics.Summary
	Langs   []metrics.LangStat
	Hist    *history.History
	Deps    *deps.Graph
	Todos   todos.Result
	Tree    *graph.Node
}

const (
	wArchitecture = 0.30
	wTesting      = 0.25
	wDependencies = 0.25
	wDocs         = 0.20
)

// Evaluate scores all four dimensions and combines them.
func Evaluate(in Input) Report {
	arch := architecture(in)
	test := testingScore(in)
	docs := documentation(in)
	depsDim := dependencies(in)

	score := arch.Score*wArchitecture + test.Score*wTesting + docs.Score*wDocs + depsDim.Score*wDependencies
	r := Report{
		Score:      math.Round(score*10) / 10,
		Grade:      grade(score),
		Dimensions: []Dimension{arch, test, docs, depsDim},
	}
	r.Verdict = verdict(r.Score)
	r.Highlights, r.Risks = collect(in, r.Dimensions)
	return r
}

func grade(s float64) string {
	switch {
	case s >= 95:
		return "A+"
	case s >= 88:
		return "A"
	case s >= 78:
		return "B"
	case s >= 68:
		return "C"
	case s >= 55:
		return "D"
	default:
		return "F"
	}
}

func verdict(s float64) string {
	switch {
	case s >= 88:
		return "Healthy — this repository is in good shape."
	case s >= 78:
		return "Solid, with a few things worth fixing."
	case s >= 68:
		return "Functional, but debt is visible."
	case s >= 55:
		return "Fragile — plan a cleanup pass."
	default:
		return "Critical — this codebase fights back."
	}
}

func clamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 100 {
		return 100
	}
	return v
}

func add(f *[]Finding, impact int, msg, detail string) {
	*f = append(*f, Finding{Impact: impact, Message: msg, Detail: detail})
}

// ---------------------------------------------------------------- architecture

func architecture(in Input) Dimension {
	d := Dimension{Key: "architecture", Label: "Architecture", Score: 100, Weight: wArchitecture}
	score := 100.0

	if n := len(in.Deps.Cycles); n > 0 {
		penalty := math.Min(40, float64(n)*18)
		score -= penalty
		var sb strings.Builder
		for i, c := range in.Deps.Cycles {
			if i == 3 {
				break
			}
			sb.WriteString(strings.Join(c, " → "))
			sb.WriteString(" → ")
			sb.WriteString(c[0])
			sb.WriteString("\n")
		}
		add(&d.Findings, -int(penalty), fmt.Sprintf("%d import cycle(s) detected", n), strings.TrimRight(sb.String(), "\n"))
	}

	// Only production code counts against architecture: oversized tests and
	// generated docs are judged on their own dimensions.
	var giants []string
	for _, f := range in.Files {
		if f.Code > 800 && !f.IsTest && !languages.Get(f.Lang).Prose {
			giants = append(giants, fmt.Sprintf("%s (%d)", f.Path, f.Code))
		}
	}
	if len(giants) > 0 {
		penalty := math.Min(30, float64(len(giants))*4)
		score -= penalty
		sort.Slice(giants, func(i, j int) bool { return len(giants[i]) > len(giants[j]) })
		detail := strings.Join(giants, "\n")
		if len(giants) > 5 {
			detail = strings.Join(giants[:5], "\n")
		}
		add(&d.Findings, -int(penalty), fmt.Sprintf("%d file(s) over 800 lines of code", len(giants)), detail)
	}

	var monoliths []string
	for _, f := range in.Files {
		if f.Code > 2000 && !f.IsTest && !languages.Get(f.Lang).Prose {
			monoliths = append(monoliths, fmt.Sprintf("%s (%d)", f.Path, f.Code))
		}
	}
	if len(monoliths) > 0 {
		penalty := math.Min(20, float64(len(monoliths))*10)
		score -= penalty
		sort.Slice(monoliths, func(i, j int) bool { return len(monoliths[i]) > len(monoliths[j]) })
		detail := strings.Join(monoliths, "\n")
		if len(monoliths) > 3 {
			detail = strings.Join(monoliths[:3], "\n")
		}
		add(&d.Findings, -int(penalty), fmt.Sprintf("%d file(s) over 2 000 lines", len(monoliths)), detail)
	}

	if in.Summary.Files > 0 {
		avg := in.Summary.AvgFileLOC
		if avg > 250 {
			penalty := math.Min(18, (avg-250)/40*3)
			score -= penalty
			add(&d.Findings, -int(penalty), fmt.Sprintf("average file is %.0f lines", avg), "large files are harder to review and reason about")
		} else if avg < 150 {
			score = math.Min(100, score+4)
			add(&d.Findings, +4, fmt.Sprintf("average file is only %.0f lines", avg), "good decomposition")
		}
	}

	maxNest := 0
	var worst string
	for _, f := range in.Files {
		if f.MaxNesting > maxNest {
			maxNest, worst = f.MaxNesting, f.Path
		}
	}
	if maxNest > 6 {
		penalty := math.Min(12, float64(maxNest-6)*2.5)
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("nesting reaches %d levels", maxNest), worst)
	}

	maxDepth := 0
	var walk func(*graph.Node, int)
	walk = func(n *graph.Node, depth int) {
		if depth > maxDepth {
			maxDepth = depth
		}
		for _, c := range n.Children {
			if c.IsDir {
				walk(c, depth+1)
			}
		}
	}
	if in.Tree != nil {
		walk(in.Tree, 0)
	}
	if maxDepth > 6 {
		penalty := math.Min(10, float64(maxDepth-6)*2)
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("directory tree is %d levels deep", maxDepth), "deep hierarchies hide intent")
	}

	if len(in.Deps.MostUnstable) > 0 && in.Deps.MostUnstable[0].FanOut > 15 {
		m := in.Deps.MostUnstable[0]
		penalty := math.Min(12, float64(m.FanOut-15)*0.8)
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("%s imports %d other packages", m.ID, m.FanOut), "a change anywhere can break it")
	}

	if len(in.Deps.Nodes) > 4 && len(in.Deps.MostDepended) > 0 {
		top := in.Deps.MostDepended[0]
		if float64(top.FanIn) > float64(len(in.Deps.Nodes))*0.4 {
			add(&d.Findings, -8, fmt.Sprintf("%s is imported by %d packages", top.ID, top.FanIn), "everything depends on it: a god module")
			score -= 8
		}
	}

	if in.Deps.MaxDepth > 8 {
		penalty := math.Min(8, float64(in.Deps.MaxDepth-8))
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("dependency chain is %d packages long", in.Deps.MaxDepth), "long chains make changes ripple")
	}

	d.Score = math.Round(clamp(score))
	d.Summary = summarise(d.Findings)
	return d
}

// -------------------------------------------------------------------- testing

// testingScore measures how much of the codebase is protected by tests.
func testingScore(in Input) Dimension {
	d := Dimension{Key: "testing", Label: "Testing", Score: 100, Weight: wTesting}

	testFiles, testLOC, prodFiles, prodLOC := 0, 0, 0, 0
	dirsWithTests := map[string]bool{}
	dirsWithCode := map[string]bool{}
	for _, f := range in.Files {
		dir := path.Dir(f.Path)
		if f.IsTest {
			testFiles++
			testLOC += f.Code
			dirsWithTests[dir] = true
			if idx := strings.Index(dir, "/test"); idx > 0 {
				dirsWithTests[dir[:idx]] = true
			}
			if idx := strings.Index(dir, "/spec"); idx > 0 {
				dirsWithTests[dir[:idx]] = true
			}
		} else {
			prodFiles++
			prodLOC += f.Code
			dirsWithCode[dir] = true
		}
	}

	if prodFiles == 0 && testFiles == 0 {
		d.Score = 50
		d.Summary = "no measurable source files"
		return d
	}

	fileRatio := float64(testFiles) / float64(testFiles+prodFiles)
	locRatio := 0.0
	if testLOC+prodLOC > 0 {
		locRatio = float64(testLOC) / float64(testLOC+prodLOC)
	}

	// 60 pts from coverage of files, 40 pts from actual test volume.
	score := 60*math.Min(1, fileRatio/0.25) + 40*math.Min(1, locRatio/0.20)

	if testFiles == 0 {
		add(&d.Findings, -60, "no test files found", "every change is a leap of faith")
	}
	add(&d.Findings, 0, fmt.Sprintf("%d test files (%.0f%% of source)", testFiles, fileRatio*100),
		fmt.Sprintf("%d lines of test vs %d of production code", testLOC, prodLOC))

	untested := 0
	for dir := range dirsWithCode {
		if !dirsWithTests[dir] && dir != "." && dir != "" {
			untested++
		}
	}
	if untested > 0 && len(dirsWithCode) > 3 {
		penalty := math.Min(20, float64(untested)*1.5)
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("%d of %d packages have no tests", untested, len(dirsWithCode)), "")
	}

	if hasCI(in.Repo) {
		score = math.Min(100, score+8)
		add(&d.Findings, +8, "continuous integration configured", "")
	} else {
		score -= 8
		add(&d.Findings, -8, "no CI configuration detected", "nothing verifies changes automatically")
	}

	d.Score = math.Round(clamp(score))
	d.Summary = summarise(d.Findings)
	return d
}

func hasCI(r *repo.Repository) bool {
	for _, f := range r.Files {
		p := strings.ToLower(f.Path)
		if strings.HasPrefix(p, ".github/workflows/") && (strings.HasSuffix(p, ".yml") || strings.HasSuffix(p, ".yaml")) {
			return true
		}
		switch f.Path {
		case ".gitlab-ci.yml", ".travis.yml", "Jenkinsfile", ".circleci/config.yml",
			"azure-pipelines.yml", ".drone.yml", "bitbucket-pipelines.yml", ".buildkite/pipeline.yml":
			return true
		}
	}
	return false
}

// -------------------------------------------------------------- documentation

func documentation(in Input) Dimension {
	d := Dimension{Key: "documentation", Label: "Documentation", Score: 100, Weight: wDocs}

	score := 0.0
	readme := ""
	readmeLines := 0
	for _, f := range in.Repo.Files {
		base := strings.ToLower(path.Base(f.Path))
		if path.Dir(f.Path) == "." && (strings.HasPrefix(base, "readme")) {
			readme = f.Path
			readmeLines = int(f.Size / 45)
			if f.Content != nil {
				readmeLines = len(strings.Split(string(f.Content), "\n"))
			}
			break
		}
	}
	if readme != "" {
		s := math.Min(30, 15+float64(readmeLines)/8)
		score += s
		add(&d.Findings, int(s), fmt.Sprintf("README present (%s, ~%d lines)", readme, readmeLines), "")
	} else {
		add(&d.Findings, -30, "no README at the repository root", "nobody knows how to start this project")
	}

	ratio := 0.0
	if in.Summary.Code+in.Summary.Comment > 0 {
		ratio = float64(in.Summary.Comment) / float64(in.Summary.Code+in.Summary.Comment) * 100
	}
	commentPts := 40 * math.Min(1, ratio/12)
	score += commentPts
	if ratio < 5 {
		add(&d.Findings, -int(40-commentPts), fmt.Sprintf("comment density is only %.1f%%", ratio), "code explains what, not why")
	} else {
		add(&d.Findings, int(commentPts), fmt.Sprintf("comment density %.1f%%", ratio), "")
	}

	docFiles := 0
	hasDocsDir := false
	for _, f := range in.Repo.Files {
		if f.IsDoc {
			docFiles++
		}
		if strings.HasPrefix(strings.ToLower(f.Path), "docs/") {
			hasDocsDir = true
		}
	}
	if hasDocsDir {
		score += 15
		add(&d.Findings, +15, fmt.Sprintf("docs/ directory with %d documents", docFiles), "")
	} else if docFiles >= 3 {
		score += 8
		add(&d.Findings, +8, fmt.Sprintf("%d documentation files", docFiles), "")
	} else {
		add(&d.Findings, -10, "no dedicated documentation", "knowledge lives in people's heads")
	}

	bonus := 0
	wanted := []string{"CONTRIBUTING.md", "CHANGELOG.md", "LICENSE", "LICENSE.md", "ARCHITECTURE.md", "DESIGN.md"}
	for _, name := range wanted {
		base := strings.SplitN(name, ".", 2)[0]
		for _, f := range in.Repo.Files {
			fb := path.Base(f.Path)
			if strings.EqualFold(fb, name) || (strings.EqualFold(fb, base) && strings.EqualFold(path.Ext(fb), ".md")) {
				bonus += 3
				break
			}
		}
	}
	if bonus > 15 {
		bonus = 15
	}
	score += float64(bonus)
	if bonus > 0 {
		add(&d.Findings, bonus, "project meta-docs present", "contributing, changelog or license")
	}

	d.Score = math.Round(clamp(score))
	d.Summary = summarise(d.Findings)
	return d
}

// -------------------------------------------------------------- dependencies

func dependencies(in Input) Dimension {
	d := Dimension{Key: "dependencies", Label: "Dependencies", Score: 100, Weight: wDependencies}
	score := 100.0

	n := len(in.Deps.External)
	if n == 0 {
		d.Score = 100
		add(&d.Findings, 0, "no third-party dependencies", "nothing external can break you")
		d.Summary = summarise(d.Findings)
		return d
	}

	kiloLOC := float64(in.Summary.Code) / 1000
	if kiloLOC < 1 {
		kiloLOC = 1
	}
	density := float64(n) / kiloLOC
	// Up to ~2 deps per 1 000 lines is normal; beyond that it starts to cost.
	penalty := 0.0
	if density > 2 {
		penalty = math.Min(30, (density-2)*6)
		score -= penalty
		add(&d.Findings, -int(penalty), fmt.Sprintf("%d external dependencies (%.1f per 1k lines)", n, density), "heavy surface to keep up to date")
	} else {
		add(&d.Findings, 0, fmt.Sprintf("%d external dependencies (%.1f per 1k lines)", n, density), "reasonable for this size")
	}

	if len(in.Deps.Ecosystems) > 2 {
		p := math.Min(10, float64(len(in.Deps.Ecosystems)-2)*5)
		score -= p
		add(&d.Findings, -int(p), fmt.Sprintf("%d different ecosystems: %s", len(in.Deps.Ecosystems), strings.Join(in.Deps.Ecosystems, ", ")), "more toolchains to maintain")
	}

	locked := false
	for _, f := range in.Repo.Files {
		base := path.Base(f.Path)
		switch base {
		case "go.sum", "package-lock.json", "yarn.lock", "pnpm-lock.yaml", "poetry.lock",
			"Pipfile.lock", "composer.lock", "Cargo.lock", "Gemfile.lock", "pnpm-lock.yml":
			locked = true
		}
	}
	if locked {
		score = math.Min(100, score+8)
		add(&d.Findings, +8, "lockfile committed", "builds are reproducible")
	} else if n > 0 {
		score -= 15
		add(&d.Findings, -15, "no lockfile found", "builds can drift between machines")
	}

	if len(in.Deps.Unpinned) > 0 {
		p := math.Min(25, float64(len(in.Deps.Unpinned))*4)
		score -= p
		detail := strings.Join(in.Deps.Unpinned, "\n")
		if len(in.Deps.Unpinned) > 5 {
			detail = strings.Join(in.Deps.Unpinned[:5], "\n")
		}
		add(&d.Findings, -int(p), fmt.Sprintf("%d dependency(ies) with floating versions", len(in.Deps.Unpinned)), detail)
	}

	d.Score = math.Round(clamp(score))
	d.Summary = summarise(d.Findings)
	return d
}

func summarise(f []Finding) string {
	if len(f) == 0 {
		return "nothing notable"
	}
	worst := f[0]
	for _, x := range f {
		if x.Impact < worst.Impact {
			worst = x
		}
	}
	if worst.Impact < 0 {
		return worst.Message
	}
	best := f[0]
	for _, x := range f {
		if x.Impact > best.Impact {
			best = x
		}
	}
	if best.Impact > 0 {
		return best.Message
	}
	return f[0].Message
}

func collect(in Input, dims []Dimension) (highlights, risks []string) {
	if len(in.Hist.Authors) > 0 {
		top := in.Hist.Authors[0]
		if top.Ownership > 60 && len(in.Hist.Authors) > 1 {
			risks = append(risks, fmt.Sprintf("%s wrote %.0f%% of the commits: bus factor is %d", top.Name, top.Ownership, in.Hist.BusFactor))
		}
	}
	if in.Hist.BusFactor <= 1 && len(in.Hist.Authors) >= 3 {
		risks = append(risks, "a single person accounts for 80% of all changes")
	}
	if len(in.Hist.Commits) > 50 {
		highlights = append(highlights, fmt.Sprintf("%d commits over %s", len(in.Hist.Commits), humanDuration(in.Hist.LastCommit.Sub(in.Hist.FirstCommit))))
	}
	if in.Hist.StreakDays > 30 {
		highlights = append(highlights, fmt.Sprintf("longest commit streak: %d consecutive days", in.Hist.StreakDays))
	}
	if in.Todos.Total > 0 {
		ratio := float64(in.Todos.Stale) / float64(in.Todos.Total)
		if ratio > 0.4 {
			risks = append(risks, fmt.Sprintf("%d of %d TODO markers are older than 6 months", in.Todos.Stale, in.Todos.Total))
		}
	}
	if len(in.Langs) > 0 && in.Langs[0].Pct > 80 {
		highlights = append(highlights, fmt.Sprintf("%.0f%% of the code is %s", in.Langs[0].Pct, in.Langs[0].Name))
	} else if len(in.Langs) > 3 {
		highlights = append(highlights, fmt.Sprintf("%d languages in play, main one is %s", len(in.Langs), in.Langs[0].Name))
	}

	for _, dim := range dims {
		if dim.Score >= 88 {
			highlights = append(highlights, fmt.Sprintf("%s scores %d", dim.Label, int(dim.Score)))
		}
		if dim.Score < 60 {
			risks = append(risks, fmt.Sprintf("%s scores %d: %s", dim.Label, int(dim.Score), dim.Summary))
		}
	}
	return highlights, risks
}

func humanDuration(d time.Duration) string {
	days := int(d.Hours() / 24)
	switch {
	case days < 1:
		return "less than a day"
	case days < 60:
		return fmt.Sprintf("%d days", days)
	case days < 730:
		return fmt.Sprintf("%.1f months", float64(days)/30.44)
	default:
		return fmt.Sprintf("%.1f years", float64(days)/365.25)
	}
}
