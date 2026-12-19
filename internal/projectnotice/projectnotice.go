// Package projectnotice finds and reads a project notice: a short Markdown
// file at .tuios/notice.md that tuios shows when a session opens in the
// project. The notice is project content, so it shows only after the person
// trusts it, with the same path and content hash rule as project tapes.
package projectnotice

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/tape/trust"
	"github.com/pelletier/go-toml/v2"
)

// RelPath is where the notice lives, relative to the project root.
var RelPath = filepath.Join(".tuios", "notice.md")

// Show values.
const (
	ShowOnce   = "once"
	ShowAlways = "always"
)

// Notice is a notice read from disk and checked against the trust store.
type Notice struct {
	// Root is the project folder, the parent of .tuios.
	Root string
	// Path is the canonical path of notice.md, the trust key.
	Path   string
	Hash   string
	Status trust.Status
	// Title, Show and Body come from the file. Body is empty unless the
	// notice is trusted.
	Title, Show, Body string
	// Raw is the exact file content that Hash covers, for a trust prompt.
	Raw []byte
	// Reason says why an ineligible notice cannot be trusted.
	Reason string
}

// Find walks up from dir to the nearest folder with .tuios/notice.md. It
// stops at the home folder and at the root of a git work tree.
func Find(dir string) (string, bool) {
	home, _ := os.UserHomeDir()
	dir = filepath.Clean(dir)
	for {
		p := filepath.Join(dir, RelPath)
		if fi, err := os.Lstat(p); err == nil && !fi.IsDir() {
			return p, true
		}
		if dir == home {
			return "", false
		}
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return "", false
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", false
		}
		dir = up
	}
}

// Load finds the notice for dir and checks it. ok is false when there is no
// notice.
func Load(store *trust.Store, dir string) (n Notice, ok bool) {
	p, found := Find(dir)
	if !found {
		return Notice{}, false
	}
	return Check(store, p), true
}

// Check reads the notice at path once and checks it against store.
func Check(store *trust.Store, path string) Notice {
	res, _ := store.Check(path)
	n := Notice{
		Root:   filepath.Dir(filepath.Dir(path)),
		Path:   res.Path,
		Hash:   res.Hash,
		Status: res.Status,
		Raw:    res.Content,
		Reason: res.Reason,
	}
	if res.Path != "" {
		n.Root = filepath.Dir(filepath.Dir(res.Path))
	}
	n.Title, n.Show, n.Body = Parse(res.Content)
	if n.Status != trust.StatusTrusted {
		n.Body = ""
	}
	return n
}

type frontMatter struct {
	Title string `toml:"title"`
	Show  string `toml:"show"`
}

var bom = []byte{0xef, 0xbb, 0xbf}

// Parse splits optional TOML front matter between +++ lines from the
// Markdown body. Show is ShowOnce unless the front matter says "always".
func Parse(content []byte) (title, show, body string) {
	show = ShowOnce
	text := string(bytes.TrimPrefix(content, bom))
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if rest, ok := strings.CutPrefix(text, "+++\n"); ok {
		if head, tail, ok := strings.Cut(rest, "\n+++"); ok {
			var fm frontMatter
			if toml.Unmarshal([]byte(head), &fm) == nil {
				title = strings.TrimSpace(fm.Title)
				if fm.Show == ShowAlways {
					show = ShowAlways
				}
			}
			text = strings.TrimPrefix(tail, "\n")
		}
	}
	return title, show, strings.TrimSpace(text)
}

// Key names one version of a notice for the once rule: an edit shows it
// again.
func (n Notice) Key() string { return n.Path + "\x00" + n.Hash }
