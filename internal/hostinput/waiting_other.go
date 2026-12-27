//go:build !darwin && !freebsd && !openbsd && !netbsd && !dragonfly && !linux

package hostinput

func waiting(interface{ Fd() uintptr }) int { return 0 }

const waitsForReadiness = false
