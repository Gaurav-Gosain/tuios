//go:build mygo0

package phone

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
)

// TestTouchOpensALink fills a pane with links. A touch opens the link, a long
// press copies it, a touch on other text opens nothing, and a program that
// takes the mouse gets the touch.
func TestTouchOpensALink(t *testing.T) {
	const url = "https://example.com/docs"
	fill := func(line string) *fingerRig {
		p := &typedPane{artPane: artPane{termview.New(40, 20, TermPalette(NewStyle(true)), nil)}}
		_, _ = p.t.Write([]byte(strings.TrimSuffix(strings.Repeat(line+"\r\n", 20), "\r\n")))
		return fingerApp(t, p)
	}
	named := "\x1b]8;;" + url + "\x1b\\" + strings.Repeat("words ", 6) + "\x1b]8;;\x1b\\"
	tap := func(f *fingerRig) []string {
		f.down()
		f.up()
		f.rest()
		return f.tt.OpenedURLs()
	}
	for name, c := range map[string]struct {
		line string
		want []string
	}{
		"a named link":    {named, []string{url}},
		"a written link":  {"see " + url + " now", []string{url}},
		"other text":      {strings.Repeat("words ", 6), nil},
		"a file link":     {strings.ReplaceAll(named, url, "file:///etc/passwd"), nil},
		"a mouse program": {mouseModes + named, nil},
	} {
		if got := tap(fill(c.line)); !slices.Equal(got, c.want) {
			t.Errorf("%s: a touch opened %q, want %q", name, got, c.want)
		}
	}

	f := fill(named)
	copied := ""
	f.a.Hooks.Copy = func(s string) { copied = s }
	f.down()
	f.tt.Advance(700 * time.Millisecond)
	frames(f.tt)
	f.up()
	f.rest()
	if copied != url || len(f.tt.OpenedURLs()) != 0 || !f.tt.HasText("Copied the link.") {
		t.Errorf("a long press copied %q and opened %q: %q", copied, f.tt.OpenedURLs(), f.tt.Texts())
	}
}
