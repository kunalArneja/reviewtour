// Package claims turns the PR description into checkable statements and tags each one.
// A claim is "proven" only when executed evidence supports it: a named test that the diff
// adds or changes and that the head's checks ran green, or a green check it names.
// "Asserted" means nothing found either way; it is not "wrong". "Unverifiable" marks the
// statements no test can establish, which can only be not contradicted.
package claims

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
)

var (
	bullet         = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])\s+(.*)$`)
	heading        = regexp.MustCompile(`^\s*#{1,6}\s`)
	fenceLine      = regexp.MustCompile("^\\s*```")
	testIdent      = regexp.MustCompile(`\b(Test[A-Z]\w+|test_\w+|it\(\s*['"][^'"]+['"])`)
	ticketOrURL    = regexp.MustCompile(`https?://\S+`)
	unverifiableRe = regexp.MustCompile(`(?i)\b(no (behaviou?r|functional|user[- ]facing|visible) change|backwards?[- ]compatible|refactor(ing)? only|pure refactor|should (work|be fine|not affect)|no impact|safe to (merge|deploy)|drop[- ]in replacement|cosmetic only|no-op)\b`)
	testsPassRe    = regexp.MustCompile(`(?i)\b(all )?(tests?|ci|checks?|build|lint(ers?)?|pipeline)\b.*\b(pass(es|ed|ing)?|green|succeed(s|ed)?|clean)\b|\bgreen (ci|build)\b`)
)

var (
	mdLink      = regexp.MustCompile(`\[([^\]]*)\]\([^)]*\)`)
	boldLabel   = regexp.MustCompile(`^\*\*[^*]+\*\*[.:]?$`)
	attribution = regexp.MustCompile(`(?i)(generated with|co-authored-by|signed-off-by)`)
	codeIdent   = regexp.MustCompile("`([A-Za-z_][A-Za-z0-9_./:-]{2,})`")
)

// Extract splits the body into candidate claims: bullet items and sentences of ordinary
// paragraphs, skipping headings, fenced code, link-only lines and HTML comments.
func Extract(body string) []string {
	body = regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(body, " ")
	var out []string
	inFence := false
	for _, line := range strings.Split(body, "\n") {
		if fenceLine.MatchString(line) {
			inFence = !inFence
			continue
		}
		if inFence || heading.MatchString(line) || strings.TrimSpace(line) == "" {
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(line), "|") { // table row
			continue
		}
		text := line
		if m := bullet.FindStringSubmatch(line); m != nil {
			text = m[1]
		}
		text = mdLink.ReplaceAllString(text, "$1")
		if boldLabel.MatchString(strings.TrimSpace(text)) || attribution.MatchString(text) {
			continue
		}
		for _, s := range splitSentences(text) {
			s = strings.TrimSpace(ticketOrURL.ReplaceAllString(s, ""))
			s = strings.Trim(s, " .:;")
			if len(s) < 12 || len(strings.Fields(s)) < 3 {
				continue
			}
			out = append(out, s)
		}
	}
	if len(out) > 40 {
		out = out[:40]
	}
	return out
}

// Tag classifies each claim against the diff and the head's checks.
func Tag(texts []string, files []model.FileChange, checks []model.Check) []model.Claim {
	added := addedTests(files)
	index := identIndex(files)
	green := map[string]model.Check{}
	allGreen := len(checks) > 0
	for _, c := range checks {
		if c.Conclusion == "success" {
			green[strings.ToLower(c.Name)] = c
		} else {
			allGreen = false
		}
	}
	var out []model.Claim
	for i, t := range texts {
		c := model.Claim{ID: fmt.Sprintf("C%d", i+1), Text: t}
		switch {
		case unverifiableRe.MatchString(t):
			c.Status = model.Unverifiable
			c.Reason = "A statement of this shape cannot be proven by a test; it can only be not contradicted."
		default:
			var ev []model.Evidence
			for _, id := range testIdent.FindAllString(t, -1) {
				if p, ok := added[id]; ok {
					ev = append(ev, model.Evidence{Kind: "test", Ref: id, Result: "added or changed in " + p})
				}
			}
			for name, chk := range green {
				if name == "" || generic[name] {
					continue // "test", "build", "lint", "ci" are words first; the tests-pass rule covers them
				}
				if namesToken(t, name) {
					ev = append(ev, model.Evidence{Kind: "check", Ref: chk.Name, URL: chk.URL, Result: "success"})
				}
			}
			if testsPassRe.MatchString(t) {
				if allGreen {
					for _, chk := range checks {
						ev = append(ev, model.Evidence{Kind: "check", Ref: chk.Name, URL: chk.URL, Result: chk.Conclusion})
					}
				} else {
					c.Reason = "Says the checks pass, but not every check on the head commit concluded success."
				}
			}
			ev = dedupe(ev)
			var located []model.Evidence
			for _, m := range codeIdent.FindAllStringSubmatch(t, -1) {
				if trivial[strings.ToLower(m[1])] || len(m[1]) < 4 {
					continue
				}
				if p, ok := index[m[1]]; ok {
					located = append(located, model.Evidence{Kind: "file", Ref: p, Result: "names `" + m[1] + "`, which the diff touches"})
				}
			}
			located = dedupe(located)
			if len(ev) > 0 {
				// A named test proves something only if the checks that run it are green.
				if hasTest(ev) && !allGreen {
					c.Status = model.Asserted
					c.Reason = "Names a test the diff touches, but the head's checks are not all green, so the test is not known to have passed."
				} else {
					c.Status = model.Proven
					c.Reason = "Executed evidence found on the head commit."
				}
				c.Evidence = append(ev, located...)
			} else {
				c.Status = model.Asserted
				c.Evidence = located
				if c.Reason == "" {
					if len(located) > 0 {
						c.Reason = "Nothing executed supports or contradicts this; the code it names is in the diff, so read it there."
					} else {
						c.Reason = "No test, check or run on the head commit supports or contradicts this."
					}
				}
			}
		}
		out = append(out, c)
	}
	return out
}

