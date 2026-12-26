//go:build windows || js

package session

import "context"

type readGate struct{}

func newReadGate(paneIO) *readGate            { return nil }
func (g *readGate) wait(paneIO) (bool, error) { return true, nil }
func (g *readGate) wake()                     {}
func (g *readGate) close()                    {}
func (g *readGate) runLoop(paneIO, func(func(<-chan struct{}) (bool, error), func([]byte) (int, error))) bool {
	return false
}
func (g *readGate) runLoopCtx(context.Context, paneIO, func(func(<-chan struct{}) (bool, error), func([]byte) (int, error))) bool {
	return false
}
