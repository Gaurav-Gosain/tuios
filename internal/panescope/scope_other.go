//go:build !linux

package panescope

import (
	"context"
	"time"
)

func serviceSlice() (string, bool) { return "", false }

func managerThere() bool { return false }

func await(context.Context, time.Duration) bool { return true }

func unit() string { return "" }

func scopes([]int) []string { return nil }

func enqueue(int, string, func(string, ...any)) {}

func mayHold(int) bool { return false }
