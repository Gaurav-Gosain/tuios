// Package releasenotes holds the release notes of the version this binary
// was released as, so a client can show them once after an update.
//
// Only the newest file in docs/release-notes goes into the binary, gzipped,
// with its file name in the gzip header. A release tags the commit that adds
// that file, so the newest file is the notes of the tagged version. Run
// `go generate ./internal/releasenotes` after a new file lands.
// TestArchiveMatchesNewestNotes fails while the archive is stale.
package releasenotes

//go:generate go run gen.go

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"strings"
	"sync"
)

//go:embed notes.md.gz
var packed []byte

var (
	loadOnce    sync.Once
	loadVersion string
	loadBody    string
)

func load() (string, string) {
	loadOnce.Do(func() {
		zr, err := gzip.NewReader(bytes.NewReader(packed))
		if err != nil {
			return
		}
		data, err := io.ReadAll(zr)
		if err != nil {
			return
		}
		loadVersion = strings.TrimSuffix(zr.Name, ".md")
		loadBody = string(data)
	})
	return loadVersion, loadBody
}

// Plain returns the notes without the pictures and the HTML of the release
// page: a line that is only a tag or only a picture goes, and so does a picture in
// a heading. The text inside a folded part stays.
func Plain(md string) string {
	var out strings.Builder
	blank, code := true, false
	for line := range strings.Lines(md) {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "```") {
			code = !code
		}
		if !code && (strings.HasPrefix(t, "<") && strings.HasSuffix(t, ">") || strings.HasPrefix(t, "![")) {
			continue
		}
		if t == "" && blank {
			continue
		}
		if !code && strings.HasPrefix(t, "#") {
			if before, after, ok := strings.Cut(line, "<img "); ok {
				_, rest, _ := strings.Cut(after, "> ")
				line = before + rest
			}
		}
		blank = t == ""
		out.WriteString(line)
	}
	return out.String()
}

// Current returns the version the embedded notes describe, such as
// "v0.13.3", and their Markdown text. Both are empty when the archive
// cannot be read.
func Current() (version, text string) { return load() }

// For returns the embedded notes when they describe the running version.
// The version may come with or without its leading v.
func For(running string) (text string, ok bool) {
	version, text := Current()
	if version == "" || text == "" {
		return "", false
	}
	if strings.TrimPrefix(running, "v") != strings.TrimPrefix(version, "v") {
		return "", false
	}
	return text, true
}
