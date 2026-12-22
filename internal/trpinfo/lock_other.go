//go:build windows || js

package trpinfo

import "os"

func holdRecord(string) *os.File { return nil }

func recordHeld(*os.File) bool { return false }
