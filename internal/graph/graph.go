// Package graph builds the directory tree with metrics attached to every node.
// This is the data behind the visual project map (treemap + sunburst).
package graph

import (
	"path"
	"sort"
	"strings"

	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/languages"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
)

// Node is a file or a directory in the project tree.
type Node struct {
	Name       string  `json:"name"`
	Path       string  `json:"path"`
	IsDir      bool    `json:"isDir"`
	Value      int     `json:"value"` // lines of code
	Complexity int     `json:"complexity"`
	Churn      int     `json:"churn"`
	Files      int     `json:"files"`
	Lang       string  `json:"lang"`
	Color      string  `json:"color"`
	Heat       float64 `json:"heat"` // 0-100, risk concentration
	Children   []*Node `json:"children,omitempty"`
}

// Build assembles the tree from the repository snapshot and its metrics.
func Build(r *repo.Repository, all []metrics.FileMetrics, hist *history.History) *Node {
	byPath := map[string]metrics.FileMetrics{}
	for _, m := range all {
		byPath[m.Path] = m
	}

	root := &Node{Name: r.Name, Path: "", IsDir: true, Color: "#7D8590"}
	index := map[string]*Node{"": root}

	var ensure func(dir string) *Node
	ensure = func(dir string) *Node {
		dir = strings.TrimPrefix(dir, "./")
		if dir == "." || dir == "/" {
			dir = ""
		}
		if n, ok := index[dir]; ok {
			return n
		}
		parent := ensure(path.Dir(dir))
		n := &Node{
			Name:  path.Base(dir),
			Path:  dir,
			IsDir: true,
			Color: "#7D8590",
		}
		parent.Children = append(parent.Children, n)
		index[dir] = n
		return n
	}

	maxChurn := 1
	for _, c := range hist.Churn {
		if c.Changes() > maxChurn {
			maxChurn = c.Changes()
		}
	}

	langTotals := map[string]int{}

	for _, f := range r.Files {
		if f.Skipped || f.IsBinary {
			continue
		}
		m := byPath[f.Path]
		value := m.Code
		if value == 0 {
			value = max(1, int(f.Size/40))
		}
		dir := path.Dir(f.Path)
		if dir == "." {
			dir = ""
		}
		parent := ensure(dir)

		churn := 0
		if c, ok := hist.ChurnIndex[f.Path]; ok {
			churn = c.Changes()
		}
		node := &Node{
			Name:       path.Base(f.Path),
			Path:       f.Path,
			Value:      value,
			Complexity: m.Complexity,
			Churn:      churn,
			Files:      1,
			Lang:       f.Lang.Name,
			Color:      f.Lang.Color,
			Heat:       float64(churn) / float64(maxChurn) * 100,
		}
		parent.Children = append(parent.Children, node)

		for d := dir; ; {
			n := index[d]
			if n == nil {
				break
			}
			n.Value += value
			n.Complexity += m.Complexity
			n.Churn += churn
			n.Files++
			langTotals[d+"|"+f.Lang.Name] += value
			if d == "" {
				break
			}
			nd := path.Dir(d)
			if nd == "." {
				nd = ""
			}
			if nd == d {
				break
			}
			d = nd
		}
		root.Files++
	}

	sortTree(root)
	compress(root)
	colourDirs(root, langTotals)
	heatTree(root)
	return root
}

func sortTree(n *Node) {
	sort.Slice(n.Children, func(i, j int) bool {
		if n.Children[i].IsDir != n.Children[j].IsDir {
			return n.Children[i].IsDir
		}
		return n.Children[i].Value > n.Children[j].Value
	})
	for _, c := range n.Children {
		if c.IsDir {
			sortTree(c)
		}
	}
}

// compress collapses directory chains that hold a single subdirectory and no
// files of their own: "a/b/c" instead of three nested boxes nobody can read.
func compress(n *Node) {
	for _, c := range n.Children {
		if c.IsDir {
			compress(c)
		}
	}
	var out []*Node
	for _, c := range n.Children {
		if c.IsDir && len(c.Children) == 1 && c.Children[0].IsDir {
			child := c.Children[0]
			child.Name = path.Join(c.Name, child.Name)
			out = append(out, child)
			continue
		}
		out = append(out, c)
	}
	n.Children = out
}

func colourDirs(n *Node, totals map[string]int) {
	if !n.IsDir {
		return
	}
	best, bestVal := "", 0
	for k, v := range totals {
		dir, lang, ok := strings.Cut(k, "|")
		if !ok || dir != n.Path {
			continue
		}
		if v > bestVal {
			best, bestVal = lang, v
		}
	}
	if best != "" {
		n.Lang = best
		n.Color = languages.Get(best).Color
	}
	for _, c := range n.Children {
		colourDirs(c, totals)
	}
}

// heatTree normalises heat so the map can use a consistent colour scale.
func heatTree(n *Node) {
	max := 0.0
	var walk func(*Node)
	walk = func(x *Node) {
		if x.Churn > 0 && !x.IsDir {
			if h := float64(x.Churn); h > max {
				max = h
			}
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(n)
	if max == 0 {
		return
	}
	var apply func(*Node)
	apply = func(x *Node) {
		h := float64(x.Churn) / max * 100
		if h > 100 {
			h = 100
		}
		x.Heat = h
		for _, c := range x.Children {
			apply(c)
		}
	}
	apply(n)
}
