package server

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kunalarneja/reviewtour/internal"
	"github.com/kunalarneja/reviewtour/internal/brain"
	"github.com/kunalarneja/reviewtour/internal/config"
	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/pr"
	"github.com/kunalarneja/reviewtour/internal/snapshot"
)

// States of a review.
const (
	Working   = "working"
	Ready     = "ready"
	Failed    = "failed"
	Submitted = "submitted"
)

// Input is what the reviewer gives for a PR.
type Input struct {
	PR            string   `json:"pr"`
	StackedOn     string   `json:"stacked_on"`
	Links         []string `json:"links"`
	Files         []string `json:"files"` // names in the PR's files folder
	Notes         string   `json:"notes"`
	OpenWhenReady bool     `json:"open_when_ready"`
	WithoutClaude bool     `json:"without_claude"`
}

// Job is one PR in the workspace, at the last version that was prepared.
type Job struct {
	Input
	Repo      string    `json:"repo"`
	Number    int       `json:"number"`
	Title     string    `json:"title"`
	HeadSHA   string    `json:"head_sha"`
	State     string    `json:"state"`
	Doing     string    `json:"doing"` // shown while working
	Error     string    `json:"error"`
	Warnings  []string  `json:"warnings"`
	ReviewURL string    `json:"review_url"`
	Draft     bool      `json:"draft"`
	Updated   time.Time `json:"updated"`
}

// Path is the review's address in the app.
func (j Job) Path() string { return fmt.Sprintf("/r/%s/%d/", j.Repo, j.Number) }

// Saved is the reviewer's work on one version: the page's own state and the decisions.
type Saved struct {
	State     json.RawMessage `json:"state"`
	Decisions model.Decisions `json:"decisions"`
}

// Brain explains PRs. brain.Claude is the real one.
type Brain interface {
	Ready(context.Context) error
	Read(ctx context.Context, links, files []string) ([]brain.Doc, error)
	Explain(context.Context, *pr.Raw, []model.FileChange, []brain.Doc, string, string) (layer.Manifest, []string, error)
}

// Store keeps every review as plain files:
//
//	<root>/<owner>/<repo>/<number>/job.json
//	<root>/<owner>/<repo>/<number>/<commit>/{pr,tour,manifest,documents,decisions}.json
//
// A new commit gets a new folder, so earlier work is never overwritten.
type Store struct {
	Root    string
	Brain   Brain
	Fetch   func(repo string, n int) (*pr.Raw, error)
	Repo    func(ctx context.Context, repo, sha, dir string) error
	OnReady func(Job)

	ctx     context.Context
	mu      sync.Mutex
	jobs    map[string]*Job
	sending map[string]bool
	slots   chan struct{}
	wg      sync.WaitGroup
}

// Open loads a workspace. Work cut off by a restart is marked so it can be retried.
func Open(ctx context.Context, root string, b Brain) (*Store, error) {
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	s := &Store{Root: root, Brain: b, Fetch: pr.Fetch, Repo: snapshot.Fetch, ctx: ctx, jobs: map[string]*Job{}, sending: map[string]bool{}, slots: make(chan struct{}, 2)}
	paths, _ := filepath.Glob(filepath.Join(root, "*", "*", "*", "job.json"))
	for _, p := range paths {
		var j Job
		if raw, err := os.ReadFile(p); err != nil || json.Unmarshal(raw, &j) != nil {
			continue
		}
		if dir, err := folder(root, j.Repo, j.Number); err != nil || dir != filepath.Dir(p) {
			continue
		}
		if j.State == Working {
			j.State, j.Doing, j.Error = Failed, "", "reviewtour was closed while this was being prepared"
		}
		s.jobs[id(j.Repo, j.Number)] = &j
	}
	return s, nil
}

func id(repo string, n int) string { return strings.ToLower(repo) + "#" + strconv.Itoa(n) }

// List returns every review, newest first.
func (s *Store) List() []Job {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Job, 0, len(s.jobs))
	for _, j := range s.jobs {
		out = append(out, *j)
	}
	sort.Slice(out, func(a, b int) bool { return out[a].Updated.After(out[b].Updated) })
	return out
}

