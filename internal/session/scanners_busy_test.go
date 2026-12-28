package session

import (
	"bytes"
	"fmt"
	"os"
	"reflect"
	"testing"
	"time"

	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

func TestPatch02ScannersParity(t *testing.T) {
	if !hasSixelStart([]byte("abc\x1bP0;1q#0\x1b\\")) {
		t.Fatal("hasSixelStart missed sixel start")
	}
	if hasSixelStart([]byte("PPPP\x1b[32mP")) {
		t.Fatal("hasSixelStart false positive on SGR + P")
	}

	var s gfxScanner
	segs, saw := s.scan([]byte("\x1b[32mcolored log\x1b[0m\r\n"), 22)
	if saw || len(segs) != 1 || s.alt {
		t.Fatalf("SGR log triggered gfxScanner: saw=%v segs=%d alt=%v", saw, len(segs), s.alt)
	}
	_, saw = s.scan([]byte("\x1b[?1049h"), 30)
	if saw || !s.alt {
		t.Fatalf("alt screen enter missed: saw=%v alt=%v", saw, s.alt)
	}
	_, saw = s.scan([]byte("\x1b["), 32)
	if saw {
		t.Fatal("partial alt screen exit triggered gfxScanner")
	}
	_, saw = s.scan([]byte("?1049l"), 38)
	if saw || s.alt {
		t.Fatalf("split alt screen exit missed: saw=%v alt=%v", saw, s.alt)
	}
	_, saw = s.scan([]byte("\x1b_Ga=T,f=24;AAAA\x1b\\"), 56)
	if !saw {
		t.Fatal("kitty graphics missed by gfxScanner")
	}

	for _, sample := range []string{
		"listening on localhost:8080",
		"127.0.0.1:3000",
		"0.0.0.0:9000",
		"[::]:4000",
		"[::1]:5000",
		"port 8000",
		"Port 8001",
		"PORT 8002",
	} {
		if !portHintIn([]byte(sample)) {
			t.Fatalf("portHintIn missed %q", sample)
		}
	}
	if portHintIn([]byte("build step 12:34 ok 100% done")) {
		t.Fatal("portHintIn false positive on timestamp")
	}

	nonce, seq := NewNestProbe()
	for split := 1; split < len(seq); split++ {
		p := &PTY{sessionID: "sess-nest-split"}
		gotCh := make(chan string, 1)
		nestSightings.Lock()
		delete(nestSightings.seen, nonce)
		nestSightings.watches[nonce] = func(sid string) { gotCh <- sid }
		nestSightings.Unlock()

		p.scanNestProbes(append([]byte("\x1b[32mlog\x1b[0m"), seq[:split]...))
		p.scanNestProbes(append(seq[split:], []byte("\x1b[31mnext\x1b[0m")...))

		var got string
		select {
		case got = <-gotCh:
		case <-time.After(time.Second):
		}
		nestSightings.Lock()
		delete(nestSightings.watches, nonce)
		delete(nestSightings.seen, nonce)
		nestSightings.Unlock()
		if got != "sess-nest-split" {
			t.Fatalf("scanNestProbes missed probe split at %d/%d", split, len(seq))
		}
	}
}

func TestHandoffHistoryDuringDeferredCompressFlood(t *testing.T) {
	emu := vt.NewEmulator(50, 10)
	emu.SetScrollbackMaxLines(2048)
	emu.SetScrollbackDeferCompress(true)
	var buf bytes.Buffer
	for i := range handoffHistoryRows + 600 {
		fmt.Fprintf(&buf, "\x1b[33m[%04d]\x1b[0m handoff-line-%04d\r\n", i, i)
	}
	_, _ = emu.Write(buf.Bytes())

	pty := &PTY{
		ID:       "pty-handoff-p02",
		terminal: emu,
		vtSeq:    int64(buf.Len()),
	}

	f, err := os.CreateTemp(t.TempDir(), "handoff-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })

	store := newHistoryStore(f, 1, 1)
	staged := store.stage(pty)
	hh := store.finish(pty, staged)
	if hh == nil || len(hh.Pages) == 0 {
		t.Fatal("handoff history produced no pages")
	}

	st, finish := snapshot.CapturePacked(emu, emu.Width(), emu.Height(), handoffHistoryRows, 0)
	finish()

	dst := vt.NewEmulator(50, 10)
	dst.SetScrollbackMaxLines(2048)
	hp := &handoffPane{State: st, History: hh}
	hp.restoreHistory(f, dst, 2048, time.Now().Add(5*time.Second))
	hp.applyState(dst)

	if dst.ScrollbackLen() != emu.ScrollbackLen() {
		t.Fatalf("restored scrollback len=%d want %d", dst.ScrollbackLen(), emu.ScrollbackLen())
	}
	for i := range emu.ScrollbackLen() {
		if !reflect.DeepEqual(dst.ScrollbackLine(i), emu.ScrollbackLine(i)) {
			t.Fatalf("restored history line %d differs", i)
		}
	}
}
