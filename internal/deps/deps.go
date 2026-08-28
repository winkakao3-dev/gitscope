// Package deps reconstructs the dependency graph: what imports what, what comes
// from outside, and where the cycles are.
package deps

import (
	"encoding/json"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/gitscope/gitscope/internal/repo"
)

// Node is one package (a directory with source files).
type Node struct {
	ID     string `json:"id"`
	Files  int    `json:"files"`
	Code   int    `json:"code"`
	Lang   string `json:"lang"`
	FanIn  int    `json:"fanIn"`
	FanOut int    `json:"fanOut"`
	Churn  int    `json:"churn"`
	IsTest bool   `json:"isTest"`
	Depth  int    `json:"depth"`
}

// Edge is a directed "from imports to" relation.
type Edge struct {
	From   string `json:"from"`
	To     string `json:"to"`
	Weight int    `json:"weight"`
}

// External is a third-party dependency declared in a manifest.
type External struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Ecosystem string `json:"ecosystem"`
	Direct    bool   `json:"direct"`
}

// Graph is the whole dependency picture.
type Graph struct {
	Nodes         map[string]*Node `json:"nodes"`
	Edges         []Edge           `json:"edges"`
	External      []External       `json:"external"`
	Ecosystems    []string         `json:"ecosystems"`
	Cycles        [][]string       `json:"cycles"`
	MaxDepth      int              `json:"maxDepth"`
	MostDepended  []Node           `json:"mostDepended"`
	MostUnstable  []Node           `json:"mostUnstable"`
	ManifestCount int              `json:"manifestCount"`
	ModulePath    string           `json:"modulePath,omitempty"`
	Unpinned      []string         `json:"unpinned,omitempty"`
}

