// Command glyphs prints the characters the browser build can draw, as a
// pyftsubset unicodes file. build.sh cuts the terminal fonts down to them.
//
// It reads lines from go list on stdin, each a package directory and then its
// Go and embedded files:
//
//	go list -deps -f '{{if not .Standard}}{{.Dir}}{{range .GoFiles}} {{.}}{{end}}{{range .EmbedFiles}} {{.}}{{end}}{{end}}' ./cmd/tuios-wasm
//
// The set is every character above ASCII in those files, written as itself or
// as a \u or \U escape, and the blocks a shell and its programs draw most:
// Latin-1 and Latin Extended-A, punctuation, arrows, technical symbols, box
// drawing, blocks, shapes, dingbats, braille and the powerline symbols.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

var blocks = [][2]rune{
	{0x20, 0x7e},
	{0xa0, 0x17f},
	{0x2000, 0x206f},
	{0x2190, 0x23ff},
	{0x2500, 0x27bf},
	{0x2800, 0x28ff},
	{0xe0a0, 0xe0d7},
}

var escape = regexp.MustCompile(`\\u([0-9a-fA-F]{4})|\\U([0-9a-fA-F]{8})`)

func main() {
	seen := map[rune]bool{}
	for _, b := range blocks {
		for r := b[0]; r <= b[1]; r++ {
			seen[r] = true
		}
	}
	in := bufio.NewScanner(os.Stdin)
	in.Buffer(nil, 1<<20)
	for in.Scan() {
		fields := strings.Fields(in.Text())
		if len(fields) < 2 {
			continue
		}
		for _, name := range fields[1:] {
			data, err := os.ReadFile(filepath.Join(fields[0], name))
			if err != nil {
				fmt.Fprintln(os.Stderr, "glyphs:", err)
				os.Exit(1)
			}
			for _, r := range string(data) {
				if r > 0x7e && r != 0xfffd {
					seen[r] = true
				}
			}
			for _, m := range escape.FindAllSubmatch(data, -1) {
				hex := m[1]
				if len(hex) == 0 {
					hex = m[2]
				}
				if n, err := strconv.ParseUint(string(hex), 16, 32); err == nil && n > 0x7e {
					seen[rune(n)] = true
				}
			}
		}
	}
	if err := in.Err(); err != nil {
		fmt.Fprintln(os.Stderr, "glyphs:", err)
		os.Exit(1)
	}
	runes := make([]rune, 0, len(seen))
	for r := range seen {
		runes = append(runes, r)
	}
	slices.Sort(runes)
	out := bufio.NewWriter(os.Stdout)
	for _, r := range runes {
		fmt.Fprintf(out, "U+%04X\n", r)
	}
	if err := out.Flush(); err != nil {
		fmt.Fprintln(os.Stderr, "glyphs:", err)
		os.Exit(1)
	}
}
