package app

import (
	"strings"
	"testing"
)

func TestThemeSearchHint(t *testing.T) {
	m := newNarrowOS(t, 80, 24)
	m.OpenCommandPalette()
	m.paletteList.Query.Set("theme")
	out, _, _ := m.renderCommandPalette()
	plain := strings.ToLower(kitPlain(m, "palette", out))
	for _, want := range []string{"theme picker", "current", "preview", "edit theme"} {
		if !strings.Contains(plain, want) {
			t.Fatalf("lost %q in %s", want, plain)
		}
	}
}

func TestSmallPaletteKeepsQueryAndRun(t *testing.T) {
	m := newNarrowOS(t, 22, 14)
	m.OpenCommandPalette()
	for _, query := range []string{"show help", "share my look"} {
		m.paletteList.Query.Set(query)
		out, _, _ := m.renderCommandPalette()
		plain := kitPlain(m, "palette", out)
		if !strings.Contains(plain, query[len(query)-6:]) || strings.Contains(plain, " commands") || !strings.Contains(plain, "run") {
			t.Fatalf("query %q:\n%s", query, plain)
		}
	}
}