var (
	goImportBlockRe = regexp.MustCompile(`import\s*\(([^)]*)\)`)
	goImportOneRe   = regexp.MustCompile(`(?m)^import\s+(?:[\w.]+\s+)?"([^"]+)"`)
	goImportInBlock = regexp.MustCompile(`(?:[\w.]+\s+)?"([^"]+)"`)
	goModuleRe      = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	goRequireBlock  = regexp.MustCompile(`require\s*\(([^)]*)\)`)
	goRequireOne    = regexp.MustCompile(`(?m)^require\s+(\S+)\s+(v[^\s]+)`)

	jsFromRe    = regexp.MustCompile(`from\s+['"]([^'"]+)['"]`)
	jsImportRe  = regexp.MustCompile(`import\s+['"]([^'"]+)['"]`)
	jsRequireRe = regexp.MustCompile(`require\(\s*['"]([^'"]+)['"]\s*\)`)
	jsDynamicRe = regexp.MustCompile(`import\(\s*['"]([^'"]+)['"]\s*\)`)

	pyImportRe = regexp.MustCompile(`(?m)^\s*import\s+([\w.]+)`)
	pyFromRe   = regexp.MustCompile(`(?m)^\s*from\s+([\w.]+)\s+import`)
	pyFromRel  = regexp.MustCompile(`(?m)^\s*from\s+(\.+)([\w.]*)\s+import`)

	rsUseRe   = regexp.MustCompile(`(?m)^\s*(?:pub\s+)?use\s+([^;]+);`)
	rsCrateRe = regexp.MustCompile(`^\s*crate::`)
	rsSelfRe  = regexp.MustCompile(`^\s*(self|super)::`)

	jvmImportRe = regexp.MustCompile(`(?m)^\s*import\s+(?:static\s+)?([\w.]+)`)
	phpUseRe    = regexp.MustCompile(`(?m)^\s*use\s+([\w\\]+)`)
	rbReqRe     = regexp.MustCompile(`require(?:_relative)?\s+['"]([^'"]+)['"]`)
	cIncludeRe  = regexp.MustCompile(`(?m)^\s*#include\s+[<"]([^>"]+)[>"]`)
	dartImpRe   = regexp.MustCompile(`(?m)^\s*import\s+['"]([^'"]+)['"]`)

	pkgDepRe   = regexp.MustCompile(`(?m)^\s*"([^"]+)"\s*:\s*"([^"]+)"`)
	reqLineRe  = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_.\-]+)\s*(?:[=><~!]=\s*|@\s*)?([0-9][^\s,;#]*)`)
	cargoDepRe = regexp.MustCompile(`(?m)^\s*([A-Za-z0-9_\-]+)\s*=\s*(?:"([^"]+)"|\{[^}]*version\s*=\s*"([^"]+)"[^}]*\})`)
	gemRe      = regexp.MustCompile(`(?m)^\s*gem\s+['"]([^'"]+)['"](?:\s*,\s*['"]([^'"]*)['"])?`)
)

// Build reads every source file plus every manifest and produces the graph.
func Build(r *repo.Repository) *Graph {
	g := &Graph{Nodes: map[string]*Node{}}

	dirs := map[string]bool{}
	files := map[string]bool{}
	for _, f := range r.Files {
		files[f.Path] = true
		d := path.Dir(f.Path)
		for d != "" && d != "." && d != "/" {
			dirs[d] = true
			d = path.Dir(d)
		}
	}
	g.ModulePath = goModulePath(r)

	edges := map[Edge]int{}
	externals := map[string]External{}
	ecosystems := map[string]bool{}

	for _, f := range r.Source() {
		if f.Lang.Prose {
			continue
		}
		src := string(f.Content)
		from := path.Dir(f.Path)
		if from == "" {
			from = "."
		}
		g.ensureNode(from, f.Lang.Name)

		var imports []string
		switch f.Lang.Name {
		case "Go":
			imports = goImports(src)
		case "JavaScript", "TypeScript", "Vue", "Svelte":
			imports = jsImports(src)
		case "Python":
			imports = pyImports(src, f.Path)
		case "Rust":
			imports = rustImports(src)
		case "Java", "Kotlin", "Scala":
			imports = jvmImports(src)
		case "PHP":
			imports = phpImports(src)
		case "Ruby":
			imports = rbImports(src)
		case "C", "C++":
			imports = cIncludes(src)
		case "Dart":
			imports = dartImports(src)
		}

		for _, imp := range imports {
			imp = strings.TrimSpace(imp)
			if imp == "" {
				continue
			}
			target, kind := g.resolve(imp, from, f.Lang.Name, dirs, files)
			switch kind {
			case kindInternal:
				if target == from {
					continue
				}
				g.ensureNode(target, f.Lang.Name)
				edges[Edge{From: from, To: target}]++
			case kindExternal:
				eco := ecosystemFor(f.Lang.Name)
				name, ver := splitExternal(imp, eco)
				if name == "" {
					continue
				}
				if _, seen := externals[eco+":"+name]; !seen {
					externals[eco+":"+name] = External{Name: name, Version: ver, Ecosystem: eco, Direct: true}
					ecosystems[eco] = true
				}
			}
		}
	}

	g.parseManifests(r, externals, ecosystems)

	g.External = make([]External, 0, len(externals))
	for _, e := range externals {
		g.External = append(g.External, e)
	}
	sort.Slice(g.External, func(i, j int) bool {
		if g.External[i].Ecosystem != g.External[j].Ecosystem {
			return g.External[i].Ecosystem < g.External[j].Ecosystem
		}
		return g.External[i].Name < g.External[j].Name
	})
	for e := range ecosystems {
		g.Ecosystems = append(g.Ecosystems, e)
	}
	sort.Strings(g.Ecosystems)

	g.Edges = make([]Edge, 0, len(edges))
	for e, w := range edges {
		e.Weight = w
		g.Edges = append(g.Edges, e)
	}
	sort.Slice(g.Edges, func(i, j int) bool {
		if g.Edges[i].From != g.Edges[j].From {
			return g.Edges[i].From < g.Edges[j].From
		}
		return g.Edges[i].To < g.Edges[j].To
	})

	for _, e := range g.Edges {
		if n, ok := g.Nodes[e.To]; ok {
			n.FanIn++
		}
		if n, ok := g.Nodes[e.From]; ok {
			n.FanOut++
		}
	}

	g.Cycles = findCycles(g)
	if g.Cycles == nil {
		g.Cycles = [][]string{}
	}
	g.MaxDepth = maxDepth(g)
	g.rank()
	return g
}

func (g *Graph) ensureNode(id, lang string) {
	if _, ok := g.Nodes[id]; ok {
		return
	}
	g.Nodes[id] = &Node{ID: id, Lang: lang, Depth: strings.Count(id, "/") + 1}
}

func (g *Graph) rank() {
	nodes := make([]Node, 0, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes = append(nodes, *n)
	}
	byDepended := append([]Node{}, nodes...)
	sort.Slice(byDepended, func(i, j int) bool {
		if byDepended[i].FanIn != byDepended[j].FanIn {
			return byDepended[i].FanIn > byDepended[j].FanIn
		}
		return byDepended[i].ID < byDepended[j].ID
	})
	if len(byDepended) > 10 {
		byDepended = byDepended[:10]
	}
	g.MostDepended = byDepended

	byUnstable := append([]Node{}, nodes...)
	sort.Slice(byUnstable, func(i, j int) bool {
		if byUnstable[i].FanOut != byUnstable[j].FanOut {
			return byUnstable[i].FanOut > byUnstable[j].FanOut
		}
		return byUnstable[i].ID < byUnstable[j].ID
	})
	if len(byUnstable) > 10 {
		byUnstable = byUnstable[:10]
	}
	g.MostUnstable = byUnstable
}

type impKind int

const (
	kindUnknown impKind = iota
	kindInternal
	kindExternal
	kindStdlib
)

func (g *Graph) resolve(imp, from, lang string, dirs, files map[string]bool) (string, impKind) {
	switch lang {
	case "Go":
		if !strings.Contains(strings.SplitN(imp, "/", 2)[0], ".") {
			return "", kindStdlib // standard library
		}
		if g.ModulePath != "" && (imp == g.ModulePath || strings.HasPrefix(imp, g.ModulePath+"/")) {
			rel := strings.TrimPrefix(strings.TrimPrefix(imp, g.ModulePath), "/")
			if rel == "" {
				return ".", kindInternal
			}
			if dirs[rel] || files[rel] {
				if files[rel] {
					rel = path.Dir(rel)
				}
				return rel, kindInternal
			}
			return "", kindUnknown
		}
		return imp, kindExternal

	case "JavaScript", "TypeScript", "Vue", "Svelte":
		if strings.HasPrefix(imp, ".") {
			base := path.Join(from, imp)
			candidates := []string{base}
			for _, ext := range []string{".ts", ".tsx", ".js", ".jsx", ".vue", ".svelte", ".mjs", ".d.ts"} {
				candidates = append(candidates, base+ext)
			}
			for _, c := range candidates {
				if files[c] {
					d := path.Dir(c)
					if d == "" {
						d = "."
					}
					return d, kindInternal
				}
			}
			for _, idx := range []string{"index.ts", "index.js", "index.tsx", "index.vue"} {
				if files[path.Join(base, idx)] {
					return base, kindInternal
				}
			}
			if dirs[base] {
				return base, kindInternal
			}
			return "", kindUnknown
		}
		if strings.HasPrefix(imp, "@/") || strings.HasPrefix(imp, "~/") {
			target := strings.TrimPrefix(strings.TrimPrefix(imp, "@/"), "~/")
			if dirs["src/"+target] {
				return "src/" + target, kindInternal
			}
			if dirs[target] {
				return target, kindInternal
			}
		}
		return imp, kindExternal

	case "Python":
		asDir := strings.ReplaceAll(imp, ".", "/")
		if dirs[asDir] {
			return asDir, kindInternal
		}
		if files[asDir+".py"] {
			return path.Dir(asDir + ".py"), kindInternal
		}
		if files[path.Join(asDir, "__init__.py")] {
			return asDir, kindInternal
		}
		top := strings.Split(imp, ".")[0]
		if dirs[top] || files[top+".py"] {
			return top, kindInternal
		}
		return imp, kindExternal

	case "Rust":
		return imp, kindExternal

	case "Java", "Kotlin", "Scala":
		asDir := strings.ReplaceAll(imp, ".", "/")
		if dirs[asDir] {
			return asDir, kindInternal
		}
		if files[asDir+".java"] || files[asDir+".kt"] {
			return path.Dir(asDir), kindInternal
		}
		// com/company/module/Class → walk up to the deepest existing directory.
		for d := path.Dir(asDir); d != "." && d != "/"; d = path.Dir(d) {
			if dirs[d] {
				return d, kindInternal
			}
		}
		return imp, kindExternal

	case "PHP":
		asDir := strings.ReplaceAll(imp, "\\", "/")
		if dirs[asDir] || files[asDir+".php"] {
			return asDir, kindInternal
		}
		return "", kindUnknown

	case "Ruby":
		if strings.HasPrefix(imp, ".") {
			base := path.Join(from, imp)
			if files[base+".rb"] || dirs[base] {
				return path.Dir(base + ".rb"), kindInternal
			}
		}
		return imp, kindExternal

	case "C", "C++":
		if files[path.Join(from, imp)] {
			return path.Dir(path.Join(from, imp)), kindInternal
		}
		if strings.Contains(imp, "/") && files[imp] {
			return path.Dir(imp), kindInternal
		}
		return "", kindStdlib

	case "Dart":
		if strings.HasPrefix(imp, "dart:") {
			return "", kindStdlib
		}
		if strings.HasPrefix(imp, ".") || strings.HasPrefix(imp, "package:") {
			return imp, kindExternal
		}
		return imp, kindExternal
	}
	return imp, kindUnknown
}

func ecosystemFor(lang string) string {
	switch lang {
	case "Go":
		return "go"
	case "JavaScript", "TypeScript", "Vue", "Svelte":
		return "npm"
	case "Python":
		return "pypi"
	case "Rust":
		return "cargo"
	case "Java", "Kotlin", "Scala":
		return "jvm"
	case "Ruby":
		return "rubygems"
	case "PHP":
		return "packagist"
	case "Dart":
		return "pub"
	}
	return "other"
}

func splitExternal(imp, eco string) (string, string) {
	switch eco {
	case "go":
		return imp, ""
	case "npm":
		if strings.HasPrefix(imp, "@") {
			parts := strings.SplitN(imp, "/", 3)
			if len(parts) >= 2 {
				return parts[0] + "/" + parts[1], ""
			}
		}
		return strings.SplitN(imp, "/", 2)[0], ""
	case "python", "pypi":
		return strings.SplitN(imp, ".", 2)[0], ""
	case "cargo", "jvm", "rubygems":
		return strings.SplitN(imp, "::", 2)[0], ""
	case "packagist":
		parts := strings.Split(imp, "\\")
		return parts[0], ""
	}
	return imp, ""
}

func goImports(src string) []string {
	var out []string
	for _, m := range goImportBlockRe.FindAllStringSubmatch(src, -1) {
		for _, s := range goImportInBlock.FindAllStringSubmatch(m[1], -1) {
			out = append(out, s[1])
		}
	}
	for _, m := range goImportOneRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func jsImports(src string) []string {
	var out []string
	for _, re := range []*regexp.Regexp{jsFromRe, jsImportRe, jsRequireRe, jsDynamicRe} {
		for _, m := range re.FindAllStringSubmatch(src, -1) {
			out = append(out, m[1])
		}
	}
	return out
}

func pyImports(src, file string) []string {
	var out []string
	for _, m := range pyFromRel.FindAllStringSubmatch(src, -1) {
		// Relative import: resolve to the package path of the current file.
		up := len(m[1]) - 1
		base := strings.Split(path.Dir(file), "/")
		if up > len(base) {
			up = len(base)
		}
		base = base[:len(base)-up]
		rest := strings.ReplaceAll(m[2], ".", "/")
		target := strings.Join(append(base, rest), "/")
		out = append(out, strings.ReplaceAll(strings.Trim(target, "/"), "/", "."))
	}
	for _, m := range pyFromRe.FindAllStringSubmatch(src, -1) {
		// Relative imports are already handled above with their dotted form.
		if strings.HasPrefix(m[1], ".") {
			continue
		}
		out = append(out, m[1])
	}
	for _, m := range pyImportRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func rustImports(src string) []string {
	var out []string
	for _, m := range rsUseRe.FindAllStringSubmatch(src, -1) {
		u := strings.TrimSpace(m[1])
		if rsCrateRe.MatchString(u) || rsSelfRe.MatchString(u) {
			continue // intra-crate paths are resolved by convention, skip
		}
		out = append(out, u)
	}
	return out
}

func jvmImports(src string) []string {
	var out []string
	for _, m := range jvmImportRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func phpImports(src string) []string {
	var out []string
	for _, m := range phpUseRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func rbImports(src string) []string {
	var out []string
	for _, m := range rbReqRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func cIncludes(src string) []string {
	var out []string
	for _, m := range cIncludeRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func dartImports(src string) []string {
	var out []string
	for _, m := range dartImpRe.FindAllStringSubmatch(src, -1) {
		out = append(out, m[1])
	}
	return out
}

func goModulePath(r *repo.Repository) string {
	for _, f := range r.Files {
		if f.Path == "go.mod" && f.Content != nil {
			if m := goModuleRe.FindStringSubmatch(string(f.Content)); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

// parseManifests pulls declared dependencies out of every lockfile-adjacent manifest.
func (g *Graph) parseManifests(r *repo.Repository, externals map[string]External, ecosystems map[string]bool) {
	for _, f := range r.Files {
		if f.Content == nil {
			continue
		}
		base := filepath.Base(f.Path)
		src := string(f.Content)
		switch base {
		case "go.mod":
			g.ManifestCount++
			ecosystems["go"] = true
			for _, m := range goRequireBlock.FindAllStringSubmatch(src, -1) {
				for _, line := range strings.Split(m[1], "\n") {
					fields := strings.Fields(line)
					if len(fields) >= 2 && strings.Contains(fields[0], ".") {
						externals["go:"+fields[0]] = External{Name: fields[0], Version: fields[1], Ecosystem: "go", Direct: true}
						if isUnpinned(fields[1]) {
							g.Unpinned = append(g.Unpinned, fields[0]+"@"+fields[1])
						}
					}
				}
			}
			for _, m := range goRequireOne.FindAllStringSubmatch(src, -1) {
				externals["go:"+m[1]] = External{Name: m[1], Version: m[2], Ecosystem: "go", Direct: true}
				if isUnpinned(m[2]) {
					g.Unpinned = append(g.Unpinned, m[1]+"@"+m[2])
				}
			}

		case "package.json":
			var pkg struct {
				Dependencies    map[string]string `json:"dependencies"`
				DevDependencies map[string]string `json:"devDependencies"`
			}
			if err := json.Unmarshal(f.Content, &pkg); err != nil {
				break
			}
			g.ManifestCount++
			ecosystems["npm"] = true
			for name, ver := range pkg.Dependencies {
				externals["npm:"+name] = External{Name: name, Version: ver, Ecosystem: "npm", Direct: true}
				if isUnpinned(ver) {
					g.Unpinned = append(g.Unpinned, name+"@"+ver)
				}
			}
			for name, ver := range pkg.DevDependencies {
				key := "npm:" + name
				if _, ok := externals[key]; !ok {
					externals[key] = External{Name: name, Version: ver, Ecosystem: "npm", Direct: false}
				}
				if isUnpinned(ver) {
					g.Unpinned = append(g.Unpinned, name+"@"+ver)
				}
			}

		case "requirements.txt", "requirements-dev.txt", "requirements/base.txt":
			g.ManifestCount++
			ecosystems["pypi"] = true
			for _, m := range reqLineRe.FindAllStringSubmatch(src, -1) {
				externals["pypi:"+m[1]] = External{Name: m[1], Version: m[2], Ecosystem: "pypi", Direct: true}
			}

		case "pyproject.toml", "Pipfile":
			g.ManifestCount++
			ecosystems["pypi"] = true
			scanTomlDeps(src, externals)

		case "Cargo.toml":
			g.ManifestCount++
			ecosystems["cargo"] = true
			scanTomlDeps(src, externals)

		case "Gemfile":
			g.ManifestCount++
			ecosystems["rubygems"] = true
			for _, m := range gemRe.FindAllStringSubmatch(src, -1) {
				externals["rubygems:"+m[1]] = External{Name: m[1], Version: m[2], Ecosystem: "rubygems", Direct: true}
				if m[2] == "" {
					g.Unpinned = append(g.Unpinned, m[1])
				}
			}

		case "composer.json":
			var comp struct {
				Require map[string]string `json:"require"`
			}
			if err := json.Unmarshal(f.Content, &comp); err != nil {
				break
			}
			g.ManifestCount++
			ecosystems["packagist"] = true
			for name, ver := range comp.Require {
				if name == "php" || strings.HasPrefix(name, "ext-") {
					continue
				}
				externals["packagist:"+name] = External{Name: name, Version: ver, Ecosystem: "packagist", Direct: true}
				if isUnpinned(ver) {
					g.Unpinned = append(g.Unpinned, name+"@"+ver)
				}
			}
		}
	}
}

func scanTomlDeps(src string, externals map[string]External) {
	eco := "pypi"
	if strings.Contains(src, "[dependencies]") && strings.Contains(src, "edition") {
		eco = "cargo"
	}
	lines := strings.Split(src, "\n")
	inSection := false
	for _, ln := range lines {
		t := strings.TrimSpace(ln)
		if strings.HasPrefix(t, "[") {
			inSection = strings.HasPrefix(t, "[dependencies]") ||
				strings.HasPrefix(t, "[project.dependencies]") ||
				strings.HasPrefix(t, "[tool.poetry.dependencies]") ||
				strings.HasPrefix(t, "[packages]")
			continue
		}
		if !inSection || t == "" || strings.HasPrefix(t, "#") {
			continue
		}
		if strings.HasSuffix(t, "]") && strings.Contains(t, "[") {
			// Inline array: name = ["a", "b"]
			continue
		}
		if m := cargoDepRe.FindStringSubmatch(t); m != nil {
			ver := m[2]
			if ver == "" {
				ver = m[3]
			}
			if strings.EqualFold(m[1], "python") || strings.EqualFold(m[1], "rust-version") {
				continue
			}
			externals[eco+":"+m[1]] = External{Name: m[1], Version: ver, Ecosystem: eco, Direct: true}
		}
	}
}

func isUnpinned(v string) bool {
	if v == "" {
		return true
	}
	return strings.ContainsAny(v, "*^~><") || strings.Contains(v, "latest")
}

// findCycles reports import cycles using a DFS with a colour stack.
func findCycles(g *Graph) [][]string {
	const (
		white = 0
		gray  = 1
		black = 2
	)
	adj := map[string][]string{}
	for _, e := range g.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	keys := make([]string, 0, len(g.Nodes))
	for k := range g.Nodes {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	color := map[string]int{}
	stack := []string{}
	var cycles [][]string
	seen := map[string]bool{}

	var visit func(string)
	visit = func(n string) {
		color[n] = gray
		stack = append(stack, n)
		for _, m := range adj[n] {
			switch color[m] {
			case white:
				visit(m)
			case gray:
				idx := len(stack) - 1
				for idx >= 0 && stack[idx] != m {
					idx--
				}
				if idx >= 0 {
					cyc := append([]string{}, stack[idx:]...)
					sort.Strings(cyc)
					key := strings.Join(cyc, ">")
					if !seen[key] {
						seen[key] = true
						cycles = append(cycles, append([]string{}, stack[idx:]...))
					}
				}
			}
		}
		stack = stack[:len(stack)-1]
		color[n] = black
	}
	for _, k := range keys {
		if color[k] == white {
			visit(k)
		}
	}
	sort.Slice(cycles, func(i, j int) bool { return len(cycles[i]) > len(cycles[j]) })
	if len(cycles) > 12 {
		cycles = cycles[:12]
	}
	return cycles
}

func maxDepth(g *Graph) int {
	adj := map[string][]string{}
	for _, e := range g.Edges {
		adj[e.From] = append(adj[e.From], e.To)
	}
	memo := map[string]int{}
	visiting := map[string]bool{}
	var walk func(string) int
	walk = func(n string) int {
		if v, ok := memo[n]; ok {
			return v
		}
		if visiting[n] {
			return 0
		}
		visiting[n] = true
		best := 0
		for _, m := range adj[n] {
			if d := walk(m); d > best {
				best = d
			}
		}
		visiting[n] = false
		memo[n] = best + 1
		return best + 1
	}
	best := 0
	for n := range g.Nodes {
		if d := walk(n); d > best {
			best = d
		}
	}
	return best
}
