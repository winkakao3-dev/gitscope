// GitScope — visual repository analyser.
//
// Usage:
//
//	gitscope [path]                     full terminal report
//	gitscope [path] -f html -o out.html self-contained visual map
//	gitscope [path] -f json             machine-readable export
//	gitscope [path] -f all --open       everything, and open the map
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gitscope/gitscope/internal/deps"
	"github.com/gitscope/gitscope/internal/graph"
	"github.com/gitscope/gitscope/internal/health"
	"github.com/gitscope/gitscope/internal/history"
	"github.com/gitscope/gitscope/internal/metrics"
	"github.com/gitscope/gitscope/internal/repo"
	"github.com/gitscope/gitscope/internal/report"
	"github.com/gitscope/gitscope/internal/todos"
)

const version = "0.1.0"

type options struct {
	path    string
	formats map[string]bool
	out     string
	open    bool
	quiet   bool
	workers int
}

func main() {
	o := parseFlags()
	if err := run(o); err != nil {
		fmt.Fprintf(os.Stderr, "gitscope: %v\n", err)
		os.Exit(1)
	}
}

func parseFlags() options {
	var (
		format  = flag.String("f", "terminal", "output format: terminal, json, html, all (comma separated)")
		out     = flag.String("o", "", "output file (json/html). Defaults to gitscope-<repo>.<ext>")
		open    = flag.Bool("open", false, "open the generated HTML in the default browser")
		quiet   = flag.Bool("q", false, "suppress the terminal report")
		workers = flag.Int("j", runtime.NumCPU(), "parallel workers for file analysis")
		ver     = flag.Bool("version", false, "print version and exit")
	)
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(),
			"GitScope %s — visual git repository analyser\n\nUsage:\n  gitscope [path] [flags]\n\nFlags:\n", version)
		flag.PrintDefaults()
		fmt.Fprintln(flag.CommandLine.Output(), "\nExamples:\n  gitscope .                     full terminal report\n  gitscope ~/code/app -f html --open\n  gitscope . -f json -o app.json")
	}
	flag.Parse()

	if *ver {
		fmt.Printf("gitscope %s (%s/%s)\n", version, runtime.GOOS, runtime.GOARCH)
		os.Exit(0)
	}

	o := options{
		path:    ".",
		out:     *out,
		open:    *open,
		quiet:   *quiet,
		workers: *workers,
		formats: map[string]bool{},
	}
	if flag.NArg() > 0 {
		o.path = flag.Arg(0)
	}
	for _, f := range strings.Split(*format, ",") {
		f = strings.TrimSpace(strings.ToLower(f))
		if f == "" {
			continue
		}
		if f == "all" {
			o.formats["terminal"], o.formats["json"], o.formats["html"] = true, true, true
			continue
		}
		o.formats[f] = true
	}
	if len(o.formats) == 0 {
		o.formats["terminal"] = true
	}
	return o
}

func run(o options) error {
	start := time.Now()

	r, err := repo.Open(o.path)
	if err != nil {
		return fmt.Errorf("cannot open repository at %s: %w", o.path, err)
	}

	hist, err := history.Extract(r.Path)
	if err != nil {
		return err
	}

	source := r.Source()
	all := metrics.Analyze(source, o.workers)

	g := deps.Build(r)
	td := todos.Scan(r, hist, metrics.Summarise(all).Code)
	tree := graph.Build(r, all, hist)

	hr := health.Evaluate(health.Input{
		Repo:    r,
		Files:   all,
		Summary: metrics.Summarise(all),
		Langs:   metrics.ByLanguage(all, map[string]int64{}),
		Hist:    hist,
		Deps:    g,
		Todos:   td,
		Tree:    tree,
	})

	a := report.Build(r, all, hist, g, td, hr, tree, time.Since(start))

	if o.formats["terminal"] && !o.quiet {
		report.RenderTerminal(a, os.Stdout)
	}

	if o.formats["json"] {
		path, err := o.outputPath(r, "json")
		if err != nil {
			return err
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := report.RenderJSON(a, f); err != nil {
			f.Close()
			return err
		}
		f.Close()
		fmt.Fprintf(os.Stdout, "\nJSON written to %s\n", path)
	}

	if o.formats["html"] {
		path, err := o.outputPath(r, "html")
		if err != nil {
			return err
		}
		f, err := os.Create(path)
		if err != nil {
			return err
		}
		if err := report.RenderHTML(a, f); err != nil {
			f.Close()
			return err
		}
		f.Close()
		fmt.Fprintf(os.Stdout, "HTML map written to %s\n", path)
		if o.open {
			openInBrowser(path)
		}
	}
	return nil
}

func (o options) outputPath(r *repo.Repository, ext string) (string, error) {
	base := o.out
	if base == "" {
		base = fmt.Sprintf("gitscope-%s.%s", r.Name, ext)
	}
	if info, err := os.Stat(base); err == nil && info.IsDir() {
		base = filepath.Join(base, fmt.Sprintf("gitscope-%s.%s", r.Name, ext))
	}
	return filepath.Abs(base)
}

func openInBrowser(path string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", path)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", path)
	default:
		cmd = exec.Command("xdg-open", path)
	}
	_ = cmd.Start()
}
