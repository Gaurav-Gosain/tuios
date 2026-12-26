//go:build linux

package session

import (
	"errors"
	"io"
	"sync"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"golang.org/x/sys/unix"
)

type epollSlot struct {
	wake   int
	woken  atomic.Bool
	ch     chan struct{}
	onFire func()
}

func (s *epollSlot) notify() {
	if s.onFire != nil {
		go s.onFire()
		return
	}
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

type epollWatch struct {
	fd   int
	slot *epollSlot
}

type epollMux struct {
	next    int32
	epfd    int
	mu      sync.Mutex
	slots   map[int32]epollWatch
	watched atomic.Int64
	loops   atomic.Int64
}

var (
	sharedMuxOnce sync.Once
	sharedMuxInst *epollMux
)

func sharedEpollMux() *epollMux {
	sharedMuxOnce.Do(func() {
		fd, err := unix.EpollCreate1(unix.EPOLL_CLOEXEC)
		if err != nil {
			return
		}
		m := &epollMux{
			epfd:  fd,
			slots: make(map[int32]epollWatch),
		}
		m.loops.Add(1)
		go m.loop()
		sharedMuxInst = m
	})
	return sharedMuxInst
}

func (m *epollMux) loop() {
	var events [64]unix.EpollEvent
	fired := make([]*epollSlot, 0, 64)
	for {
		n, err := unix.EpollWait(m.epfd, events[:], -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		m.mu.Lock()
		fired = fired[:0]
		for _, ev := range events[:n] {
			watch := m.slots[ev.Fd]
			slot := watch.slot
			if slot == nil {
				continue
			}
			if slot.onFire != nil {
				delete(m.slots, ev.Fd)
				m.watched.Add(-1)
				_ = unix.EpollCtl(m.epfd, unix.EPOLL_CTL_DEL, watch.fd, nil)
			} else if watch.fd == slot.wake {
				slot.woken.Store(true)
			}
			fired = append(fired, slot)
		}
		m.mu.Unlock()
		for _, slot := range fired {
			slot.notify()
		}
	}
}

func (m *epollMux) add(fd int, slot *epollSlot, events uint32) (int32, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.next++
	for m.slots[m.next].slot != nil {
		m.next++
	}
	ev := unix.EpollEvent{Events: events, Fd: m.next}
	if err := unix.EpollCtl(m.epfd, unix.EPOLL_CTL_ADD, fd, &ev); err != nil {
		return 0, err
	}
	m.slots[m.next] = epollWatch{fd, slot}
	m.watched.Add(1)
	return m.next, nil
}

func (m *epollMux) remove(key int32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if watch, ok := m.slots[key]; ok {
		delete(m.slots, key)
		m.watched.Add(-1)
		_ = unix.EpollCtl(m.epfd, unix.EPOLL_CTL_DEL, watch.fd, nil)
	}
}

func (m *epollMux) waitFD(fd int) error {
	slot := &epollSlot{wake: -1, ch: make(chan struct{}, 1)}
	key, err := m.add(fd, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT)
	if err != nil {
		return err
	}
	<-slot.ch
	m.remove(key)
	return nil
}

func (m *epollMux) watchOnce(fd int, fn func()) error {
	slot := &epollSlot{wake: -1, onFire: fn}
	_, err := m.add(fd, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT)
	return err
}

func pollGateFallback(master, wake int) (bool, error) {
	fds := []unix.PollFd{
		{Fd: int32(master), Events: unix.POLLIN}, //nolint:gosec // a descriptor number
		{Fd: int32(wake), Events: unix.POLLIN},   //nolint:gosec
	}
	if _, err := unix.Poll(fds, -1); err != nil {
		return false, err
	}
	return fds[1].Revents != 0, nil
}

func newGateWaiter(_, wake int) (func(master, wake int) (bool, error), func(), error) {
	waiter, release, _, err := newLinuxGateWaiter(wake)
	return waiter, release, err
}

func newLinuxGateWaiter(wake int) (func(master, wake int) (bool, error), func(), *epollSlot, error) {
	mux := sharedEpollMux()
	if mux == nil {
		return pollGateFallback, func() {}, nil, nil
	}
	slot := &epollSlot{wake: wake, ch: make(chan struct{}, 1)}
	wakeKey, err := mux.add(wake, slot, unix.EPOLLIN|unix.EPOLLONESHOT)
	if err != nil {
		return pollGateFallback, func() {}, nil, nil
	}
	waiter := func(mfd, wfd int) (bool, error) {
		if slot.woken.Load() {
			return true, nil
		}
		select {
		case <-slot.ch:
		default:
		}
		if slot.woken.Load() {
			return true, nil
		}
		key, err := mux.add(mfd, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT)
		if err != nil {
			if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EINVAL) {
				return pollGateFallback(mfd, wfd)
			}
			return false, err
		}
		<-slot.ch
		mux.remove(key)
		return slot.woken.Load(), nil
	}
	release := func() {
		slot.woken.Store(true)
		mux.remove(wakeKey)
		slot.notify()
	}
	return waiter, release, slot, nil
}

//go:noinline
func (g *readGate) runLoop(pty paneIO, fn func(wait func(<-chan struct{}) (bool, error), read func([]byte) (int, error))) bool {
	mux := sharedEpollMux()
	if mux == nil || g.slot == nil {
		return false
	}
	slot := g.slot
	ok := false
	ptyspawn.ControlMaster(pty, func(master int) {
		key, err := mux.add(master, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT)
		if err != nil {
			return
		}
		defer mux.remove(key)
		ok = true
		ev := unix.EpollEvent{Events: unix.EPOLLIN | unix.EPOLLRDHUP | unix.EPOLLONESHOT, Fd: key}
		armed := true
		wait := func(done <-chan struct{}) (bool, error) {
			if slot.woken.Load() {
				return false, nil
			}
			if !armed {
				select {
				case <-slot.ch:
				default:
				}
				if slot.woken.Load() {
					return false, nil
				}
				for {
					if err := unix.EpollCtl(mux.epfd, unix.EPOLL_CTL_MOD, master, &ev); err != nil {
						if errors.Is(err, unix.EINTR) {
							continue
						}
						return false, err
					}
					break
				}
				armed = true
			}
			select {
			case <-slot.ch:
				armed = false
				return !slot.woken.Load(), nil
			case <-done:
				return false, nil
			}
		}
		var pollFD [1]unix.PollFd
		read := func(buf []byte) (int, error) {
			for {
				n, rerr := unix.Read(master, buf)
				if rerr == unix.EINTR {
					continue
				}
				if rerr == unix.EAGAIN || rerr == unix.EWOULDBLOCK {
					return 0, nil
				}
				if rerr == nil && n == 0 && len(buf) > 0 {
					return 0, io.EOF
				}
				for rerr == nil && n >= 2048 && n < len(buf) && !slot.woken.Load() {
					pollFD[0] = unix.PollFd{Fd: int32(master), Events: unix.POLLIN} //nolint:gosec
					k, perr := unix.Poll(pollFD[:], 0)
					if perr != nil || k == 0 || pollFD[0].Revents&unix.POLLIN == 0 {
						break
					}
					m, err := unix.Read(master, buf[n:])
					if err != nil || m <= 0 {
						break
					}
					n += m
				}
				return n, rerr
			}
		}
		fn(wait, read)
	})
	return ok
}
