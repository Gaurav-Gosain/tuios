package session

import (
	"bytes"
	"encoding/gob"
	"reflect"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func upgradePictures(t *testing.T, from *PTY) *PTY {
	t.Helper()
	var out, in handoffPane
	out.State, out.Live = from.handoffCapture()
	b, err := encodeGob(out)
	if err != nil {
		t.Fatal(err)
	}
	if err := gob.NewDecoder(bytes.NewReader(b)).Decode(&in); err != nil {
		t.Fatal(err)
	}
	term, to := newReplayTerm(t)
	ApplyTerminalState(term, in.State)
	to.restoreLive(in.Live)
	return to
}

// TestAnUpgradeKeepsThePicturesOfAPane: a client that attaches after an
// upgrade gets the same picture commands and sixel images, at the same rows,
// as one that attaches before it. An upload that was cut in two by the upgrade
// goes on after it.
func TestAnUpgradeKeepsThePicturesOfAPane(t *testing.T) {
	term, before := newReplayTerm(t)
	term.SetSixelAdvertised(func() bool { return true })
	_, _ = term.WriteString(strings.Repeat("line\r\n", handoffHistoryRows+200) +
		"\x1b[5;7H\x1b_Ga=T,f=32,s=1,v=1,t=d,i=1,c=2,r=2,C=1,q=2;AAAA\x1b\\" +
		"\x1b[9;3H\x1bP0;1;0q\"1;1;10;20#0;2;100;0;0#0!10~-!10~-!10~-!10~\x1b\\" +
		"\x1b[15;2H\x1b_Ga=T,f=32,s=1,v=2,t=d,i=2,m=1,C=1,q=2;AAAA\x1b\\")
	after := upgradePictures(t, before)
	rest := "\x1b_Gm=0;BBBB\x1b\\"
	for _, p := range []*PTY{before, after} {
		_, _ = p.terminal.Write([]byte(rest))
	}
	if want, got := before.kittyReplayLocked(), after.kittyReplayLocked(); len(want) != 3 || !reflect.DeepEqual(got, want) {
		t.Errorf("after the upgrade a client draws %+v, want %+v", got, want)
	}
	want, got := before.sixelReplayLocked(), after.sixelReplayLocked()
	if len(want) != 1 || !reflect.DeepEqual(got, want) {
		t.Errorf("after the upgrade a client gets %d sixel images, want %d of 1", len(got), len(want))
	}
	if c := after.terminal.CellAt(2, 8); c == nil || !vt.IsSixelMarker(c.Content) {
		t.Errorf("the cell of the sixel image is %+v after the upgrade", c)
	}
}
