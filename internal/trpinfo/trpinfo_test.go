package trpinfo

import (
	"errors"
	"os/exec"
	"runtime"
	"testing"

	"github.com/adrg/xdg"
)

// TestRecordOfAServerInAnotherPidNamespace checks a server whose process id
// reads as a dead process, as one in another pid namespace does. The lock it
// holds on the record says that it runs.
func TestRecordOfAServerInAnotherPidNamespace(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no pid namespaces")
	}
	old := xdg.StateHome
	xdg.StateHome = t.TempDir()
	t.Cleanup(func() { xdg.StateHome = old })
	gone := exec.Command("true")
	if err := gone.Run(); err != nil {
		t.Fatal(err)
	}
	pid := gone.ProcessState.Pid()

	first, err := WriteInfo(Info{Pin: "one", PID: pid})
	if err != nil {
		t.Fatal(err)
	}
	if in, err := ReadInfo(); err != nil || in.Pin != "one" {
		t.Fatalf("the record of a server that runs reads %q, %v", in.Pin, err)
	}
	second, err := WriteInfo(Info{Pin: "two", PID: pid})
	if err != nil {
		t.Fatal(err)
	}
	first()
	if in, err := ReadInfo(); err != nil || in.Pin != "two" {
		t.Fatalf("the first server took the record of the second away: %q, %v", in.Pin, err)
	}
	second()
	if _, err := ReadInfo(); !errors.Is(err, ErrNotRunning) {
		t.Fatalf("after the servers stopped the record reads %v, want ErrNotRunning", err)
	}
}