// Get returns one review.
func (s *Store) Get(repo string, n int) (Job, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	j, ok := s.jobs[id(repo, n)]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

// Upload is a file attached in the browser.
type Upload struct {
	Name string `json:"name"`
	Data []byte `json:"data"`
}

var fileTypes = map[string]bool{".pdf": true, ".md": true, ".txt": true, ".html": true, ".htm": true, ".png": true, ".jpg": true, ".jpeg": true}

var (
	htmlDrop  = regexp.MustCompile(`(?is)<(script|style|svg)\b.*?</(script|style|svg)>|<!--.*?-->|<[^>]*>`)
	blankRuns = regexp.MustCompile(`[ \t]*\n\s*\n\s*`)
	unsafe    = regexp.MustCompile(`[^\p{L}\p{N}._ -]+`)
)

// Attach saves files for a PR and returns their names. A saved web page is reduced to its
// text, because most of it is styling and embedded images.
func (s *Store) Attach(repo string, n int, ups []Upload) ([]string, error) {
	base, err := folder(s.Root, repo, n)
	if err != nil {
		return nil, err
	}
	var names []string
	for i, u := range ups {
		ext := strings.ToLower(filepath.Ext(u.Name))
		if !fileTypes[ext] {
			return nil, fmt.Errorf("%s: attach a PDF, web page, image, or text file", u.Name)
		}
		stem := strings.TrimSpace(unsafe.ReplaceAllString(strings.TrimSuffix(filepath.Base(u.Name), filepath.Ext(u.Name)), "-"))
		if ext == ".html" || ext == ".htm" {
			ext = ".txt"
			u.Data = []byte(blankRuns.ReplaceAllString(html.UnescapeString(htmlDrop.ReplaceAllString(string(u.Data), " ")), "\n\n"))
		}
		name := fmt.Sprintf("%d %s%s", i+1, strings.TrimLeft(stem, "."), ext)
		dir := filepath.Join(base, "files")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := writeFile(filepath.Join(dir, name), u.Data); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	return names, nil
}

// Start prepares a PR at its latest commit in the background.
func (s *Store) Start(in Input) (Job, error) {
	in.PR = strings.TrimSpace(in.PR)
	if !strings.Contains(in.PR, "/") {
		return Job{}, fmt.Errorf("paste the full PR link, like https://github.com/owner/repo/pull/12")
	}
	repo, n, err := pr.Parse(in.PR)
	if err != nil {
		return Job{}, fmt.Errorf("that doesn't look like a GitHub PR link")
	}
	if _, err := folder(s.Root, repo, n); err != nil {
		return Job{}, err
	}
	var links []string
	for _, l := range in.Links {
		if l = strings.TrimSpace(l); l == "" {
			continue
		}
		if !validLink(l) {
			return Job{}, fmt.Errorf("this isn't a full https link: %s", l)
		}
		links = append(links, l)
	}
	if len(links) > 10 {
		return Job{}, fmt.Errorf("use at most 10 links")
	}
	in.Links = links
	if in.StackedOn = strings.TrimSpace(in.StackedOn); in.StackedOn != "" {
		if _, _, err := stackedRef(in.StackedOn, repo); err != nil {
			return Job{}, err
		}
	}
	s.mu.Lock()
	if old := s.jobs[id(repo, n)]; old != nil && old.State == Working {
		s.mu.Unlock()
		return Job{}, fmt.Errorf("this PR is already being prepared")
	}
	j := &Job{Input: in, Repo: repo, Number: n, State: Working, Doing: "Waiting to start", Updated: time.Now()}
	if old := s.jobs[id(repo, n)]; old != nil {
		j.Title = old.Title
	}
	s.jobs[id(repo, n)] = j
	out := *j
	s.mu.Unlock()
	s.persist(out)
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.slots <- struct{}{}
		defer func() { <-s.slots }()
		s.work(out)
	}()
	return out, nil
}

// Wait blocks until background work ends. Tests use it.
func (s *Store) Wait() { s.wg.Wait() }

var stackedBody = regexp.MustCompile(`(?i)\bstacked on\s+(https://github\.com/\S+/pull/\d+|[\w.-]+/[\w.-]+#\d+|#\d+)`)

func stackedRef(ref, repo string) (string, int, error) {
	if strings.HasPrefix(ref, "#") {
		ref = repo + ref
	}
	if !strings.Contains(ref, "/") {
		return "", 0, fmt.Errorf("the stacked-on PR should be a link or #number")
	}
	r, n, err := pr.Parse(ref)
	if err != nil {
		return "", 0, fmt.Errorf("the stacked-on PR should be a link or #number")
	}
	return r, n, nil
}

func (s *Store) work(j Job) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Minute)
	defer cancel()
	step := func(what string) { s.update(&j, func(x *Job) { x.Doing = what }) }
	bad := func(err error) {
		s.update(&j, func(x *Job) { x.State, x.Doing, x.Error = Failed, "", err.Error() })
	}

	step("Getting the latest version from GitHub")
	raw, err := s.Fetch(j.Repo, j.Number)
	if err != nil {
		bad(err)
		return
	}
	dir := s.dir(j.Repo, j.Number, raw.HeadSHA)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		bad(err)
		return
	}
	prev := j.HeadSHA
	if old := s.lastPrepared(j); prev == "" {
		prev = old
	}
	s.update(&j, func(x *Job) { x.Title = raw.Title })

	opt := internal.Options{Config: s.config(j.Repo)}
	ref := j.StackedOn
	if m := stackedBody.FindStringSubmatch(raw.Body); ref == "" && m != nil {
		ref = m[1] // only used to set aside files whose patch is identical, so a wrong hint is harmless
	}
	own := raw.Files
	if ref != "" {
		if r, n, err := stackedRef(ref, j.Repo); err == nil && id(r, n) != id(j.Repo, j.Number) {
			if opt.StackedOn, err = s.Fetch(r, n); err != nil {
				if j.StackedOn != "" {
					bad(fmt.Errorf("could not read the PR it is stacked on: %w", err))
					return
				}
				opt.StackedOn = nil
			} else if mine, _ := internal.SplitStacked(raw.Files, opt.StackedOn.Files); len(mine) > 0 {
				own = mine
			} else {
				opt.StackedOn = nil // nothing of its own: show everything
			}
		}
	}

	var docs []brain.Doc
	if !j.WithoutClaude {
		if len(j.Links)+len(j.Files) > 0 {
			step("Reading the documents you added")
			var files []string
			for _, f := range j.Files {
				files = append(files, filepath.Join(filepath.Dir(dir), "files", filepath.Base(f)))
			}
			if docs, err = s.Brain.Read(ctx, j.Links, files); err != nil {
				bad(err)
				return
			}
			for _, d := range docs {
				if !d.OK {
					opt.Notes = append(opt.Notes, fmt.Sprintf("Could not read %s (%s). Claude wrote the explanations without it.", d.Link, d.Error))
				}
			}
			if err := writeFile(filepath.Join(dir, "documents.json"), docs); err != nil {
				bad(err)
				return
			}
		}
		step("Getting the rest of the code so Claude can look things up")
		copyDir, err := os.MkdirTemp("", "reviewtour-repo-")
		if err != nil {
			bad(err)
			return
		}
		defer os.RemoveAll(copyDir)
		repo := copyDir
		if err := s.Repo(ctx, j.Repo, raw.HeadSHA, copyDir); err != nil {
			repo = ""
			opt.Notes = append(opt.Notes, "Claude saw only the changed lines, not the rest of the code: "+err.Error())
		}
		step("Claude is reading the change and the code around it")
		m, cut, err := s.Brain.Explain(ctx, raw, own, docs, j.Notes, repo)
		if err != nil {
			bad(err)
			return
		}
		if len(cut) > 0 {
			opt.Notes = append(opt.Notes, "The change was too long to give Claude in full. It saw only part of: "+strings.Join(cut, ", "))
		}
		opt.WrittenBy = "Claude"
		opt.ManifestPath = filepath.Join(dir, "manifest.json")
		if err := writeFile(opt.ManifestPath, m); err != nil {
			bad(err)
			return
		}
	}
	step("Building your review")
	t, err := internal.Build(raw, opt)
	if err != nil {
		bad(err)
		return
	}
	if err := writeFile(filepath.Join(dir, "pr.json"), raw); err == nil {
		err = writeFile(filepath.Join(dir, "tour.json"), t)
	}
	if err != nil {
		bad(err)
		return
	}
	s.keepWork(j, prev, t)
	s.update(&j, func(x *Job) {
		x.State, x.Doing, x.Error, x.HeadSHA, x.Warnings, x.ReviewURL = Ready, "", "", raw.HeadSHA, opt.Notes, ""
	})
	if s.OnReady != nil {
		s.OnReady(j)
	}
}

