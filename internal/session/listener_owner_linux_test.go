package session

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

func TestAdoptedSocketNamesTheNewDaemon(t *testing.T) {
	dial := func(path string) int {
		conn, err := net.Dial("unix", path)
		if err != nil {
			t.Fatal(err)
		}
		defer conn.Close()
		return procinfo.PeerPID(conn)
	}
	if path := os.Getenv("ADOPT_SOCKET"); path != "" {
		f := os.NewFile(3, "main")
		l, err := net.FileListener(f)
		if err != nil {
			t.Fatal(err)
		}
		l.(*net.UnixListener).SetUnlinkOnClose(false)
		if got := dial(path); got != os.Getppid() {
			t.Fatalf("before the claim the socket names %d, want the old process %d", got, os.Getppid())
		}
		if err := claimListener(l); err != nil {
			t.Fatal(err)
		}
		if got := dial(path); got != os.Getpid() {
			t.Fatalf("the socket names %d, want %d", got, os.Getpid())
		}
		return
	}
	path := filepath.Join(t.TempDir(), "s")
	l, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	f, err := l.(*net.UnixListener).File()
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cmd := exec.Command(os.Args[0], "-test.run=^TestAdoptedSocketNamesTheNewDaemon$")
	cmd.Env = append(os.Environ(), "ADOPT_SOCKET="+path)
	cmd.ExtraFiles = []*os.File{f}
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
