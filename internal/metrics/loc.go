// Package metrics measures size, shape and risk of every source file.
package metrics

import (
	"regexp"
	"strings"
	"sync"

	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/repo"
)

// FileMetrics is what we know about one file after reading it line by line.
type FileMetrics struct {
	Path        string `json:"path"`
	Lang        string `json:"lang"`
	Total       int    `json:"total"`
	Code        int    `json:"code"`
	Comment     int    `json:"comment"`
	Blank       int    `json:"blank"`
	Complexity  int    `json:"complexity"`
	MaxNesting  int    `json:"maxNesting"`
	Funcs       int    `json:"funcs"`
	LongestFunc int    `json:"longestFunc"`
	IsTest      bool   `json:"isTest"`
}

// CommentRatio is the share of non-blank lines that are comments.
func (f FileMetrics) CommentRatio() float64 {
	nb := f.Code + f.Comment
	if nb == 0 {
		return 0
	}
	return float64(f.Comment) / float64(nb) * 100
}

// Density is complexity per 100 lines of code — normalises risk across file sizes.
func (f FileMetrics) Density() float64 {
	if f.Code == 0 {
		return 0
	}
	return float64(f.Complexity) / float64(f.Code) * 100
}

// Summary aggregates every file.
type Summary struct {
	Files      int     `json:"files"`
	Total      int     `json:"total"`
	Code       int     `json:"code"`
	Comment    int     `json:"comment"`
	Blank      int     `json:"blank"`
	Complexity int     `json:"complexity"`
	Funcs      int     `json:"funcs"`
	AvgFileLOC float64 `json:"avgFileLOC"`
	MaxFileLOC int     `json:"maxFileLOC"`
}

// LangStat is the footprint of one language in the repository.
type LangStat struct {
	Name    string  `json:"name"`
	Color   string  `json:"color"`
	Files   int     `json:"files"`
	Code    int     `json:"code"`
	Comment int     `json:"comment"`
	Blank   int     `json:"blank"`
	Bytes   int64   `json:"bytes"`
	Pct     float64 `json:"pct"`
}

