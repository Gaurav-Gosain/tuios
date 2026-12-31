//go:build !linux && !darwin && !freebsd

package transport

import "time"

func lookTCP(int, *uint64, uint64, time.Duration) tcpLook { return tcpLook{} }
