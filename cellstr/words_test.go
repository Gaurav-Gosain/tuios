package cellstr

import (
	"slices"
	"strings"
	"testing"
)

func styledLines(s []string, width int) []string {
	lines := WrapStyled(s, width, func(s string) (string, bool) { return s, false }, func(_, part string) string { return part }, nil)
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = strings.Join(l, "")
	}
	return out
}

func TestWordWidths(t *testing.T) {
	for _, c := range []struct {
		text                       string
		cells, limit               int
		prefix, left, right, lines string
	}{
		{"abc", 3, 2, "ab", "…c", "a…", "ab|c"},
		{"a界b", 4, 3, "a界", "…b", "a…", "a界|b"},
		{"界a", 3, 1, "", "…", "…", "界|a"},
		{"e\u0301ab", 3, 2, "e\u0301a", "…b", "e\u0301…", "e\u0301a|b"},
		{"a👍🏽b", 4, 3, "a👍🏽", "…b", "a…", "a👍🏽|b"},
		{"👨‍👩‍👧ab", 4, 3, "👨‍👩‍👧a", "…ab", "👨‍👩‍👧…", "👨‍👩‍👧a|b"},
		{"a🇯🇵b", 4, 3, "a🇯🇵", "…b", "a…", "a🇯🇵|b"},
		{"❤️ab", 4, 3, "❤️a", "…ab", "❤️…", "❤️a|b"},
		{"a\u200bb", 2, 1, "a\u200b", "…", "…", "a\u200b|b"},
		{"\u200b", 0, 1, "\u200b", "\u200b", "\u200b", "\u200b"},
		{"abc", 3, 0, "", "", "", "a|b|c"},
	} {
		got := []string{Prefix(c.text, c.limit), CutLeft(c.text, c.limit, "…"), Cut(c.text, c.limit, "…"), strings.Join(styledLines([]string{c.text}, c.limit), "|")}
		want := []string{c.prefix, c.left, c.right, c.lines}
		if Width(c.text) != c.cells || !slices.Equal(got, want) {
			t.Errorf("%q at %d: width %d, got %q, want %d, %q", c.text, c.limit, Width(c.text), got, c.cells, want)
		}
		if c.limit > 0 {
			words := WrapWords(strings.FieldsSeq(c.text), c.limit, "…")
			if !slices.Equal(words, []string{c.right}) {
				t.Errorf("plain %q: got %q, want %q", c.text, words, c.right)
			}
		}
	}
}

func TestStyledWordBoundaries(t *testing.T) {
	for _, c := range []struct {
		runs []string
		want string
	}{
		{[]string{"a b", "cd e"}, "a|bcd|e"},
		{[]string{"a\n\nb"}, "a||b"},
		{[]string{" a  ", "b "}, "a  b"},
		{[]string{"a ", " b"}, "a  b"},
	} {
		if got := strings.Join(styledLines(c.runs, 4), "|"); got != c.want {
			t.Errorf("%q: got %q, want %q", c.runs, got, c.want)
		}
	}
}
