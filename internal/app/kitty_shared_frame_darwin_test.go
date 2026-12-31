//go:build darwin

package app

import (
	"encoding/base64"
	"fmt"
	"os"
	"syscall"
	"testing"
	"unsafe"

	"github.com/Gaurav-Gosain/tuios/internal/kittyshm"
)

func shmObject(t *testing.T, name string, size int) {
	t.Helper()
	p, err := syscall.BytePtrFromString(name)
	if err != nil {
		t.Fatal(err)
	}
	fd, _, errno := syscall.Syscall(syscall.SYS_SHM_OPEN, uintptr(unsafe.Pointer(p)), uintptr(os.O_CREATE|os.O_EXCL|os.O_RDWR), 0o600)
	if errno != 0 {
		t.Fatalf("shm_open: %v", errno)
	}
	defer func() { _ = syscall.Close(int(fd)) }()
	t.Cleanup(func() { _, _, _ = syscall.Syscall(syscall.SYS_SHM_UNLINK, uintptr(unsafe.Pointer(p)), 0, 0) })
	page := os.Getpagesize()
	size = (size + page - 1) / page * page
	if err := syscall.Ftruncate(int(fd), int64(size)); err != nil {
		t.Fatal(err)
	}
	m, err := syscall.Mmap(int(fd), 0, size, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		t.Fatal(err)
	}
	for i := range m {
		m[i] = byte(i * 7)
	}
	_ = syscall.Munmap(m)
}

func shmObjectStream(name string, w, h int) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=T,i=1,f=32,s=%d,v=%d,t=s,q=2,C=1;%s\x1b\\",
		w, h, base64.StdEncoding.EncodeToString([]byte(name)))
}

// TestRepeatKeepsTheObjectOfTheHost sends one frame twice in one object. The
// host may not have read it yet, and the pane draws its next frame in it, so it
// stays. The same frame in another object is of no use to anyone and goes.
func TestRepeatKeepsTheObjectOfTheHost(t *testing.T) {
	if !kittyshm.Available() {
		t.Fatal("shared memory does not work on this machine")
	}
	const w, h = 400, 300
	r := newPaneRig(t, 121, 33, 1)
	name := fmt.Sprintf("/tuios-rf-%d", os.Getpid())
	shmObject(t, name, w*h*4)
	if tx, _ := graphicsKinds(r.frame(shmObjectStream(name, w, h))); tx != 1 {
		t.Fatalf("the first frame reached the host %d times, want 1", tx)
	}
	if tx, _ := graphicsKinds(r.frame(shmObjectStream(name, w, h))); tx != 0 {
		t.Fatalf("the repeat reached the host %d times, want 0", tx)
	}
	if _, err := kittyshm.Stat(name); err != nil {
		t.Errorf("tuios deleted the object it had just told the host to read: %v", err)
	}

	next := name + "-2"
	shmObject(t, next, w*h*4)
	if tx, _ := graphicsKinds(r.frame(shmObjectStream(next, w, h))); tx != 0 {
		t.Fatalf("the repeat in another object reached the host %d times, want 0", tx)
	}
	if _, err := kittyshm.Stat(next); err == nil {
		t.Error("the object of a frame the host was not sent stays in shared memory")
	}
}
