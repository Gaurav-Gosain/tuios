package app

import (
	"strings"
	"testing"
)

func TestPaletteCommandTitleMatchesInputMode(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	m.OpenCommandPalette()
	for _, tc := range []struct {
		files, partial bool
		query, want    string
	}{
		{true, false, ":notes", "Search files"},
		{true, true, ":notes", "Search files (partial)"},
		{false, false, " :list-sessions", "Run a tuios command"},
	} {
		m.fileSearch, m.fileSearchTruncated = tc.files, tc.partial
		m.paletteList.Query.Set(tc.query)
		content, _, _ := m.renderCommandPalette()
		got := strings.ToLower(kitPlain(m, "palette", content))
		if !strings.Contains(got, strings.ToLower(tc.want)) {
			t.Errorf("The title %q is missing from %q.", tc.want, got)
		}
	}
}
