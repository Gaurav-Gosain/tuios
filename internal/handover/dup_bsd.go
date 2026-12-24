//go:build darwin || dragonfly || freebsd

package handover

import "golang.org/x/sys/unix"

func dup(from, to int) error { return unix.Dup2(from, to) }
