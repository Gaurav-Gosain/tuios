//go:build !linux && !darwin

package procinfo

import (
	"net"
	"time"
)

// UID has no answer where processes cannot be looked up.
func UID(int) (int, bool) { return 0, false }

// PeerPID is 0 where the kernel does not give the peer's pid.
func PeerPID(net.Conn) int { return 0 }

// StartTime cannot be read here.
func StartTime(int) (uint64, bool) { return 0, false }

// LiveStart cannot be read here.
func LiveStart(int) (uint64, bool) { return 0, false }

// RunningStart is unavailable on this platform.
func RunningStart(int) (uint64, bool) { return 0, false }

// ParentPID cannot be read here.
func ParentPID(int) (int, bool) { return 0, false }

// EnvVar cannot be read here.
func EnvVar(int, string) (string, bool) { return "", false }

// StartedAt cannot be read here.
func StartedAt(int) (time.Time, bool) { return time.Time{}, false }

// SessionID is unknown where the kernel does not give the peer's pid.
func SessionID(int) (int, bool) { return 0, false }

// Environ reads nothing here: the kernel does not give it.
func Environ(int) (Env, bool) { return Env{}, false }

// SessionMembers is nil here: the kernel does not say.
func SessionMembers(int) []int { return nil }

// RSS is not read here.
func RSS(int) (int64, bool) { return 0, false }

// ExeID is not read here.
func ExeID(int) (FileID, bool) { return FileID{}, false }
