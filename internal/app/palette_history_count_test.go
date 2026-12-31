package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestCommandLineCountUsesItsOwnRows(t *testing.T) {
	m := newNarrowOS(t, 120, 40)
	for i := range 11 {
		m.rememberCommandLine(fmt.Sprintf("list-windows -s work%d", i))
	}
	m.OpenCommandLine()
	for _, tc := range []struct{ q, want string }{
		{":", "11 commands"},
		{":list", "12 commands"},
	} {
		m.paletteList.Query.Set(tc.q)
		content, _, _ := m.renderCommandPalette()
		got := kitPlain(m, "palette", content)
		if !strings.Contains(got, tc.want) || strings.Contains(got, " of ") {
			t.Errorf("The count for %q should be %q. Got %q.", tc.q, tc.want, got)
		}
	}
}
