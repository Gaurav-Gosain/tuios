//go:build linux

package session

import (
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ptyspawn"
	"golang.org/x/sys/unix"
)

func selfThreadCount(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		t.Fatalf("read /proc/self/task: %v", err)
	}
	return len(entries)
}

// TestLinuxEpollMuxMultiplexesReadGatesAndExitPeeks verifies that many active
// PTY read gates and child exit peeks share one epoll loop instead of pinning
// two OS threads per pane, and still wake promptly on output or exit.
func TestLinuxEpollMuxMultiplexesReadGatesAndExitPeeks(t *testing.T) {
	fd, err := unix.PidfdOpen(os.Getpid(), 0)
	if err != nil {
		t.Skipf("pidfd_open is unavailable: %v", err)
	}
	_ = unix.Close(fd)
	const n = 20
	mux := sharedEpollMux()
	if mux == nil {
		t.Fatal("sharedEpollMux returned nil on linux")
	}
	baseThreads := selfThreadCount(t)

	type item struct {
		pty  paneIO
		cmd  *exec.Cmd
		gate *readGate
		read chan bool
		exit chan error
	}
	items := make([]item, 0, n)
	t.Cleanup(func() {
		for _, it := range items {
			it.gate.wake()
			_ = it.cmd.Process.Kill()
			_ = it.pty.Close()
			_ = it.cmd.Wait()
			it.gate.close()
		}
	})

	for range n {
		pty, cmd, err := ptyspawn.Spawn(80, 24, func() *exec.Cmd {
			//tuios:allow-exec a quiet test pane for epoll multiplexing
			return exec.Command("sleep", "60")
		}, func(string, ...any) {})
		if err != nil {
			t.Fatalf("spawn: %v", err)
		}
		g := newReadGate(pty)
		if g == nil {
			t.Fatal("newReadGate returned nil")
		}
		it := item{
			pty:  pty,
			cmd:  cmd,
			gate: g,
			read: make(chan bool, 1),
			exit: make(chan error, 1),
		}
		items = append(items, it)
		go func() {
			ready, err := it.gate.wait(it.pty)
			it.read <- err == nil && ready
		}()
		go func() {
			it.exit <- peekExit(it.cmd.Process.Pid)
		}()
	}

	deadline := time.Now().Add(5 * time.Second)
	for mux.watched.Load() < 3*n {
		if time.Now().After(deadline) {
			t.Fatalf("mux.watched = %d, want at least %d (wake + master + pidfd for %d panes)", mux.watched.Load(), 3*n, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if loops := mux.loops.Load(); loops != 1 {
		t.Fatalf("mux.loops = %d, want 1", loops)
	}
	if added := selfThreadCount(t) - baseThreads; added >= n {
		t.Fatalf("%d panes added %d OS threads (base %d), want < %d", n, added, baseThreads, n)
	}

	_ = items[0].cmd.Process.Kill()
	select {
	case err := <-items[0].exit:
		if err != nil {
			t.Fatalf("peekExit after kill returned %v, want nil", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("peekExit did not wake promptly when child exited")
	}

	items[1].gate.wake()
	select {
	case ready := <-items[1].read:
		if ready {
			t.Fatal("woken readGate reported ready=true, want false")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("readGate.wait did not wake promptly on wake()")
	}
}

func TestLinuxGateReleaseAfterMasterReuse(t *testing.T) {
	mux := sharedEpollMux()
	if mux == nil {
		t.Skip("epoll is unavailable")
	}
	old, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	master := int(old.Fd())
	wake, stop, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.Close()
	defer stop.Close()
	_, release, err := newGateWaiter(master, int(wake.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	reader, output, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer output.Close()
	if int(reader.Fd()) != master {
		release()
		t.Skip("the kernel chose another descriptor")
	}
	slot := &epollSlot{wake: -1, ch: make(chan struct{}, 1)}
	key, err := mux.add(master, slot, unix.EPOLLIN|unix.EPOLLONESHOT)
	if err != nil {
		t.Fatal(err)
	}
	defer mux.remove(key)
	release()
	if _, err := output.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	select {
	case <-slot.ch:
	case <-time.After(time.Second):
		t.Fatal("the old gate removed the new reader's watch")
	}
}

func TestLinuxGateReleaseWakesBlockedWaiter(t *testing.T) {
	mux := sharedEpollMux()
	if mux == nil {
		t.Skip("epoll is unavailable")
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	wake, stop, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer wake.Close()
	defer stop.Close()
	mfd, wfd := int(reader.Fd()), int(wake.Fd())
	wait, release, err := newGateWaiter(mfd, wfd)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan bool, 1)
	go func() {
		woken, err := wait(mfd, wfd)
		done <- woken && err == nil
	}()
	registered := func() bool {
		mux.mu.Lock()
		defer mux.mu.Unlock()
		for _, watch := range mux.slots {
			if watch.fd == mfd {
				return true
			}
		}
		return false
	}
	deadline := time.Now().Add(2 * time.Second)
	for !registered() {
		if time.Now().After(deadline) {
			release()
			t.Fatal("the waiter never registered the master")
		}
		time.Sleep(time.Millisecond)
	}
	release()
	select {
	case woken := <-done:
		if !woken || registered() {
			t.Fatal("release must stop the reader and retire its watch")
		}
	case <-time.After(time.Second):
		t.Fatal("release left the reader blocked on a quiet master")
	}
}

func TestLinuxGateRunLoopReusesWatch(t *testing.T) {
	pty, cmd, err := ptyspawn.Spawn(80, 24, func() *exec.Cmd {
		//tuios:allow-exec a test pane that prints several lines and waits
		return exec.Command("/bin/sh", "-c", "for i in 1 2 3 4 5; do echo line-$i; sleep 0.02; done; exec sleep 30")
	}, func(string, ...any) {})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = pty.Close()
		_ = cmd.Wait()
	})
	g := newReadGate(pty)
	if g == nil {
		t.Fatal("newReadGate returned nil")
	}
	t.Cleanup(g.close)

	mux := sharedEpollMux()
	got := make(chan string, 16)
	done := make(chan bool, 1)
	stop := make(chan struct{})
	go func() {
		ran := g.runLoop(pty, func(wait func(<-chan struct{}) (bool, error), read func([]byte) (int, error)) {
			var buf [1024]byte
			for {
				ready, werr := wait(stop)
				if werr != nil || !ready {
					return
				}
				n, rerr := read(buf[:])
				if rerr != nil {
					return
				}
				got <- string(buf[:n])
			}
		})
		done <- ran
	}()

	var all string
	deadline := time.After(5 * time.Second)
	for len(all) < 35 {
		select {
		case s := <-got:
			all += s
		case ran := <-done:
			t.Fatalf("runLoop exited early (ran=%v), got %q", ran, all)
		case <-deadline:
			t.Fatalf("timed out waiting for output, got %q", all)
		}
	}
	watchedBefore := mux.watched.Load()
	close(stop)
	select {
	case ran := <-done:
		if !ran {
			t.Fatal("runLoop returned false on Linux PTY")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runLoop did not exit after stop")
	}
	if mux.watched.Load() >= watchedBefore {
		t.Fatalf("watched count did not drop after exit: before=%d after=%d", watchedBefore, mux.watched.Load())
	}
}

func TestLinuxGateRunLoopBatchesBulkReadsAndKeepsExitBytes(t *testing.T) {
	const wantLines = 256
	pty, cmd, err := ptyspawn.Spawn(80, 24, func() *exec.Cmd {
		//tuios:allow-exec a test pane that emits a 16 KiB burst and exits
		return exec.Command("/bin/sh", "-c", "i=0; while [ $i -lt 256 ]; do printf '0123456789abcdef0123456789abcdef0123456789abcdef0123456789ab%03d\\n' $i; i=$((i+1)); done")
	}, func(string, ...any) {})
	if err != nil {
		t.Fatalf("spawn: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = pty.Close()
		_ = cmd.Wait()
	})
	g := newReadGate(pty)
	if g == nil {
		t.Fatal("newReadGate returned nil")
	}
	t.Cleanup(g.close)

	gotCh := make(chan []byte, 64)
	done := make(chan bool, 1)
	stop := make(chan struct{})
	go func() {
		ran := g.runLoop(pty, func(wait func(<-chan struct{}) (bool, error), read func([]byte) (int, error)) {
			var buf [16 * 1024]byte
			for {
				ready, werr := wait(stop)
				if werr != nil || !ready {
					return
				}
				n, rerr := read(buf[:])
				if n > 0 {
					cp := make([]byte, n)
					copy(cp, buf[:n])
					gotCh <- cp
				}
				if rerr != nil {
					return
				}
			}
		})
		done <- ran
	}()

	var got []byte
	lines := 0
	maxChunk := 0
	deadline := time.After(5 * time.Second)
	for lines < wantLines {
		select {
		case chunk := <-gotCh:
			if len(chunk) > maxChunk {
				maxChunk = len(chunk)
			}
			got = append(got, chunk...)
			for _, b := range chunk {
				if b == '\n' {
					lines++
				}
			}
		case ran := <-done:
			t.Fatalf("runLoop exited early (ran=%v) after %d/%d lines", ran, lines, wantLines)
		case <-deadline:
			close(stop)
			t.Fatalf("timed out after %d/%d lines (%d bytes)", lines, wantLines, len(got))
		}
	}
	close(stop)
	select {
	case ran := <-done:
		if !ran {
			t.Fatal("runLoop returned false on Linux PTY")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("runLoop did not exit after stop")
	}
	if lines != wantLines {
		t.Fatalf("read %d lines (%d bytes), want %d lines", lines, len(got), wantLines)
	}
	if maxChunk == 0 {
		t.Fatal("read zero bytes")
	}
}
