package x11fwd

import (
	"bytes"
	"crypto/rand"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

// Hub is the end of the forwarding where the X server is. It holds the real
// cookie and the fake one it gave the far side.
type Hub struct {
	target  Target
	display string
	real    []byte
	fake    []byte
	trusted bool

	// Logf reports a refused connection. It is called once per Hub, so a far
	// side that keeps trying cannot fill the log.
	Logf func(format string, args ...any)

	refusedOnce  sync.Once
	noCookieOnce sync.Once
	dialOnce     sync.Once
	refused      atomic.Int64

	gen       func() ([]byte, error)
	now       func() time.Time
	mu        sync.Mutex
	active    int
	idleSince time.Time
}

// UntrustedTimeout is how long the X server keeps an untrusted cookie with
// no client on it, as ssh's ForwardX11Timeout. A connection after that gets
// a new cookie.
const UntrustedTimeout = 20 * time.Minute

const untrustedSlack = time.Minute

// ErrNoDisplay reports a hub with no X server to forward to.
var ErrNoDisplay = errors.New("this machine has no X display: DISPLAY is not set for the tuios daemon")

// NewHub prepares forwarding to display. trusted uses the person's own
// cookie, like ssh -Y. Untrusted asks the X server for a new cookie with
// xauth generate ... untrusted, like ssh -X, so the X SECURITY extension
// limits what a far program can do to other windows.
//
// xauthority is the Xauthority file that holds the person's cookie. Empty
// uses AuthorityPath.
func NewHub(display, xauthority string, trusted bool) (*Hub, error) {
	if display == "" {
		return nil, ErrNoDisplay
	}
	t, err := ParseDisplay(display)
	if err != nil {
		return nil, err
	}
	h := &Hub{target: t, display: display, trusted: trusted, fake: make([]byte, 16)}
	_, _ = rand.Read(h.fake)
	if xauthority == "" {
		xauthority = AuthorityPath()
	}
	if trusted {
		h.real = trustedCookie(t, xauthority)
		return h, nil
	}
	h.gen = func() ([]byte, error) { return untrustedCookie(display, xauthority) }
	h.now = time.Now
	h.real, err = h.gen()
	if err != nil {
		return nil, err
	}
	h.idleSince = h.now()
	return h, nil
}

// Display is the display the hub forwards to.
func (h *Hub) Display() string { return h.display }

// Trusted says whether the hub forwards with the person's own cookie.
func (h *Hub) Trusted() bool { return h.trusted }

// Offer is what the far side needs to set up its display: the fake cookie.
func (h *Hub) Offer() Offer {
	return Offer{Proto: MagicCookie, Cookie: h.fake}
}

// Refused is how many connections the hub refused for a wrong cookie.
func (h *Hub) Refused() int64 { return h.refused.Load() }

func trustedCookie(t Target, xauthority string) []byte {
	f, err := os.Open(xauthority)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	entries, _ := ReadAuthority(f)
	host, _ := os.Hostname()
	c, _ := findCookie(entries, t, host)
	return c
}

func untrustedCookie(display, xauthority string) ([]byte, error) {
	xauth, err := exec.LookPath("xauth")
	if err != nil {
		return nil, errors.New("untrusted X11 forwarding needs xauth on this machine. Install xauth, or set forward_x11_trusted = true for the host")
	}
	dir, err := os.MkdirTemp("", "tuios-x11-")
	if err != nil {
		return nil, err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "auth")
	timeout := strconv.Itoa(int((UntrustedTimeout + untrustedSlack).Seconds()))
	cmd := childproc.Command(xauth, "-q", "-f", path, "generate", display, MagicCookie, "untrusted", "timeout", timeout)
	cmd.Env = append(os.Environ(), "DISPLAY="+display, "XAUTHORITY="+xauthority)
	if out, err := cmd.CombinedOutput(); err != nil {
		return nil, errfmt.Errorf("xauth could not make an untrusted cookie for %s: %s", display, bytes.TrimSpace(out))
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	entries, err := ReadAuthority(f)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.Name == MagicCookie && len(e.Data) > 0 {
			return e.Data, nil
		}
	}
	return nil, errfmt.Errorf("xauth made no cookie for %s", display)
}

// Serve relays one X connection that arrived from the far side. It checks the
// fake cookie, swaps in the real one, and copies bytes both ways until either
// end closes. A stream that sends no setup request is closed after a short
// time. A wrong cookie gets a failed setup reply and the stream ends.
func (h *Hub) Serve(stream io.ReadWriteCloser) {
	defer func() { _ = stream.Close() }()
	late := time.AfterFunc(setupWait(), func() { _ = stream.Close() })
	req, err := readSetup(stream)
	if !late.Stop() || err != nil {
		return
	}
	if !req.matches(h.fake) {
		h.refused.Add(1)
		h.refusedOnce.Do(func() {
			h.logf("X11 forwarding refused a connection with a wrong cookie. Later refusals are not logged.")
		})
		_, _ = stream.Write(refusal(req, "X11 forwarding: wrong authorization"))
		return
	}
	real, err := h.acquire()
	if err != nil {
		h.logf("X11 forwarding could not renew the untrusted cookie: %v", err)
		_, _ = stream.Write(refusal(req, "X11 forwarding: no cookie for the display on the other machine"))
		return
	}
	defer h.release()
	conn, err := h.target.Dial()
	if err != nil {
		h.dialOnce.Do(func() {
			h.logf("X11 forwarding could not reach the display %s: %v. Later failures are not logged.", h.display, err)
		})
		_, _ = stream.Write(refusal(req, "X11 forwarding: the display on the other machine does not answer"))
		return
	}
	defer func() { _ = conn.Close() }()
	if real != nil {
		req.name, req.data = MagicCookie, real
	} else {
		h.noCookieOnce.Do(func() {
			h.logf("X11 forwarding found no cookie for the display %s. X clients connect without authorization.", h.display)
		})
		req.name, req.data = "", nil
	}
	if _, err := conn.Write(req.encode()); err != nil {
		return
	}
	pipe(stream, conn)
}

func (h *Hub) acquire() ([]byte, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.gen != nil && h.active == 0 && h.now().Sub(h.idleSince) > UntrustedTimeout {
		c, err := h.gen()
		if err != nil {
			return nil, err
		}
		h.real = c
	}
	h.active++
	return h.real, nil
}

func (h *Hub) release() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.active--
	if h.active == 0 && h.now != nil {
		h.idleSince = h.now()
	}
}

func (h *Hub) logf(format string, args ...any) {
	if h.Logf != nil {
		h.Logf(format, args...)
		return
	}
	log.Printf(format, args...)
}

func pipe(a, b io.ReadWriteCloser) {
	done := make(chan struct{}, 2)
	go func() { _, _ = io.Copy(a, b); done <- struct{}{} }()
	go func() { _, _ = io.Copy(b, a); done <- struct{}{} }()
	<-done
	_ = a.Close()
	_ = b.Close()
	<-done
}
