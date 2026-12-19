package watchtask

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

const gitTimeout = 5 * time.Second

type ignored struct {
	root string
	git  bool
	dirs map[string]bool
}

func readIgnored(root string) *ignored {
	ig := &ignored{root: root, dirs: map[string]bool{}}
	out, err := gitOutput(root, nil, "ls-files", "--others", "--ignored", "--exclude-standard", "--directory", "-z")
	if err != nil {
		return ig
	}
	ig.git = true
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name = strings.TrimSuffix(name, "/"); name != "" {
			ig.dirs[name] = true
		}
	}
	return ig
}

func (ig *ignored) skip(rel string) bool {
	for p := rel; p != "." && p != "" && p != "/"; p = parentOf(p) {
		if ig.dirs[p] || pathBase(p) == ".git" {
			return true
		}
	}
	return false
}

func (ig *ignored) filter(rels []string) []string {
	if !ig.git || len(rels) == 0 {
		return rels
	}
	var in bytes.Buffer
	for _, r := range rels {
		in.WriteString(r)
		in.WriteByte(0)
	}
	out, err := gitOutput(ig.root, &in, "check-ignore", "-z", "--stdin")
	if err != nil && len(out) == 0 {
		return rels
	}
	drop := map[string]bool{}
	for name := range strings.SplitSeq(string(out), "\x00") {
		drop[name] = true
	}
	kept := rels[:0]
	for _, r := range rels {
		if !drop[r] {
			kept = append(kept, r)
		}
	}
	return kept
}

func gitOutput(dir string, stdin *bytes.Buffer, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	cmd := childproc.Git(ctx, dir, args...)
	if stdin != nil {
		cmd.Stdin = stdin
	}
	return cmd.Output()
}

func parentOf(p string) string {
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		return p[:i]
	}
	return ""
}

func pathBase(p string) string {
	return p[strings.LastIndexByte(p, '/')+1:]
}

func relSlash(root, p string) (string, bool) {
	rel, err := filepath.Rel(root, p)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", false
	}
	return filepath.ToSlash(rel), true
}
