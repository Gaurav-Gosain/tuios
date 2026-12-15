package glint

import (
	"strings"
	"testing"
)

// TestKwTables checks every keyword table against a plain map: each word
// is found with the class of its first group, and near misses are not.
func TestKwTables(t *testing.T) {
	check := func(name string, groups []kwGroup, ci bool, tab *kwTable) {
		want := map[string]Class{}
		for _, g := range groups {
			for w := range fields(g.words) {
				k := w
				if ci {
					k = lowerASCII(w)
				}
				if _, ok := want[k]; !ok {
					want[k] = g.c
				}
			}
		}
		probe := func(w string) {
			k := w
			if ci {
				k = lowerASCII(w)
			}
			c, ok := want[k]
			e, got := tab.find(w)
			if got != ok || (ok && e.c != c) {
				t.Errorf("%s: find(%q) = %v %v, want %v %v", name, w, e.c, got, c, ok)
			}
			// The same word inside a longer line, so the eight-byte load
			// path runs too.
			s := "(" + w + ")........"
			e, got = tab.findAt(s, 1, 1+len(w))
			if got != ok || (ok && e.c != c) {
				t.Errorf("%s: findAt(%q) = %v %v, want %v %v", name, w, e.c, got, c, ok)
			}
		}
		for w := range want {
			probe(w)
			probe(w + "x")
			probe(w[:len(w)-1] + "\xc3")
			if len(w) > 1 {
				probe(w[:len(w)-1])
			}
			probe(strings.ToUpper(w))
		}
	}
	ciGroups := []kwGroup{{c: Keyword, words: "select from where insert_into a Zz longkeyword_ab"}, {c: KeywordType, words: "INT varchar"}}
	check("ci", ciGroups, true, buildKw(ciGroups, true))
	for _, l := range langs {
		if l.code != nil {
			check(l.name, l.code.kw, l.code.ci, l.code.table())
		}
		if l.shell != nil {
			check(l.name+" shell", l.shell.kw, false, l.shell.lazy.get(l.shell.kw, false))
		}
	}
}
