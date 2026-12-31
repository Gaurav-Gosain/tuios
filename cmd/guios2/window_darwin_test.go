package main

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2"
)

func TestMacCloseAndQuit(t *testing.T) {
	hidden := 0
	closeWindow := hideOnClose(func() { hidden++ })
	closeEvent := &mygo.CloseEvent{}
	closeWindow(closeEvent)
	if !closeEvent.DefaultPrevented() || hidden != 1 {
		t.Fatal("Closing a reusable window must hide it.")
	}
	quit := &mygo.CloseEvent{Quitting: true}
	closeWindow(quit)
	if quit.DefaultPrevented() || hidden != 1 {
		t.Fatal("A hidden window blocked Quit.")
	}
}
