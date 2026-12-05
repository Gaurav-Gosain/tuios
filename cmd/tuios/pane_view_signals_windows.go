//go:build windows

package main

import (
	"os"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
)

var paneViewSignals = []os.Signal{os.Interrupt}

func signalNumber(os.Signal) int { return 2 }

var paneViewHangup os.Signal = os.Interrupt

func isDetachSignal(os.Signal) bool { return false }

func isHangupSignal(os.Signal) bool { return false }

func execOwned(string, string, string, int, string) error {
	return errfmt.Errorf("pane-view --new is not offered on Windows")
}

func (v *paneView) blockClosedOnPurpose() bool { return false }

func (v *paneView) closeRexBlock() {}
