//go:build ignore

// gen.go packs the text of the newest file in docs/release-notes, without its
// pictures, into notes.md.gz, the archive the releasenotes package embeds:
//
//	go generate ./internal/releasenotes
//
// The gzip header carries the file name and no time, so the same file gives
// the same bytes on the same Go version.
package main

import (
	"bytes"
	"compress/gzip"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/releasenotes"
)

var noteName = regexp.MustCompile(`^v(\d+)\.(\d+)\.(\d+)\.md$`)

func main() {
	dir := filepath.Join("..", "..", "docs", "release-notes")
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Fatal(err)
	}
	var best string
	var bestV [3]int
	for _, e := range entries {
		m := noteName.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		var v [3]int
		for i := range v {
			v[i], _ = strconv.Atoi(m[i+1])
		}
		if best == "" || compare(v, bestV) > 0 {
			best, bestV = e.Name(), v
		}
	}
	if best == "" {
		log.Fatalf("no vX.Y.Z.md file in %s", dir)
	}
	data, err := os.ReadFile(filepath.Join(dir, best))
	if err != nil {
		log.Fatal(err)
	}
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		log.Fatal(err)
	}
	zw.Name = best
	if _, err := zw.Write([]byte(releasenotes.Plain(string(data)))); err != nil {
		log.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("notes.md.gz", buf.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

func compare(a, b [3]int) int {
	for i := range a {
		if a[i] != b[i] {
			return a[i] - b[i]
		}
	}
	return 0
}
