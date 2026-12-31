package server

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kunalarneja/reviewtour/internal/brain"
	"github.com/kunalarneja/reviewtour/internal/layer"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/pr"
)

type fakeBrain struct {
	err   error
	notes string
	docs  []brain.Doc
	files []string
	paths []string
	repo  string
}

func (f *fakeBrain) Ready(context.Context) error { return f.err }
func (f *fakeBrain) Read(_ context.Context, links, files []string) ([]brain.Doc, error) {
	f.paths = files
	return []brain.Doc{{Link: links[0], OK: true, Text: "wants a limit"}, {Link: links[1], Error: "no access"}}, nil
}
func (f *fakeBrain) Explain(_ context.Context, _ *pr.Raw, files []model.FileChange, docs []brain.Doc, notes, repo string) (layer.Manifest, []string, error) {
	f.docs, f.notes, f.files, f.repo = docs, notes, nil, repo
	for _, x := range files {
		f.files = append(f.files, x.Path)
	}
	return layer.Manifest{Title: "Slow down", Summary: "Limits calls.", Layers: []layer.ManifestLayer{{Title: "Limiter", Question: "What if it fails?", Files: []string{"internal/auth/"}}}}, nil, f.err
}

type app struct {
	t       *testing.T
	store   *Store
	srv     *Server
	ts      *httptest.Server
	c       *http.Client
	raw     *pr.Raw
	head    string
	sent    []string
	repoErr error
}

func start(t *testing.T, b *fakeBrain) *app {
	t.Helper()
	raw, err := pr.LoadFixture("../../testdata/pr_rate_limit.json")
	if err != nil {
		t.Fatal(err)
	}
	a := &app{t: t, raw: raw, head: raw.HeadSHA}
	a.store, err = Open(context.Background(), t.TempDir(), b)
	if err != nil {
		t.Fatal(err)
	}
	a.store.Fetch = func(string, int) (*pr.Raw, error) { c := *a.raw; return &c, nil }
	a.store.Repo = func(_ context.Context, _, _, dir string) error { return a.repoErr }
	a.srv = New(a.store)
	a.srv.Opener = func(string) {}
	a.srv.Head = func(string, int) (string, error) { return a.head, nil }
	a.srv.Post = func(_ *model.Decisions, body string, comment bool) (string, error) {
		a.sent = append(a.sent, body)
		return "https://github.com/acme/api/pull/421#r1", nil
	}
	a.ts = httptest.NewUnstartedServer(nil)
	a.srv.Attach(a.ts.Listener.Addr().String())
	a.ts.Config.Handler = a.srv.Handler()
	a.ts.Start()
	t.Cleanup(a.ts.Close)
	jar, _ := cookiejar.New(nil)
	a.c = &http.Client{Jar: jar}
	res, err := a.c.Get(a.ts.URL + "/?key=" + a.srv.key)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return a
}

func (a *app) call(method, path string, body any) (int, string) {
	a.t.Helper()
	b, _ := json.Marshal(body)
	r, _ := http.NewRequest(method, a.ts.URL+path, strings.NewReader(string(b)))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Origin", a.ts.URL)
	res, err := a.c.Do(r)
	if err != nil {
		a.t.Fatal(err)
	}
	defer res.Body.Close()
	out, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(out)
}

const api = "/api/reviews/acme/api/421/"

func (a *app) prepare(in map[string]any) Job {
	a.t.Helper()
	in["pr"] = "https://github.com/acme/api/pull/421"
	if code, out := a.call("POST", "/api/reviews", in); code != 200 {
		a.t.Fatalf("create: %d %s", code, out)
	}
	a.store.Wait()
	j, _ := a.store.Get("acme/api", 421)
	return j
}

func (a *app) decide(items ...model.Decision) {
	a.t.Helper()
	code, out := a.call("PUT", api+"decisions", Saved{State: json.RawMessage(`{"steps":{},"lines":{}}`), Decisions: model.Decisions{Repo: "acme/api", Number: 421, HeadSHA: a.raw.HeadSHA, Items: items}})
	if code != 200 {
		a.t.Fatalf("save: %d %s", code, out)
	}
}

func (a *app) preview() string {
	a.t.Helper()
	code, out := a.call("GET", api+"preview", nil)
	var p struct{ Body string }
	if code != 200 || json.Unmarshal([]byte(out), &p) != nil {
		a.t.Fatalf("preview: %d %s", code, out)
	}
	return p.Body
}

