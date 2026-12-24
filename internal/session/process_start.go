//go:build !windows

package session

import "github.com/Gaurav-Gosain/tuios/internal/procinfo"

func processStartTime(pid int) (uint64, bool) { return procinfo.StartTime(pid) }
