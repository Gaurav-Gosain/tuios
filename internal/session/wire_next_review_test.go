package session

import (
	"bufio"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"tuios.dev/vt"
)

type znView struct {
	mu    sync.Mutex
	c     net.Conn
	em    *vt.Emulator
	seq   int64
	snaps int
	end   string
}

func (v *znView) frame(kind byte, p []byte) {
	buf := make([]byte, 5+len(p))
	buf[0] = kind
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(p)))
	copy(buf[5:], p)
	_, _ = v.c.Write(buf)
}

func (v *znView) read(r io.Reader) {
	var h [5]byte
	for {
		if _, err := io.ReadFull(r, h[:]); err != nil {
			return
		}
		b := make([]byte, binary.BigEndian.Uint32(h[1:]))
		if _, err := io.ReadFull(r, b); err != nil {
			return
		}
		v.mu.Lock()
		switch h[0] {
		case dc.PaneFrameSnapshot:
			v.snaps++
			v.em = vt.NewEmulator(int(binary.BigEndian.Uint16(b[8:])), int(binary.BigEndian.Uint16(b[10:])))
			_, _ = v.em.Write(b[12:])
			v.seq = int64(binary.BigEndian.Uint64(b))
		case dc.PaneFrameOutput:
			_, _ = v.em.Write(b[8:])
			v.seq = int64(binary.BigEndian.Uint64(b))
		case dc.PaneFrameResize:
			v.em.Resize(int(binary.BigEndian.Uint16(b[8:])), int(binary.BigEndian.Uint16(b[10:])))
		case dc.PaneFrameEnd:
			v.end = string(b)
		}
		v.mu.Unlock()
	}
}

func (v *znView) screen() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.em == nil {
		return "no snapshot"
	}
	return v.em.Render()
}

func znOpen(t *testing.T, sp, win string) *znView {
	raw, err := net.Dial("unix", sp)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = raw.Close() })
	vc := &verbConn{conn: raw, r: bufio.NewReaderSize(raw, 64<<10)}
	_ = vc.call(t, fmt.Sprintf(`{"id":1,"verb":"stream-pane","params":{"session":"zn","window":%q}}`, win))
	v := &znView{c: raw}
	_ = raw.SetDeadline(time.Time{})
	go v.read(vc.r)
	return v
}

