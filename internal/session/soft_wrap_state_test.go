package session

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"tuios.dev/vt"
)

// A snapshot writes cells, and cells say nothing about whether a row wrapped.
// These tests hold ApplyTerminalState to the flags the sending emulator had,
// on whichever backend the build selects.

const wrapW, wrapH = 10, 4

func wrapTerm(t *testing.T, input string) vt.Terminal {
	t.Helper()
	term := vt.NewWithScrollback(wrapW, wrapH, 100)
	t.Cleanup(func() { _ = term.Close() })
	if _, err := term.Write([]byte(input)); err != nil {
		t.Fatal(err)
	}
	return term
}

func rowWraps(t *testing.T, term vt.Terminal) []bool {
	t.Helper()
	out := make([]bool, wrapH)
	for y := range out {
		out[y], _ = term.RowSoftWrapped(y)
	}
	return out
}

func sameFlags(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// The reviewer's case. The client's emulator survived a workspace switch
// holding a row that wrapped. While it was away the pane printed a URL that
// fills its row and ends with a newline, then a line a URL could carry on
// into. Applied over the old screen, the snapshot must leave row 0 ending,
// or hints and the link hover join "http://b.c" and "foo.bar/zz".
func TestApplyTerminalStateClearsStaleWraps(t *testing.T) {
	client := wrapTerm(t, "0123456789abc")
	if w, _ := client.RowSoftWrapped(0); !w {
		t.Fatal("the fixture needs a wrapped row 0 on the client")
	}
	daemon := wrapTerm(t, "\x1b[2J\x1b[Hhttp://b.c\r\nfoo.bar/zz")
	if w, _ := daemon.RowSoftWrapped(0); w {
		t.Fatal("the daemon's row 0 ends with a newline and must not read as wrapped")
	}

	state := TerminalStateOf(daemon, wrapW, wrapH, 100, client.ScrollbackLen())
	ApplyTerminalState(client, state)

	if got := rowWraps(t, client); !sameFlags(got, rowWraps(t, daemon)) {
		t.Errorf("client wrap flags %v, daemon's %v", got, rowWraps(t, daemon))
	}
	if cell := client.CellAt(0, 1); cell == nil || cell.Content != "f" {
		t.Fatalf("the snapshot did not land: row 1 starts with %v", cell)
	}
}

// A snapshot from a peer that predates the flags carries none, which reads
// as no row wrapped: stale flags go, and nothing is joined by guesswork.
func TestApplyTerminalStateWithoutWrapBitsClearsFlags(t *testing.T) {
	client := wrapTerm(t, "0123456789abc")
	daemon := wrapTerm(t, "http://b.c\r\nfoo.bar/zz")
	state := TerminalStateOf(daemon, wrapW, wrapH, 100, client.ScrollbackLen())
	state.ScreenWraps, state.ScrollbackWraps = nil, nil // an old peer
	ApplyTerminalState(client, state)
	for y, w := range rowWraps(t, client) {
		if w {
			t.Errorf("row %d reads as wrapped after a snapshot that carries no flags", y)
		}
	}
}

// The positive half, and the loss on attach this fixes: an emulator rebuilt
// from a snapshot gets the wraps the pane had, on the screen and in the
// history, the newest history row included. That row carries on into the
// screen, so it is where a later width change joins the history to the
// screen: rebuilt and daemon emulators must reflow to the same rows, wider
// and narrower. Row one of each input pair wraps and the pairs end with a
// newline, enough of them to push the first pairs into history. "fresh" is
// the emulator an attach rebuilds; "surviving" is one a workspace switch
// kept, which already holds the oldest history rows and is sent only the
// rest. "surviving-autowrap-off" left while the guest had autowrap off, after
// the rows the snapshot sends had wrapped. The guest ends with its cursor on
// the second row: libghostty keeps the rows above the cursor in place when
// the pane grows, and counts the rows that continue a wrapped one to do it.
func TestApplyTerminalStateCarriesWraps(t *testing.T) {
	pair := "0123456789abc\r\n"
	awmOff := "h\r\n" + pair + "0123456789abc\x1b[?7l"
	for _, tc := range []struct {
		name, stream, prior string
	}{
		{"fresh", strings.Repeat(pair, 4), ""},
		{"surviving", strings.Repeat(pair, 4), strings.Repeat(pair, 3)},
		{"surviving-autowrap-off", awmOff + "\r\nc\r\nd\r\ne", awmOff},
	} {
		for _, size := range [][2]int{{wrapW + 6, wrapH}, {wrapW - 4, wrapH}, {wrapW - 4, wrapH + 3}} {
			t.Run(fmt.Sprintf("%s/to-%dx%d", tc.name, size[0], size[1]), func(t *testing.T) {
				daemon := wrapTerm(t, tc.stream+"\x1b[2;1H")
				client := wrapTerm(t, tc.prior)

				state := TerminalStateOf(daemon, wrapW, wrapH, 100, client.ScrollbackLen())
				ApplyTerminalState(client, state)

				if got, want := rowWraps(t, client), rowWraps(t, daemon); !sameFlags(got, want) {
					t.Errorf("screen wrap flags %v, want %v", got, want)
				}
				n := daemon.ScrollbackLen()
				if client.ScrollbackLen() != n {
					t.Fatalf("history holds %d rows, want %d", client.ScrollbackLen(), n)
				}
				for i := range n {
					got, _ := client.ScrollbackSoftWrapped(i)
					want, _ := daemon.ScrollbackSoftWrapped(i)
					if got != want {
						t.Errorf("history row %d (%q): wrapped = %v, want %v", i, client.ScrollbackLine(i).String(), got, want)
					}
				}

				daemon.Resize(size[0], size[1])
				client.Resize(size[0], size[1])
				if got, want := historyText(client), historyText(daemon); !slices.Equal(got, want) {
					t.Errorf("history after a resize %q, want %q", got, want)
				}
				if got, want := client.String(), daemon.String(); got != want {
					t.Errorf("screen after a resize %q, want %q", got, want)
				}
				if got, want := client.CursorPosition(), daemon.CursorPosition(); got != want {
					t.Errorf("cursor after a resize %v, want %v", got, want)
				}
			})
		}
	}
}

// historyText is each history row's text, oldest first.
func historyText(term vt.Terminal) []string {
	out := make([]string, term.ScrollbackLen())
	for i := range out {
		out[i] = term.ScrollbackLine(i).String()
	}
	return out
}
