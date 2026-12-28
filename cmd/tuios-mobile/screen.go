package main

import (
	"runtime"

	"github.com/Gaurav-Gosain/mygo/v2"
)

// screenKeeper keeps the screen of a phone or a tablet on, or is nil elsewhere.
// Call the function on the main thread.
func screenKeeper() func(on bool) {
	if runtime.GOOS != "ios" && runtime.GOOS != "android" {
		return nil
	}
	return oneHold(func() func() { return mygo.Power.KeepAwake("An agent works", true) })
}

// oneHold holds one hold at most.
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