func TestFromLinkToSubmittedReview(t *testing.T) {
	b := &fakeBrain{}
	a := start(t, b)
	j := a.prepare(map[string]any{"links": []string{"https://x.atlassian.net/browse/A-1", "https://x.atlassian.net/browse/A-2"}, "notes": "mind the header",
		"uploads": []Upload{{Name: "../../Design doc.html", Data: []byte("<style>x{}</style><h1>Plan &amp; limits</h1>")}}})
	if j.State != Ready || j.HeadSHA != a.raw.HeadSHA {
		t.Fatalf("job %+v", j)
	}
	if b.notes != "mind the header" || len(b.docs) != 2 || len(j.Warnings) != 1 || !strings.Contains(j.Warnings[0], "A-2") {
		t.Fatalf("context lost: notes=%q docs=%v warnings=%v", b.notes, b.docs, j.Warnings)
	}
	if len(b.paths) != 1 || !strings.HasPrefix(b.paths[0], a.store.Root) {
		t.Fatalf("attached files %v", b.paths)
	}
	if txt, _ := os.ReadFile(b.paths[0]); strings.TrimSpace(string(txt)) != "Plan & limits" {
		t.Fatalf("saved page text %q", txt)
	}
	if code, _ := a.call("POST", "/api/reviews", map[string]any{"pr": "https://github.com/acme/api/pull/421", "uploads": []Upload{{Name: "x.sh"}}}); code != 400 {
		t.Fatal("only document types may be attached")
	}
	if code, page := a.call("GET", "/r/acme/api/421/", nil); code != 200 || !strings.Contains(page, "Preview review") || !strings.Contains(page, "connect-src 'self'") {
		t.Fatalf("review page %d", code)
	}
	if code, _ := a.call("GET", api+"preview", nil); code != 400 {
		t.Fatal("an empty review must not be sent")
	}
	a.decide(model.Decision{Target: "layer:L1", Title: "Limiter", Verdict: "dissent", Note: "no reset"})
	body := a.preview()
	if !strings.Contains(body, "**Problem**\n- Limiter: no reset") {
		t.Fatalf("body %s", body)
	}
	if code, _ := a.call("POST", api+"submit", map[string]any{"body": "something else"}); code != 409 || len(a.sent) != 0 {
		t.Fatal("only the previewed text may be sent")
	}
	a.head = "ffffffffffff"
	if code, out := a.call("POST", api+"submit", map[string]any{"body": body}); code != 409 || !strings.Contains(out, "now at") || len(a.sent) != 0 {
		t.Fatalf("a stale review must be refused: %s", out)
	}
	a.head = a.raw.HeadSHA
	if code, out := a.call("POST", api+"submit", map[string]any{"body": body}); code != 200 || len(a.sent) != 1 {
		t.Fatalf("submit %d %s", code, out)
	}
	if j, _ := a.store.Get("acme/api", 421); j.State != Submitted || !j.Draft || j.ReviewURL == "" {
		t.Fatalf("after submit %+v", j)
	}
}

func TestWithoutTheRepositoryTheReviewSaysSo(t *testing.T) {
	b := &fakeBrain{}
	a := start(t, b)
	if j := a.prepare(map[string]any{}); b.repo == "" || len(j.Warnings) != 0 {
		t.Fatalf("repo %q warnings %v", b.repo, j.Warnings)
	}
	if _, err := os.Stat(b.repo); err == nil {
		t.Fatal("the copy of the repository must be deleted")
	}
	a.repoErr = os.ErrPermission
	if j := a.prepare(map[string]any{}); j.State != Ready || b.repo != "" || len(j.Warnings) != 1 {
		t.Fatalf("repo %q job %+v", b.repo, j)
	}
}

func TestFailureCanBeRetriedOrContinuedWithoutClaude(t *testing.T) {
	b := &fakeBrain{err: brain.ErrSignIn}
	a := start(t, b)
	if j := a.prepare(map[string]any{}); j.State != Failed || !strings.Contains(j.Error, "auth login") {
		t.Fatalf("job %+v", j)
	}
	if code, out := a.call("POST", api+"retry", map[string]any{"without_claude": true}); code != 200 {
		t.Fatal(out)
	}
	a.store.Wait()
	if j, _ := a.store.Get("acme/api", 421); j.State != Ready {
		t.Fatalf("job %+v", j)
	}
}

func TestANewCommitKeepsLineCommentsOnUnchangedFilesOnly(t *testing.T) {
	a := start(t, &fakeBrain{})
	old := a.prepare(map[string]any{})
	a.decide(model.Decision{Target: "layer:L1", Title: "Limiter", Verdict: "agree"},
		model.Decision{Target: "line:internal/auth/limiter.go:9", Verdict: "comment", Note: "keep", Path: "internal/auth/limiter.go", Line: 9},
		model.Decision{Target: "line:internal/auth/token.go:41", Verdict: "comment", Note: "drop", Path: "internal/auth/token.go", Line: 41})
	next := *a.raw
	next.HeadSHA = "9999999999999999999999999999999999999999"
	next.Files = append([]model.FileChange(nil), a.raw.Files...)
	for i := range next.Files {
		if next.Files[i].Path == "internal/auth/token.go" {
			next.Files[i].Patch += "+// more\n"
		}
	}
	a.raw = &next
	j := a.prepare(map[string]any{})
	var sv Saved
	if err := json.Unmarshal(a.store.Saved(j), &sv); err != nil {
		t.Fatal(err)
	}
	if len(sv.Decisions.Items) != 1 || sv.Decisions.Items[0].Note != "keep" || sv.Decisions.HeadSHA != next.HeadSHA {
		t.Fatalf("carried over %+v", sv.Decisions)
	}
	if a.store.Saved(old) == nil {
		t.Fatal("the earlier version's work must stay on disk")
	}
}

