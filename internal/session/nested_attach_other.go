//go:build !unix

package session

func stdinIsTerminal(string) bool { return false }

func isTerminalDevice(string, int64) bool { return false }
