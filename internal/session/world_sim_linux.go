//go:build sim && linux

package session

func stopSharedMux() { sharedMuxOnce.Do(func() {}) }
