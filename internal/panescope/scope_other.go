//go:build !linux

package panescope

import (
	"context"
	"time"
)

func serviceSlice() (string, bool) { return "", false }

func managerThere() bool { return false }

func await(context.Context, time.Duration) bool { return true }

func place(int, string, func(string, ...any)) {}
