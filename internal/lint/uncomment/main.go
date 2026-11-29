// Command uncomment deletes the comments that TestNoNewInlineComments counts,
// in the Go files under each directory it is given. It checks that each file
// keeps the same Go tokens, formats it with gofmt, and writes it back.
//
//	go run ./internal/lint/uncomment ./internal/app
//	go test ./internal/lint -run TestNoNewInlineComments -update-comments
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"go/parser"
	"go/scanner"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lint"
)

func main() {
	failed := false
	total := 0
	for _, root := range os.Args[1:] {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			name := d.Name()
			if d.IsDir() {
				if p != root && (name == "testdata" || name == "vendor" || name == "node_modules" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_")) {
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(name, ".go") {
				return nil
			}
			n, err := clean(p, strings.HasSuffix(name, "_test.go"))
			if err != nil {
				fmt.Fprintf(os.Stderr, "%s: %v\n", p, err)
				failed = true
				return nil
			}
			total += n
			return nil
		})
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			failed = true
		}
	}
	fmt.Printf("removed %d comment lines\n", total)
	if failed {
		os.Exit(1)
	}
}

func clean(path string, isTest bool) (int, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return 0, err
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, path, src, parser.ParseComments|parser.SkipObjectResolution)
	if err != nil {
		return 0, err
	}
	found := lint.CommentsToRemove(fset, f, isTest)
	if len(found) == 0 {
		return 0, nil
	}
	type span struct{ s, e int }
	var spans []span
	lines := 0
	for _, c := range found {
		spans = append(spans, span{fset.Position(c.Comment.Pos()).Offset, fset.Position(c.Comment.End()).Offset})
		lines += c.Lines
	}
	slices.SortFunc(spans, func(a, b span) int { return b.s - a.s })
	out := slices.Clone(src)
	for _, sp := range spans {
		ls := bytes.LastIndexByte(out[:sp.s], '\n') + 1
		le := len(out)
		if i := bytes.IndexByte(out[sp.e:], '\n'); i >= 0 {
			le = sp.e + i
		}
		blankBefore := len(bytes.TrimSpace(out[ls:sp.s])) == 0
		blankAfter := len(bytes.TrimSpace(out[sp.e:le])) == 0
		switch {
		case blankBefore && blankAfter:
			end := le
			if end < len(out) {
				end++
			}
			out = append(out[:ls:ls], out[end:]...)
		case blankAfter:
			s := sp.s
			for s > ls && (out[s-1] == ' ' || out[s-1] == '\t') {
				s--
			}
			out = append(out[:s:s], out[sp.e:]...)
		default:
			e := sp.e
			for e < le && (out[e] == ' ' || out[e] == '\t') {
				e++
			}
			out = append(out[:sp.s:sp.s], out[e:]...)
		}
	}
	formatted, err := format.Source(out)
	if err != nil {
		return 0, fmt.Errorf("gofmt after the cut: %w", err)
	}
	if !sameTokens(src, formatted) {
		return 0, fmt.Errorf("the Go tokens changed")
	}
	info, err := os.Stat(path)
	if err != nil {
		return 0, err
	}
	return lines, os.WriteFile(path, formatted, info.Mode().Perm())
}

func sameTokens(a, b []byte) bool {
	ta, tb := tokens(a), tokens(b)
	return slices.Equal(ta, tb)
}

func tokens(src []byte) []string {
	var s scanner.Scanner
	fset := token.NewFileSet()
	s.Init(fset.AddFile("", -1, len(src)), src, nil, 0)
	var out []string
	for {
		_, tok, lit := s.Scan()
		if tok == token.EOF {
			return out
		}
		if tok == token.SEMICOLON {
			lit = ";"
		}
		out = append(out, tok.String()+" "+lit)
	}
}
