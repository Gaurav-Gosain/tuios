//go:build !(darwin || dragonfly || freebsd || linux)

package ttymode

import "os"

// Mode is empty here.
type Mode string

// Get reads nothing here.
func Get(*os.File) Mode { return "" }

// Set does nothing here.
func (Mode) Set(*os.File) {}

// SetAndDrop does nothing here.
func (Mode) SetAndDrop(*os.File) {}

// Alike is true here.
func (Mode) Alike(Mode) bool { return true }
