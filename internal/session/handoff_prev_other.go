//go:build !linux

package session

import "os"

func (p *prevBinary) startable() (*prevBinary, error) { return p, nil }

func runningPath() (string, error) { return os.Executable() }