var (
	strRe       = regexp.MustCompile(`"(\\.|[^"\\])*"|'(\\.|[^'\\])*'|` + "`[^`]*`")
	wordRe      = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]*`)
	goFuncRe    = regexp.MustCompile(`^func\s`)
	jsFuncRe    = regexp.MustCompile(`^\s*(export\s+)?(async\s+)?function\s|^\s*(const|let|var)\s+\w+\s*=\s*(async\s*)?(\([^)]*\)|\w+)\s*=>`)
	pyFuncRe    = regexp.MustCompile(`^\s*(async\s+)?(def|class)\s`)
	rbFuncRe    = regexp.MustCompile(`^\s*(def|class|module)\s`)
	cFuncRe     = regexp.MustCompile(`^[A-Za-z_].*\(.*\)\s*\{?\s*$`)
	javaFuncRe  = regexp.MustCompile(`^\s*(public|private|protected|static|final|abstract|synchronized).*[;{]\s*$`)
	phpFuncRe   = regexp.MustCompile(`^\s*(public|private|protected|static)?\s*function\s`)
	swiftFuncRe = regexp.MustCompile(`^\s*(public|private|internal|fileprivate|open|static)?\s*func\s`)
	luaFuncRe   = regexp.MustCompile(`^\s*(local\s+)?function\s`)
)

// Analyze walks every file with a worker pool and returns per-file metrics.
func Analyze(files []repo.FileEntry, workers int) []FileMetrics {
	if workers < 1 {
		workers = 4
	}
	jobs := make(chan repo.FileEntry)
	out := make(chan FileMetrics, 64)

	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for f := range jobs {
				out <- AnalyzeFile(f)
			}
		}()
	}
	go func() {
		for _, f := range files {
			jobs <- f
		}
		close(jobs)
		wg.Wait()
		close(out)
	}()

	res := make([]FileMetrics, 0, len(files))
	for m := range out {
		res = append(res, m)
	}
	return res
}

// AnalyzeFile measures a single file.
func AnalyzeFile(f repo.FileEntry) FileMetrics {
	m := FileMetrics{Path: f.Path, Lang: f.Lang.Name, IsTest: f.IsTest}
	if f.Content == nil {
		return m
	}
	lang := f.Lang
	lines := strings.Split(string(f.Content), "\n")
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	m.Total = len(lines)

	inBlock := false
	depth := 0
	funcStart := -1
	funcDepth := 0

	for i, raw := range lines {
		line := strings.TrimRight(raw, "\r")
		trimmed := strings.TrimSpace(line)

		if trimmed == "" {
			m.Blank++
			continue
		}

		// Block comments win over everything else.
		if inBlock {
			m.Comment++
			if lang.BlockEnd != "" && strings.Contains(trimmed, lang.BlockEnd) {
				inBlock = false
			}
			continue
		}
		if lang.BlockStart != "" && strings.HasPrefix(trimmed, lang.BlockStart) {
			m.Comment++
			endIdx := strings.Index(trimmed, lang.BlockEnd)
			if endIdx < len(lang.BlockStart) && lang.BlockEnd != "" {
				inBlock = true
			}
			continue
		}
		isComment := false
		for _, lc := range lang.LineComment {
			if strings.HasPrefix(trimmed, lc) {
				isComment = true
				break
			}
		}
		if isComment && !lang.Prose {
			m.Comment++
			continue
		}
		if lang.Prose {
			// Markdown, JSON and friends: every line is content, not logic.
			m.Code++
			continue
		}

		m.Code++
		m.Complexity += countBranches(line, lang)
		if lang.Braced {
			depth += strings.Count(line, "{") - strings.Count(line, "}")
			if depth > m.MaxNesting {
				m.MaxNesting = depth
			}
		} else if lang.Indented {
			lvl := indentLevel(line)
			if lvl > m.MaxNesting {
				m.MaxNesting = lvl
			}
		}

		if startsFunction(line, lang) {
			m.Funcs++
			funcStart = i
			if lang.Braced {
				funcDepth = depth
			} else {
				funcDepth = indentLevel(line)
			}
			continue
		}
		if funcStart >= 0 {
			end := false
			if lang.Braced {
				// The block ends once the brace depth drops below the body depth.
				end = depth < funcDepth && i > funcStart
			} else if lvl := indentLevel(line); lvl <= funcDepth && i > funcStart {
				end = true
			}
			if end {
				if size := i - funcStart + 1; size > m.LongestFunc {
					m.LongestFunc = size
				}
				funcStart = -1
			}
		}
	}
	if funcStart >= 0 {
		if size := len(lines) - funcStart; size > m.LongestFunc {
			m.LongestFunc = size
		}
	}
	return m
}

func indentLevel(line string) int {
	n := 0
	for _, c := range line {
		if c == '\t' {
			n++
		} else if c == ' ' {
			n++
		} else {
			break
		}
	}
	return n
}

func startsFunction(line string, lang languages.Language) bool {
	switch lang.Name {
	case "Go":
		return goFuncRe.MatchString(line)
	case "JavaScript", "TypeScript", "Vue", "Svelte":
		return jsFuncRe.MatchString(line)
	case "Python":
		return pyFuncRe.MatchString(line)
	case "Ruby":
		return rbFuncRe.MatchString(line)
	case "Java", "C#", "Kotlin", "Scala":
		return javaFuncRe.MatchString(line)
	case "PHP":
		return phpFuncRe.MatchString(line)
	case "Swift", "Dart", "Rust", "Zig":
		return swiftFuncRe.MatchString(line)
	case "Lua":
		return luaFuncRe.MatchString(line)
	case "C", "C++":
		return cFuncRe.MatchString(line)
	}
	return false
}

// countBranches is a cyclomatic approximation: one point per decision.
// It is not McCabe-exact (that would need a real parser per language) but it is
// stable and comparable between files of the same language.
func countBranches(line string, lang languages.Language) int {
	if len(lang.BranchWords) == 0 {
		return 0
	}
	clean := strRe.ReplaceAllString(line, `""`)
	n := 0
	for _, w := range lang.BranchWords {
		switch w {
		case "&&", "||":
			n += strings.Count(clean, w)
		case "?":
			n += countTernary(clean)
		default:
			for _, tok := range wordRe.FindAllString(clean, -1) {
				if tok == w {
					n++
				}
			}
		}
	}
	return n
}

func countTernary(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] != '?' {
			continue
		}
		// Optional chaining (?.), nullish coalescing (??) and type
		// annotations (?:) are not branches.
		if i+1 < len(s) && (s[i+1] == ':' || s[i+1] == '.' || s[i+1] == '?') {
			continue
		}
		if i > 0 && s[i-1] == '?' {
			continue
		}
		n++
	}
	return n
}

// Summarise collapses per-file metrics into global totals.
func Summarise(all []FileMetrics) Summary {
	s := Summary{Files: len(all)}
	for _, f := range all {
		s.Total += f.Total
		s.Code += f.Code
		s.Comment += f.Comment
		s.Blank += f.Blank
		s.Complexity += f.Complexity
		s.Funcs += f.Funcs
		if f.Total > s.MaxFileLOC {
			s.MaxFileLOC = f.Total
		}
	}
	if s.Files > 0 {
		s.AvgFileLOC = float64(s.Total) / float64(s.Files)
	}
	return s
}

// ByLanguage groups metrics per language, sorted by share of code.
func ByLanguage(all []FileMetrics, sizes map[string]int64) []LangStat {
	acc := map[string]*LangStat{}
	for _, f := range all {
		st, ok := acc[f.Lang]
		if !ok {
			st = &LangStat{Name: f.Lang, Color: languages.Get(f.Lang).Color}
			acc[f.Lang] = st
		}
		st.Files++
		st.Code += f.Code
		st.Comment += f.Comment
		st.Blank += f.Blank
	}
	total := 0
	for _, st := range acc {
		total += st.Code
	}
	out := make([]LangStat, 0, len(acc))
	for _, st := range acc {
		st.Bytes = sizes[st.Name]
		if total > 0 {
			st.Pct = float64(st.Code) / float64(total) * 100
		}
		out = append(out, *st)
	}
	return out
}
