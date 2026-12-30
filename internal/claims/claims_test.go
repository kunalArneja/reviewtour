package claims

import (
	"strings"
	"testing"

	"github.com/kunalarneja/reviewtour/internal/model"
)

func TestExtractDropsLabelsLinksAndAttribution(t *testing.T) {
	body := "## Summary\n\n**What this PR adds**\n\n- Adds a limiter; see [the design](https://example.test/d) for details.\n- `Allow` returns false over the limit.\n\n🤖 Generated with [Claude Code](https://claude.com/claude-code)\n"
	got := Extract(body)
	joined := strings.Join(got, "\n")
	if strings.Contains(joined, "What this PR adds") || strings.Contains(joined, "Generated with") || strings.Contains(joined, "](") {
		t.Fatalf("noise survived extraction: %q", got)
	}
	if !strings.Contains(joined, "see the design for details") {
		t.Fatalf("markdown link should keep its text: %q", got)
	}
}

func TestTagLocatesNamedCodeWithoutProvingIt(t *testing.T) {
	files := []model.FileChange{{Path: "internal/auth/limiter.go", Patch: "@@ -0,0 +1,2 @@\n+func (l *Limiter) Allow(subject string) bool {\n+\treturn count(subject) < l.max\n"}}
	cs := Tag([]string{"`Allow` returns false over the limit"}, files, nil)
	if len(cs) != 1 || cs[0].Status != model.Asserted {
		t.Fatalf("named code is located, not proven: %+v", cs)
	}
	if len(cs[0].Evidence) != 1 || cs[0].Evidence[0].Kind != "file" || cs[0].Evidence[0].Ref != "internal/auth/limiter.go" {
		t.Fatalf("expected a file pointer: %+v", cs[0].Evidence)
	}
}
