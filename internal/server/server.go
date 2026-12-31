// Package server is the local app: paste a PR, let the user's Claude prepare the walkthrough,
// review it, and send the review to GitHub. It listens on 127.0.0.1 only, and every request
// needs the key from the address the app opened, so other pages and programs in the browser
// cannot reach it.
package server

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/kunalarneja/reviewtour/internal/doctor"
	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/pr"
	"github.com/kunalarneja/reviewtour/internal/publish"
	"github.com/kunalarneja/reviewtour/internal/render"
)

//go:embed home.html
var home []byte

// Server is the running app.
type Server struct {
	Store  *Store
	Head   func(repo string, n int) (string, error)
	Post   func(d *model.Decisions, body string, comment bool) (string, error)
	Opener func(url string)

	key, base, host string
	stop            func()
}

// New makes a server for a workspace folder.
func New(store *Store) *Server {
	b := make([]byte, 24)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return &Server{Store: store, Head: pr.HeadSHA, Post: publish.Post, Opener: OpenBrowser, key: hex.EncodeToString(b)}
}

// Run serves until ctx ends. Port 0 picks a free one.
func (s *Server) Run(ctx context.Context, port int, open bool) error {
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return fmt.Errorf("could not start on port %d (is reviewtour already running?): %w", port, err)
	}
	s.Attach(ln.Addr().String())
	ctx, s.stop = context.WithCancel(ctx)
	defer s.stop()
	me := Running{Base: s.base, Key: s.key}
	if err := writeFile(runningFile(s.Store.Root), me); err != nil {
		return err
	}
	defer func() {
		if b, err := os.ReadFile(runningFile(s.Store.Root)); err == nil && strings.Contains(string(b), s.key) {
			_ = os.Remove(runningFile(s.Store.Root)) // unless another app has replaced it
		}
	}()
	start := me.Address()
	fmt.Printf("reviewtour is running. Open:\n  %s\nWork is saved in %s. Press Ctrl+C to stop.\n", start, s.Store.Root)
	if open {
		s.Opener(start)
	}
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

// Attach tells the server which address it is reached at.
func (s *Server) Attach(host string) {
	s.host, s.base = host, "http://"+host
	s.Store.OnReady = func(j Job) {
		if j.OpenWhenReady {
			s.Opener(s.base + j.Path())
		}
	}
}

// Handler is the app behind its access checks.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, _ *http.Request) { writeHTML(w, home) })
	mux.HandleFunc("GET /api/ping", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]bool{"ok": true}) })
	mux.HandleFunc("POST /api/stop", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, 200, map[string]bool{"ok": true})
		if s.stop != nil {
			time.AfterFunc(200*time.Millisecond, s.stop) // after the answer is out
		}
	})
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/reviews", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, s.Store.List()) })
	mux.HandleFunc("POST /api/reviews", s.create)
	mux.HandleFunc("POST /api/reviews/{owner}/{repo}/{n}/retry", s.retry)
	mux.HandleFunc("GET /r/{owner}/{repo}/{n}/{$}", s.review)
	mux.HandleFunc("PUT /api/reviews/{owner}/{repo}/{n}/decisions", s.save)
	mux.HandleFunc("GET /api/reviews/{owner}/{repo}/{n}/preview", s.preview)
	mux.HandleFunc("GET /api/reviews/{owner}/{repo}/{n}/fresh", s.fresh)
	mux.HandleFunc("POST /api/reviews/{owner}/{repo}/{n}/submit", s.submit)
	return s.guard(mux)
}

// cookieName includes the port, because cookies are shared by every port of a host.
func cookieName(host string) string { return "reviewtour_" + host[strings.LastIndex(host, ":")+1:] }

func (s *Server) guard(next http.Handler) http.Handler {
	cookie := cookieName(s.host)
	same := func(v string) bool { return subtle.ConstantTimeCompare([]byte(v), []byte(s.key)) == 1 }
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-store")
		if r.Host != s.host { // a hostile domain pointed at 127.0.0.1
			http.Error(w, "wrong host", http.StatusForbidden)
			return
		}
		if r.Method == http.MethodGet && r.URL.Path == "/" && same(r.URL.Query().Get("key")) {
			http.SetCookie(w, &http.Cookie{Name: cookie, Value: s.key, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode})
			// A page that refreshes itself, not a redirect: a strict cookie is not sent on a
			// redirect that another program started.
			writeHTML(w, []byte(`<!doctype html><meta http-equiv="refresh" content="0;url=/"><title>reviewtour</title>`))
			return
		}
		c, err := r.Cookie(cookie)
		if err != nil || !same(c.Value) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprintln(w, "Open reviewtour from the address it printed when it started.")
			return
		}
		if r.Method != http.MethodGet {
			if o := r.Header.Get("Origin"); o != s.base || !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				http.Error(w, "not allowed", http.StatusForbidden)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, 30<<20)
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, map[string]any{"problems": doctor.Problems(doctor.Run(r.Context(), s.Store.Brain.Ready)), "folder": s.Store.Root})
}

