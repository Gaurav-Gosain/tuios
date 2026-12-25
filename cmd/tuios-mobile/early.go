package main

import "sync"

type early[T any] struct {
	mu    sync.Mutex
	waits []T
	to    func(T)
}

func (e *early[T]) take(v T) {
	e.mu.Lock()
	to := e.to
	if to == nil {
		e.waits = append(e.waits, v)
	}
	e.mu.Unlock()
	if to != nil {
		to(v)
	}
}

func (e *early[T]) ready(to func(T)) {
	e.mu.Lock()
	waits := e.waits
	e.waits, e.to = nil, to
	e.mu.Unlock()
	for _, v := range waits {
		to(v)
	}
}

type picked struct{ id, action, text string }

type touches struct {
	links, notes early[string]
	actions      early[picked]
	answers      early[picked]
}
