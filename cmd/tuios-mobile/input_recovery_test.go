package main

import (
	"encoding/binary"
	"io"
	"net"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type inputLink struct {
	net.Conn
	reply        *strings.Reader
	got          []byte
	writes, fail int
	block        chan struct{}
}

func (l *inputLink) SetReadDeadline(time.Time) error  { return nil }
func (l *inputLink) SetWriteDeadline(time.Time) error { return nil }
func (l *inputLink) Read(b []byte) (int, error)       { return l.reply.Read(b) }

func (l *inputLink) Write(b []byte) (int, error) {
	if b[0] == '{' {
		return len(b), nil
	}
	if b[0] != dc.PaneFrameInput || int(binary.BigEndian.Uint32(b[1:])) != len(b)-5 {
		return 0, io.ErrUnexpectedEOF
	}
	l.writes++
	if l.block != nil {
		<-l.block
	}
	if l.fail == l.writes {
		return 0, io.ErrClosedPipe
	}
	l.got = append(l.got, b[5:]...)
	return len(b), nil
}

func (l *inputLink) connect(t *testing.T, p *livePane) {
	t.Helper()
	l.reply = strings.NewReader("{\"result\":{}}\n")
	ps, _, err := dc.New(l, nil).OpenPaneStream(nil)
	if err != nil {
		t.Fatal(err)
	}
	p.ps = ps
	p.sendHeld(ps)
}

func (l *inputLink) check(t *testing.T, p *livePane, got, waiting, late string) {
	t.Helper()
	synctest.Wait()
	w, n := p.Unsent()
	if len(got)+len(waiting)+len(late) <= 32 {
		t.Logf("received %q, waiting %q, decision %q", l.got, p.held, p.late)
	} else {
		t.Logf("received %d, waiting %d, decision %d", len(l.got), w, n)
	}
	if string(l.got) != got || string(p.held) != waiting || string(p.late) != late || w != len(waiting) || n != len(late) {
		t.Errorf("expected %d received, %d waiting and %d for a decision, in order", len(got), len(waiting), len(late))
	}
}

func TestInputReconnect(t *testing.T) {
	for _, choice := range []string{"send", "discard", "quick"} {
		t.Run(choice, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, l := &livePane{changed: func() {}}, &inputLink{}
				p.Send([]byte("A"))
				l.check(t, p, "", "A", "")
				if choice == "quick" {
					time.Sleep(time.Second)
					l.connect(t, p)
					p.Send([]byte("B"))
					l.check(t, p, "AB", "", "")
					return
				}
				time.Sleep(11 * time.Second)
				l.connect(t, p)
				l.check(t, p, "", "", "A")
				p.Send([]byte("B"))
				l.check(t, p, "", "", "AB")
				if choice == "send" {
					p.SendUnsent()
					p.SendUnsent()
					l.check(t, p, "AB", "", "")
				} else {
					p.DropUnsent()
					p.DropUnsent()
					l.check(t, p, "", "", "")
				}
			})
		})
	}
}

func TestInputPasteFailure(t *testing.T) {
	for _, test := range []struct {
		name   string
		chunks []string
	}{
		{"first", []string{strings.Repeat("a", 5<<10)}},
		{"boundary", []string{"\x1b[200~", strings.Repeat("界", 1363), "é", strings.Repeat("x", 1024) + "\x1b[201~"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, l := &livePane{changed: func() {}}, &inputLink{fail: len(test.chunks)}
				l.connect(t, p)
				for _, s := range test.chunks {
					p.Send([]byte(s))
					synctest.Wait()
				}
				all := strings.Join(test.chunks, "")
				prefix := strings.Join(test.chunks[:len(test.chunks)-1], "")
				l.check(t, p, prefix, "", all)
				p.Send([]byte("B"))
				l.check(t, p, prefix, "", all+"B")
			})
		})
	}
}

func TestInputManualFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{block: make(chan struct{}), fail: 1}
		p.Send([]byte("A"))
		time.Sleep(11 * time.Second)
		l.connect(t, p)
		p.SendUnsent()
		synctest.Wait()
		p.SendUnsent()
		p.Send([]byte("é"))
		synctest.Wait()
		if l.writes != 1 {
			t.Fatalf("manual writes: %d", l.writes)
		}
		close(l.block)
		l.check(t, p, "", "", "Aé")
		p.ps = nil
		p.SendUnsent()
		l.connect(t, p)
		l.check(t, p, "", "", "Aé")
		p.SendUnsent()
		p.SendUnsent()
		l.check(t, p, "Aé", "", "")
	})
}

func TestInputDecisionPerPane(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		a, b := &livePane{changed: func() {}}, &livePane{changed: func() {}}
		left, right := &inputLink{}, &inputLink{}
		a.Send([]byte("A"))
		b.Send([]byte("界"))
		time.Sleep(11 * time.Second)
		left.connect(t, a)
		right.connect(t, b)
		a.DropUnsent()
		b.Send([]byte("é"))
		a.DropUnsent()
		left.check(t, a, "", "", "")
		right.check(t, b, "", "", "界é")
		b.SendUnsent()
		right.check(t, b, "界é", "", "")
	})
}

