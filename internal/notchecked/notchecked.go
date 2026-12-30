// Package notchecked writes the list every record must carry: what reviewtour did not
// establish. A reviewer who sees only findings reads less of the change; the list is what
// keeps attention on the rest.
package notchecked

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/config"
	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/risk"
)

// Build returns the list for a record whose layers, claims and checks are already set.
func Build(t *model.Tour, allFiles []model.FileChange, rules *risk.Rules, cfg config.Config, manifestProblems []string) []string {
	var out []string
	out = append(out, "reviewtour ran no tests, no mutants and no model on this change; every status above comes from the diff, the PR description and the head commit's checks.")

	var generated, nopatch, oversized []string
	for _, f := range allFiles {
		switch {
		case rules.Generated(f.Path):
			generated = append(generated, f.Path)
		case f.Patch == "":
			nopatch = append(nopatch, f.Path)
		case strings.Count(f.Patch, "\n") > cfg.MaxPatchLines:
			oversized = append(oversized, f.Path)
		}
	}
	if len(generated) > 0 {
		out = append(out, fmt.Sprintf("%d generated or vendored file(s) are not in any layer: %s", len(generated), list(generated)))
	}
	if len(nopatch) > 0 {
		out = append(out, fmt.Sprintf("%d file(s) have no readable patch (binary, or too large for the API): %s", len(nopatch), list(nopatch)))
	}
	if len(oversized) > 0 {
		out = append(out, fmt.Sprintf("%d file(s) exceed %d patch lines and are shown truncated: %s", len(oversized), cfg.MaxPatchLines, list(oversized)))
	}

	var asserted, unverifiable int
	for _, c := range t.Claims {
		switch c.Status {
		case model.Asserted:
			asserted++
		case model.Unverifiable:
			unverifiable++
		}
	}
	if len(t.Claims) == 0 {
		out = append(out, "The PR description makes no checkable claim, so nothing in it was verified or contradicted.")
	}
	if asserted > 0 {
		out = append(out, fmt.Sprintf("%d claim(s) in the description have no evidence either way.", asserted))
	}
	if unverifiable > 0 {
		out = append(out, fmt.Sprintf("%d claim(s) are of a kind no test can establish.", unverifiable))
	}

	if len(t.Checks) == 0 {
		out = append(out, "No check run or status was found on the head commit.")
	} else {
		var pending, failed []string
		for _, c := range t.Checks {
			switch {
			case c.Status != "completed":
				pending = append(pending, c.Name)
			case c.Conclusion != "success" && c.Conclusion != "skipped" && c.Conclusion != "neutral":
				failed = append(failed, c.Name+" ("+c.Conclusion+")")
			}
		}
		if len(pending) > 0 {
			out = append(out, "Checks still running on the head commit: "+list(pending))
		}
		if len(failed) > 0 {
			out = append(out, "Checks that did not succeed on the head commit: "+list(failed))
		}
	}

	codeFiles, testTouched := 0, false
	for _, f := range allFiles {
		switch layer.Kind(f.Path) {
		case "code", "contract":
			codeFiles++
		case "test":
			testTouched = true
		}
	}
	if codeFiles > 0 && !testTouched {
		out = append(out, "No test file changes in this PR; whatever the code layers do, no new test exercises it.")
	}
	for _, l := range t.Layers {
		if l.Kind == "unassigned" {
			out = append(out, fmt.Sprintf("The author's reading order left %d file(s) unplaced; they are in the last layer.", len(l.Files)))
		}
	}
	out = append(out, manifestProblems...)
	if t.Manifest == "generated" {
		out = append(out, "The reading order was generated from file paths, not written by the author; it says nothing about intent.")
	}
	return out
}

func list(xs []string) string {
	sort.Strings(xs)
	if len(xs) > 8 {
		return strings.Join(xs[:8], ", ") + fmt.Sprintf(", and %d more", len(xs)-8)
	}
	return strings.Join(xs, ", ")
}