func znPane(t *testing.T) (*Session, *PTY, string, string) {
	d, sp := startTestDaemon(t)
	sess, err := d.manager.CreateSession("zn", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	stopSessionSaver(sess)
	w, err := sess.AddDaemonWindow("p", nil)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(1500 * time.Millisecond)
	return sess, sess.GetPTY(w.PTYID), sp, w.ID
}

func znWant(p *PTY) string {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	return p.terminal.(interface{ Render() string }).Render()
}

func znSame(t *testing.T, p *PTY, v *znView, what string) bool {
	t.Helper()
	deadline := time.Now().Add(1500 * time.Millisecond)
	for time.Now().Before(deadline) {
		if v.screen() == znWant(p) {
			return true
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

func TestZNHideAndShowAtOnce(t *testing.T) {
	_, p, sp, win := znPane(t)
	v := znOpen(t, sp, win)
	time.Sleep(200 * time.Millisecond)
	rnd := rand.New(rand.NewSource(1))
	bad := 0
	const rounds = 150
	for i := range rounds {
		v.frame(dc.PaneFrameShown, []byte{1})
		time.Sleep(20 * time.Millisecond)
		feedPTYWithVT(p, []byte("\x1b[H\x1b[2J"))
		time.Sleep(15 * time.Millisecond)
		feedPTYWithVT(p, []byte("one "))
		time.Sleep(300 * time.Microsecond)
		feedPTYWithVT(p, fmt.Appendf(nil, "two-%d", i))
		time.Sleep(time.Duration(rnd.Intn(2500)) * time.Microsecond)
		v.frame(dc.PaneFrameShown, []byte{0})
		time.Sleep(time.Duration(5+rnd.Intn(20)) * time.Millisecond)
		v.frame(dc.PaneFrameShown, []byte{1})
		if !znSame(t, p, v, "") {
			bad++
			if bad == 1 {
				v.mu.Lock()
				t.Logf("round %d: client seq %d, client row %q, daemon row %q", i, v.seq, strings.Split(v.em.String(), "\n")[0], strings.Split(p.terminal.(interface{ String() string }).String(), "\n")[0])
				v.mu.Unlock()
			}
		}
	}
	if bad > 0 {
		t.Errorf("a pane that was hidden and shown again has a wrong screen in %d of %d rounds", bad, rounds)
	}
}

func TestZNTwoViewersRandom(t *testing.T) {
	_, p, sp, win := znPane(t)
	a, b := znOpen(t, sp, win), znOpen(t, sp, win)
	time.Sleep(200 * time.Millisecond)
	text := strings.Repeat("\x1b[31mred\x1b[0m plain \x1b[1;44m\xe4\xb8\xad\xe6\x96\x87\x1b[m \xf0\x9f\x98\x80x\r\n\x1b[5;10Hpos\x1b[K\x1b[?1049h alt \x1b[?1049l\x1b]0;title\x07\x1b[3;8r\x1b[2Sy\x1b[r", 4)
	rnd := rand.New(rand.NewSource(7))
	badA, badB := 0, 0
	at := 0
	const rounds = 150
	for i := range rounds {
		for range 12 {
			n := 1 + rnd.Intn(9)
			end := min(len(text), at+n)
			feedPTYWithVT(p, []byte(text[at:end]))
			at = end
			if at == len(text) {
				at = 0
			}
			switch rnd.Intn(5) {
			case 0:
				b.frame(dc.PaneFrameShown, []byte{0})
			case 1:
				b.frame(dc.PaneFrameShown, []byte{byte(1 + rnd.Intn(2))})
			}
			time.Sleep(time.Duration(rnd.Intn(6000)) * time.Microsecond)
		}
		b.frame(dc.PaneFrameShown, []byte{1})
		if !znSame(t, p, a, "a") {
			badA++
		}
		if !znSame(t, p, b, "b") {
			badB++
			if badB == 1 {
				t.Logf("round %d\nclient %q\ndaemon %q", i, b.screen(), znWant(p))
			}
			b.frame(dc.PaneFrameShown, []byte{0})
			time.Sleep(20 * time.Millisecond)
			feedPTYWithVT(p, []byte("."))
			time.Sleep(20 * time.Millisecond)
		}
	}
	t.Logf("snapshots: viewer shown %d, viewer hidden at times %d", a.snaps, b.snaps)
	if badA+badB > 0 {
		t.Errorf("wrong screens: the shown viewer %d, the viewer hidden at times %d, of %d", badA, badB, rounds)
	}
}

func TestZNExitWhileHidden(t *testing.T) {
	_, p, sp, win := znPane(t)
	v := znOpen(t, sp, win)
	time.Sleep(300 * time.Millisecond)
	v.frame(dc.PaneFrameShown, []byte{0})
	time.Sleep(100 * time.Millisecond)
	_, _ = p.Write([]byte("clear; echo LAST-WORDS; exit 3\n"))
	eventually(t, "the end frame of the hidden pane", 6*time.Second, func() bool {
		v.mu.Lock()
		defer v.mu.Unlock()
		return v.end != ""
	})
	s := v.screen()
	v.mu.Lock()
	defer v.mu.Unlock()
	t.Logf("end frame %q", v.end)
	if !strings.Contains(s, "LAST-WORDS") {
		t.Errorf("the program ended while the pane was hidden, the stream ended with %q, and the client never got the last output", v.end)
	}
}

func TestZNResizeAndBackWhileHidden(t *testing.T) {
	_, p, sp, win := znPane(t)
	v := znOpen(t, sp, win)
	time.Sleep(200 * time.Millisecond)
	w0, h0 := p.Size()
	v.mu.Lock()
	snapsBefore := v.snaps
	v.mu.Unlock()

	v.frame(dc.PaneFrameShown, []byte{0})
	time.Sleep(80 * time.Millisecond)
	_ = p.Resize(40, 12)
	_ = p.Resize(w0, h0)
	time.Sleep(80 * time.Millisecond)
	v.frame(dc.PaneFrameShown, []byte{1})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		v.mu.Lock()
		snaps := v.snaps
		v.mu.Unlock()
		if snaps > snapsBefore {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("resize and back while hidden sent no snapshot (snaps=%d)", snapsBefore)
}

func TestZNHostListingAfterARename(t *testing.T) {
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Cleanup(useResurrectionDir(t.TempDir()))
	dir, err := os.MkdirTemp("", "zn")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	far := &farSide{socket: filepath.Join(dir, "s")}
	far.daemon = NewDaemon(&DaemonConfig{Version: "far", SocketPath: far.socket, DisableAutoRestore: true})
	if err := far.daemon.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(far.daemon.Stop)
	makeSessionWithWindow(t, far.daemon, "before")
	hub := NewDaemon(&DaemonConfig{Version: "hub", DisableAutoRestore: true, Hosts: []federation.Host{{Name: "mac", Addr: "unused"}},
		HostDial: far.dialer(func() (net.Conn, error) { return net.DialTimeout("unix", far.socket, 3*time.Second) })})
	if err := hub.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(hub.Stop)
	waitForHostUp(t, hub, "mac")
	waitFleetLive(t, hub, "mac")
	hubC, farC := hubVerb(t), dialVerb(t, far.socket)
	row := func() map[string]any {
		res := result(t, hubC.call(t, `{"id":2,"verb":"list-host-sessions","params":{}}`))
		for _, h := range res["hosts"].([]any) {
			if m := h.(map[string]any); m["host"] == "mac" {
				if s, _ := m["sessions"].([]any); len(s) > 0 {
					return s[0].(map[string]any)
				}
			}
		}
		return nil
	}
	waitRow := func(what string, within time.Duration, ready func(map[string]any) bool) {
		t.Helper()
		eventually(t, what, within, func() bool { return ready(row()) })
	}
	waitRow("the first name of the session", 2*time.Second, func(r map[string]any) bool { return r["name"] == "before" })
	_ = result(t, farC.call(t, `{"id":3,"verb":"rename-session","params":{"session":"before","name":"after"}}`))
	waitRow("the new name in the list of the host", 5*time.Second, func(r map[string]any) bool { return r["name"] == "after" || r["display_name"] == "after" })
	attachTUI(t, far.socket, "after")
	waitRow("the client in the list of the host", 3*time.Second, func(r map[string]any) bool { return r["attached"] == true })
}
