// Package snapshot unpacks a repository at one commit so Claude can look things up in it.
// The files are untrusted: links are skipped, and files that give instructions to coding
// agents are left out, because a PR can change them to steer its own review.
package snapshot

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

const (
	maxFile  = 2 << 20
	maxTotal = 1 << 30
	maxFiles = 200_000
)

var agentFiles = regexp.MustCompile(`(?i)(^|/)((claude|agents|gemini)(\.local)?\.md$|\.mcp\.json$|\.cursorrules$|\.(claude|agents|codex|cursor|gemini)/|\.github/(copilot|instructions))`)

// Fetch downloads repo at sha with the user's gh login and unpacks it into dir.
func Fetch(ctx context.Context, repo, sha, dir string) error {
	cmd := exec.CommandContext(ctx, "gh", "api", "repos/"+repo+"/tarball/"+sha)
	var stderr strings.Builder
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	uerr := Unpack(out, dir)
	_, _ = io.Copy(io.Discard, out)
	if err := cmd.Wait(); err != nil {
		return fmt.Errorf("could not download the repository: %s", strings.TrimSpace(stderr.String()))
	}
	return uerr
}

// Unpack writes the regular files of a GitHub tarball under dir, without its top folder.
func Unpack(r io.Reader, dir string) error {
	gz, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	root, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	var total int64
	for n := 0; ; {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		_, name, _ := strings.Cut(h.Name, "/")
		if h.Typeflag != tar.TypeReg || name == "" || h.Size > maxFile || agentFiles.MatchString(name) || !filepath.IsLocal(name) {
			continue
		}
		if n++; n > maxFiles || total+h.Size > maxTotal {
			return errors.New("the repository is too large to unpack")
		}
		total += h.Size
		p := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			return err
		}
		f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue // names that differ only by case, on a disk that ignores case
		}
		if err != nil {
			return err
		}
		_, err = io.Copy(f, tr)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			return err
		}
	}
}

// Lines returns the code around a line, or false when that place does not exist.
func Lines(dir, path string, line, around int) (string, int, bool) {
	if line < 1 || !filepath.IsLocal(path) {
		return "", 0, false
	}
	f, err := os.Open(filepath.Join(dir, path))
	if err != nil {
		return "", 0, false
	}
	defer f.Close()
	from := max(1, line-around)
	var out []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), maxFile+1)
	n := 0
	for sc.Scan() {
		if n++; n > line+around {
			break
		}
		if n >= from {
			t := sc.Text()
			if r := []rune(t); len(r) > 200 {
				t = string(r[:200]) + "…"
			}
			out = append(out, t)
		}
	}
	if n < line {
		return "", 0, false
	}
	return strings.Join(out, "\n"), from, true
}
