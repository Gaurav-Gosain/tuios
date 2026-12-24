package session

import (
	"runtime"
	"testing"
)

func skipWithoutPeerPID(t *testing.T) {
	t.Helper()
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("the peer pid is read on Linux and macOS only")
	}
}
