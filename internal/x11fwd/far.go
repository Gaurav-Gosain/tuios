package x11fwd

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"
)

// Display offsets, as sshd uses them: the first display tried is 10, so a
// real X server on :0 to :9 is never shadowed.
const (
	FirstDisplay = 10
	lastDisplay  = 1000
	maxConns     = 64
)

var setupWait = 10 * time.Second

// Display is the far end: a loopback X display whose connections go to the
// hub.
type Display struct {
	number    int
	listeners []net.Listener
	authPath  string
	cookie    []byte
	open      func() (io.ReadWriteCloser, error)

	mu      sync.Mutex
	waiting []net.Conn

	sem  chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

// Listen opens the first free display from FirstDisplay on loopback, writes
// cookie into a private Xauthority file at authPath, and sends each
// connection that shows the cookie to open. A connection that sends no setup
// request takes no place of the ones that do. authPath's directory must
// already be private to the user.
func Listen(authPath string, cookie []byte, open func() (io.ReadWriteCloser, error)) (*Display, error) {
	if len(cookie) == 0 {
		return nil, errors.New("no cookie to write")
	}
	n, ls, err := bindFirstFree()
	if err != nil {
		return nil, err
	}
	return ListenOn(n, ls, authPath, cookie, open)
}

// ListenOn is Listen on listeners that already hold display number, as a
// Held display sends them. It takes the listeners: Close closes them.
func ListenOn(number int, listeners []net.Listener, authPath string, cookie []byte, open func() (io.ReadWriteCloser, error)) (*Display, error) {
	d := &Display{number: number, listeners: listeners, authPath: authPath, cookie: cookie, open: open, sem: make(chan struct{}, maxConns)}
	if len(cookie) == 0 {
		d.closeListeners()
		return nil, errors.New("no cookie to write")
	}
	if err := writeAuthFile(authPath, strconv.Itoa(number), cookie); err != nil {
		d.closeListeners()
		return nil, err
	}
	for _, l := range d.listeners {
		d.wg.Go(func() { d.accept(l) })
	}
	return d, nil
}

func bindFirstFree() (int, []net.Listener, error) {
	for n := FirstDisplay; n < lastDisplay; n++ {
		if ls, err := listenLoopback(6000 + n); err == nil {
			return n, ls, nil
		}
	}
	return 0, nil, errors.New("no free X display number between 10 and 999")
}

func listenLoopback(port int) ([]net.Listener, error) {
	v4, err := net.Listen("tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return nil, err
	}
	v6, err := net.Listen("tcp6", net.JoinHostPort("::1", strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.EADDRINUSE) {
			_ = v4.Close()
			return nil, err
		}
		return []net.Listener{v4}, nil
	}
	return []net.Listener{v4, v6}, nil
}

func writeAuthFile(path, number string, cookie []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".x11-auth-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	err = WriteAuthority(tmp, []AuthEntry{{Family: familyWild, Number: number, Name: MagicCookie, Data: cookie}})
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// Number is the display number.
func (d *Display) Number() int { return d.number }

// Env is DISPLAY and XAUTHORITY for a program that should use this display.
func (d *Display) Env() (display, authority string) {
	return fmt.Sprintf("localhost:%d.0", d.number), d.authPath
}

func (d *Display) accept(l net.Listener) {
	for {
		c, err := l.Accept()
		if err != nil {
			return
		}
		d.await(c)
		d.wg.Go(func() { d.serve(c) })
	}
}

func (d *Display) await(c net.Conn) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.waiting) >= maxConns {
		_ = d.waiting[0].Close()
		d.waiting = slices.Delete(d.waiting, 0, 1)
	}
	d.waiting = append(d.waiting, c)
}

func (d *Display) setup(c net.Conn) (setupRequest, error) {
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		if i := slices.Index(d.waiting, c); i >= 0 {
			d.waiting = slices.Delete(d.waiting, i, i+1)
		}
	}()
	_ = c.SetDeadline(time.Now().Add(setupWait))
	return readSetup(c)
}

func (d *Display) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	req, err := d.setup(c)
	if err != nil {
		return
	}
	if !req.matches(d.cookie) {
		_, _ = c.Write(refusal(req, "X11 forwarding: wrong authorization"))
		return
	}
	select {
	case d.sem <- struct{}{}:
	default:
		_, _ = c.Write(refusal(req, "X11 forwarding: too many X programs are open on this display"))
		return
	}
	defer func() { <-d.sem }()
	s, err := d.open()
	if err != nil {
		return
	}
	_ = c.SetDeadline(time.Time{})
	if _, err := s.Write(req.encode()); err != nil {
		_ = s.Close()
		return
	}
	pipe(c, s)
}

func (d *Display) closeListeners() {
	for _, l := range d.listeners {
		_ = l.Close()
	}
}

// Close stops listening and removes the Xauthority file. Connections already
// open end when the carrier closes their streams.
func (d *Display) Close() {
	d.once.Do(func() {
		d.closeListeners()
		_ = os.Remove(d.authPath)
	})
}
