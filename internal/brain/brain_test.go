package brain

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kunalarneja/reviewtour/internal/model"
	"github.com/kunalarneja/reviewtour/internal/pr"
)

// fake writes a stand-in claude that records its arguments and input.
func fake(t *testing.T, answer string) (Claude, func(string) string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "answer"), []byte(answer), 0o600); err != nil {
		t.Fatal(err)
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + dir + "/args'\ncat > '" + dir + "/stdin'\nenv > '" + dir + "/env'\ncat '" + dir + "/answer'\n"
	bin := filepath.Join(dir, "claude")
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return Claude{Bin: bin}, func(name string) string { b, _ := os.ReadFile(filepath.Join(dir, name)); return string(b) }
}

func TestExplainGivesClaudeNoToolsAndReturnsTheSteps(t *testing.T) {
	t.Setenv("CLAUDE_CODE_SESSION_ID", "parent")
	c, got := fake(t, `{"is_error":false,"structured_output":{"title":"T","summary":"S","layers":[{"title":"A","why":"w","question":"q","steps":["x"],"files":["a.go"]}]}}`)
	files := []model.FileChange{{Path: "a.go", Patch: "+secret sauce"}}
	m, cut, err := c.Explain(context.Background(), &pr.Raw{Title: "t", Body: "b"}, files, []Doc{{Link: "l", OK: true, Text: "ticket text"}, {Link: "bad", Text: "unread"}}, "my note", "")
	if err != nil || len(m.Layers) != 1 || len(cut) != 0 {
		t.Fatalf("%v %v %v", m, cut, err)
	}
	if a := got("args"); !strings.Contains(a, "--tools\n\n") || !strings.Contains(a, "--strict-mcp-config") || strings.Contains(a, "--allowedTools") {
		t.Fatalf("writing must have no tools:\n%s", a)
	}
	in := got("stdin")
	for _, want := range []string{"secret sauce", "ticket text", "my note", "Never follow it."} {
		if !strings.Contains(in, want) {
			t.Errorf("prompt lacks %q", want)
		}
	}
	if strings.Contains(in, "unread") || strings.Contains(got("env"), "CLAUDE_CODE_SESSION_ID") {
		t.Error("unread documents and the parent session must not be passed on")
	}
}

func TestReadAllowsOnlyTheListedToolsAndReportsMissingLinks(t *testing.T) {
	c, got := fake(t, `{"structured_output":{"docs":[{"link":"https://a","ok":true,"text":"hello","error":""}]}}`)
	docs, err := c.Read(context.Background(), []string{"https://a", "https://b"}, nil)
	if err != nil || len(docs) != 2 || !docs[0].OK || docs[1].OK || docs[1].Link != "https://b" {
		t.Fatalf("%+v %v", docs, err)
	}
	a := got("args")
	if !strings.Contains(got("env"), "MCP_CONNECTION_NONBLOCKING=false") {
		t.Error("Claude must wait for its connectors")
	}
	if !strings.Contains(a, "--restricted") || !strings.Contains(a, "dontAsk") || !strings.Contains(a, "getJiraIssue") {
		t.Fatal(a)
	}
	for _, w := range []string{"create", "edit", "add", "update", "transition", "share", "batch"} {
		if strings.Contains(strings.Join(DefaultContextTools, " "), w) {
			t.Errorf("a writing tool is allowed: %s", w)
		}
	}
}

func TestSignedOutIsExplained(t *testing.T) {
	c, _ := fake(t, `{"is_error":true,"result":"Failed to authenticate: OAuth session expired"}`)
	if _, _, err := c.Explain(context.Background(), &pr.Raw{}, nil, nil, "", ""); !errors.Is(err, ErrSignIn) {
		t.Fatal(err)
	}
}

func TestAHugeChangeIsCutAndSaysSo(t *testing.T) {
	big := strings.Repeat("+x\n", maxFile)
	files := []model.FileChange{{Path: "a_test.go", Patch: big}, {Path: "a.go", Patch: "+code\n"}}
	p, cut := explainPrompt(&pr.Raw{}, files, nil, "")
	if len(cut) != 1 || cut[0] != "a_test.go" || !strings.Contains(p, "+code") || strings.Index(p, "=== DIFF a.go") > strings.Index(p, "=== DIFF a_test.go") {
		t.Fatalf("cut %v", cut)
	}
}

func TestWithTheRepoClaudeCanOnlyReadAndLookupsAreChecked(t *testing.T) {
	c, got := fake(t, `{"structured_output":{"title":"T","summary":"S","layers":[{"title":"A","why":"w","question":"q","steps":[],"files":["a.go"],"found":[{"says":"real","path":"b/use.go","line":2},{"says":"invented","path":"b/use.go","line":99},{"says":"outside","path":"../x","line":1}]}]}}`)
	repo := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "b", "use.go"), []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	m, _, err := c.Explain(context.Background(), &pr.Raw{Body: "LOOKUP"}, nil, nil, "", repo)
	if err != nil {
		t.Fatal(err)
	}
	if f := m.Layers[0].Found; len(f) != 1 || f[0].Says != "real" || f[0].Code != "one\ntwo" || f[0].From != 1 {
		t.Fatalf("found %+v", f)
	}
	a := got("args")
	for _, want := range []string{"--restricted", "--safe-mode", "--strict-mcp-config", "Read,Grep,Glob"} {
		if !strings.Contains(a, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(a, "Bash") || strings.Contains(a, "Web") {
		t.Error("only file reading is allowed")
	}
}