func TestStackedFilesNeverReachClaude(t *testing.T) {
	b := &fakeBrain{}
	a := start(t, b)
	base := &pr.Raw{Repo: "acme/api", Number: 420, Files: a.raw.Files[:1]}
	full := a.raw
	a.store.Fetch = func(_ string, n int) (*pr.Raw, error) {
		if n == 420 {
			return base, nil
		}
		c := *full
		c.Body = "Stacked on #420.\n" + c.Body
		return &c, nil
	}
	a.prepare(map[string]any{})
	for _, f := range b.files {
		if f == base.Files[0].Path {
			t.Fatalf("%s belongs to #420", f)
		}
	}
	if len(b.files) != len(full.Files)-1 {
		t.Fatalf("files %v", b.files)
	}
}

func TestAnotherCommandCanUseAndStopTheRunningApp(t *testing.T) {
	root := t.TempDir()
	if _, ok := Find(root); ok {
		t.Fatal("nothing is running")
	}
	store, err := Open(context.Background(), root, &fakeBrain{})
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := pr.LoadFixture("../../testdata/pr_rate_limit.json")
	store.Fetch = func(string, int) (*pr.Raw, error) { c := *raw; return &c, nil }
	store.Repo = func(context.Context, string, string, string) error { return nil }
	done := make(chan error, 1)
	go func() { done <- New(store).Run(context.Background(), 0, false) }()
	var r Running
	for i := 0; ; i++ {
		var ok bool
		if r, ok = Find(root); ok {
			break
		}
		if i > 200 {
			t.Fatal("not found")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if st, err := os.Stat(runningFile(root)); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("the key must be private: %v %v", st, err)
	}
	if _, err := r.Start(Input{PR: "nonsense"}); err == nil || !strings.Contains(err.Error(), "full PR link") {
		t.Fatalf("err %v", err)
	}
	if j, err := r.Start(Input{PR: "https://github.com/acme/api/pull/421"}); err != nil || j.Number != 421 {
		t.Fatalf("%+v %v", j, err)
	}
	store.Wait()
	bad := r
	bad.Key = "x"
	if bad.Stop() == nil {
		t.Fatal("stopping needs the key")
	}
	if err := r.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(runningFile(root)); err == nil {
		t.Fatal("the file must be removed")
	}
}

func TestAccessIsLimitedToTheOpenedPage(t *testing.T) {
	a := start(t, &fakeBrain{})
	get := func(change func(*http.Request), c *http.Client) int {
		r, _ := http.NewRequest("POST", a.ts.URL+"/api/reviews", strings.NewReader("{}"))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", a.ts.URL)
		change(r)
		res, err := c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		return res.StatusCode
	}
	if c := get(func(*http.Request) {}, a.c); c != 400 {
		t.Fatalf("the app's own page is let in and gets a form error, got %d", c)
	}
	if c := get(func(*http.Request) {}, http.DefaultClient); c != 403 {
		t.Fatalf("no key: %d", c)
	}
	if c := get(func(r *http.Request) { r.Header.Set("Origin", "https://evil.example") }, a.c); c != 403 {
		t.Fatalf("other site: %d", c)
	}
	if c := get(func(r *http.Request) { r.Header.Set("Content-Type", "text/plain") }, a.c); c != 403 {
		t.Fatalf("plain form post: %d", c)
	}
	if c := get(func(r *http.Request) { r.Host = "evil.example" }, a.c); c != 403 {
		t.Fatalf("rebound host: %d", c)
	}
}

func TestInterruptedWorkIsMarkedAndNamesStayInsideTheFolder(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "acme", "api", "1")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(filepath.Join(dir, "job.json"), Job{Repo: "acme/api", Number: 1, State: Working}); err != nil {
		t.Fatal(err)
	}
	s, err := Open(context.Background(), root, &fakeBrain{})
	if err != nil {
		t.Fatal(err)
	}
	if j, _ := s.Get("acme/api", 1); j.State != Failed {
		t.Fatalf("state %s", j.State)
	}
	for _, bad := range []string{"../x", "a/..", "a/b c", "a"} {
		if _, err := folder(root, bad, 1); err == nil {
			t.Errorf("%q must be refused", bad)
		}
	}
}