// keepWork carries earlier work into a new tour. Steps are cut afresh, so step decisions are
// set aside; comments on a line move only if that file's patch did not change.
func (s *Store) keepWork(j Job, prev string, t *model.Tour) {
	dir := s.dir(j.Repo, j.Number, t.HeadSHA)
	from := filepath.Join(dir, "decisions.json")
	if prev != "" && prev != t.HeadSHA {
		from = filepath.Join(s.dir(j.Repo, j.Number, prev), "decisions.json")
	}
	b, err := os.ReadFile(from)
	if err != nil {
		return
	}
	if from == filepath.Join(dir, "decisions.json") {
		_ = os.Rename(from, filepath.Join(dir, "decisions."+time.Now().Format("20060102-150405")+".json"))
	}
	var old Saved
	var before pr.Raw
	pb, err := os.ReadFile(filepath.Join(filepath.Dir(from), "pr.json"))
	if json.Unmarshal(b, &old) != nil || err != nil || json.Unmarshal(pb, &before) != nil {
		return
	}
	if before.HeadSHA == "" {
		return
	}
	patch := map[string]string{}
	for _, f := range before.Files {
		patch[f.Path] = f.Patch
	}
	same := map[string]bool{}
	for _, l := range t.Layers {
		for _, f := range l.Files {
			same[f.Path] = f.Patch != "" && patch[f.Path] == f.Patch
		}
	}
	next := Saved{Decisions: model.Decisions{Repo: t.Repo, Number: t.Number, HeadSHA: t.HeadSHA}}
	lines := map[string]string{}
	for _, it := range old.Decisions.Items {
		if it.Line > 0 && same[it.Path] {
			next.Decisions.Items = append(next.Decisions.Items, it)
			lines[fmt.Sprintf("%s:%d", it.Path, it.Line)] = it.Note
		}
	}
	if len(lines) == 0 {
		return
	}
	next.State, _ = json.Marshal(map[string]any{"steps": map[string]any{}, "lines": lines})
	_ = writeFile(filepath.Join(dir, "decisions.json"), next)
}