func (s *Server) create(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Input
		Uploads []Upload `json:"uploads"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, fmt.Errorf("could not read the form (attachments can be 20 MB in total): %w", err))
		return
	}
	in.Files = nil
	if len(in.Uploads) > 0 {
		repo, n, err := pr.Parse(strings.TrimSpace(in.PR))
		if err == nil {
			in.Files, err = s.Store.Attach(repo, n, in.Uploads)
		}
		if err != nil {
			fail(w, 400, err)
			return
		}
	}
	job, err := s.Store.Start(in.Input)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, job)
}

func (s *Server) retry(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	var in struct {
		WithoutClaude bool `json:"without_claude"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, err)
		return
	}
	next := j.Input
	next.WithoutClaude = in.WithoutClaude
	job, err := s.Store.Start(next)
	if err != nil {
		fail(w, 400, err)
		return
	}
	writeJSON(w, 200, job)
}

func (s *Server) review(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	if j.HeadSHA == "" || (j.State != Ready && j.State != Submitted) {
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	t, err := s.Store.Tour(j)
	if err != nil {
		fail(w, 500, err)
		return
	}
	page, err := render.Served(t, render.App{API: "/api/reviews" + strings.TrimPrefix(j.Path(), "/r"), Saved: s.Store.Saved(j), Posted: j.ReviewURL})
	if err != nil {
		fail(w, 500, err)
		return
	}
	writeHTML(w, page)
}

func (s *Server) save(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	var in Saved
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, err)
		return
	}
	if in.Decisions.HeadSHA != j.HeadSHA {
		fail(w, 409, fmt.Errorf("this page is for an older version of the PR; reload it"))
		return
	}
	if err := s.Store.Save(j, in); err != nil {
		fail(w, 500, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"saved": true})
}

// draft loads what would be posted, after every check that needs no network.
func (s *Server) draft(j Job) (*model.Decisions, string, error) {
	t, err := s.Store.Tour(j)
	if err != nil {
		return nil, "", err
	}
	var sv Saved
	if err := json.Unmarshal(s.Store.Saved(j), &sv); err != nil || len(sv.Decisions.Items) == 0 {
		return nil, "", fmt.Errorf("decide at least one step or leave a comment first")
	}
	if err := publish.Check(&sv.Decisions, t); err != nil {
		return nil, "", err
	}
	return &sv.Decisions, publish.Body(&sv.Decisions, t), nil
}

func (s *Server) preview(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	d, body, err := s.draft(j)
	if err != nil {
		fail(w, 400, err)
		return
	}
	lines := publish.Lines(d)
	if lines == nil {
		lines = []model.Decision{}
	}
	writeJSON(w, 200, map[string]any{"body": body, "lines": lines})
}

func (s *Server) fresh(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	head, err := s.Head(j.Repo, j.Number)
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"fresh": head == j.HeadSHA})
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	j, ok := s.job(w, r)
	if !ok {
		return
	}
	var in struct {
		Comment bool   `json:"comment"`
		Body    string `json:"body"` // the text the reviewer saw, so nothing else is ever posted
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		fail(w, 400, err)
		return
	}
	d, body, err := s.draft(j)
	if err != nil {
		fail(w, 400, err)
		return
	}
	if in.Body != body {
		fail(w, 409, fmt.Errorf("your review changed after the preview; look at it again"))
		return
	}
	head, err := s.Head(j.Repo, j.Number)
	if err != nil {
		fail(w, 502, err)
		return
	}
	if err := publish.Fresh(d, head); err != nil {
		fail(w, 409, err)
		return
	}
	if !s.Store.BeginSubmit(j) {
		fail(w, 409, fmt.Errorf("this review is already being sent"))
		return
	}
	link, err := s.Post(d, body, in.Comment)
	s.Store.EndSubmit(j, link, in.Comment, err)
	if err != nil {
		fail(w, 502, err)
		return
	}
	writeJSON(w, 200, map[string]string{"url": link})
}

func (s *Server) job(w http.ResponseWriter, r *http.Request) (Job, bool) {
	n, _ := strconv.Atoi(r.PathValue("n"))
	j, ok := s.Store.Get(r.PathValue("owner")+"/"+r.PathValue("repo"), n)
	if !ok {
		fail(w, 404, fmt.Errorf("no such review"))
	}
	return j, ok
}

func fail(w http.ResponseWriter, code int, err error) {
	writeJSON(w, code, map[string]string{"error": err.Error()})
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeHTML(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = io.Copy(w, strings.NewReader(string(b)))
}

// OpenBrowser shows a page in the user's browser.
func OpenBrowser(u string) {
	name, args := "xdg-open", []string{u}
	switch runtime.GOOS {
	case "darwin":
		name = "open"
	case "windows":
		name, args = "rundll32", []string{"url.dll,FileProtocolHandler", u}
	}
	_ = exec.Command(name, args...).Start()
}

var safePart = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

// folder is where a PR's work lives: <root>/<owner>/<repo>/<number>.
func folder(root, repo string, n int) (string, error) {
	owner, name, _ := strings.Cut(repo, "/")
	for _, p := range []string{owner, name} {
		if !safePart.MatchString(p) || strings.Trim(p, ".") == "" {
			return "", fmt.Errorf("unexpected repository name %q", repo)
		}
	}
	return filepath.Join(root, owner, name, strconv.Itoa(n)), nil
}

func validLink(s string) bool {
	u, err := url.Parse(s)
	return err == nil && u.Scheme == "https" && u.Host != "" && !strings.ContainsAny(s, " \n\t")
}

func writeFile(path string, v any) error {
	b, ok := v.([]byte)
	if !ok {
		var err error
		if b, err = json.MarshalIndent(v, "", "  "); err != nil {
			return err
		}
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
