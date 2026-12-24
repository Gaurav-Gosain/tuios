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
			watch := m.slots[ev.Fd]
			slot := watch.slot
			if slot == nil {
				continue
			}
			if watch.fd == slot.wake {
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
	mux := sharedEpollMux()
	if mux == nil {
		return pollGateFallback, func() {}, nil
	}
	slot := &epollSlot{wake: wake, ch: make(chan struct{}, 1)}
	wakeKey, err := mux.add(wake, slot, unix.EPOLLIN|unix.EPOLLONESHOT)
	if err != nil {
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
	return waiter, release, nil
}
