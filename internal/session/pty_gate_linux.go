//go:build linux

package session

import (
	"errors"
	"sync"
	"sync/atomic"

	"golang.org/x/sys/unix"
)

type epollSlot struct {
	wake  int
	woken atomic.Bool
	ch    chan struct{}
}

func (s *epollSlot) notify() {
	select {
	case s.ch <- struct{}{}:
	default:
	}
}

type epollMux struct {
	epfd    int
	mu      sync.Mutex
	slots   map[int]*epollSlot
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
			slots: make(map[int]*epollSlot),
		}
		m.loops.Add(1)
		go m.loop()
		sharedMuxInst = m
	})
	return sharedMuxInst
}

func (m *epollMux) loop() {
	var events [64]unix.EpollEvent
	for {
		n, err := unix.EpollWait(m.epfd, events[:], -1)
		if err != nil {
			if errors.Is(err, unix.EINTR) {
				continue
			}
			return
		}
		m.mu.Lock()
		fired := make([]*epollSlot, 0, n)
		for _, ev := range events[:n] {
			fd := int(ev.Fd)
			slot := m.slots[fd]
			if slot == nil {
				continue
			}
			if fd == slot.wake {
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

func (m *epollMux) add(fd int, slot *epollSlot, events uint32) error {
	ev := unix.EpollEvent{Events: events, Fd: int32(fd)} //nolint:gosec // a descriptor number
	m.mu.Lock()
	_, existed := m.slots[fd]
	m.slots[fd] = slot
	err := unix.EpollCtl(m.epfd, unix.EPOLL_CTL_ADD, fd, &ev)
	if errors.Is(err, unix.EEXIST) {
		err = unix.EpollCtl(m.epfd, unix.EPOLL_CTL_MOD, fd, &ev)
	}
	if err != nil {
		if !existed {
			delete(m.slots, fd)
		}
	} else if !existed {
		m.watched.Add(1)
	}
	m.mu.Unlock()
	return err
}

func (m *epollMux) remove(fd int, slot *epollSlot) {
	m.mu.Lock()
	if cur, ok := m.slots[fd]; ok && cur == slot {
		delete(m.slots, fd)
		m.watched.Add(-1)
	}
	_ = unix.EpollCtl(m.epfd, unix.EPOLL_CTL_DEL, fd, nil)
	m.mu.Unlock()
}

func (m *epollMux) waitFD(fd int) error {
	slot := &epollSlot{wake: -1, ch: make(chan struct{}, 1)}
	if err := m.add(fd, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT); err != nil {
		return err
	}
	<-slot.ch
	m.remove(fd, slot)
	return nil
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

func newGateWaiter(master, wake int) (func(master, wake int) (bool, error), func(), error) {
	mux := sharedEpollMux()
	if mux == nil {
		return pollGateFallback, func() {}, nil
	}
	slot := &epollSlot{wake: wake, ch: make(chan struct{}, 1)}
	if err := mux.add(wake, slot, unix.EPOLLIN|unix.EPOLLONESHOT); err != nil {
		return pollGateFallback, func() {}, nil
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
		if err := mux.add(mfd, slot, unix.EPOLLIN|unix.EPOLLRDHUP|unix.EPOLLONESHOT); err != nil {
			if errors.Is(err, unix.EPERM) || errors.Is(err, unix.EINVAL) {
				return pollGateFallback(mfd, wfd)
			}
			return false, err
		}
		<-slot.ch
		mux.remove(mfd, slot)
		return slot.woken.Load(), nil
	}
	release := func() {
		mux.remove(master, slot)
		mux.remove(wake, slot)
	}
	return waiter, release, nil
}
