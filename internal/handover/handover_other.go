//go:build !(darwin || dragonfly || freebsd || linux)

package handover

import (
	"errors"
	"time"
)

// Possible is false: a window cannot start its next build here.
const Possible = false

// Swap does nothing here.
type Swap struct{}

// NewSwap returns a Swap.
func NewSwap() *Swap { return &Swap{} }

// Run fails here.
func (*Swap) Run([]string, []string, *State, time.Duration) error { return errors.ErrUnsupported }

// End reports false here.
func (*Swap) End() bool { return false }

// Finish does nothing here.
func (*Swap) Finish([]string) {}

// Take is nil here.
func Take(int) *State { return nil }

// Taken is nil here.
func Taken() *State { return nil }

// Holding is false here.
func Holding() bool { return false }

// Ready does nothing here.
func Ready() {}

// OnQuit does nothing here.
func OnQuit(func()) {}

// KeepParent is empty here.
func KeepParent() []string { return nil }
