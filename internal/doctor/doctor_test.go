package doctor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRunExplainsEachMissingPiece(t *testing.T) {
	ok := func(context.Context) error { return nil }
	signedOut := func(context.Context) error {
		return errors.New("your local Claude isn't signed in. Run: claude auth login")
	}
	for _, test := range []struct {
		name, gh string
		claude   func(context.Context) error
		want     []string
	}{
		{"all good", `[ "$1" = auth ] || echo "gh version 2.83.2"`, ok, nil},
		{"no gh", "", ok, []string{"isn't installed"}},
		{"old gh", `echo "gh version 2.40.0"`, ok, []string{"2.40 is too old"}},
		{"signed out of both", `[ "$1" = auth ] && exit 1; echo "gh version 2.83.2"`, signedOut, []string{"Fix: gh auth login", "Claude Code, signed in: your local Claude isn't signed in. Fix: claude auth login"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("PATH", dir)
			if test.gh != "" {
				if err := os.WriteFile(filepath.Join(dir, "gh"), []byte("#!/bin/sh\n"+test.gh+"\n"), 0o700); err != nil {
					t.Fatal(err)
				}
			}
			got := Problems(Run(context.Background(), test.claude))
			if len(got) != len(test.want) {
				t.Fatalf("got %v", got)
			}
			for i, w := range test.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("%q lacks %q", got[i], w)
				}
			}
		})
	}
}
