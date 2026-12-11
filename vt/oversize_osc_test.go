package vt

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// TestAnOversizedTitleIsClampedWhenSet: a title of megabytes, pushed onto the
// title stack and set again, went whole into every snapshot of the pane, so
// a pane could make a snapshot larger than the client takes. The emulator
// must keep at most MaxTitleBytes of a title, an icon name and each entry of
// the stack.
func TestAnOversizedTitleIsClampedWhenSet(t *testing.T) {
	e := NewEmulator(40, 4)
	big := strings.Repeat("\xc3\xa9", 512<<10)
	_, _ = e.Write([]byte("\x1b]0;" + big + "\x07\x1b[22t\x1b]2;" + big + "x\x07\x1b]1;" + big + "\x07"))
	ti := e.Titles()
	for name, s := range map[string]string{"title": ti.Title, "icon": ti.Icon, "explicit icon": ti.ExplicitIcon} {
		if len(s) > MaxTitleBytes {
			t.Errorf("ASSERTION: the %s keeps %d bytes, want at most %d", name, len(s), MaxTitleBytes)
		}
		if !utf8.ValidString(s) {
			t.Errorf("the %s was cut inside a character", name)
		}
	}
	if len(ti.Stack) != 1 {
		t.Fatalf("setup: the stack holds %d entries, want 1", len(ti.Stack))
	}
	if n := len(ti.Stack[0].Title) + len(ti.Stack[0].Icon); n > 2*MaxTitleBytes {
		t.Errorf("ASSERTION: the stack entry keeps %d bytes, want at most %d", n, 2*MaxTitleBytes)
	}
	if !strings.HasPrefix(ti.Title, "\xc3\xa9\xc3\xa9") {
		t.Errorf("the clamped title lost its start")
	}
}

// TestAnOversizedLinkIsNotKept: every cell of an OSC 8 link held its whole
// address, and a pane could fill the memory of the daemon with one long link
// per cell. A link whose address or parameters are longer than MaxHostLinkURI
// is drawn as plain text. A link of normal length stays.
func TestAnOversizedLinkIsNotKept(t *testing.T) {
	e := NewEmulator(40, 4)
	long := "https://example.com/" + strings.Repeat("a", MaxHostLinkURI)
	_, _ = e.Write([]byte("\x1b]8;;" + long + "\x1b\\A\x1b]8;id=" + strings.Repeat("p", MaxHostLinkURI) + ";https://example.com/\x1b\\B\x1b]8;;https://example.com/ok\x1b\\C\x1b]8;;\x1b\\"))
	if c := e.CellAt(0, 0); c == nil || c.Content != "A" || c.Link.URL != "" {
		t.Errorf("ASSERTION: the first cell keeps a long link address: %d bytes", len(c.Link.URL))
	}
	if c := e.CellAt(1, 0); c == nil || c.Content != "B" || c.Link.URL != "" {
		t.Errorf("ASSERTION: the second cell keeps long link parameters: %d bytes", len(c.Link.Params))
	}
	if c := e.CellAt(2, 0); c == nil || c.Link.URL != "https://example.com/ok" {
		t.Errorf("a link of normal length was dropped: %+v", c)
	}
}
