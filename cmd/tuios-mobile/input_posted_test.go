package main

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type postedWire struct {
	*decisionWire
	frames                chan []byte
	tail                  []byte
	seq                   uint64
	opens, stops, notices atomic.Int32
}

func (w *postedWire) Status() dc.TransportStatus { return dc.TransportStatus{} }
func (w *postedWire) Caps() dc.Caps              { return 0 }
func (w *postedWire) Open(context.Context, dc.OpenOptions) (net.Conn, error) {
	if w.opens.Add(1) != 1 {
		return nil, io.ErrClosedPipe
	}
	return w, nil
}

func (w *postedWire) Read(b []byte) (int, error) {
	if w.reply.Len() != 0 {
		return w.reply.Read(b)
	}
	if len(w.tail) == 0 {
		select {
		case <-w.done:
			return 0, io.EOF
		case w.tail = <-w.frames:
		}
	}
	n := copy(b, w.tail)
	w.tail = w.tail[n:]
	return n, nil
}

type postedBackend struct {
	*decisionBackend
	stream *postedWire
	wrap   func(*postedWire) dc.Transport
}

func (b *postedBackend) OpenPane(machine, session, window string, changed func()) phone.Pane {
	w := &postedWire{decisionWire: &decisionWire{done: make(chan struct{})}, frames: make(chan []byte, 1)}
	w.reply = strings.NewReader("{\"id\":1,\"result\":{\"protocol\":1}}\n{\"id\":2,\"result\":{\"boot_id\":\"test-boot\",\"session\":\"web\",\"session_id\":\"test-session\",\"window\":\"w2\"}}\n")
	notify := func() { w.notices.Add(1); changed() }
	var link dc.Transport = w
	if b.wrap != nil {
		link = b.wrap(w)
	}
	remote := dc.NewRemote(link, "test")
	ctx, cancel := context.WithCancel(context.Background())
	p := &livePane{term: termview.New(40, 12, termview.Palette{}, notify), changed: notify, machine: machine, session: session, window: window, up: b.up.Load, kick: make(chan struct{}, 1)}
	p.cancel = func() { w.stops.Add(1); cancel() }
	p.remote = func() (*dc.Remote, error) { return remote, nil }
	b.p, b.wire, b.stream = p, w.decisionWire, w
	go p.run(ctx)
	return p
}

type postedRig struct {
	*decisionRig
	backendUI *postedBackend
}

func openPosted(t *testing.T) *postedRig {
	t.Helper()
	return openPostedAt(t, 1376, 1032, nil)
}

func openPostedAt(t *testing.T, width, height float32, wrap func(*postedWire) dc.Transport) *postedRig {
	t.Helper()
	b := &postedBackend{wrap: wrap, decisionBackend: &decisionBackend{Backend: phonetest.New()}}
	b.up.Store(true)
	b.Panes = []dc.WindowRow{{ID: "w2", DisplayName: "shell"}}
	b.Tree = &phone.Tree{Pane: "w2"}
	a := phone.New(b, phone.Hooks{}, phone.Settings{KeyBar: phone.KeyBarAlways})
	a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w2", Title: "shell"}, false)
	r := &postedRig{&decisionRig{ui.NewTesterWith(a.View, width, height, ui.TesterOptions{Dark: true}), a, b.decisionBackend}, b}
	t.Cleanup(func() {
		r.Tester.Close()
		synctest.Wait()
		if b.p != nil && b.stream.stops.Load() == 0 {
			b.p.Close()
		}
		synctest.Wait()
	})
	r.SetPreferences(ui.Preferences{TextScale: 1.8})
	r.SetInsets(32, 0, 20, 0)
	r.step(time.Second)
	if b.p == nil || b.p.ps == nil || b.stream.opens.Load() != 1 {
		t.Fatal("the stream did not open")
	}
	return r
}

func (r *postedRig) step(d time.Duration) {
	synctest.Wait()
	r.Advance(d)
	synctest.Wait()
	r.Frame()
	synctest.Wait()
}

func (r *postedRig) postFrame(t *testing.T, kind byte, text string) {
	t.Helper()
	w := r.backendUI.stream
	if w.closes.Load() != 0 {
		t.Fatal("stream already closed before reply")
	}
	payload := []byte(text)
	if kind == dc.PaneFrameOutput {
		w.seq += uint64(len(payload))
		payload = append(binary.BigEndian.AppendUint64(nil, w.seq), payload...)
	}
	before := w.notices.Load()
	w.frames <- append(binary.BigEndian.AppendUint32([]byte{kind}, uint32(len(payload))), payload...)
	synctest.Wait()
	if w.notices.Load() == before {
		t.Fatal("the stream posted no notification")
	}
	r.step(0)
}

func (r *postedRig) paste(t *testing.T, raw string) {
	t.Helper()
	r.Tester.SetClipboard(raw)
	menu := "Menu of shell"
	if _, ok := r.AccessNamed(menu); !ok {
		menu = "Pane menu"
	}
	r.choose(t, menu)
	r.choose(t, "Paste")
	r.step(0)
}

func (r *postedRig) hide(t *testing.T) time.Time {
	t.Helper()
	now := r.Now()
	r.app.SetTab(phone.TabMore)
	r.step(600 * time.Millisecond)
	if _, ok := r.AccessNamed("Terminal shell"); ok {
		t.Fatal("last terminal view is still on screen")
	}
	return now
}

func (r *postedRig) closes(t *testing.T, w *postedWire, start time.Time, want int32) {
	t.Helper()
	synctest.Wait()
	t.Logf("hidden=%s notifications=%d pane closes=%d transport closes=%d writes=%d bytes=%d", r.Now().Sub(start), w.notices.Load(), w.stops.Load(), w.closes.Load(), w.writes, len(w.got))
	if w.stops.Load() != want || w.closes.Load() != want || w.opens.Load() != 1 {
		t.Errorf("expected %d pane and transport closes with one open", want)
	}
}

type decisionWire struct {
	inputLink
	done   chan struct{}
	closes atomic.Int32
}

func (l *decisionWire) Close() error {
	if l.closes.Add(1) == 1 {
		close(l.done)
	}
	return nil
}

func (l *decisionWire) Write(b []byte) (int, error) {
	if len(b) > 0 && b[0] == dc.PaneFrameInput {
		l.writes++
		if l.block != nil {
			select {
			case <-l.done:
				return 0, io.ErrClosedPipe
			case <-l.block:
			}
		}
		if l.closes.Load() != 0 || l.fail == l.writes {
			return 0, io.ErrClosedPipe
		}
		l.got = append(l.got, b[5:]...)
	}
	return len(b), nil
}

type decisionBackend struct {
	*phonetest.Backend
	p    *livePane
	wire *decisionWire
	up   atomic.Bool
}

type decisionRig struct {
	*ui.Tester
	app     *phone.App
	backend *decisionBackend
}

func (r *decisionRig) settle() {
	r.Advance(time.Second)
	synctest.Wait()
	r.Frame()
	synctest.Wait()
}

func (r *decisionRig) choose(t *testing.T, label string) {
	t.Helper()
	if err := r.Click(label); err != nil {
		t.Fatal(err)
	}
	r.settle()
}

const decisionMenu = "The pane refused the text. Check the pane before you send."
