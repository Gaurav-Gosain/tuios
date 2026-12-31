//go:build !js

package app

import (
	"strings"
	"testing"
)

func TestHelpSearchExplainsAnEmptyList(t *testing.T) {
	for _, tc := range []struct{ query, want string }{
		{"?", "Type at least three characters to search the help."},
		{"?ab", "Type at least three characters to search the help."},
		{"?xxzzqq99771", "No help topics match. Try another word."},
	} {
		m := newNarrowOS(t, 120, 40)
		m.OpenHelpSearch()
		m.paletteList.Query.Set(tc.query)
		content, _, _ := m.renderCommandPalette()
		got := strings.ToLower(kitPlain(m, "palette", content))
		if !strings.Contains(got, "search the help") || m.paletteEmpty() != tc.want {
			t.Errorf("The help search for %q shows %q.", tc.query, got)
		}
		m.ActivateCommandPalette()
		if n := len(m.Notifications); n == 0 || m.Notifications[n-1].Message != tc.want {
			t.Errorf("Enter gave the wrong hint for %q.", tc.query)
		}
	}
}
