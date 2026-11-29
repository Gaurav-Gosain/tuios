package session

import (
	"bytes"
	"fmt"
	"testing"

	"tuios.dev/vt"
)

// The kitty replay log holds what a program in a pane sends, so the program
// decides how much it grows. These are the ways it could grow without bound:
//
//   - A program that animates under one id uploads it again for every frame.
//   - A program that uploads unnamed images, which nothing replaces, one after
//     another.
//   - Many panes, each under its own bound, together over the daemon's.
//   - A screen cleared, or the alternate screen left, with its commands kept.
//
// Each case checks the bound the log promises for it.

func replayUpload(id uint32, size int) (*vt.KittyCommand, []byte) {
	body := fmt.Appendf(nil, "Ga=T,f=100,i=%d;", id)
	body = append(body, bytes.Repeat([]byte("A"), size)...)
	return &vt.KittyCommand{Action: vt.KittyActionTransmitPlace, ImageID: id, Medium: vt.KittyMediumDirect}, body
}

func TestKittyReplayLogStaysBounded(t *testing.T) {
	t.Cleanup(func() {
		kittyReplayLogs.mu.Lock()
		kittyReplayLogs.logs, kittyReplayLogs.bytes = nil, 0
		kittyReplayLogs.mu.Unlock()
	})
	at := kittyReplayPos{row: 10, col: 2}

	t.Run("one named image keeps one upload", func(t *testing.T) {
		var l kittyReplayLog
		defer l.close()
		for range 500 {
			cmd, body := replayUpload(7, 64<<10)
			l.note(cmd, body, at)
		}
		if len(l.entries) != 1 || l.bytes > 65<<10 {
			t.Fatalf("500 frames of one image left %d entries, %d bytes", len(l.entries), l.bytes)
		}
	})

	t.Run("unnamed uploads stop at the pane bound", func(t *testing.T) {
		var l kittyReplayLog
		defer l.close()
		for range 600 {
			cmd, body := replayUpload(0, 64<<10)
			l.note(cmd, body, at)
		}
		if l.bytes > kittyReplayPaneBytes {
			t.Fatalf("the pane keeps %d bytes, over its bound of %d", l.bytes, kittyReplayPaneBytes)
		}
		got := l.replay(false, 0, 0)
		if len(got) == 0 || got[len(got)-1].Row != 10 || got[len(got)-1].Col != 2 {
			t.Fatalf("the newest upload is not the last one replayed at its cell: %d entries", len(got))
		}
	})

	t.Run("many panes stop at the daemon bound", func(t *testing.T) {
		logs := make([]*kittyReplayLog, 8)
		for i := range logs {
			logs[i] = &kittyReplayLog{}
			defer logs[i].close()
			for range 200 {
				cmd, body := replayUpload(0, 64<<10)
				logs[i].note(cmd, body, at)
			}
		}
		total := 0
		for _, l := range logs {
			total += l.bytes
		}
		if total > kittyReplayTotalBytes {
			t.Fatalf("the panes keep %d bytes, over the daemon bound of %d", total, kittyReplayTotalBytes)
		}
		if logs[len(logs)-1].bytes == 0 {
			t.Fatal("the newest pane kept nothing: the oldest commands should go first")
		}
	})

	t.Run("sixel images stop at the pane bound and only shown ones come back", func(t *testing.T) {
		var l kittyReplayLog
		defer l.close()
		var ids []uint32
		for range 400 {
			raw := append([]byte("0;1;0q"), bytes.Repeat([]byte("~"), 64<<10)...)
			if id := l.noteSixel(&vt.SixelCommand{RawSequence: raw}, at); id != 0 {
				ids = append(ids, id)
			}
		}
		if l.bytes > kittyReplayPaneBytes {
			t.Fatalf("the pane keeps %d bytes of sixel images, over its bound of %d", l.bytes, kittyReplayPaneBytes)
		}
		newest := ids[len(ids)-1]
		got := l.sixelReplay(map[uint32]bool{newest: true, ids[0]: true})
		if len(got) != 1 || got[0].ID != newest {
			t.Fatalf("replayed %d images, want only the newest one shown, %d", len(got), newest)
		}
		if l.sixels != 1 {
			t.Fatalf("the log keeps %d sixel images after a replay that showed one", l.sixels)
		}
	})

	t.Run("a clear and a change of screen drop their commands", func(t *testing.T) {
		var l kittyReplayLog
		defer l.close()
		cmd, body := replayUpload(1, 16)
		l.note(cmd, body, at)
		cmd, body = replayUpload(2, 16)
		l.note(cmd, body, kittyReplayPos{alt: true})
		if got := l.replay(true, 0, 0); len(got) != 1 {
			t.Fatalf("the alternate screen replays %d commands, want 1", len(got))
		}
		l.clearScreen(true)
		if got := l.replay(true, 0, 0); len(got) != 0 {
			t.Fatalf("a cleared alternate screen replays %d commands", len(got))
		}
		l.clearScreen(false)
		if l.bytes != 0 || len(l.entries) != 0 {
			t.Fatalf("a cleared main screen keeps %d entries, %d bytes", len(l.entries), l.bytes)
		}
	})
}
