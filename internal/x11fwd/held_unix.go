//go:build unix

package x11fwd

import (
	"errors"
	"net"
	"os"
	"sync"
	"syscall"
	"time"
)

// Held is a display number that a long-lived process keeps bound while no
// link serves it. A pane that outlived a link drop still points at the
// number, so the number must stay out of reach of other users until the
// link comes back or the pane ends. While nothing serves it, Held accepts
// each connection and closes it at once.
type Held struct {
	number    int
	listeners []*net.TCPListener

	mu       sync.Mutex
	refusing bool
	wg       sync.WaitGroup
}

// Reserve binds the first free display from FirstDisplay and refuses its
// connections until Send hands it on.
func Reserve() (*Held, error) {
	n, ls, err := bindFirstFree()
	if err != nil {
		return nil, err
	}
	h := &Held{number: n}
	for _, l := range ls {
		tl, ok := l.(*net.TCPListener)
		if !ok {
			for _, l := range ls {
				_ = l.Close()
			}
			return nil, errors.New("an X display listener is not TCP")
		}
		h.listeners = append(h.listeners, tl)
	}
	h.Refuse()
	return h, nil
}

// Number is the display number.
func (h *Held) Number() int { return h.number }

// Refuse accepts each connection and closes it, until the next Send.
func (h *Held) Refuse() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.refuseLocked()
}

func (h *Held) refuseLocked() {
	if h.refusing {
		return
	}
	h.refusing = true
	for _, l := range h.listeners {
		_ = l.SetDeadline(time.Time{})
		deferSilent(l, 0)
		h.wg.Go(func() {
			for {
				c, err := l.Accept()
				if errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrDeadlineExceeded) {
					return
				}
				if err != nil {
					time.Sleep(50 * time.Millisecond)
					continue
				}
				_ = c.Close()
			}
		})
	}
}

func (h *Held) stopRefusingLocked() {
	if !h.refusing {
		return
	}
	for _, l := range h.listeners {
		_ = l.SetDeadline(time.Unix(1, 0))
	}
	h.wg.Wait()
	for _, l := range h.listeners {
		_ = l.SetDeadline(time.Time{})
	}
	h.refusing = false
}

// Send stops refusing and hands a copy of each listener to the process at
// the other end of c, which reads them with Receive. Held keeps its own
// copies, so the number stays bound when that process ends.
func (h *Held) Send(c *net.UnixConn) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopRefusingLocked()
	files := make([]*os.File, 0, len(h.listeners))
	defer func() {
		for _, f := range files {
			_ = f.Close()
		}
	}()
	fds := make([]int, 0, len(h.listeners))
	for _, l := range h.listeners {
		f, err := l.File()
		if err != nil {
			h.refuseLocked()
			return err
		}
		files = append(files, f)
		fds = append(fds, int(f.Fd()))
	}
	if _, _, err := c.WriteMsgUnix([]byte{0}, syscall.UnixRights(fds...), nil); err != nil {
		h.refuseLocked()
		return err
	}
	return nil
}

// Close releases the number.
func (h *Held) Close() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.stopRefusingLocked()
	for _, l := range h.listeners {
		_ = l.Close()
	}
}

// Receive reads the listeners that Held.Send wrote to c.
func Receive(c *net.UnixConn) ([]net.Listener, error) {
	buf := make([]byte, 1)
	oob := make([]byte, syscall.CmsgSpace(4*4))
	_, oobn, flags, _, err := c.ReadMsgUnix(buf, oob)
	if err != nil {
		return nil, err
	}
	if flags&syscall.MSG_CTRUNC != 0 {
		return nil, errors.New("the X display listeners did not fit in the message")
	}
	msgs, err := syscall.ParseSocketControlMessage(oob[:oobn])
	if err != nil || len(msgs) != 1 {
		return nil, errors.New("the message holds no X display listeners")
	}
	fds, err := syscall.ParseUnixRights(&msgs[0])
	if err != nil || len(fds) == 0 {
		return nil, errors.New("the message holds no X display listeners")
	}
	var out []net.Listener
	for _, fd := range fds {
		f := os.NewFile(uintptr(fd), "x11-display")
		l, err := net.FileListener(f)
		_ = f.Close()
		if err != nil {
			for _, l := range out {
				_ = l.Close()
			}
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}
