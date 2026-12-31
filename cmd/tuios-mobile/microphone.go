package main

import (
	"context"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/permissionflow"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

func microphoneAccess(ctx context.Context, request bool) phone.MicAccess {
	const mic = permissionflow.Microphone
	st, err := permissionflow.Check(mic)
	if request && err == nil && st != permissionflow.Granted {
		st, err = permissionflow.Request(ctx, mic)
	}
	switch {
	case err != nil:
		return phone.MicError
	case st == permissionflow.Granted:
		return phone.MicGranted
	case st == permissionflow.NotDetermined:
		return phone.MicAsk
	}
	var retry bool
	if mygo.Native("tuiosmedia").Call(ctx, "micRetry", nil, &retry) == nil && retry {
		return phone.MicDenied
	}
	return phone.MicBlocked
}
