package render

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
)

// Markdown renders a summary suitable for a PR comment or a job summary (GFM, no HTML).
func Markdown(t *model.Tour) []byte {
	var b strings.Builder
	fmt.Fprintf(&b, "## reviewtour: %s#%d at `%s`\n\n", t.Repo, t.Number, short(t.HeadSHA))
	if len(t.Hidden) > 0 {
		b.WriteString("> **Hidden content found.** Read the raw text before trusting the description or the diff.\n>\n")
		for _, h := range t.Hidden {
			fmt.Fprintf(&b, "> - `%s`: %s, %s\n", h.Where, h.Kind, h.Detail)
		}
		b.WriteString("\n")
	}
	fmt.Fprintf(&b, "Reading order: %s. %d files, +%d −%d.\n\n", t.Manifest, t.Stats.Files, t.Stats.Additions, t.Stats.Deletions)
	b.WriteString("### Reading order\n\n| # | Layer | Tier | Files | Focus |\n|---|---|---|---|---|\n")
	for _, l := range t.Layers {
		fmt.Fprintf(&b, "| %s | %s | %s | %d | %s |\n", l.ID, cell(l.Title), l.Risk, len(l.Files), cell(l.Prompt))
	}
	b.WriteString("\n### Claims\n\n| # | Claim | Status | Evidence / reason |\n|---|---|---|---|\n")
	for _, c := range t.Claims {
		ev := c.Reason
		for _, e := range c.Evidence {
			ev = fmt.Sprintf("%s `%s` %s; ", e.Kind, e.Ref, e.Result) + ev
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s |\n", c.ID, cell(c.Text), c.Status, cell(ev))
	}
	if len(t.Claims) == 0 {
		b.WriteString("| | No checkable claim in the description. | | |\n")
	}
	b.WriteString("\n### Not checked\n\n")
	for _, n := range t.NotChecked {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return []byte(b.String())
}

// CodeTour renders a VS Code CodeTour file (github.com/microsoft/codetour) pinned to the head
// commit: one step per file, in reading order, with the layer's focus line as the description.
func CodeTour(t *model.Tour) ([]byte, error) {
	type step struct {
		File        string `json:"file"`
		Line        int    `json:"line,omitempty"`
		Description string `json:"description"`
	}
	tour := struct {
		Schema string `json:"$schema"`
		Title  string `json:"title"`
		Ref    string `json:"ref"`
		Steps  []step `json:"steps"`
	}{Schema: "https://aka.ms/codetour-schema", Title: fmt.Sprintf("reviewtour %s#%d", t.Repo, t.Number), Ref: t.HeadSHA}
	for _, l := range t.Layers {
		for _, f := range l.Files {
			if f.Status == "removed" {
				continue
			}
			line := 1
			if len(f.Hunks) > 0 {
				line = f.Hunks[0].NewStart
			}
			tour.Steps = append(tour.Steps, step{File: f.Path, Line: line, Description: fmt.Sprintf("%s · %s (%s)\n\n%s", l.ID, l.Title, l.Risk, l.Prompt)})
		}
	}
	return json.MarshalIndent(tour, "", "  ")
}

// RDJSONL renders reviewdog's line-delimited diagnostics for the findings that have a
// location: hidden content per file, and files in protected layers. Claims have no line
// and are not emitted here.
func RDJSONL(t *model.Tour) []byte {
	type pos struct {
		Line int `json:"line"`
	}
	type rng struct {
		Start pos `json:"start"`
	}
	type loc struct {
		Path  string `json:"path"`
		Range rng    `json:"range"`
	}
	type diag struct {
		Message  string `json:"message"`
		Location loc    `json:"location"`
		Severity string `json:"severity"`
		Source   struct {
			Name string `json:"name"`
		} `json:"source"`
	}
	var b strings.Builder
	emit := func(path string, line int, sev, msg string) {
		var d diag
		d.Message, d.Severity = msg, sev
		d.Location = loc{Path: path, Range: rng{Start: pos{Line: line}}}
		d.Source.Name = "reviewtour"
		raw, _ := json.Marshal(d)
		b.Write(raw)
		b.WriteByte('\n')
	}
	for _, h := range t.Hidden {
		if h.Where != "body" {
			emit(h.Where, 1, "WARNING", "hidden content: "+h.Kind+", "+h.Detail)
		}
	}
	for _, l := range t.Layers {
		if l.Risk != model.RiskProtected {
			continue
		}
		for _, f := range l.Files {
			line := 1
			if len(f.Hunks) > 0 {
				line = f.Hunks[0].NewStart
			}
			emit(f.Path, line, "INFO", "protected tier: "+strings.Join(l.RiskWhy, "; ")+". A human reads this whatever the evidence.")
		}
	}
	return []byte(b.String())
}

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

func cell(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ")
}
