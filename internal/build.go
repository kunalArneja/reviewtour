// Package internal assembles a Tour from a raw pull request. It is the one place the
// pipeline order lives: hidden-content scan, layers (manifest or generated), claims,
// risk, not-checked.
package internal

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/kunalarneja/reviewtour/internal/claims"
	"github.com/kunalarneja/reviewtour/internal/config"
	"github.com/kunalarneja/reviewtour/internal/hidden"
	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/notchecked"
	"github.com/kunalarneja/reviewtour/internal/pr"
	"github.com/kunalarneja/reviewtour/internal/risk"
)

// Options for Build.
type Options struct {
	Config       config.Config
	ManifestPath string   // reviewer-supplied manifest file; wins over a PR-body block
	WrittenBy    string   // who wrote the manifest file, when the app knows
	Notes        []string // extra "not checked" lines, for example links that could not be read
	StackedOn    *pr.Raw  // a PR this one is stacked on; files with the same patch there are set aside
	Now          time.Time
}

// Build runs the pipeline.
func Build(raw *pr.Raw, opt Options) (*model.Tour, error) {
	rules, err := risk.Compile(opt.Config)
	if err != nil {
		return nil, err
	}
	if opt.Now.IsZero() {
		opt.Now = time.Now()
	}
	t := &model.Tour{Repo: raw.Repo, Number: raw.Number, Title: raw.Title, URL: raw.URL, Author: raw.Author,
		HeadSHA: raw.HeadSHA, BaseRef: raw.BaseRef, GeneratedAt: opt.Now, Body: raw.Body}
	var ignored []string
	for _, c := range raw.Checks {
		if matchesAny(opt.Config.IgnoreChecks, c.Name) {
			ignored = append(ignored, c.Name)
			continue
		}
		t.Checks = append(t.Checks, c)
	}

	files := make([]model.FileChange, len(raw.Files))
	copy(files, raw.Files)
	for i := range files {
		pr.SplitHunks(&files[i])
		t.Stats.Files++
		t.Stats.Additions += files[i].Additions
		t.Stats.Deletions += files[i].Deletions
	}

	t.Hidden = append(t.Hidden, hidden.Scan("body", raw.Body)...)
	for _, f := range files {
		t.Hidden = append(t.Hidden, hidden.Scan(f.Path, f.Patch)...)
	}

	if re, err := regexp.Compile(opt.Config.TicketPattern); err == nil {
		seen := map[string]bool{}
		for _, m := range re.FindAllString(raw.Title+"\n"+raw.Body, -1) {
			if !seen[m] {
				seen[m] = true
				t.Tickets = append(t.Tickets, m)
			}
		}
		sort.Strings(t.Tickets)
	}

	var manifestProblems []string
	var m layer.Manifest
	haveManifest := false
	switch {
	case opt.ManifestPath != "":
		raw, err := os.ReadFile(opt.ManifestPath)
		if err != nil {
			return nil, err
		}
		if err := jsonUnmarshal(raw, &m); err != nil {
			return nil, fmt.Errorf("%s: %w", opt.ManifestPath, err)
		}
		haveManifest, t.Manifest = true, "file"
	default:
		var found bool
		m, found, err = layer.ParseManifestFromBody(raw.Body)
		if found && err != nil {
			manifestProblems = append(manifestProblems, err.Error())
		} else if found {
			haveManifest, t.Manifest = true, "pr-body"
			for i := range m.Layers {
				m.Layers[i].Found = nil // an author cannot present their own text as code we looked up
			}
		}
	}
	own, stacked := files, []model.FileChange(nil)
	if opt.StackedOn != nil {
		own, stacked = SplitStacked(files, opt.StackedOn.Files)
	}
	if haveManifest {
		layers, problems, err := layer.FromManifest(m, own, rules)
		manifestProblems = append(manifestProblems, problems...)
		if err != nil {
			manifestProblems = append(manifestProblems, err.Error()+"; reading order generated instead")
			haveManifest = false
		} else {
			t.Layers, t.PlainTitle, t.Summary, t.WrittenBy = layers, m.Title, m.Summary, opt.WrittenBy
		}
	}
	if !haveManifest {
		t.Layers = layer.Generate(own, rules)
		t.Manifest = "generated"
	}
	if len(stacked) > 0 {
		ref := fmt.Sprintf("%s#%d", opt.StackedOn.Repo, opt.StackedOn.Number)
		l := model.Layer{ID: fmt.Sprintf("L%d", len(t.Layers)+1), Title: "Already in " + ref, Kind: "stacked", StackedOn: ref, Files: stacked,
			Why:    "Every file here has exactly the same patch in " + ref + ", so it is reviewed there.",
			Prompt: "Are you reviewing " + ref + " as well?"}
		l.Risk, l.RiskWhy = rules.Tier(stacked)
		t.Layers = append(t.Layers, l)
	}

	t.Claims = claims.Tag(claims.Extract(raw.Body), files, t.Checks)
	t.LooseClaims = claims.Place(t.Claims, t.Layers)
	t.NotChecked = notchecked.Build(t, files, rules, opt.Config, manifestProblems)
	t.NotChecked = append(t.NotChecked, opt.Notes...)
	if len(ignored) > 0 {
		sort.Strings(ignored)
		t.NotChecked = append(t.NotChecked, fmt.Sprintf("%d check(s) ignored by .reviewtour.json and not used as evidence: %s", len(ignored), strings.Join(ignored, ", ")))
	}

	for li := range t.Layers {
		for fi := range t.Layers[li].Files {
			f := &t.Layers[li].Files[fi]
			if n := countLines(f.Patch); n > opt.Config.MaxPatchLines {
				f.Patch = truncate(f.Patch, opt.Config.MaxPatchLines) + fmt.Sprintf("\n… %d more lines not shown; open the file in the PR.", n-opt.Config.MaxPatchLines)
			}
		}
	}
	return t, nil
}

func matchesAny(pats []string, s string) bool {
	for _, p := range pats {
		if re, err := regexp.Compile("(?i)" + p); err == nil && re.MatchString(s) {
			return true
		}
	}
	return false
}

// SplitStacked separates files whose patch is byte-identical in the base PR. A file both PRs
// touch differently, or one without a readable patch, stays with this PR.
func SplitStacked(files, base []model.FileChange) (own, stacked []model.FileChange) {
	patches := map[string]string{}
	for _, f := range base {
		patches[f.Path] = f.Patch
	}
	for _, f := range files {
		if p, ok := patches[f.Path]; ok && p != "" && p == f.Patch {
			stacked = append(stacked, f)
		} else {
			own = append(own, f)
		}
	}
	return own, stacked
}
