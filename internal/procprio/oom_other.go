//go:build !linux

package procprio

func protect(func(string, ...any)) (own, child int, ok bool) { return 0, 0, false }

func raise([]int) {}

func raiseSoon(int) {}
