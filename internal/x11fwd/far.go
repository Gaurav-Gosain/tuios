package x11fwd

import (
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

// Display offsets, as sshd uses them: the first display tried is 10, so a
// real X server on :0 to :9 is never shadowed.
const (
	FirstDisplay = 10
	lastDisplay  = 1000
	maxConns     = 64
	maxSilent    = 256
	maxBrief     = 256
)

const (
	defaultSetupWait = 10 * time.Second
	briefWait        = 250 * time.Millisecond
)

var setupWaitOverride atomic.Int64

func setupWait() time.Duration {
	if d := setupWaitOverride.Load(); d > 0 {
		return time.Duration(d)
	}
	return defaultSetupWait
}

// Display is the far end: a loopback X display whose connections go to the
// hub.
type Display struct {
	number    int
	listeners []net.Listener
	authPath  string
	cookie    []byte
	open      func() (io.ReadWriteCloser, error)

	silent chan struct{}
	brief  chan struct{}
	done   chan struct{}

	sem  chan struct{}
	once sync.Once
	wg   sync.WaitGroup
}

// Listen opens the first free display from FirstDisplay on loopback, writes
// cookie into a private Xauthority file at authPath, and sends each
// connection that shows the cookie to open. A connection that sends no setup
// request takes no place of the ones that do, and none closes an older one.
// authPath's directory must already be private to the user.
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
	d := &Display{number: number, listeners: listeners, authPath: authPath, cookie: cookie, open: open, sem: make(chan struct{}, maxConns), silent: make(chan struct{}, maxSilent), brief: make(chan struct{}, maxBrief), done: make(chan struct{})}
	if len(cookie) == 0 {
		d.closeListeners()
		return nil, errors.New("no cookie to write")
	}
	if err := writeAuthFile(authPath, strconv.Itoa(number), cookie); err != nil {
		d.closeListeners()
		return nil, err
	}
	for _, l := range d.listeners {
		deferSilent(l, max(1, int(setupWait().Seconds())))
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
	var pause time.Duration
	for {
		c, err := l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil {
			pause = min(max(2*pause, 5*time.Millisecond), time.Second)
			select {
			case <-d.done:
				return
			case <-time.After(pause):
			}
			continue
		}
		pause = 0
		room, wait := d.silent, setupWait()
		select {
		case d.silent <- struct{}{}:
		default:
			room, wait = d.brief, briefWait
			select {
			case d.brief <- struct{}{}:
			case <-d.done:
				_ = c.Close()
				return
			}
		}
		d.wg.Go(func() {
			defer func() { _ = c.Close() }()
			_ = c.SetDeadline(time.Now().Add(wait))
			req, err := readSetup(c)
			<-room
			d.serve(c, req, err)
		})
	}
}

func (d *Display) serve(c net.Conn, req setupRequest, err error) {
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
		close(d.done)
		d.closeListeners()
		_ = os.Remove(d.authPath)
	})
}
