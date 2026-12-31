// Package render writes the review record in the formats a reviewer and their tools read.
// The HTML page is self-contained: no network, a strict CSP, every string escaped by
// html/template. It shows one step at a time: what the change does, then each layer beside
// its explanation and one decision, then what nobody checked, then the review to export.
// Reviewer state lives in localStorage under the head SHA.
package render

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"html/template"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
)

//go:embed page.html
var page string

// row is one line of a rendered diff. New is the line number in the new file, 0 when the
// line does not exist there.
type row struct {
	Class string
	New   int
	Sign  string
	Text  string
}

type fileView struct {
	model.FileChange
	Rows []row
	Test bool
	Open bool
}

type stepView struct {
	model.Layer
	Views     []fileView
	ClaimList []model.Claim
	Lines     int
}

type pageView struct {
	*model.Tour
	Steps    []stepView
	Loose    []model.Claim
	ToReview int // steps that need a decision
	OwnFiles int
	OwnLines int
	Stacked  *stepView
	Passed   int
	Failed   []model.Check
	Running  []model.Check
	Meta     map[string]any
	App      *App
}

// App is set when the local app serves the page: work is saved to it and sent from it.
type App struct {
	API    string          `json:"api"`
	Saved  json.RawMessage `json:"saved"`
	Posted string          `json:"posted"`
}

// HTML renders the page as a file that needs nothing else.
func HTML(t *model.Tour) ([]byte, error) { return renderPage(view(t)) }

// Served renders the page for the local app.
func Served(t *model.Tour, app App) ([]byte, error) {
	if !json.Valid(app.Saved) {
		app.Saved = json.RawMessage("null")
	}
	v := view(t)
	v.App = &app
	return renderPage(v)
}

func renderPage(v pageView) ([]byte, error) {
	tpl, err := template.New("page").Funcs(template.FuncMap{
		"inc":    func(i int) int { return i + 1 },
		"base":   func(p string) string { return p[strings.LastIndex(p, "/")+1:] },
		"dir":    func(p string) string { return p[:strings.LastIndex(p, "/")+1] },
		"risk":   riskLabel,
		"status": statusLabel,
	}).Parse(page)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, v); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func view(t *model.Tour) pageView {
	v := pageView{Tour: t}
	claim := map[string]model.Claim{}
	for _, c := range t.Claims {
		claim[c.ID] = c
	}
	shape := fnv.New64a() // decisions must not carry over to a differently cut tour of the same head
	for _, l := range t.Layers {
		l.Found = append([]model.Lookup(nil), l.Found...)
		for i := range l.Found {
			code := strings.Split(visible(l.Found[i].Code), "\n")
			for k := range code {
				code[k] = fmt.Sprintf("%5d  %s", l.Found[i].From+k, code[k])
			}
			l.Found[i].Code = strings.Join(code, "\n")
		}
		s := stepView{Layer: l}
		for _, id := range l.Claims {
			s.ClaimList = append(s.ClaimList, claim[id])
		}
		for _, f := range l.Files {
			fv := fileView{FileChange: f, Rows: rows(f.Patch), Test: layer.Kind(f.Path) == "test"}
			fv.Open = !fv.Test && l.StackedOn == "" && len(fv.Rows) <= 160
			s.Views = append(s.Views, fv)
			s.Lines += f.Additions + f.Deletions
			fmt.Fprintf(shape, "%s|%s\n", l.ID, f.Path)
		}
		v.Steps = append(v.Steps, s)
		if l.StackedOn != "" {
			v.Stacked = &v.Steps[len(v.Steps)-1]
			continue
		}
		v.ToReview++
		v.OwnFiles += len(l.Files)
		v.OwnLines += s.Lines
	}
	for _, id := range t.LooseClaims {
		v.Loose = append(v.Loose, claim[id])
	}
	for _, c := range t.Checks {
		switch {
		case c.Status != "completed":
			v.Running = append(v.Running, c)
		case c.Conclusion == "success" || c.Conclusion == "skipped" || c.Conclusion == "neutral":
			v.Passed++
		default:
			v.Failed = append(v.Failed, c)
		}
	}
	v.Meta = map[string]any{"repo": t.Repo, "number": t.Number, "head_sha": t.HeadSHA, "shape": fmt.Sprintf("%x", shape.Sum64())}
	return v
}

func rows(patch string) []row {
	if patch == "" {
		return nil
	}
	var out []row
	n := 0
	for _, line := range strings.Split(strings.TrimRight(patch, "\n"), "\n") {
		if m := hunkStart(line); m > 0 || strings.HasPrefix(line, "@@") {
			n = m
			_, after, _ := strings.Cut(strings.TrimPrefix(line, "@@"), "@@")
			out = append(out, row{Class: "hunk", Text: visible(strings.TrimSpace(after))})
			continue
		}
		r := row{Sign: " ", Text: line}
		if line != "" {
			r.Sign, r.Text = line[:1], line[1:]
		}
		switch r.Sign {
		case "+":
			r.Class, r.New = "add", n
			n++
		case "-":
			r.Class = "del"
		case " ":
			r.New = n
			n++
		default: // "\ No newline at end of file", or the truncation note
			r = row{Class: "hunk", Text: line}
		}
		r.Text = visible(r.Text)
		out = append(out, r)
	}
	return out
}

func hunkStart(line string) int {
	var oldPart string
	var n int
	if _, err := fmt.Sscanf(line, "@@ %s +%d", &oldPart, &n); err != nil {
		return 0
	}
	return n
}

// visible spells out characters that would hide or reorder code on screen.
func visible(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0x200B && r <= 0x200F, r >= 0x202A && r <= 0x202E, r >= 0x2060 && r <= 0x2069, r == 0xFEFF, r == 0x00AD, r >= 0xE0000 && r <= 0xE007F:
			fmt.Fprintf(&b, "⟨U+%04X⟩", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func riskLabel(r string) string {
	switch r {
	case model.RiskProtected:
		return "Read closely"
	case model.RiskCosmetic:
		return "Skim"
	}
	return "Normal"
}

func statusLabel(s string) string {
	switch s {
	case model.Proven:
		return "checks passed"
	case model.Unverifiable:
		return "no test can show this"
	}
	return "not verified"
}
