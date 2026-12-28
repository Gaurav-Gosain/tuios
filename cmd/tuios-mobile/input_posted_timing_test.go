package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const refusalBudget = 4 * (64 << 10)

type refusalWire struct {
	*postedWire
	finish, read, deliver        chan struct{}
	outputs                      int
	accepted, rejected, busy     []byte
	pending, queued              int
	offers, taken, returned, eof int
}

func (w *refusalWire) Open(ctx context.Context, opts dc.OpenOptions) (net.Conn, error) {
	if _, err := w.postedWire.Open(ctx, opts); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *refusalWire) Write(buf []byte) (int, error) {
	n, err := w.decisionWire.Write(buf)
	if err != nil || len(buf) == 0 || buf[0] != dc.PaneFrameInput {
		return n, err
	}
	if len(buf) < 5 || int(binary.BigEndian.Uint32(buf[1:5])) != len(buf)-5 {
		return 0, io.ErrUnexpectedEOF
	}
	data := buf[5:]
	if w.queued > 0 && w.pending+len(data) > refusalBudget {
		w.rejected = append(w.rejected, data...)
		w.busy = []byte(fmt.Sprintf("{\"code\":\"busy\",\"accepted\":%d}", len(w.accepted)))
		<-w.finish
		return n, nil
	}
	if w.pending > 0 {
		w.queued++
	}
	w.pending += len(data)
	w.accepted = append(w.accepted, data...)
	return n, nil
}

func (w *refusalWire) offer() {
	w.offers++
	w.frames <- append(binary.BigEndian.AppendUint32([]byte{dc.PaneFrameError}, uint32(len(w.busy))), w.busy...)
}

func (w *refusalWire) Read(buf []byte) (int, error) {
	if w.outputs == 0 && w.taken == 0 {
		select {
		case <-w.done:
			w.eof++
			return 0, io.EOF
		case <-w.read:
		}
	}
	n, err := w.postedWire.Read(buf)
	if err == io.EOF {
		w.eof++
	}
	if n > 0 && buf[0] == dc.PaneFrameOutput {
		w.outputs--
	}
	if n > 0 && buf[0] == dc.PaneFrameError {
		w.taken++
		<-w.deliver
		w.returned++
	}
	return n, err
}

func TestInputPostedRefusalTiming(t *testing.T) {
	for _, size := range []struct {
		name          string
		width, height float32
	}{
		{"iPhone", 402, 874}, {"tablet", 1376, 1032},
	} {
		for _, choice := range []string{"OK", "Discard copy", "ordinary", "OK then output"} {
			for _, timing := range []string{"before", "queued then read", "queued", "in flight", "after"} {
				if choice == "OK then output" && timing != "after" {
					continue
				}
				t.Run(size.name+"/"+choice+"/"+timing, func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						checkRefusalTiming(t, size.width, size.height, choice, timing)
					})
				})
			}
		}
	}
}