func (s *Store) lastPrepared(j Job) string {
	d, _ := folder(s.Root, j.Repo, j.Number)
	paths, _ := filepath.Glob(filepath.Join(d, "*", "decisions.json"))
	var newest time.Time
	sha := ""
	for _, p := range paths {
		if st, err := os.Stat(p); err == nil && st.ModTime().After(newest) {
			newest, sha = st.ModTime(), filepath.Base(filepath.Dir(p))
		}
	}
	return sha
}

func (s *Store) config(repo string) config.Config {
	owner, name, _ := strings.Cut(repo, "/")
	for _, p := range []string{filepath.Join(s.Root, owner, name, ".reviewtour.json"), filepath.Join(s.Root, ".reviewtour.json")} {
		if _, err := os.Stat(p); err == nil {
			if c, err := config.Load(p); err == nil {
				return c
			}
		}
	}
	return config.Default()
}

func (s *Store) dir(repo string, n int, sha string) string {
	d, _ := folder(s.Root, repo, n) // repo was checked in Start and Open
	return filepath.Join(d, filepath.Base(sha))
}

// Tour loads the prepared review.
func (s *Store) Tour(j Job) (*model.Tour, error) {
	b, err := os.ReadFile(filepath.Join(s.dir(j.Repo, j.Number, j.HeadSHA), "tour.json"))
	if err != nil {
		return nil, err
	}
	var t model.Tour
	return &t, json.Unmarshal(b, &t)
}

// Saved returns the reviewer's work, or nil.
func (s *Store) Saved(j Job) []byte {
	b, err := os.ReadFile(filepath.Join(s.dir(j.Repo, j.Number, j.HeadSHA), "decisions.json"))
	if err != nil {
		return nil
	}
	return b
}

// Save stores the reviewer's work.
func (s *Store) Save(j Job, v Saved) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return writeFile(filepath.Join(s.dir(j.Repo, j.Number, j.HeadSHA), "decisions.json"), v)
}

// BeginSubmit stops the same review being sent twice at once.
func (s *Store) BeginSubmit(j Job) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := id(j.Repo, j.Number)
	if s.sending[k] {
		return false
	}
	s.sending[k] = true
	return true
}

// EndSubmit records the outcome.
func (s *Store) EndSubmit(j Job, link string, comment bool, err error) {
	s.mu.Lock()
	delete(s.sending, id(j.Repo, j.Number))
	s.mu.Unlock()
	if err == nil {
		s.update(&j, func(x *Job) { x.State, x.ReviewURL, x.Draft = Submitted, link, !comment })
	}
}

func (s *Store) update(j *Job, f func(*Job)) {
	s.mu.Lock()
	cur := s.jobs[id(j.Repo, j.Number)]
	f(cur)
	cur.Updated = time.Now()
	*j = *cur
	s.mu.Unlock()
	s.persist(*j)
}

func (s *Store) persist(j Job) {
	d, err := folder(s.Root, j.Repo, j.Number)
	if err == nil && os.MkdirAll(d, 0o700) == nil {
		_ = writeFile(filepath.Join(d, "job.json"), j)
	}
}
