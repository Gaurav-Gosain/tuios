package tuie2e

import (
	"bytes"
	"os"
	"testing"

	"golang.org/x/sys/unix"
)

func processExe(pid int) string {
	buf, err := unix.SysctlRaw("kern.procargs2", pid)
	if err != nil || len(buf) <= 4 {
		return ""
	}
	path, _, ok := bytes.Cut(buf[4:], []byte{0})
	if !ok {
		return ""
	}
	return string(path)
}

func TestProcessExeOnDarwin(t *testing.T) {
	want, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	got := processExe(os.Getpid())
	a, err := os.Stat(got)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(a, b) {
		t.Fatalf("got %q, want %q", got, want)
	}
}
