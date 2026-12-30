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

func TestTestNamesInDocsAreNotEvidence(t *testing.T) {
	files := []model.FileChange{
		{Path: "docs/review.md", Patch: "@@ -0,0 +1 @@\n+Covered by TestTokenRateLimit.\n"},
		{Path: "internal/auth/limiter_test.go", Patch: "@@ -0,0 +1 @\n+func TestOther(t *testing.T) {}\n"},
	}
	green := []model.Check{{Name: "test", Status: "completed", Conclusion: "success"}}
	cs := Tag([]string{"TestTokenRateLimit covers the limit", "TestOther covers the rest", "The `true` flag is set"}, files, green)
	if cs[0].Status != model.Asserted {
		t.Fatalf("a test name in a doc must not prove: %+v", cs[0])
	}
	if cs[1].Status != model.Proven {
		t.Fatalf("a test in a test file with green checks proves: %+v", cs[1])
	}
	if len(cs[2].Evidence) != 0 {
		t.Fatalf("trivial identifiers must not locate: %+v", cs[2].Evidence)
	}
}

func TestPlacePutsAClaimWhereItsCodeIs(t *testing.T) {
	layers := []model.Layer{
		{ID: "L1", Files: []model.FileChange{{Path: "a.go", Patch: "+func loadPlan() { shared() }"}}},
		{ID: "L2", Files: []model.FileChange{{Path: "b.go", Patch: "+func pickArm() { shared() }"}}},
		{ID: "L3", StackedOn: "o/r#1", Files: []model.FileChange{{Path: "c.go", Patch: "+func elsewhere() {}"}}},
	}
	loose := Place([]model.Claim{{ID: "C1", Text: "`pickArm` uses `shared`"}, {ID: "C2", Text: "It is fast"}, {ID: "C3", Text: "`elsewhere` works"}}, layers)
	if len(layers[1].Claims) != 1 || layers[1].Claims[0] != "C1" || len(layers[0].Claims) != 0 {
		t.Fatalf("placed wrongly: %+v", layers)
	}
	if strings.Join(loose, ",") != "C2,C3" {
		t.Fatalf("loose %v", loose)
	}
}
