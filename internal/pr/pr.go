// Package pr reads a pull request through the gh CLI, so the user's own authentication and
// host configuration apply and reviewtour never holds a token. It can also load a fixture,
// which is how the tests and the offline demo run.
package pr

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"github.com/kunalarneja/reviewtour/internal/model"
)

// Raw is what the GitHub API gives us, before it becomes a Tour.
type Raw struct {
	Repo    string             `json:"repo"`
	Number  int                `json:"number"`
	Title   string             `json:"title"`
	Body    string             `json:"body"`
	URL     string             `json:"url"`
	Author  string             `json:"author"`
	HeadSHA string             `json:"head_sha"`
	BaseRef string             `json:"base_ref"`
	Files   []model.FileChange `json:"files"`
	Checks  []model.Check      `json:"checks"`
}

var prURL = regexp.MustCompile(`^https?://[^/]+/([^/]+)/([^/]+)/pull/(\d+)`)
var prShort = regexp.MustCompile(`^([^/\s]+)/([^#\s]+)#(\d+)$`)

// Parse accepts a PR URL, owner/repo#n, or a bare number (then repo comes from the cwd).
func Parse(arg string) (repo string, number int, err error) {
	if m := prURL.FindStringSubmatch(arg); m != nil {
		n, _ := strconv.Atoi(m[3])
		return m[1] + "/" + m[2], n, nil
	}
	if m := prShort.FindStringSubmatch(arg); m != nil {
		n, _ := strconv.Atoi(m[3])
		return m[1] + "/" + m[2], n, nil
	}
	n, err := strconv.Atoi(strings.TrimPrefix(arg, "#"))
	if err != nil {
		return "", 0, fmt.Errorf("not a PR URL, owner/repo#n or number: %q", arg)
	}
	out, err := gh("repo", "view", "--json", "nameWithOwner", "--jq", ".nameWithOwner")
	if err != nil {
		return "", 0, fmt.Errorf("a bare number needs a repository in the working directory: %w", err)
	}
	return strings.TrimSpace(out), n, nil
}

// Fetch reads the PR, its files and the head's check runs and statuses.
func Fetch(repo string, number int) (*Raw, error) {
	var meta struct {
		Title        string `json:"title"`
		Body         string `json:"body"`
		URL          string `json:"html_url"`
		ChangedFiles int    `json:"changed_files"`
		User         struct {
			Login string `json:"login"`
		} `json:"user"`
		Head struct {
			SHA string `json:"sha"`
		} `json:"head"`
		Base struct {
			Ref string `json:"ref"`
		} `json:"base"`
	}
	if err := ghJSON(&meta, "api", fmt.Sprintf("repos/%s/pulls/%d", repo, number)); err != nil {
		return nil, err
	}
	out, err := gh("api", "--paginate", "--slurp", fmt.Sprintf("repos/%s/pulls/%d/files?per_page=100", repo, number))
	if err != nil {
		return nil, fmt.Errorf("reading the file list (needs gh 2.48 or later): %w", err)
	}
	files, err := decodeFilePages([]byte(out))
	if err != nil {
		return nil, err
	}
	if len(files) != meta.ChangedFiles {
		// GitHub lists at most 3000 files; never present part of a PR as the whole of it.
		return nil, fmt.Errorf("the PR changes %d files but GitHub listed %d; refusing to build a partial tour", meta.ChangedFiles, len(files))
	}
	raw := &Raw{Repo: repo, Number: number, Title: meta.Title, Body: meta.Body, URL: meta.URL, Author: meta.User.Login, HeadSHA: meta.Head.SHA, BaseRef: meta.Base.Ref}
	raw.Files = files
	var runs struct {
		CheckRuns []struct {
			Name       string `json:"name"`
			Status     string `json:"status"`
			Conclusion string `json:"conclusion"`
			URL        string `json:"html_url"`
		} `json:"check_runs"`
	}
	if err := ghJSON(&runs, "api", fmt.Sprintf("repos/%s/commits/%s/check-runs?per_page=100", repo, meta.Head.SHA)); err == nil {
		for _, r := range runs.CheckRuns {
			raw.Checks = append(raw.Checks, model.Check{Name: r.Name, Status: r.Status, Conclusion: r.Conclusion, URL: r.URL})
		}
	}
	var st struct {
		Statuses []struct {
			Context string `json:"context"`
			State   string `json:"state"` // success, failure, pending, error
			URL     string `json:"target_url"`
		} `json:"statuses"`
	}
	if err := ghJSON(&st, "api", fmt.Sprintf("repos/%s/commits/%s/status", repo, meta.Head.SHA)); err == nil {
		for _, s := range st.Statuses {
			c := model.Check{Name: s.Context, URL: s.URL, Status: "completed", Conclusion: s.State}
			if s.State == "pending" {
				c.Status, c.Conclusion = "in_progress", ""
			}
			raw.Checks = append(raw.Checks, c)
		}
	}
	return raw, nil
}

// decodeFilePages flattens gh's --slurp output, which is one array per page.
func decodeFilePages(b []byte) ([]model.FileChange, error) {
	var pages [][]struct {
		Filename  string `json:"filename"`
		Status    string `json:"status"`
		Additions int    `json:"additions"`
		Deletions int    `json:"deletions"`
		Patch     string `json:"patch"`
	}
	if err := json.Unmarshal(b, &pages); err != nil {
		return nil, fmt.Errorf("file list: %w", err)
	}
	var out []model.FileChange
	for _, page := range pages {
		for _, f := range page {
			out = append(out, model.FileChange{Path: f.Filename, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions, Patch: f.Patch})
		}
	}
	return out, nil
}

// LoadFixture reads a Raw from a JSON file.
func LoadFixture(path string) (*Raw, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var raw Raw
	if err := json.Unmarshal(b, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &raw, nil
}

// HeadSHA returns the PR's current head, for the publish step's freshness check.
func HeadSHA(repo string, number int) (string, error) {
	out, err := gh("api", fmt.Sprintf("repos/%s/pulls/%d", repo, number), "--jq", ".head.sha")
	return strings.TrimSpace(out), err
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@(.*)$`)

// SplitHunks fills Hunks from Patch.
func SplitHunks(f *model.FileChange) {
	f.Hunks = nil
	var cur *model.Hunk
	var body strings.Builder
	flush := func() {
		if cur != nil {
			cur.Body = body.String()
			f.Hunks = append(f.Hunks, *cur)
		}
		body.Reset()
	}
	for _, line := range strings.Split(f.Patch, "\n") {
		if m := hunkHeader.FindStringSubmatch(line); m != nil {
			flush()
			cur = &model.Hunk{Header: line}
			cur.OldStart, _ = strconv.Atoi(m[1])
			cur.OldLines = atoiDefault(m[2], 1)
			cur.NewStart, _ = strconv.Atoi(m[3])
			cur.NewLines = atoiDefault(m[4], 1)
			continue
		}
		if cur != nil {
			body.WriteString(line)
			body.WriteByte('\n')
		}
	}
	flush()
}

func atoiDefault(s string, d int) int {
	if s == "" {
		return d
	}
	n, _ := strconv.Atoi(s)
	return n
}

func gh(args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		var ee *exec.Error
		if errors.As(err, &ee) {
			return "", fmt.Errorf("gh is not installed or not on PATH: %w", err)
		}
		return "", fmt.Errorf("gh %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}

func ghJSON(v any, args ...string) error {
	out, err := gh(args...)
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(out), v)
}