func hasTest(ev []model.Evidence) bool {
	for _, e := range ev {
		if e.Kind == "test" {
			return true
		}
	}
	return false
}

// addedTests maps test identifiers that appear on added lines to the file that holds them.
func addedTests(files []model.FileChange) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		if layer.Kind(f.Path) != "test" {
			continue // a test name in a doc or a comment is a mention, not a test
		}
		for _, line := range strings.Split(f.Patch, "\n") {
			if !strings.HasPrefix(line, "+") {
				continue
			}
			for _, id := range testIdent.FindAllString(line, -1) {
				out[id] = f.Path
			}
		}
	}
	return out
}

func splitSentences(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if (s[i] == '.' || s[i] == '!' || s[i] == '?') && i+1 < len(s) && s[i+1] == ' ' {
			out = append(out, s[start:i+1])
			start = i + 2
		}
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

// Summary counts by status, for the header line.
func Summary(cs []model.Claim) string {
	n := map[string]int{}
	for _, c := range cs {
		n[c.Status]++
	}
	keys := []string{model.Proven, model.Asserted, model.Unverifiable}
	parts := make([]string, 0, 3)
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%d %s", n[k], k))
	}
	return strings.Join(parts, ", ")
}

func dedupe(ev []model.Evidence) []model.Evidence {
	seen := map[string]bool{}
	out := ev[:0]
	for _, e := range ev {
		k := e.Kind + "\x00" + e.Ref
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, e)
	}
	return out
}

// identIndex maps identifiers that appear on changed lines to the first file holding them.
func identIndex(files []model.FileChange) map[string]string {
	out := map[string]string{}
	for _, f := range files {
		for _, line := range strings.Split(f.Patch, "\n") {
			if !strings.HasPrefix(line, "+") && !strings.HasPrefix(line, "-") {
				continue
			}
			for _, w := range identWords.FindAllString(line, -1) {
				if _, seen := out[w]; !seen && len(w) > 2 {
					out[w] = f.Path
				}
			}
		}
		base := f.Path[strings.LastIndex(f.Path, "/")+1:]
		out[base] = f.Path
		out[f.Path] = f.Path
	}
	return out
}

var identWords = regexp.MustCompile(`[A-Za-z_][A-Za-z0-9_]{2,}`)

// trivial identifiers say nothing about where a claim lives.
var trivial = map[string]bool{"true": true, "false": true, "nil": true, "null": true, "none": true, "self": true, "this": true, "return": true, "error": true, "string": true, "int": true, "bool": true, "main": true, "test": true, "tests": true}

var generic = map[string]bool{"test": true, "tests": true, "build": true, "lint": true, "ci": true, "check": true, "checks": true, "deploy": true}

// namesToken says whether text contains name as a whole token (case-insensitive), so a
// check called "test" does not match inside "TestTokenRateLimit".
func namesToken(text, name string) bool {
	re, err := regexp.Compile(`(?i)(^|[^A-Za-z0-9_])` + regexp.QuoteMeta(name) + `($|[^A-Za-z0-9_])`)
	return err == nil && re.MatchString(text)
}

// Place puts each claim on the step whose changed lines name most of the code the claim names,
// counting a name less the more steps it appears in. It sets Layer.Claims and returns the IDs
// of claims that name no code in any step. Stacked layers are skipped: they are not this PR's.
func Place(cs []model.Claim, layers []model.Layer) []string {
	words := make([]map[string]bool, len(layers))
	spread := map[string]int{}
	for i, l := range layers {
		words[i] = map[string]bool{}
		if l.StackedOn != "" {
			continue
		}
		for w := range identIndex(l.Files) {
			words[i][w] = true
			spread[w]++
		}
	}
	var loose []string
	for _, c := range cs {
		best, bestScore := -1, 0.0
		for i := range layers {
			score := 0.0
			for w := range namedCode(c.Text) {
				if words[i][w] {
					score += 1 / float64(spread[w])
				}
			}
			if score > bestScore {
				best, bestScore = i, score
			}
		}
		if best < 0 {
			loose = append(loose, c.ID)
			continue
		}
		layers[best].Claims = append(layers[best].Claims, c.ID)
	}
	return loose
}

var codeSpan = regexp.MustCompile("`([^`]+)`")

// namedCode is the set of identifiers inside a claim's backticks.
func namedCode(text string) map[string]bool {
	out := map[string]bool{}
	for _, m := range codeSpan.FindAllStringSubmatch(text, -1) {
		for _, w := range identWords.FindAllString(m[1], -1) {
			if len(w) >= 4 && !trivial[strings.ToLower(w)] {
				out[w] = true
			}
		}
	}
	return out
}
