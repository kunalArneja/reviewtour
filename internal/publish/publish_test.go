package publish

import (
	"strings"
	"testing"

	"github.com/kunalarneja/reviewtour/internal/model"
)

func sample() (*model.Tour, *model.Decisions) {
	t := &model.Tour{Repo: "acme/api", Number: 1, HeadSHA: "abcdef0123456789",
		Layers:     []model.Layer{{ID: "L1", Title: "Schema"}, {ID: "L2", Title: "Endpoint"}, {ID: "L3", Title: "Docs"}, {ID: "L4", Title: "Already in #0", StackedOn: "acme/api#0"}},
		NotChecked: []string{"no tests were run"}}
	d := &model.Decisions{Repo: "acme/api", Number: 1, HeadSHA: "abcdef0123456789", Items: []model.Decision{
		{Target: "layer:L1", Title: "Schema", Verdict: "agree"},
		{Target: "layer:L2", Title: "Endpoint", Verdict: "dissent", Note: "no test for the header"},
		{Target: "line:a.go:7", Verdict: "comment", Note: "why \"here\"?\n", Path: "a.go", Line: 7},
	}}
	return t, d
}

func TestBodyUsesThePagesWordsAndListsSkippedSteps(t *testing.T) {
	tour, d := sample()
	want := "Reviewed at commit `abcdef012`.\n\n**Problem**\n- Endpoint: no test for the header\n\n**Looks right**\n- Schema\n\n**Not reviewed**\n- Docs\n\n<details><summary>What the review tool didn't check</summary>\n\n- no tests were run\n\n</details>\n"
	if got := Body(d, tour); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestCheckRefusesARebuiltTour(t *testing.T) {
	tour, d := sample()
	if err := Check(d, tour); err != nil {
		t.Fatal(err)
	}
	tour.Layers[0].Title, tour.Layers[1].Title = "Endpoint", "Schema"
	if err := Check(d, tour); err == nil || !strings.Contains(err.Error(), "rebuilt after you decided") {
		t.Fatalf("steps in a new order must be refused, got %v", err)
	}
	d.Items[0].Title, d.Items[1].Title = "", "" // an older export
	if err := Check(d, tour); err != nil {
		t.Fatalf("older exports have no titles and still work: %v", err)
	}
}

func TestFreshRefusesANewCommit(t *testing.T) {
	_, d := sample()
	if Fresh(d, d.HeadSHA) != nil || Fresh(d, "bbbbbbbbbb") == nil {
		t.Fatal("only the reviewed commit is fresh")
	}
}

func TestReviewInputIsADraftUnlessAskedAndNeverApproves(t *testing.T) {
	_, d := sample()
	in := reviewInput(d, "b", false)
	if _, ok := in["event"]; ok {
		t.Fatal("no event means a draft")
	}
	if th := in["threads"].([]map[string]any); len(th) != 1 || th[0]["line"] != 7 || th[0]["path"] != "a.go" {
		t.Fatalf("line comment lost: %v", in["threads"])
	}
	if reviewInput(d, "b", true)["event"] != "COMMENT" {
		t.Fatal("posting is always a plain comment")
	}
}
