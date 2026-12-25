//go:build spec && !linux

package session

import (
	"testing"
	"time"
)

func inStoppedTime(t *testing.T, test func(*testing.T)) { test(t) }

func realSleep(d time.Duration) { time.Sleep(d) }
