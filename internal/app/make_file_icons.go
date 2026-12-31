//go:build ignore

package main

import (
	"bytes"
	"compress/gzip"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
)

var entry = regexp.MustCompile(`^\s*"([^"\\]+)":\s*\{Icon: "([^"\\]+)", Color: "([^"\\]+)"\},\s*$`)

func table(dir, file string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "internal", "icons", "icons_by_"+file+".go"))
	if err != nil {
		panic(err)
	}
	var rows []string
	for line := range strings.Lines(string(raw)) {
		if !strings.Contains(line, "Icon:") {
			continue
		}
		parts := entry.FindStringSubmatch(line)
		if len(parts) != 4 {
			panic("unexpected go-devicons entry: " + line)
		}
		rows = append(rows, strings.Join(parts[1:], "\t"))
	}
	if len(rows) == 0 {
		panic("no entries in " + file)
	}
	return strings.Join(rows, "\n")
}

func main() {
	path, err := exec.Command("go", "list", "-f", "{{.Dir}}", "github.com/epilande/go-devicons").Output()
	if err != nil {
		panic(err)
	}
	dir := strings.TrimSpace(string(path))
	payload := table(dir, "filename") + "\x00" + table(dir, "file_extension")
	var buf bytes.Buffer
	zw, err := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if err != nil {
		panic(err)
	}
	if _, err := zw.Write([]byte(payload)); err != nil {
		panic(err)
	}
	if err := zw.Close(); err != nil {
		panic(err)
	}
	if err := os.WriteFile("file_icons.txt.gz", buf.Bytes(), 0o644); err != nil {
		panic(err)
	}
}
