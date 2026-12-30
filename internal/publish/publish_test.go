package publish

import (
	"strings"
	"testing"

	"github.com/kunalarneja/reviewtour/internal/model"
)

func TestBodyOrdersDissentFirstAndCarriesNotChecked(t *testing.T) {
	tour := &model.Tour{
		Claims:     []model.Claim{{ID: "C1", Status: model.Asserted, Text: "returns 429"}},
		Layers:     []model.Layer{{ID: "L1", Risk: model.RiskProtected, Title: "Schema"}},
		NotChecked: []string{"reviewtour ran no tests"},
	}
	d := &model.Decisions{HeadSHA: "abcdef0123456789", Items: []model.Decision{
		{Target: "layer:L1", Verdict: "agree"},
		{Target: "claim:C1", Verdict: "dissent", Note: "no test for the header"},
	}}
	body := Body(d, tour)
	if strings.Index(body, "Dissent") > strings.Index(body, "Agree") {
		t.Fatalf("dissent must come first:\n%s", body)
	}
	for _, want := range []string{"C1 (asserted): returns 429 — no test for the header", "L1 (protected): Schema", "reviewtour ran no tests"} {
		if !strings.Contains(body, want) {
			t.Errorf("body lacks %q:\n%s", want, body)
		}
	}
}

func TestPendingRefusesAStaleHead(t *testing.T) {
	d := &model.Decisions{Repo: "acme/api", Number: 1, HeadSHA: "aaaaaaaaa1"}
	if _, err := Pending(d, "x", "bbbbbbbbb2"); err == nil || !strings.Contains(err.Error(), "head is now") {
		t.Fatalf("expected a stale-head refusal, got %v", err)
	}
}
