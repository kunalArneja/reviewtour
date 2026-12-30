// Package publish turns an exported decisions file into a pending GitHub review under the
// reviewer's own gh token. It never submits: the human opens GitHub, reads the pending
// review and presses the button. It refuses decisions recorded against a different head.
package publish

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"sort"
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

// Body renders the review body from the decisions and the tour they were made against.
func Body(d *model.Decisions, t *model.Tour) string {
	label := map[string]string{}
	for _, c := range t.Claims {
		label["claim:"+c.ID] = fmt.Sprintf("%s (%s): %s", c.ID, c.Status, c.Text)
	}
	for _, l := range t.Layers {
		label["layer:"+l.ID] = fmt.Sprintf("%s (%s): %s", l.ID, l.Risk, l.Title)
	}
	items := append([]model.Decision(nil), d.Items...)
	sort.SliceStable(items, func(i, j int) bool { return rank(items[i].Verdict) < rank(items[j].Verdict) })
	var b strings.Builder
	fmt.Fprintf(&b, "reviewtour review of `%s`\n\n", short(d.HeadSHA))
	var last string
	for _, it := range items {
		if it.Verdict == "" || (it.Path != "" && it.Line > 0) {
			continue // line comments become review threads
		}
		if it.Verdict != last {
			fmt.Fprintf(&b, "**%s**\n", strings.ToUpper(it.Verdict[:1])+it.Verdict[1:])
			last = it.Verdict
		}
		name := label[it.Target]
		if name == "" {
			name = it.Target
		}
		fmt.Fprintf(&b, "- %s", name)
		if it.Note != "" {
			fmt.Fprintf(&b, " — %s", it.Note)
		}
		b.WriteString("\n")
	}
	b.WriteString("\nNot checked by reviewtour:\n")
	for _, n := range t.NotChecked {
		fmt.Fprintf(&b, "- %s\n", n)
	}
	return b.String()
}

// Pending creates the pending review. It returns the review URL.
func Pending(d *model.Decisions, body string, currentHead string) (string, error) {
	if currentHead != "" && !strings.HasPrefix(currentHead, d.HeadSHA) && !strings.HasPrefix(d.HeadSHA, currentHead) {
		return "", fmt.Errorf("decisions were recorded against %s but the PR head is now %s: rebuild the tour and review the new commits", short(d.HeadSHA), short(currentHead))
	}
	prID, err := gh("api", "graphql", "-f", fmt.Sprintf(`query=query{repository(owner:%q,name:%q){pullRequest(number:%d){id}}}`, owner(d.Repo), name(d.Repo), d.Number), "--jq", ".data.repository.pullRequest.id")
	if err != nil {
		return "", err
	}
	prID = strings.TrimSpace(prID)
	var threads []string
	for _, it := range d.Items {
		if it.Path == "" || it.Line == 0 {
			continue
		}
		threads = append(threads, fmt.Sprintf(`{path:%q,line:%d,side:RIGHT,body:%q}`, it.Path, it.Line, it.Note))
	}
	mutation := fmt.Sprintf(`mutation{addPullRequestReview(input:{pullRequestId:%q,commitOID:%q,body:%q,threads:[%s]}){pullRequestReview{url state}}}`, prID, d.HeadSHA, body, strings.Join(threads, ","))
	out, err := gh("api", "graphql", "-f", "query="+mutation, "--jq", ".data.addPullRequestReview.pullRequestReview | \"\\(.url) \\(.state)\"")
	if err != nil {
		return "", fmt.Errorf("could not create the pending review (is there already a pending review of yours on this PR?): %w", err)
	}
	return strings.TrimSpace(out), nil
}

func rank(v string) int {
	switch v {
	case "dissent":
		return 0
	case "unsure":
		return 1
	}
	return 2
}

func owner(repo string) string { o, _, _ := strings.Cut(repo, "/"); return o }
func name(repo string) string  { _, n, _ := strings.Cut(repo, "/"); return n }
func short(sha string) string {
	if len(sha) > 9 {
		return sha[:9]
	}
	return sha
}

func gh(args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("gh %s: %w", strings.Join(args[:min(3, len(args))], " "), err)
	}
	return string(out), nil
}
