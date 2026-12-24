package session

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func newReplayTerm(t *testing.T) (*vt.Emulator, *PTY) {
	t.Helper()
	t.Cleanup(func() {
		kittyReplayLogs.mu.Lock()
		kittyReplayLogs.logs, kittyReplayLogs.bytes = nil, 0
		kittyReplayLogs.mu.Unlock()
	})
	term := vt.NewEmulator(80, 24)
	s := &Session{}
	pty := &PTY{terminal: term, emit: func(SessionEvent) {}}
	pty.home.Store(s)
	t.Cleanup(func() { pty.kittyReplay.close() })
	s.setUpPaneTerminal(pty, term)
	return term, pty
}

func scrolledReplayRows(t *testing.T, alt bool, in string) map[int]int {
	t.Helper()
	term, pty := newReplayTerm(t)
	if alt {
		_, _ = term.WriteString("\x1b[?1049h\x1b[2J")
	}
	for id, row := range []int{1, 10, 20} {
		_, _ = fmt.Fprintf(term, "\x1b[%d;5H\x1b_Ga=T,f=32,s=1,v=1,t=d,i=%d,c=2,r=2,C=1,q=2;AAAA\x1b\\", row+1, id+1)
	}
	_, _ = term.WriteString(in)
	rows := map[int]int{}
	for _, r := range pty.kittyReplayLocked() {
		for id := 1; id <= 3; id++ {
			if strings.Contains(string(r.Body), fmt.Sprintf(",i=%d,", id)) {
				rows[id] = r.Row
			}
		}
	}
	return rows
}

func TestKittyReplayRowFollowsLineShifts(t *testing.T) {
	t.Run("the whole screen", func(t *testing.T) {
		got := scrolledReplayRows(t, true, "\x1b[24;1H"+strings.Repeat("\n", 6))
		if got[2] != 4 || got[3] != 14 {
			t.Fatalf("replay rows %v after a 6-line scroll, want image 2 on row 4 and image 3 on row 14", got)
		}
	})
	t.Run("inside DECSTBM margins", func(t *testing.T) {
		got := scrolledReplayRows(t, true, "\x1b[6;16r\x1b[16;1H"+strings.Repeat("\n", 3))
		if got[1] != 1 || got[2] != 7 || got[3] != 20 {
			t.Fatalf("replay rows %v after a 3-line scroll of rows 5 to 15, want 1, 7 and 20", got)
		}
	})
	t.Run("a line inserted on the main screen", func(t *testing.T) {
		got := scrolledReplayRows(t, false, "\x1b[6;1H\x1b[3L")
		if got[1] != 1 || got[2] != 13 || got[3] != 23 {
			t.Fatalf("replay rows %v after 3 lines were inserted at row 5, want 1, 13 and 23", got)
		}
	})
	t.Run("a placement that leaves the screen is dropped and its upload kept", func(t *testing.T) {
		term, pty := newReplayTerm(t)
		_, _ = term.WriteString("\x1b[?1049h\x1b[2J\x1b[11;5H" +
			"\x1b_Ga=t,f=32,s=1,v=1,t=d,i=9,q=2;AAAA\x1b\\\x1b_Ga=p,i=9,c=2,r=2,C=1,q=2\x1b\\")
		bodies := func() []string {
			var out []string
			for _, r := range pty.kittyReplayLocked() {
				out = append(out, string(r.Body))
			}
			return out
		}
		_, _ = term.WriteString("\x1b[24;1H" + strings.Repeat("\n", 10))
		if got := bodies(); len(got) != 2 {
			t.Fatalf("replay %q with the placement's row still on screen, want the upload and the placement", got)
		}
		_, _ = term.WriteString("\n")
		if got := bodies(); len(got) != 1 || !strings.Contains(got[0], "a=t") {
			t.Fatalf("replay %q after the placement's row left the screen, want the upload alone", got)
		}
	})
}

func TestKittyReplayAfterHistoryFills(t *testing.T) {
	term, pty := newReplayTerm(t)
	term.SetScrollbackMaxLines(50)
	_, _ = term.WriteString("\x1b[24;1H" + strings.Repeat("fill\n", 80))
	_, _ = term.WriteString("\x1b[11;5H\x1b_Ga=T,f=32,s=1,v=1,t=d,i=7,c=2,r=2,C=1,q=2;AAAA\x1b\\")
	check := func(want int) {
		t.Helper()
		got := pty.kittyReplayLocked()
		if len(got) != 1 || got[0].Row != want || got[0].Col != 4 {
			t.Fatalf("replay = %v, want one image at row %d, column 4", got, want)
		}
	}
	check(10)
	_, _ = term.WriteString("\x1b[24;1H" + strings.Repeat("\n", 6))
	check(4)
	_, _ = term.WriteString(strings.Repeat("\n", 6))
	check(-2)
	_, _ = term.WriteString(strings.Repeat("\n", 50))
	if got := pty.kittyReplayLocked(); len(got) != 0 {
		t.Fatalf("replayed an image after its row left history: %v", got)
	}
}
