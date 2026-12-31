// Package publish turns a reviewer's decisions into a GitHub review under their own gh
// login. By default the review is a draft only they can see. It never approves or blocks a
// PR, and it refuses decisions made against a different commit or a differently cut tour.
package publish

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
)

// Load reads a decisions file.
func Load(path string) (*model.Decisions, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var d model.Decisions
	if err := json.Unmarshal(b, &d); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if d.Repo == "" || d.Number == 0 || d.HeadSHA == "" {
		return nil, fmt.Errorf("%s: repo, number and head_sha are required", path)
	}
	return &d, nil
}

// Check refuses decisions that do not belong to this tour. Step IDs are positions, so the
// title recorded with each decision must still be the title of that step.
func Check(d *model.Decisions, t *model.Tour) error {
	if d.Repo != t.Repo || d.Number != t.Number {
		return fmt.Errorf("decisions are for %s#%d but the tour is for %s#%d", d.Repo, d.Number, t.Repo, t.Number)
	}
	if d.HeadSHA != t.HeadSHA {
		return fmt.Errorf("decisions are for commit %s but the tour is for %s", short(d.HeadSHA), short(t.HeadSHA))
	}
	title := map[string]string{}
	for _, l := range t.Layers {
		title["layer:"+l.ID] = l.Title
	}
	for _, it := range d.Items {
		if !strings.HasPrefix(it.Target, "layer:") {
			continue
		}
		now, ok := title[it.Target]
		if !ok {
			return fmt.Errorf("the tour has no step %s; it was rebuilt with different steps after you decided", it.Target)
		}
		if it.Title != "" && it.Title != now { // exports from before titles were recorded have none
			return fmt.Errorf("you decided on step %q, but the tour now calls that step %q; it was rebuilt after you decided", it.Title, now)
		}
	}
	return nil
}

var groups = []struct{ verdict, heading string }{
	{"dissent", "Problem"}, {"unsure", "Not sure"}, {"agree", "Looks right"},
}

// Body writes the review text, in the words the page uses. Steps without a decision are
// listed, so nobody reads silence as agreement.
func Body(d *model.Decisions, t *model.Tour) string {
	name := map[string]string{}
	for _, l := range t.Layers {
		name["layer:"+l.ID] = l.Title
	}
	for _, c := range t.Claims {
		name["claim:"+c.ID] = c.Text
	}
	decided := map[string]bool{}
	var b strings.Builder
	fmt.Fprintf(&b, "Reviewed at commit `%s`.\n", short(d.HeadSHA))
	for _, g := range groups {
		first := true
		for _, it := range d.Items {
			if it.Verdict != g.verdict || isLine(it) {
				continue
			}
			if first {
				fmt.Fprintf(&b, "\n**%s**\n", g.heading)
				first = false
			}
			decided[it.Target] = true
			n := name[it.Target]
			if n == "" {
				n = it.Target
			}
			b.WriteString("- " + n)
			if note := strings.TrimSpace(it.Note); note != "" {
				b.WriteString(": " + strings.ReplaceAll(note, "\n", "\n  "))
			}
			b.WriteString("\n")
		}
	}
	var skipped []string
	for _, l := range t.Layers {
		if l.StackedOn == "" && !decided["layer:"+l.ID] {
			skipped = append(skipped, l.Title)
		}
	}
	if len(skipped) > 0 {
		b.WriteString("\n**Not reviewed**\n")
		for _, s := range skipped {
			b.WriteString("- " + s + "\n")
		}
	}
	b.WriteString("\n<details><summary>What the review tool didn't check</summary>\n\n")
	for _, n := range t.NotChecked {
		b.WriteString("- " + n + "\n")
	}
	b.WriteString("\n</details>\n")
	return b.String()
}

// Lines are the decisions that become comments on a line.
func Lines(d *model.Decisions) []model.Decision {
	var out []model.Decision
	for _, it := range d.Items {
		if isLine(it) && strings.TrimSpace(it.Note) != "" {
			out = append(out, it)
		}
	}
	return out
}

func isLine(it model.Decision) bool { return it.Path != "" && it.Line > 0 }

// Fresh refuses to post when the PR has moved on from the reviewed commit.
func Fresh(d *model.Decisions, head string) error {
	if head != d.HeadSHA {
		return fmt.Errorf("you reviewed commit %s but the PR is now at %s: rebuild the review and look at the new version", short(d.HeadSHA), short(head))
	}
	return nil
}

// Post creates the review. With comment false it stays a draft that only the reviewer sees;
// with comment true it is submitted as a plain comment, never an approval or a block.
func Post(d *model.Decisions, body string, comment bool) (string, error) {
	owner, name, _ := strings.Cut(d.Repo, "/")
	var pr struct {
		Data struct {
			Repository struct {
				PullRequest struct {
					ID string `json:"id"`
				} `json:"pullRequest"`
			} `json:"repository"`
		} `json:"data"`
	}
	err := graphql(`query($o:String!,$n:String!,$p:Int!){repository(owner:$o,name:$n){pullRequest(number:$p){id}}}`,
		map[string]any{"o": owner, "n": name, "p": d.Number}, &pr)
	if err != nil {
		return "", err
	}
	input := reviewInput(d, body, comment)
	input["pullRequestId"] = pr.Data.Repository.PullRequest.ID
	var res struct {
		Data struct {
			Add struct {
				Review struct {
					URL string `json:"url"`
				} `json:"pullRequestReview"`
			} `json:"addPullRequestReview"`
		} `json:"data"`
	}
	err = graphql(`mutation($i:AddPullRequestReviewInput!){addPullRequestReview(input:$i){pullRequestReview{url}}}`, map[string]any{"i": input}, &res)
	if err != nil {
		return "", fmt.Errorf("GitHub did not accept the review. If you already have a draft review on this PR, submit or delete it first. %w", err)
	}
	return res.Data.Add.Review.URL, nil
}

func reviewInput(d *model.Decisions, body string, comment bool) map[string]any {
	threads := []map[string]any{}
	for _, it := range Lines(d) {
		threads = append(threads, map[string]any{"path": it.Path, "line": it.Line, "side": "RIGHT", "body": it.Note})
	}
	in := map[string]any{"commitOID": d.HeadSHA, "body": body, "threads": threads}
	if comment {
		in["event"] = "COMMENT"
	}
	return in
}

func graphql(query string, vars map[string]any, out any) error {
	payload, err := json.Marshal(map[string]any{"query": query, "variables": vars})
	if err != nil {
		return err
	}
	cmd := exec.Command("gh", "api", "graphql", "--input", "-")
	cmd.Stdin = bytes.NewReader(payload)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	b, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("%s", strings.TrimSpace(stderr.String()))
	}
	return json.Unmarshal(b, out)
}

func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}
