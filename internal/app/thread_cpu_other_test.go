//go:build !linux && !darwin

package app

import "time"

func threadCPU() (time.Duration, bool) { return 0, false }
