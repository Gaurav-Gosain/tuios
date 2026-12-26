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
