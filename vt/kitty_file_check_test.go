//go:build unix

package vt

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestKittyOpenRegularDoesNotWaitOnAFIFO opens a FIFO the way the check opens
// a file. Without O_NONBLOCK the open waits for a writer that never comes.
func TestKittyOpenRegularDoesNotWaitOnAFIFO(t *testing.T) {
	fifo := filepath.Join(t.TempDir(), "frame.png")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Skipf("mkfifo: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- kittyOpenRegular(fifo, nil) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("a FIFO passed as a regular file")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("opening a FIFO waited for a writer")
	}
}

// TestKittyFileUploadIsCheckedOffTheLock makes the look at a file hang, as a
// dead mount does. Handle must return at once, and the guest must still get
// an answer, EBADF, when the look runs out of time.
func TestKittyFileUploadIsCheckedOffTheLock(t *testing.T) {
	release := make(chan struct{})
	defer close(release)
	prevCheck, prevTimeout := kittyFileCheck, kittyFileCheckTimeout
	kittyFileCheck = func(KittyGraphicsMedium, string) string { <-release; return "" }
	kittyFileCheckTimeout = 200 * time.Millisecond
	t.Cleanup(func() { kittyFileCheck, kittyFileCheckTimeout = prevCheck, prevTimeout })

	path := base64.StdEncoding.EncodeToString([]byte("/mnt/dead/frame.png"))
	cmd, err := ParseKittyCommand([]byte("a=t,t=f,f=100,i=5;" + path))
	if err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var replies []string
	write := func(b []byte) { mu.Lock(); replies = append(replies, string(b)); mu.Unlock() }

	var g KittyGuestImages
	returned := make(chan bool, 1)
	go func() { returned <- g.Handle(cmd, write) }()
	select {
	case <-returned:
	case <-time.After(time.Second):
		t.Fatal("Handle waited for the file check, under the emulator's lock")
	}

	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		got := strings.Join(replies, "")
		mu.Unlock()
		if strings.Contains(got, "i=5;EBADF:") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no EBADF after the check ran out of time: %q", replies)
}

// TestKittyOpenRegularRefusesAnotherFile: a directory in the path can change
// between the check and the open, so the open reaches another file of the
// same user, such as a key. The open must refuse a file whose device and
// inode differ from the checked one, though it is regular and owned.
func TestKittyOpenRegularRefusesAnotherFile(t *testing.T) {
	dir := t.TempDir()
	checkedPath, otherPath := filepath.Join(dir, "frame.png"), filepath.Join(dir, "id_ed25519")
	for _, p := range []string{checkedPath, otherPath} {
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	checked, err := os.Stat(checkedPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := kittyOpenRegular(checkedPath, checked); err != nil {
		t.Fatalf("the checked file was refused: %v", err)
	}
	if err := kittyOpenRegular(otherPath, checked); err == nil {
		t.Fatal("ASSERTION: the open took a file other than the checked one")
	}
}

// TestKittyQueryLooksDoNotPileUp makes the look of a file query hang, as a
// dead mount does. The first query must fail after the short query budget,
// and a query while that look still hangs must fail at once, without a new
// look. The caller holds a pane lock while it waits. The cleanup takes the
// slot itself, so the hung look has ended before the check is put back.
func TestKittyQueryLooksDoNotPileUp(t *testing.T) {
	release := make(chan struct{})
	var mu sync.Mutex
	started := 0
	prev := kittyQueryFileCheck
	kittyQueryFileCheck = func(KittyGraphicsMedium, string) string {
		mu.Lock()
		started++
		mu.Unlock()
		<-release
		return ""
	}
	t.Cleanup(func() {
		close(release)
		kittyQueryLooks <- struct{}{}
		<-kittyQueryLooks
		kittyQueryFileCheck = prev
	})

	path := base64.StdEncoding.EncodeToString([]byte("/mnt/dead/frame.png"))
	cmd, err := ParseKittyCommand([]byte("a=q,t=f,f=100,i=7;" + path))
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now()
	if got := KittyQueryError(cmd); got != KittyFileReadError {
		t.Fatalf("a hung look answered %q, want %q", got, KittyFileReadError)
	}
	if d := time.Since(at); d > time.Second {
		t.Fatalf("ASSERTION: the first query waited %v under the caller's lock", d)
	}
	at = time.Now()
	for range 5 {
		if got := KittyQueryError(cmd); got != KittyFileReadError {
			t.Fatalf("a query during a hung look answered %q", got)
		}
	}
	if d := time.Since(at); d > 100*time.Millisecond {
		t.Fatalf("ASSERTION: queries during a hung look waited %v, want an answer at once", d)
	}
	mu.Lock()
	defer mu.Unlock()
	if started != 1 {
		t.Fatalf("ASSERTION: %d looks started, want 1 while the first one hangs", started)
	}
}

// TestKittyQueryBackToBackIsAnswered sends file queries one after another, as
// kitten icat does. A finished look must free its slot before its answer
// arrives, or the next query finds the slot taken and is refused.
func TestKittyQueryBackToBackIsAnswered(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.png")
	if err := os.WriteFile(path, []byte("123"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd, err := ParseKittyCommand([]byte("a=q,t=f,f=100,i=4;" + base64.StdEncoding.EncodeToString([]byte(path))))
	if err != nil {
		t.Fatal(err)
	}
	refused := 0
	for range 2000 {
		if KittyQueryError(cmd) != "" {
			refused++
		}
	}
	if refused > 0 {
		t.Fatalf("ASSERTION: %d of 2000 queries for a readable file were refused", refused)
	}
}
