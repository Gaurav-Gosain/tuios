//go:build !linux

package session

import "github.com/Gaurav-Gosain/tuios/internal/procinfo"

func askpassParent(pid int) (int, bool) { return procinfo.ParentPID(pid) }

func askingProgram(pid int) []string { return readArgvExact(pid) }
