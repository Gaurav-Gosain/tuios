//go:build !linux && !darwin

package session

import "context"

func watchPressure(context.Context, func(), func(bool)) {}
