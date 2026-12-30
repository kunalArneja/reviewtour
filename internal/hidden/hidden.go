// Package hidden finds content a reviewer cannot see in a rendered page: HTML comments,
// zero-width and bidirectional characters, Unicode tag characters, and long base64 runs.
// Any of these in a PR body or patch is a reason to read the raw text before trusting it.
package hidden

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
)

var (
	htmlComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	base64Run   = regexp.MustCompile(`[A-Za-z0-9+/]{200,}={0,2}`)
)

// Scan returns one finding per kind per location, with a short detail.
func Scan(where, text string) []model.Finding {
	var out []model.Finding
	if m := htmlComment.FindAllString(text, -1); len(m) > 0 {
		out = append(out, model.Finding{Where: where, Kind: "html-comment", Detail: fmt.Sprintf("%d HTML comment(s); first: %s", len(m), clip(m[0], 80))})
	}
	var zero, bidi, tags int
	for _, r := range text {
		switch {
		case r == 0x200B || r == 0x200C || r == 0x200D || r == 0x2060 || r == 0xFEFF || r == 0x00AD:
			zero++
		case (r >= 0x202A && r <= 0x202E) || (r >= 0x2066 && r <= 0x2069) || r == 0x200E || r == 0x200F:
			bidi++
		case r >= 0xE0000 && r <= 0xE007F:
			tags++
		}
	}
	if zero > 0 {
		out = append(out, model.Finding{Where: where, Kind: "zero-width", Detail: fmt.Sprintf("%d zero-width or soft-hyphen character(s)", zero)})
	}
	if bidi > 0 {
		out = append(out, model.Finding{Where: where, Kind: "bidi", Detail: fmt.Sprintf("%d bidirectional control character(s); text may read differently from how it is stored", bidi)})
	}
	if tags > 0 {
		out = append(out, model.Finding{Where: where, Kind: "unicode-tag", Detail: fmt.Sprintf("%d Unicode tag character(s): invisible text that a model can read", tags)})
	}
	if m := base64Run.FindAllString(text, -1); len(m) > 0 {
		out = append(out, model.Finding{Where: where, Kind: "base64-blob", Detail: fmt.Sprintf("%d run(s) of 200+ base64-like characters", len(m))})
	}
	return out
}

func clip(s string, n int) string {
	s = strings.ReplaceAll(s, "\n", " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}
