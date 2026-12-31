package session

import (
	"slices"
	"testing"

	"github.com/charmbracelet/x/ansi/kitty"
)

func TestKittyReplayNamesThePlaceOfAPrintedPicture(t *testing.T) {
	cells := string(kitty.Placeholder) + string(kitty.Diacritic(0)) + string(kitty.Diacritic(0))
	term, pty := newReplayTerm(t)
	_, _ = term.WriteString("\x1b_Ga=t,f=32,s=1,v=1,t=d,i=7,q=2;AAAA\x1b\\\x1b_Ga=p,U=1,i=7,c=2,r=1,q=2\x1b\\" +
		"\x1b[4;5H\x1b[38;5;7m" + cells + "\x1b[39m\x1b[13;5H\x1b[38;5;7m" + cells + "\x1b[39m")
	var got []string
	rows := map[string]int{}
	for _, r := range pty.kittyReplayLocked() {
		got = append(got, string(r.Body))
		rows[string(r.Body)] = r.Row
	}
	const want = "Ga=p,i=7,C=1,q=2,p=4294967294,c=2,r=1"
	if len(got) != 3 || !slices.Contains(got, want) || rows[want] != 12 {
		t.Fatalf("the replay is %q on rows %v, want %q one time on row 12", got, rows, want)
	}
}
