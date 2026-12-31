// Package layer builds the reading order. The order is deterministic: contracts and
// migrations first (they define what the code must do), then code grouped by package,
// then tests, then configuration, then documentation. An author-written manifest, when
// present, replaces the generated grouping but is validated against the diff: a manifest
// may order the change, it may not hide part of it.
package layer

import (
	"encoding/json"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/risk"
)

// Kinds in reading order.
var kindOrder = []string{"contract", "code", "test", "config", "docs", "unassigned"}

var (
	contractRe = regexp.MustCompile(`(?i)(openapi|swagger|\.proto$|\.graphql$|(^|/)(migrations?|schema|schemas)(/|\.|_|-)|\.sql$|(^|/)api/.*\.(ya?ml|json)$)`)
	testRe     = regexp.MustCompile(`(?i)(_test\.go$|(^|/)tests?/|(^|/)test_[^/]*\.py$|_test\.py$|\.spec\.[jt]sx?$|\.test\.[jt]sx?$|(^|/)__tests__/|(^|/)spec/|(^|/)testdata/|(^|/)fixtures?/|(^|/)golden/)`)
	configRe   = regexp.MustCompile(`(?i)(\.(ya?ml|toml|ini|cfg|env)$|(^|/)\.github/|(^|/)\.circleci/|(^|/)Dockerfile|(^|/)Makefile|(^|/)(go\.mod|go\.sum|package\.json|package-lock\.json|yarn\.lock|pnpm-lock\.yaml|requirements[^/]*\.txt|poetry\.lock|pyproject\.toml|Cargo\.(toml|lock)|Gemfile(\.lock)?)$)`)
	docsRe     = regexp.MustCompile(`(?i)(\.(md|rst|txt|adoc)$|(^|/)(docs?|doc)/|(^|/)(CHANGELOG|LICENSE|NOTICE|CODEOWNERS))`)
)

// Prompts are the one-line focus per kind. A short, specific instruction raised defect
// detection about eightfold in a 150-person experiment where checklists added nothing.
var prompts = map[string]string{
	"contract":   "Does the new shape match what callers already send, and who runs this first?",
	"code":       "Where does this read or write, and what happens on the empty, nil and repeated case?",
	"test":       "Would each test fail on the base branch without the change?",
	"config":     "What runs differently in production after this, and who can now do what?",
	"docs":       "Does the text match the code in the layers above, not the intent?",
	"unassigned": "These files are in the diff but not in the author's reading order. Why?",
}

var whys = map[string]string{
	"contract":   "Contracts and schemas define what the code below must do; read them first.",
	"code":       "Implementation, grouped by package.",
	"test":       "Tests come after the code they claim to cover.",
	"config":     "Build, dependency and deployment changes alter what runs, not how it reads.",
	"docs":       "Prose is checked against the code, so it comes last.",
	"unassigned": "Files the manifest did not place.",
}

// Kind classifies one path.
func Kind(p string) string {
	switch {
	case testRe.MatchString(p):
		return "test"
	case contractRe.MatchString(p):
		return "contract"
	case docsRe.MatchString(p):
		return "docs"
	case configRe.MatchString(p):
		return "config"
	default:
		return "code"
	}
}

// Manifest is the author's reading order. It is data, not configuration: a manifest can
// say what to read first, nothing else.
type Manifest struct {
	Title   string          `json:"title"` // plain-language title for the page
	Summary string          `json:"summary"`
	Layers  []ManifestLayer `json:"layers"`
}

// ManifestLayer names files by exact path or by glob (path.Match syntax, "**" not supported).
type ManifestLayer struct {
	Title    string         `json:"title"`
	Why      string         `json:"why"`
	Question string         `json:"question"` // replaces the generic focus line
	Steps    []string       `json:"steps"`    // pseudo-code; leading spaces are kept as indentation
	Files    []string       `json:"files"`
	Found    []model.Lookup `json:"found,omitempty"` // only the local app sets this
}

// Generate builds the reading order without a manifest.
func Generate(files []model.FileChange, rules *risk.Rules) []model.Layer {
	groups := map[string][]model.FileChange{} // key: kind + "\x00" + package
	for _, f := range files {
		if rules.Generated(f.Path) {
			continue
		}
		k := Kind(f.Path)
		key := k + "\x00" + pkg(f.Path, k)
		groups[key] = append(groups[key], f)
	}
	keys := make([]string, 0, len(groups))
	for k := range groups {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		ki, pi, _ := strings.Cut(keys[i], "\x00")
		kj, pj, _ := strings.Cut(keys[j], "\x00")
		if ki != kj {
			return kindIndex(ki) < kindIndex(kj)
		}
		return pi < pj
	})
	var out []model.Layer
	for i, key := range keys {
		k, p, _ := strings.Cut(key, "\x00")
		fs := groups[key]
		sort.Slice(fs, func(a, b int) bool { return fs[a].Path < fs[b].Path })
		title := strings.ToUpper(k[:1]) + k[1:]
		if p != "" {
			title += ": " + p
		}
		out = append(out, finish(model.Layer{ID: fmt.Sprintf("L%d", i+1), Title: title, Kind: k, Why: whys[k], Prompt: prompts[k], Files: fs}, rules))
	}
	return out
}

