// Command reviewtour turns a pull request into a review record and the pages a reviewer
// reads, and turns the reviewer's decisions into a pending GitHub review.
//
//	reviewtour build <pr-url|owner/repo#n|n> [--out DIR] [--manifest FILE] [--fixture FILE] [--config FILE]
//	reviewtour publish <decisions.json> [--tour DIR/tour.json] [--dry-run]
//	reviewtour version
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/kunalarneja/reviewtour/internal"
	"github.com/kunalarneja/reviewtour/internal/brain"
	"github.com/kunalarneja/reviewtour/internal/config"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/pr"
	"github.com/kunalarneja/reviewtour/internal/publish"
	"github.com/kunalarneja/reviewtour/internal/render"
	"github.com/kunalarneja/reviewtour/internal/server"
)

var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "build":
		err = build(os.Args[2:])
	case "ui":
		err = ui(os.Args[2:])
	case "publish":
		err = doPublish(os.Args[2:])
	case "version":
		fmt.Println("reviewtour", version)
	case "-h", "--help", "help":
		usage()
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "reviewtour:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  reviewtour ui [--dir ~/reviewtour] [--port 7420] [--model NAME] [--no-open]
      opens the app: paste a PR link, review it, send the review to GitHub
  reviewtour build <pr-url|owner/repo#n|n> [--out DIR] [--manifest FILE] [--stacked-on PR] [--fixture FILE] [--config FILE]
      writes DIR/index.html, DIR/summary.md, DIR/tour.json, DIR/codetour.tour, DIR/findings.rdjsonl
  reviewtour publish <decisions.json> [--tour DIR/tour.json] [--dry-run]
      creates a PENDING review under your gh token from the decisions you exported; you submit it in GitHub
  reviewtour version`)
}

func ui(args []string) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	fs := flag.NewFlagSet("ui", flag.ContinueOnError)
	dir := fs.String("dir", filepath.Join(home, "reviewtour"), "folder that holds every review")
	port := fs.Int("port", 7420, "local port; 0 picks a free one")
	name := fs.String("model", "", "Claude model to use (default: your Claude default)")
	noOpen := fs.Bool("no-open", false, "do not open the browser")
	if err := fs.Parse(flagsFirst(args)); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := server.Open(ctx, *dir, brain.Claude{Model: *name})
	if err != nil {
		return err
	}
	return server.New(store).Run(ctx, *port, !*noOpen)
}

func build(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	out := fs.String("out", "", "output directory (default .reviewtour/<number>)")
	manifest := fs.String("manifest", "", "reading-order manifest file (JSON); overrides a reviewtour block in the PR body")
	fixture := fs.String("fixture", "", "read the PR from this JSON fixture instead of GitHub")
	stackedOn := fs.String("stacked-on", "", "a PR this one is stacked on; files with an identical patch there are set aside in a last step")
	cfgPath := fs.String("config", ".reviewtour.json", "reviewer-side config; read from the working directory, never from the PR")
	if err := fs.Parse(flagsFirst(args)); err != nil {
		return err
	}
	cfg, err := config.Load(*cfgPath)
	if err != nil {
		return err
	}
	var raw *pr.Raw
	switch {
	case *fixture != "":
		raw, err = pr.LoadFixture(*fixture)
	case fs.NArg() == 1:
		repo, n, perr := pr.Parse(fs.Arg(0))
		if perr != nil {
			return perr
		}
		raw, err = pr.Fetch(repo, n)
	default:
		return fmt.Errorf("build needs a PR reference or --fixture")
	}
	if err != nil {
		return err
	}
	opt := internal.Options{Config: cfg, ManifestPath: *manifest}
	if *stackedOn != "" {
		repo, n, err := pr.Parse(*stackedOn)
		if err != nil {
			return err
		}
		if opt.StackedOn, err = pr.Fetch(repo, n); err != nil {
			return err
		}
	}
	t, err := internal.Build(raw, opt)
	if err != nil {
		return err
	}
	dir := *out
	if dir == "" {
		dir = filepath.Join(".reviewtour", fmt.Sprint(t.Number))
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	page, err := render.HTML(t)
	if err != nil {
		return err
	}
	tour, _ := json.MarshalIndent(t, "", "  ")
	ct, err := render.CodeTour(t)
	if err != nil {
		return err
	}
	for name, data := range map[string][]byte{
		"index.html": page, "summary.md": render.Markdown(t), "tour.json": tour,
		"codetour.tour": ct, "findings.rdjsonl": render.RDJSONL(t),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			return err
		}
	}
	fmt.Printf("%s#%d at %s: %d layers, %d claims, %d not-checked item(s), %d hidden-content finding(s)\n",
		t.Repo, t.Number, t.HeadSHA[:min(9, len(t.HeadSHA))], len(t.Layers), len(t.Claims), len(t.NotChecked), len(t.Hidden))
	fmt.Printf("open %s\n", filepath.Join(dir, "index.html"))
	return nil
}

func doPublish(args []string) error {
	fs := flag.NewFlagSet("publish", flag.ContinueOnError)
	tourPath := fs.String("tour", "", "tour.json the decisions were made against (default .reviewtour/<number>/tour.json)")
	dry := fs.Bool("dry-run", false, "print the review body and stop")
	if err := fs.Parse(flagsFirst(args)); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return fmt.Errorf("publish needs the exported decisions file")
	}
	d, err := publish.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	if *tourPath == "" {
		*tourPath = filepath.Join(".reviewtour", fmt.Sprint(d.Number), "tour.json")
	}
	raw, err := os.ReadFile(*tourPath)
	if err != nil {
		return fmt.Errorf("need the tour the decisions were made against: %w", err)
	}
	var t model.Tour
	if err := json.Unmarshal(raw, &t); err != nil {
		return err
	}
	if err := publish.Check(d, &t); err != nil {
		return err
	}
	body := publish.Body(d, &t)
	if *dry {
		fmt.Print(body)
		for _, l := range publish.Lines(d) {
			fmt.Printf("\nComment on %s:%d\n%s\n", l.Path, l.Line, l.Note)
		}
		return nil
	}
	head, err := pr.HeadSHA(d.Repo, d.Number)
	if err != nil {
		return err
	}
	if err := publish.Fresh(d, head); err != nil {
		return err
	}
	url, err := publish.Post(d, body, false)
	if err != nil {
		return err
	}
	fmt.Println("pending review created:", url)
	fmt.Println("open it in GitHub, read it once more, and submit it yourself.")
	return nil
}

// flagsFirst lets a flag follow the positional argument: `build <pr> --out dir` works.
func flagsFirst(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "-") {
			flags = append(flags, a)
			if !strings.Contains(a, "=") && i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") && a != "--dry-run" && a != "--no-open" {
				i++
				flags = append(flags, args[i])
			}
			continue
		}
		rest = append(rest, a)
	}
	return append(flags, rest...)
}
