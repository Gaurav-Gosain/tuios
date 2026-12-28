package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type lateBusyWire struct {
	*postedWire
	accepted []byte
	pending  int
	busy     []string
	offsets  []int64
}

func (w *lateBusyWire) Open(ctx context.Context, opts dc.OpenOptions) (net.Conn, error) {
	if _, err := w.postedWire.Open(ctx, opts); err != nil {
		return nil, err
	}
	return w, nil
}

func (w *lateBusyWire) Write(b []byte) (int, error) {
	if b[0] != dc.PaneFrameInput && b[0] != dc.PaneFrameInputAt {
		return len(b), nil
	}
	data := b[5:]
	at := int64(-1)
	if b[0] == dc.PaneFrameInputAt {
		at = int64(binary.BigEndian.Uint64(data))
		data = data[8:]
	}
	w.offsets = append(w.offsets, at)
	if w.block != nil {
		select {
		case <-w.done:
			return 0, io.ErrClosedPipe
		case <-w.block:
		}
	}
	w.writes++
	w.got = append(w.got, data...)
	if at >= 0 && at != int64(len(w.accepted)) || w.pending+len(data) > refusalBudget {
		w.busy = append(w.busy, fmt.Sprintf(`{"code":"busy","accepted":%d}`, len(w.accepted)))
	} else {
		w.accepted = append(w.accepted, data...)
		w.pending += len(data)
	}
	return len(b), nil
}

func fillLateBusy(t *testing.T, offsets bool) (*postedRig, *lateBusyWire) {
	t.Helper()
	w := &lateBusyWire{}
	r := openPostedAt(t, 402, 874, func(link *postedWire) dc.Transport {
		if w.postedWire != nil {
			return link
		}
		w.postedWire = link
		link.reply = strings.NewReader(fmt.Sprintf("{\"id\":1,\"result\":{\"protocol\":1}}\n{\"id\":2,\"result\":{\"input_offsets\":%t,\"boot_id\":\"test-boot\",\"session\":\"web\",\"session_id\":\"test-session\",\"window\":\"w2\"}}\n", offsets))
		return w
	})
	r.SetPreferences(ui.Preferences{TextScale: 1})
	r.step(time.Second)
	prefix := strings.Repeat("A", refusalBudget)
	r.backend.p.Send([]byte(prefix))
	synctest.Wait()
	if w.writes != 8 || string(w.accepted) != prefix || len(w.busy) != 0 {
		t.Fatal("expected eight accepted frames")
	}
	return r, w
}

func TestInputHiddenOutputBeforeBusy(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := fillLateBusy(t, true)
		p := r.backend.p
		w.block = make(chan struct{})
		p.Send([]byte("B"))
		synctest.Wait()
		start := r.hide(t)
		r.step(3 * time.Second)
		r.closes(t, w.postedWire, start, 0)
		if p.writing != 1 || len(w.offsets) != 9 {
			t.Fatal("B did not stall")
		}
		close(w.block)
		synctest.Wait()
		if len(w.busy) != 1 || p.writing != 0 {
			t.Fatal("expected B to return with busy pending")
		}
		r.postFrame(t, dc.PaneFrameOutput, "unrelated output")
		r.step(time.Second)
		msg := []byte(w.busy[0])
		w.frames <- append(binary.BigEndian.AppendUint32([]byte{dc.PaneFrameError}, uint32(len(msg))), msg...)
		r.step(time.Second)
		r.app.SetTab(phone.TabHome)
		r.step(2 * time.Second)
		now := r.backend.p
		t.Logf("after output: closes=%d unread=%d same=%t kept=%q notice=%q", w.closes.Load(), len(w.frames), now == p, now.late, now.notice)
		if now != p || string(now.late) != "B" || now.notice == "" || w.writes != 9 || len(w.accepted) != refusalBudget {
			t.Fatal("the posted cleanup lost refused B after unrelated output")
		}
	})
}

func TestInputBusyThenDrainBeforeC(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := fillLateBusy(t, true)
		p := r.backend.p
		p.Send([]byte("B"))
		synctest.Wait()
		if len(w.busy) != 1 || w.busy[0] != `{"code":"busy","accepted":262144}` {
			t.Fatal("expected B to be refused")
		}
		w.pending = 0
		p.Send([]byte("C"))
		synctest.Wait()
		t.Logf("before busy: accepted suffix=%q offsets=%v replies=%d", w.accepted[refusalBudget:], w.offsets, len(w.busy))
		for _, msg := range w.busy {
			r.postFrame(t, dc.PaneFrameError, msg)
		}
		t.Logf("decision=%q notice=%q", p.late, p.notice)
		if !r.HasText("Send now") {
			t.Fatal("no retry action")
		}
		r.choose(t, "Send now")
		t.Logf("after retry: accepted suffix=%q offsets=%v", w.accepted[refusalBudget:], w.offsets)
		if string(w.accepted[refusalBudget:]) != "BC" || len(p.late) != 0 {
			t.Fatal("the pane must receive BC in order exactly once")
		}
	})
}

func TestInputLegacyBusyAfterDrain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := fillLateBusy(t, false)
		p := r.backend.p
		p.Send([]byte("B"))
		synctest.Wait()
		w.pending = 0
		p.Send([]byte("C"))
		synctest.Wait()
		if len(w.busy) != 1 || string(w.accepted[refusalBudget:]) != "C" {
			t.Fatal("expected legacy C after the drain")
		}
		r.postFrame(t, dc.PaneFrameError, w.busy[0])
		send, ok := r.AccessNamed("Send now")
		if !ok || !send.Disabled || !strings.Contains(p.notice, "cannot confirm") && !strings.Contains(p.notice, "may have arrived") {
			t.Error("the legacy decision allows an unsafe retry")
		}
		p.SendUnsent()
		synctest.Wait()
		t.Logf("legacy accepted suffix=%q kept=%q notice=%q", w.accepted[refusalBudget:], p.late, p.notice)
		if string(w.accepted[refusalBudget:]) != "C" || string(p.late) != "BC" {
			t.Fatal("an ambiguous retry repeated C or lost BC")
		}
		r.choose(t, "Discard")
		if len(p.late) > 0 || p.notice != "" {
			t.Fatal("explicit discard did not end recovery")
		}
	})
}

func TestInputBusyAfterImmediateRetry(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r, w := fillLateBusy(t, true)
		p := r.backend.p
		p.Send([]byte("B"))
		synctest.Wait()
		w.pending = 0
		p.Send([]byte("C"))
		synctest.Wait()
		if len(w.busy) != 2 {
			t.Fatal("expected offset refusals for both frames")
		}
		r.postFrame(t, dc.PaneFrameError, w.busy[0])
		r.choose(t, "Send now")
		r.postFrame(t, dc.PaneFrameError, w.busy[1])
		t.Logf("after the second reply: accepted suffix=%q retained=%q offset=%d", w.accepted[refusalBudget:], p.late, p.offset)
		if string(w.accepted[refusalBudget:]) != "BC" || len(p.late) != 0 || p.offset != refusalBudget+2 || r.HasText("Send now") {
			t.Fatal("an old refusal offered the accepted retry again")
		}
	})
}
