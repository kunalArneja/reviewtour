// Package doctor checks what reviewtour needs and says how to fix what is missing.
package doctor

import (
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Check is one requirement.
type Check struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
	Need string `json:"need"` // what is wrong, empty when OK
	Fix  string `json:"fix"`  // the command or page that fixes it
}

var version = regexp.MustCompile(`(\d+)\.(\d+)`)

// Run checks everything. claude reports whether the local Claude can be used.
func Run(ctx context.Context, claude func(context.Context) error) []Check {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	gh := Check{Name: "GitHub command line (gh)", OK: true}
	in := Check{Name: "Signed in to GitHub", OK: true}
	out, err := exec.CommandContext(ctx, "gh", "--version").Output()
	switch m := version.FindStringSubmatch(string(out)); {
	case errors.Is(err, exec.ErrNotFound):
		gh = Check{Name: gh.Name, Need: "it isn't installed", Fix: "https://cli.github.com"}
	case err != nil:
		gh = Check{Name: gh.Name, Need: "it doesn't start: " + err.Error(), Fix: "https://cli.github.com"}
	case m != nil && old(m[1], m[2]):
		gh = Check{Name: gh.Name, Need: "version " + m[0] + " is too old; 2.48 or later is needed", Fix: "https://cli.github.com"}
	}
	if gh.OK && exec.CommandContext(ctx, "gh", "auth", "token").Run() != nil {
		in = Check{Name: in.Name, Need: "you aren't signed in", Fix: "gh auth login"}
	}
	checks := []Check{gh}
	if gh.OK {
		checks = append(checks, in)
	}
	c := Check{Name: "Claude Code, signed in", OK: true}
	if err := claude(ctx); err != nil {
		need, fix, _ := strings.Cut(err.Error(), ": ")
		need = strings.TrimSuffix(need, ". Run")
		c = Check{Name: c.Name, Need: need, Fix: fix}
	}
	return append(checks, c)
}

func old(major, minor string) bool {
	a, _ := strconv.Atoi(major)
	b, _ := strconv.Atoi(minor)
	return a < 2 || a == 2 && b < 48
}

// Problems lists what is missing, one line each.
func Problems(cs []Check) []string {
	out := []string{}
	for _, c := range cs {
		if !c.OK {
			out = append(out, c.Name+": "+c.Need+". Fix: "+c.Fix)
		}
	}
	return out
}
