package main

import (
	"runtime"

	"github.com/Gaurav-Gosain/mygo/v2"
)

func screenKeeper() func(on bool) {
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		return nil
	}
	return oneHold(func() func() { return mygo.Power.KeepAwake("An agent works", true) })
}

func oneHold(hold func() func()) func(on bool) {
	var drop func()
	return func(on bool) {
		switch {
		case on && drop == nil:
			drop = hold()
		case !on && drop != nil:
			drop()
			drop = nil
		}
	}
}