// FromManifest applies an author's order. Files the manifest does not place go into a final
// "unassigned" layer, and the returned problems name any manifest entry that matched nothing
// in the diff. A manifest that matches nothing at all is rejected.
func FromManifest(m Manifest, files []model.FileChange, rules *risk.Rules) ([]model.Layer, []string, error) {
	placed := map[string]int{} // path -> manifest layer index
	rank := map[string]int{}   // path -> position of the entry that placed it, so files keep the listed order
	var problems []string
	// Exact paths first, across every layer, so a glob in an earlier layer cannot take a
	// file a later layer names outright.
	for pass := 0; pass < 2; pass++ {
		for li, ml := range m.Layers {
			for pi, pat := range ml.Files {
				isGlob := strings.ContainsAny(pat, "*?[") || strings.HasSuffix(pat, "/")
				if (pass == 0) == isGlob {
					continue
				}
				hit := false
				for _, f := range files {
					if _, done := placed[f.Path]; done || rules.Generated(f.Path) {
						continue
					}
					if f.Path == pat || (isGlob && globMatch(pat, f.Path)) {
						placed[f.Path], rank[f.Path] = li, pi
						hit = true
					}
				}
				if !hit {
					problems = append(problems, fmt.Sprintf("manifest layer %q: %q matches no file in the diff", ml.Title, pat))
				}
			}
		}
	}
	var out []model.Layer
	for li, ml := range m.Layers {
		var fs []model.FileChange
		for _, f := range files {
			if idx, ok := placed[f.Path]; ok && idx == li {
				fs = append(fs, f)
			}
		}
		if len(fs) == 0 {
			continue
		}
		sort.SliceStable(fs, func(a, b int) bool { return rank[fs[a].Path] < rank[fs[b].Path] })
		k := majorityKind(fs)
		why := ml.Why
		if why == "" {
			why = whys[k]
		}
		question := ml.Question
		if question == "" {
			question = prompts[k]
		}
		out = append(out, finish(model.Layer{Title: ml.Title, Kind: k, Why: why, Prompt: question, Steps: ml.Steps, Found: ml.Found, Files: fs}, rules))
	}
	if len(out) == 0 {
		return nil, problems, fmt.Errorf("manifest places no file from the diff")
	}
	var rest []model.FileChange
	for _, f := range files {
		if _, ok := placed[f.Path]; !ok && !rules.Generated(f.Path) {
			rest = append(rest, f)
		}
	}
	if len(rest) > 0 {
		out = append(out, finish(model.Layer{Title: "Unassigned by the manifest", Kind: "unassigned", Why: whys["unassigned"], Prompt: prompts["unassigned"], Files: rest}, rules))
	}
	for i := range out {
		out[i].ID = fmt.Sprintf("L%d", i+1)
	}
	return out, problems, nil
}

// ParseManifestFromBody finds a ```reviewtour fenced block in the PR body.
func ParseManifestFromBody(body string) (Manifest, bool, error) {
	const fence = "```reviewtour"
	i := strings.Index(body, fence)
	if i < 0 {
		return Manifest{}, false, nil
	}
	rest := body[i+len(fence):]
	j := strings.Index(rest, "```")
	if j < 0 {
		return Manifest{}, true, fmt.Errorf("reviewtour block in the PR body is not closed")
	}
	var m Manifest
	if err := json.Unmarshal([]byte(strings.TrimSpace(rest[:j])), &m); err != nil {
		return Manifest{}, true, fmt.Errorf("reviewtour block in the PR body is not valid JSON: %w", err)
	}
	return m, true, nil
}

func finish(l model.Layer, rules *risk.Rules) model.Layer {
	l.Risk, l.RiskWhy = rules.Tier(l.Files)
	return l
}

func pkg(p, kind string) string {
	dir := path.Dir(p)
	if dir == "." {
		return ""
	}
	parts := strings.Split(dir, "/")
	if len(parts) > 2 {
		parts = parts[:2] // one layer per service or top-level package; deeper paths are read inside it
	}
	return strings.Join(parts, "/")
}

func kindIndex(k string) int {
	for i, x := range kindOrder {
		if x == k {
			return i
		}
	}
	return len(kindOrder)
}

func majorityKind(fs []model.FileChange) string {
	count := map[string]int{}
	for _, f := range fs {
		count[Kind(f.Path)]++
	}
	best, n := "code", -1
	for _, k := range kindOrder {
		if count[k] > n {
			best, n = k, count[k]
		}
	}
	return best
}

func globMatch(pat, p string) bool {
	if strings.HasSuffix(pat, "/") {
		return strings.HasPrefix(p, pat)
	}
	ok, err := path.Match(pat, p)
	return err == nil && ok
}
