// Command tsgo writes FILE.gts.ref beside each corpus file: the highlight
// capture of each run of bytes from gotreesitter's grammars and highlight
// queries. The rows have the same layout as tsref.lua writes (row, start
// column, end column, capture), so the accuracy check reads either. Set
// REF=gts there to score against these files.
package main

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter/grammars"
)

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: tsgo CORPUS...")
		os.Exit(2)
	}
	for _, root := range os.Args[1:] {
		dirs, err := os.ReadDir(root)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		for _, d := range dirs {
			if !d.IsDir() {
				continue
			}
			for _, p := range files(filepath.Join(root, d.Name())) {
				lang, err := one(d.Name(), p)
				if err != nil {
					fmt.Printf("%s\tERROR\t%v\n", p, err)
					continue
				}
				fmt.Printf("%s\t%s\n", p, lang)
			}
		}
	}
}

func files(dir string) []string {
	var out []string
	ents, _ := os.ReadDir(dir)
	for _, e := range ents {
		n := e.Name()
		if strings.HasSuffix(n, ".ref") || n == "SOURCES" {
			continue
		}
		p := filepath.Join(dir, n)
		if e.IsDir() {
			out = append(out, files(p)...)
			continue
		}
		out = append(out, p)
	}
	return out
}

var alias = map[string]string{
	"csharp": "c_sharp", "objective-c": "objc", "protobuf": "proto",
	"terraform": "hcl", "systemverilog": "verilog",
}

func entry(dir, path string) *grammars.LangEntry {
	names := []string{dir}
	if i := strings.LastIndexByte(dir, '-'); i > 0 && len(dir)-i == 2 {
		names = append(names, dir[:i])
	}
	names = append(names, strings.TrimRight(dir, "0123456789"))
	for _, name := range names {
		if a, ok := alias[name]; ok {
			name = a
		}
		if e := grammars.DetectLanguageByName(name); e != nil {
			return e
		}
	}
	return grammars.DetectLanguage(filepath.Base(path))
}

func one(dir, path string) (string, error) {
	out := path + ".gts.ref"
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	src := strings.ReplaceAll(string(data), "\r\n", "\n")
	src = strings.TrimSuffix(src, "\n")
	e := entry(dir, path)
	if e == nil {
		os.WriteFile(out, []byte("ERROR no grammar\n"), 0o644)
		return "", fmt.Errorf("no grammar")
	}
	h, err := e.NewHighlighter()
	if err != nil {
		os.WriteFile(out, []byte("ERROR "+err.Error()+"\n"), 0o644)
		return "", err
	}
	b := []byte(src)
	ranges := h.Highlight(b)
	starts := []int{0}
	for i, c := range b {
		if c == '\n' {
			starts = append(starts, i+1)
		}
	}
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	w := bufio.NewWriter(f)
	row := 0
	for _, r := range ranges {
		s, en := int(r.StartByte), int(r.EndByte)
		if en > len(b) {
			en = len(b)
		}
		if row >= len(starts) || starts[row] > s {
			row = 0
		}
		for row+1 < len(starts) && starts[row+1] <= s {
			row++
		}
		for rr := row; s < en; rr++ {
			lineEnd := len(b)
			if rr+1 < len(starts) {
				lineEnd = starts[rr+1] - 1
			}
			e2 := min(en, lineEnd)
			if e2 > s {
				fmt.Fprintf(w, "%d %d %d %s\n", rr, s-starts[rr], e2-starts[rr], r.Capture)
			}
			if rr+1 >= len(starts) {
				break
			}
			s = starts[rr+1]
		}
	}
	w.Flush()
	f.Close()
	return e.Name, nil
}
