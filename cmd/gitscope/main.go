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

// reorderArgs moves positional arguments to the end so that
// `gitscope ~/code/app -f html` works as naturally as `gitscope -f html ~/code/app`.
// Go's flag package stops parsing at the first non-flag argument otherwise.
func reorderArgs(fs *flag.FlagSet, args []string) []string {
	var flags, positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" || !strings.HasPrefix(a, "-") || a == "-" {
			positional = append(positional, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		inline := strings.Contains(name, "=")
		if i := strings.Index(name, "="); i >= 0 {
			name = name[:i]
		}
		flags = append(flags, a)

		f := fs.Lookup(name)
		if f == nil || inline {
			continue
		}
		if _, isBool := f.Value.(interface{ IsBoolFlag() bool }); isBool {
			continue
		}
		if i+1 < len(args) {
			i++
			flags = append(flags, args[i])
		}
	}
	return append(flags, positional...)
}

func parseFlags() options {
	fs := flag.NewFlagSet("gitscope", flag.ContinueOnError)
	var (
		format  = fs.String("f", "terminal", "output format: terminal, json, html, all (comma separated)")
		out     = fs.String("o", "", "output file (json/html). Defaults to gitscope-<repo>.<ext>")
		open    = fs.Bool("open", false, "open the generated HTML in the default browser")
		quiet   = fs.Bool("q", false, "suppress the terminal report")
		workers = fs.Int("j", runtime.NumCPU(), "parallel workers for file analysis")
		ver     = fs.Bool("version", false, "print version and exit")
	)
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(),
			"GitScope %s — visual git repository analyser\n\nUsage:\n  gitscope [path] [flags]\n\nFlags:\n", version)
		fs.PrintDefaults()
		fmt.Fprintln(fs.Output(), "\nExamples:\n  gitscope .                     full terminal report\n  gitscope ~/code/app -f html --open\n  gitscope . -f json -o app.json")
	}
	if err := fs.Parse(reorderArgs(fs, os.Args[1:])); err != nil {
		os.Exit(2)
	}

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
	if fs.NArg() > 0 {
		o.path = fs.Arg(0)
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
		return filepath.Abs(fmt.Sprintf("gitscope-%s.%s", r.Name, ext))
	}
	if info, err := os.Stat(base); err == nil && info.IsDir() {
		return filepath.Abs(filepath.Join(base, fmt.Sprintf("gitscope-%s.%s", r.Name, ext)))
	}
	// A plain file path was given. With a single format we honour it verbatim, so
	// `-o report.json` lands exactly where the user asked. With several formats the
	// same path would make them overwrite each other, so each one keeps the stem and
	// takes its own extension.
	if len(o.formats) <= 1 {
		return filepath.Abs(base)
	}
	return filepath.Abs(strings.TrimSuffix(base, filepath.Ext(base)) + "." + ext)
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