func checkRefusalTiming(t *testing.T, width, height float32, choice, timing string) {
	t.Helper()
	w := &refusalWire{finish: make(chan struct{}), read: make(chan struct{}), deliver: make(chan struct{}), outputs: 1}
	if choice == "OK then output" {
		w.outputs++
	}
	var streams []*postedWire
	r := openPostedAt(t, width, height, func(link *postedWire) dc.Transport {
		streams = append(streams, link)
		if len(streams) > 1 {
			return link
		}
		w.postedWire = link
		return w
	})
	if width == 402 {
		r.SetPreferences(ui.Preferences{TextScale: 1})
		r.SetInsets(59, 0, 34, 0)
		r.step(time.Second)
	}
	finish := sync.OnceFunc(func() { close(w.finish) })
	read := sync.OnceFunc(func() { close(w.read) })
	deliver := sync.OnceFunc(func() { close(w.deliver) })
	defer finish()
	defer read()
	defer deliver()
	p := r.backend.p
	r.postFrame(t, dc.PaneFrameOutput, "\x1b[?2004h")
	raw := strings.Repeat("x", refusalBudget-12)
	prefix := "\x1b[200~" + raw + "\x1b[201~"
	r.paste(t, raw)
	if w.writes != 8 || string(w.accepted) != prefix || w.pending != refusalBudget || w.queued != 7 {
		t.Fatalf("prefix: writes=%d accepted=%d waiting=%d queued=%d", w.writes, len(w.accepted), w.pending, w.queued)
	}
	if choice != "ordinary" {
		r.paste(t, strings.Repeat("P", pendingInputMax-len(prefix)-11))
		if p.Refusal() != phone.ErrInputFull || w.writes != 8 || !r.HasText("OK") || !r.HasText("Discard copy") {
			t.Fatal("the second paste did not offer a copy decision")
		}
		if choice == "Discard copy" {
			r.choose(t, choice)
		} else {
			r.choose(t, "OK")
		}
		if choice == "OK then output" {
			r.postFrame(t, dc.PaneFrameOutput, "a")
		}
	}
	wantRecent := prefix
	if choice == "Discard copy" {
		wantRecent = ""
	}
	if p.full || (choice == "OK" && p.heard != 0) || (choice == "OK then output" && p.heard != len(prefix)) || string(p.recent) != wantRecent || p.offset != refusalBudget || w.outputs != 0 {
		t.Fatalf("copy: full=%t saved=%t recent=%d offset=%d outputs left=%d", p.full, len(p.recent) > p.heard, len(p.recent), p.offset, w.outputs)
	}
	w.block = make(chan struct{})
	unblock := sync.OnceFunc(func() { close(w.block) })
	defer unblock()
	p.Send([]byte("B"))
	synctest.Wait()
	if p.writing != 1 || w.writes != 9 || string(w.got) != prefix {
		t.Fatal("B was not blocked")
	}
	start := r.hide(t)
	r.step(3 * time.Second)
	r.closes(t, w.postedWire, start, 0)
	unblock()
	synctest.Wait()
	if string(w.got) != prefix+"B" || string(w.accepted) != prefix || string(w.rejected) != "B" || string(w.busy) != "{\"code\":\"busy\",\"accepted\":262144}" || p.writing != 1 {
		t.Fatalf("model: received=%d accepted=%d rejected=%q reply=%q writing=%d", len(w.got), len(w.accepted), w.rejected, w.busy, p.writing)
	}
	if timing == "queued then read" || timing == "queued" || timing == "in flight" {
		w.offer()
		synctest.Wait()
		if len(w.frames) != 1 || w.taken != 0 || p.writing != 1 {
			t.Error("busy was not queued before B returned")
		}
		if timing == "in flight" {
			read()
		}
		synctest.Wait()
	}
	t.Logf("pre-return offered=%d depth=%d taken=%d writing=%d", w.offers, len(w.frames), w.taken, p.writing)
	finish()
	synctest.Wait()
	if p.writing != 0 || p.offset != refusalBudget+1 {
		t.Fatal("write completion is out of order")
	}
	if timing == "before" {
		w.offer()
	}
	early := timing == "before" || timing == "queued then read"
	if early {
		read()
		deliver()
		synctest.Wait()
	}
	t.Logf("pre-cleanup offers=%d buffered=%d taken=%d returned=%d offset=%d notices=%d closes=%d", w.offers, len(w.frames), w.taken, w.returned, p.offset, w.notices.Load(), w.closes.Load())
	switch timing {
	case "before", "queued then read":
		if w.returned != 1 || string(p.late) != "B" || p.offset != refusalBudget {
			t.Error("busy did not reach the pane before cleanup")
		}
	case "queued":
		if len(w.frames) != 1 || w.taken != 0 {
			t.Error("the reply was not queued")
		}
	case "in flight":
		if w.taken != 1 || w.returned != 0 {
			t.Error("the reply was not in Read")
		}
	case "after":
		if w.offers != 0 || w.taken != 0 {
			t.Error("the reply arrived too soon")
		}
	}
	r.step(3 * time.Second)
	stops, closes, notices := w.stops.Load(), w.closes.Load(), w.notices.Load()
	if timing == "after" {
		w.offer()
	}
	read()
	deliver()
	synctest.Wait()
	t.Logf("post-cleanup pane_closes=%d stream_closes=%d offers=%d buffered=%d taken=%d returned=%d eof=%d new_notices=%d old_offset=%d old_late=%q", stops, closes, w.offers, len(w.frames), w.taken, w.returned, w.eof, w.notices.Load()-notices, p.offset, p.late)
	if w.offers != 1 || w.returned+len(w.frames) != 1 || w.returned != w.taken || w.stops.Load() != w.closes.Load() || w.closes.Load() > 1 {
		t.Error("reply or stream accounting changed")
	}
	if w.returned == 1 && (string(p.late) != "B" || p.offset != refusalBudget) {
		t.Error("the old pane did not process the exact refusal")
	}
	if !early && w.notices.Load()-notices != int32(w.returned) {
		t.Error("unexpected posted notification count")
	}
	r.step(time.Second)
	r.app.SetTab(phone.TabHome)
	r.step(3 * time.Second)
	now := r.backend.p
	if _, ok := r.AccessNamed("Terminal shell"); !ok || now == nil {
		t.Fatal("the terminal did not reopen")
	}
	_, menu := r.AccessNamed(decisionMenu)
	if menu && !r.HasText("Discard") {
		r.choose(t, decisionMenu)
	}
	actions := menu && r.HasText("Send now") && r.HasText("Discard")
	waiting, late := now.Unsent()
	recovered := now == p && waiting == 0 && late == 1 && string(now.late) == "B" && actions
	t.Logf("reopen same=%t actions=%t waiting=%d late=%q queued=%d recovered=%t", now == p, actions, waiting, now.late, len(now.input), recovered)
	if actions {
		r.choose(t, "Discard")
	}
	r.step(3 * time.Second)
	final := r.hide(t)
	r.step(3 * time.Second)
	r.closes(t, r.backendUI.stream, final, 1)
	var writes, received int
	for _, s := range streams {
		writes += s.writes
		received += len(s.got)
		if s.opens.Load() != 1 || s.stops.Load() != 1 || s.closes.Load() != 1 {
			t.Error("expected one open and one close per stream")
		}
	}
	t.Logf("total prefix=%d B_attempted=%d B_accepted=%d B_refused=%d frames=%d payload=%d streams=%d original_closes=%d last_closes=%d replay_frames=%d replay_bytes=%d", len(w.accepted), len(w.got)-len(prefix), len(w.accepted)-len(prefix), len(w.rejected), writes, received, len(streams), w.closes.Load(), r.backendUI.stream.closes.Load(), writes-9, received-len(prefix)-1)
	if len(streams) > 2 || writes != 9 || received != len(prefix)+1 || string(w.got) != prefix+"B" || string(w.accepted) != prefix || string(w.rejected) != "B" {
		t.Error("replay or payload mismatch")
	}
	if !recovered {
		t.Error("reopened pane lost refused B")
	}
}
