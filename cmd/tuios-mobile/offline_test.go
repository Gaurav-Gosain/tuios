//go:build mygo0

package main

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func wiredBackend(t *testing.T) (*backend, *wire, string) {
	t.Helper()
	r := newTouchRig(t)
	path := filepath.Join(r.dir, "machines.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var ms []saved
	if err := json.Unmarshal(raw, &ms); err != nil || len(ms) == 0 {
		t.Fatalf("no machine in %s: %v", raw, err)
	}
	w := newWire(t, ms[0].Addr)
	ms[0].Addr, ms[0].Addrs = w.l.Addr().String(), nil
	if raw, err = json.Marshal(ms); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := newBackend(r.dir, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, c := range b.conns {
			c.stop()
		}
	})
	return b, w, ms[0].Name
}

func within(t *testing.T, what string, limit time.Duration, ok func() bool) {
	t.Helper()
	at := time.Now()
	for !ok() {
		if time.Since(at) > limit {
			t.Fatalf("not in %v: %s", limit, what)
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Logf("%s after %v", what, time.Since(at).Round(time.Millisecond))
}

func paneText(p phone.Pane) string {
	var out strings.Builder
	for _, l := range p.Term().Frame().Lines {
		for _, run := range l.Runs {
			out.WriteString(run.Text)
		}
		out.WriteByte('\n')
	}
	return out.String()
}

// TestALostLinkSaysSoAndComesBack: a key on a link that is silent shows that
// it is offline within 2 seconds. No typed text is lost without a word, and a
// touch brings the pane back soon after the network is there again.
func TestALostLinkSaysSoAndComesBack(t *testing.T) {
	b, w, machine := wiredBackend(t)
	within(t, "the machine connects", 20*time.Second, func() bool { _, _, err := b.remote(machine); return err == nil })
	var rows []dc.WindowRow
	within(t, "the session has a pane", 20*time.Second, func() bool {
		rows, _ = b.Windows(machine, "qa")
		return len(rows) > 0
	})
	p := b.OpenPane(machine, "qa", rows[0].ID, func() {})
	t.Cleanup(p.Close)
	p.Fit(80, 24)
	within(t, "the pane opens", 20*time.Second, func() bool { return p.Err() == "" && strings.TrimSpace(paneText(p)) != "" })
	p.Send([]byte("echo first"))
	within(t, "the text shows", 10*time.Second, func() bool { return strings.Contains(paneText(p), "echo first") })
	time.Sleep(2 * answerWait)
	if e := p.Err(); e != "" {
		t.Fatalf("a link that works says %q", e)
	}

	w.set("freeze")
	p.Send([]byte(" second"))
	within(t, "the pane is offline", 2*time.Second+300*time.Millisecond, func() bool { return p.Err() == phone.Offline })
	p.Send([]byte(" third"))
	if waiting, _ := p.Unsent(); waiting != len(" third") {
		t.Fatalf("%d bytes wait", waiting)
	}
	w.set("cut")
	within(t, "the doubtful text is kept, in order", 10*time.Second, func() bool {
		waiting, late := p.Unsent()
		return waiting == 0 && late == len(" second third")
	})
	time.Sleep(6 * time.Second)

	w.set("ok")
	p.Used()
	within(t, "the pane is back", 6*time.Second, func() bool { return p.Err() == "" })
	p.SendUnsent()
	within(t, "the kept text shows", 10*time.Second, func() bool { return strings.Contains(paneText(p), "echo first second third") })
	within(t, "the machine is up", 6*time.Second, func() bool { return b.Snapshot().Machines[0].Up() })
}

// TestALostTuiosLinkSaysSoAndComesBack is the same over tuios://.
func TestALostTuiosLinkSaysSoAndComesBack(t *testing.T) {
	l := startLive(t, 1280, 800)
	rows, err := l.b.Windows(l.machine, liveSession)
	if err != nil || len(rows) == 0 {
		t.Fatalf("no pane: %v", err)
	}
	p := l.b.OpenPane(l.machine, liveSession, rows[0].ID, func() {})
	t.Cleanup(p.Close)
	p.Fit(80, 24)
	within(t, "the pane opens", 20*time.Second, func() bool { return p.Err() == "" && strings.TrimSpace(paneText(p)) != "" })
	p.Send([]byte("echo first"))
	within(t, "the text shows", 10*time.Second, func() bool { return strings.Contains(paneText(p), "echo first") })
	l.silent.Store(true)
	p.Send([]byte(" second"))
	within(t, "the pane is offline", 2*time.Second+300*time.Millisecond, func() bool { return p.Err() == phone.Offline })
	time.Sleep(4 * time.Second)
	l.silent.Store(false)
	p.Used()
	within(t, "the pane is back", 6*time.Second, func() bool { return p.Err() == "" })
	within(t, "the text is there or kept", 10*time.Second, func() bool {
		_, late := p.Unsent()
		return strings.Contains(paneText(p), "echo first second") || late == len(" second")
	})
	_, late := p.Unsent()
	t.Logf("%d bytes are kept: %q", late, strings.TrimSpace(paneText(p)))
}

type wire struct {
	l     net.Listener
	mu    sync.Mutex
	mode  string
	conns []net.Conn
}

func newWire(t *testing.T, to string) *wire {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	w := &wire{l: l}
	t.Cleanup(func() {
		_ = l.Close()
		w.set("cut")
	})
	go func() {
		for {
			a, err := l.Accept()
			if err != nil {
				return
			}
			if w.is("cut") {
				_ = a.Close()
				continue
			}
			b, err := net.Dial("tcp", to)
			if err != nil {
				_ = a.Close()
				continue
			}
			w.mu.Lock()
			w.conns = append(w.conns, a, b)
			w.mu.Unlock()
			go w.pipe(a, b)
			go w.pipe(b, a)
		}
	}()
	return w
}

func (w *wire) is(m string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.mode == m
}

func (w *wire) set(m string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.mode = m
	if m == "cut" {
		for _, c := range w.conns {
			_ = c.Close()
		}
		w.conns = nil
	}
}

func (w *wire) pipe(a, b net.Conn) {
	defer a.Close()
	defer b.Close()
	buf := make([]byte, 32<<10)
	for {
		n, err := a.Read(buf)
		for w.is("freeze") {
			time.Sleep(20 * time.Millisecond)
		}
		if n > 0 {
			if _, e := b.Write(buf[:n]); e != nil {
				return
			}
		}
		if err != nil {
			return
		}
	}
}
