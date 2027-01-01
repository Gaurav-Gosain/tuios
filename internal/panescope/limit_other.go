//go:build !linux || sim

package panescope

func limit(int, uint64, func(uint64), func(string, ...any)) {}