func TestInputBusy(t *testing.T) {
	for _, test := range []struct {
		reply string
		late  string
	}{
		{`{"code":"busy","accepted":3}`, "é"},
		{`{"code":"busy","accepted":0}`, "界é"},
		{`{"code":"busy"}`, "界é"},
	} {
		t.Run(test.reply, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, l := &livePane{changed: func() {}}, &inputLink{}
				l.connect(t, p)
				p.Send([]byte("界"))
				synctest.Wait()
				p.Send([]byte("é"))
				l.check(t, p, "界é", "", "")
				p.inputFrame(dc.PaneFrameResize, nil)
				p.inputFrame(dc.PaneFrameError, []byte(test.reply))
				p.inputFrame(dc.PaneFrameError, []byte(test.reply))
				p.Send([]byte("B"))
				l.check(t, p, "界é", "", test.late+"B")
				p.SendUnsent()
				p.SendUnsent()
				if test.late == "界é" {
					l.check(t, p, "界é", "", "界éB")
					if !p.RetryBlocked() || p.notice == "" {
						t.Error("two legacy frames need a warning and no replay")
					}
				} else {
					l.check(t, p, "界é"+test.late+"B", "", "")
				}
			})
		})
	}
}

func TestInputFrameDuringWrite(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{block: make(chan struct{}), fail: 1}
		l.connect(t, p)
		p.Send([]byte("A"))
		synctest.Wait()
		p.inputFrame(dc.PaneFrameOutput, nil)
		p.Send([]byte("B"))
		p.up = func() bool { return false }
		p.Send([]byte("C"))
		l.check(t, p, "", "C", "")
		close(l.block)
		l.check(t, p, "", "", "ABC")
		p.SendUnsent()
		l.check(t, p, "", "", "ABC")
		p.up = nil
		p.SendUnsent()
		l.check(t, p, "ABC", "", "")
	})
}

func TestInputStreamLostDuringSend(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{block: make(chan struct{}), fail: 1}
		p.Send([]byte("A"))
		time.Sleep(11 * time.Second)
		l.connect(t, p)
		p.SendUnsent()
		synctest.Wait()
		p.Send([]byte("B"))
		p.mu.Lock()
		p.ps = nil
		p.keepUnheardLocked()
		p.mu.Unlock()
		p.Send([]byte("C"))
		next := &inputLink{}
		next.connect(t, p)
		next.check(t, p, "", "", "ABC")
		close(l.block)
		l.check(t, p, "", "", "ABC")
		next.check(t, p, "", "", "ABC")
		p.SendUnsent()
		next.check(t, p, "ABC", "", "")
	})
}

func TestInputLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{}
		held := strings.Repeat("a", pendingInputMax-1)
		p.Send([]byte(held))
		p.Send([]byte("é"))
		p.Send([]byte("x"))
		l.connect(t, p)
		l.check(t, p, "", "", held)
		if p.Refusal() != phone.ErrInputFull {
			t.Fatal("missing overflow warning")
		}
		p.DropUnsent()
		l.check(t, p, "", "", "")
		if p.Refusal() != nil {
			t.Fatal("overflow warning after discard")
		}
		p.Send([]byte("\x1b[200~" + held + "\x1b[201~"))
		l.check(t, p, "", "", "")
		if p.Refusal() != phone.ErrInputFull {
			t.Fatal("missing paste warning")
		}
		p.DropUnsent()
		p.Send([]byte("ok"))
		l.check(t, p, "ok", "", "")
	})
}

func TestInputBusyStopsPaste(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{block: make(chan struct{})}
		l.connect(t, p)
		paste := "\x1b[200~" + strings.Repeat("界", dc.PaneStreamMaxInput) + "\x1b[201~"
		p.Send([]byte(paste))
		synctest.Wait()
		p.Send([]byte("B"))
		p.inputFrame(dc.PaneFrameError, []byte(`{"code":"busy","accepted":0}`))
		close(l.block)
		l.check(t, p, paste[:dc.PaneStreamMaxInput], "", paste+"B")
		if l.writes != 1 {
			t.Errorf("sent %d frames after busy", l.writes)
		}
		p.SendUnsent()
		p.SendUnsent()
		l.check(t, p, paste[:dc.PaneStreamMaxInput]+paste+"B", "", "")
	})
}

func TestInputQueuedWhileConnected(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{block: make(chan struct{})}
		l.connect(t, p)
		p.Send([]byte("A"))
		synctest.Wait()
		key := []byte("B")
		p.Send(key)
		key[0] = 'X'
		p.Send([]byte("C"))
		l.check(t, p, "", "", "")
		close(l.block)
		l.check(t, p, "ABC", "", "")
		p.inputFrame(dc.PaneFrameOutput, nil)
		p.Send([]byte("D"))
		synctest.Wait()
		p.inputFrame(dc.PaneFrameResize, nil)
		p.mu.Lock()
		p.keepUnheardLocked()
		p.mu.Unlock()
		l.check(t, p, "ABCD", "", "D")
	})
}

func TestInputFullPasteAcrossReconnect(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, l := &livePane{changed: func() {}}, &inputLink{fail: 2}
		paste := strings.Repeat("界x", 1<<18)
		l.connect(t, p)
		p.Send([]byte(paste))
		l.check(t, p, paste[:dc.PaneStreamMaxInput], "", paste)
		next := &inputLink{}
		next.connect(t, p)
		p.SendUnsent()
		p.SendUnsent()
		next.check(t, p, paste, "", "")
	})
}
