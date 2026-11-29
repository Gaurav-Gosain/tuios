//go:build !windows

package session

import (
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/charmbracelet/x/xpty"
	"golang.org/x/sys/unix"
)

// readWinsize reads the real PTY's window size, as a guest would.
func readWinsize(t *testing.T, p *PTY) *unix.Winsize {
	t.Helper()
	fd, ok := p.pty.(interface{ Fd() uintptr })
	if !ok {
		t.Skip("the pane has no local pty")
	}
	ws, err := unix.IoctlGetWinsize(int(fd.Fd()), unix.TIOCGWINSZ)
	if err != nil {
		t.Fatalf("TIOCGWINSZ: %v", err)
	}
	return ws
}

// settledWinsize is readWinsize once no resize is held back. A resize inside
// a burst reaches the kernel when the burst's quiet period ends (see
// pty_winsize.go), and this reads the size the guest is left at.
func settledWinsize(t *testing.T, p *PTY) *unix.Winsize {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for p.winsizeHeld.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	return readWinsize(t, p)
}

// A resize carries the pixel size in the same winsize as the cells, so a
// kitty graphics or sixel guest never reads a size with zero pixels in it.
// Resize used to write zero pixels and rely on the UpdatePixelDimensions call
// after it to put them back, which was a second ioctl and a second SIGWINCH.
func TestPTYResizeKeepsThePixelSize(t *testing.T) {
	_, sess := newTestDaemonSession(t)
	pty, err := sess.CreatePTY("win-winsize", 40, 12, func(string) {})
	if err != nil {
		t.Fatalf("CreatePTY failed: %v", err)
	}

	if err := pty.UpdatePixelDimensions(9, 18); err != nil {
		t.Fatalf("UpdatePixelDimensions: %v", err)
	}
	ws := readWinsize(t, pty)
	if ws.Col != 40 || ws.Row != 12 || ws.Xpixel != 40*9 || ws.Ypixel != 12*18 {
		t.Fatalf("after UpdatePixelDimensions winsize = %dx%d %dx%dpx, want 40x12 360x216px",
			ws.Col, ws.Row, ws.Xpixel, ws.Ypixel)
	}

	if err := pty.Resize(50, 10); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	ws = settledWinsize(t, pty)
	if ws.Col != 50 || ws.Row != 10 {
		t.Fatalf("after Resize winsize is %dx%d cells, want 50x10", ws.Col, ws.Row)
	}
	if ws.Xpixel != 50*9 || ws.Ypixel != 10*18 {
		t.Errorf("ASSERTION: Resize left the pixel size at %dx%d, want %dx%d: the guest sees a size with no pixels",
			ws.Xpixel, ws.Ypixel, 50*9, 10*18)
	}

	// A cell size change on its own still reaches the PTY.
	if err := pty.UpdatePixelDimensions(10, 20); err != nil {
		t.Fatalf("UpdatePixelDimensions: %v", err)
	}
	ws = settledWinsize(t, pty)
	if ws.Xpixel != 500 || ws.Ypixel != 200 {
		t.Errorf("after a cell size change the pixel size is %dx%d, want 500x200", ws.Xpixel, ws.Ypixel)
	}
}

// The pane scripts below stand in for readline's set_winsize (see
// winsizeKeep): told by a line of input, the script sets the window size to
// ROWS by COLS with stty, as readline writes back the size it read before a
// resize. Echo is off, so the pane prints only what a script prints.
const (
	// putBackThenPrint prints after it puts the size back, as readline draws
	// its prompt, and then reads nothing more.
	putBackThenPrint = `stty -echo; echo READY; read x; stty rows $ROWS cols $COLS; echo PUT; exec sleep 600`
	// putBackSilently prints nothing after it, so only the next input can
	// find it.
	putBackSilently = `stty -echo; echo READY; read x; stty rows $ROWS cols $COLS; read y; exec sleep 600`
	// putBackPrintThenRead prints PUT, and AFTER on the next line of input:
	// reading AFTER means the reader is done with the chunk that holds PUT.
	putBackPrintThenRead = `stty -echo; echo READY; read x; stty rows $ROWS cols $COLS; echo PUT; read y; echo AFTER; exec sleep 600`
)

// waitOutput waits for want in what tap has collected into seen.
func waitOutput(t *testing.T, tap *outputTap, seen *strings.Builder, want string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !strings.Contains(seen.String(), want) {
		if time.Now().After(deadline) {
			t.Fatalf("the pane never printed %q; it printed %q", want, seen.String())
		}
		time.Sleep(5 * time.Millisecond)
		seen.Write(tap.take())
	}
}

// waitKernelCells waits up to 5 seconds for the kernel to hold cols by rows,
// and returns what it holds.
func waitKernelCells(t *testing.T, p *PTY, cols, rows uint16) *unix.Winsize {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		ws := settledWinsize(t, p)
		if ws.Col == cols && ws.Row == rows || time.Now().After(deadline) {
			return ws
		}
		time.Sleep(5 * time.Millisecond)
	}
}

// putBackPane starts script at 40x12, resizes it to 50x10 and types the line
// that makes it set rows by cols.
func putBackPane(t *testing.T, script string, rows, cols int) (*PTY, *outputTap, *strings.Builder) {
	t.Helper()
	_, sess := newTestDaemonSession(t)
	pty, err := sess.createPTY(40, 12, ptySpawn{windowID: "w-put-back", command: []string{"/bin/sh", "-c", script},
		env: []string{"ROWS=" + strconv.Itoa(rows), "COLS=" + strconv.Itoa(cols)}})
	if err != nil {
		t.Fatalf("createPTY: %v", err)
	}
	tap := pty.addOutputTap()
	seen := &strings.Builder{}
	waitOutput(t, tap, seen, "READY")
	if err := pty.Resize(50, 10); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if ws := settledWinsize(t, pty); ws.Col != 50 || ws.Row != 10 {
		t.Fatalf("after Resize the kernel has %dx%d, want 50x10", ws.Col, ws.Row)
	}
	if _, err := pty.Write([]byte("\n")); err != nil {
		t.Fatalf("write: %v", err)
	}
	return pty, tap, seen
}

// A shell that writes back the window size it read before a resize, as
// readline does each time it goes back to its prompt, has the daemon's size
// written again: by the reader once the shell prints, or before the next
// input when it has not printed yet. Without that the kernel kept the old
// size and the daemon's record the new one, and nothing wrote it again
// (issue #1827).
//
// How this could pass wrongly: a daemon that writes its size over any size
// the pane sets would pass the first two cases, so the third checks that a
// size of the pane's own, not the replaced one, is kept through output and
// input both.
func TestPTYWritesTheSizeAgainWhenThePanePutsTheOldOneBack(t *testing.T) {
	t.Run("put back, then output", func(t *testing.T) {
		pty, tap, seen := putBackPane(t, putBackThenPrint, 12, 40)
		waitOutput(t, tap, seen, "PUT")
		if ws := waitKernelCells(t, pty, 50, 10); ws.Col != 50 || ws.Row != 10 {
			t.Errorf("ASSERTION: the pane put 40x12 back over 50x10 and printed, and the kernel kept %dx%d: the reader did not write the size again", ws.Col, ws.Row)
		}
	})
	t.Run("put back, then input", func(t *testing.T) {
		pty, _, _ := putBackPane(t, putBackSilently, 12, 40)
		if ws := waitKernelCells(t, pty, 40, 12); ws.Col != 40 || ws.Row != 12 {
			t.Fatalf("the pane never put 40x12 back; the kernel has %dx%d", ws.Col, ws.Row)
		}
		if _, err := pty.Write([]byte("\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
		if ws := readWinsize(t, pty); ws.Col != 50 || ws.Row != 10 {
			t.Errorf("ASSERTION: the pane put 40x12 back over 50x10 and was typed to, and the kernel had %dx%d once the input was written: the input did not write the size first", ws.Col, ws.Row)
		}
	})
	t.Run("a size of its own", func(t *testing.T) {
		pty, tap, seen := putBackPane(t, putBackPrintThenRead, 8, 33)
		waitOutput(t, tap, seen, "PUT")
		if _, err := pty.Write([]byte("\n")); err != nil {
			t.Fatalf("write: %v", err)
		}
		waitOutput(t, tap, seen, "AFTER")
		if ws := settledWinsize(t, pty); ws.Col != 33 || ws.Row != 8 {
			t.Errorf("ASSERTION: the pane set 33x8 and the kernel has %dx%d: the daemon fought a size of the pane's own", ws.Col, ws.Row)
		}
	})
}

// A hosted pane, run here for another machine's daemon, has its pump write
// the owner's size again the same way.
func TestHostedPaneWritesTheSizeAgainWhenThePanePutsTheOldOneBack(t *testing.T) {
	p, err := xpty.NewPty(40, 12)
	if err != nil {
		t.Fatalf("NewPty: %v", err)
	}
	cmd := exec.Command("/bin/sh", "-c", putBackThenPrint)
	cmd.Env = append(os.Environ(), "ROWS=12", "COLS=40")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	if err := p.Start(cmd); err != nil {
		t.Fatalf("start: %v", err)
	}
	hp := &hostedPane{id: "hp-put-back", pty: p, cmd: cmd}
	t.Cleanup(func() { hp.close(); _ = cmd.Wait() })
	go hp.pump()
	printed := func(want string) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for {
			hp.out.Lock()
			ring := string(hp.ring)
			hp.out.Unlock()
			if strings.Contains(ring, want) {
				return
			}
			if time.Now().After(deadline) {
				t.Fatalf("the pane never printed %q; it printed %q", want, ring)
			}
			time.Sleep(5 * time.Millisecond)
		}
	}
	printed("READY")
	if err := hp.resize(50, 10, 500, 200); err != nil {
		t.Fatalf("resize: %v", err)
	}
	hp.writeInput([]byte("\n"))
	printed("PUT")
	deadline := time.Now().Add(5 * time.Second)
	w, h, _ := p.Size()
	for (w != 50 || h != 10) && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
		w, h, _ = p.Size()
	}
	if w != 50 || h != 10 {
		t.Errorf("ASSERTION: the pane put 40x12 back over 50x10 and printed, and the kernel kept %dx%d: the hosted pane did not write the owner's size again", w, h)
	}
}

// The put-back check disarms once a check at least winsizeKeepFor after the
// write that armed it finds no put-back, so output and input stop taking the
// lock and reading the kernel's size for the rest of the pane's life.
//
// How this could pass wrongly: a keep that disarms on any check that finds no
// put-back would pass the second case, so the first checks that a check
// inside the window leaves it armed, and the third that a put-back is still
// reported inside the window.
func TestWinsizeKeepDisarmsAfterTheWindow(t *testing.T) {
	armedAt := time.Unix(1000, 0)
	armed := func() *winsizeKeep {
		k := &winsizeKeep{}
		k.wrote(40, 12, true, 50, 10, armedAt)
		if !k.armed.Load() {
			t.Fatal("a write from 40x12 to 50x10 left the keep disarmed")
		}
		return k
	}
	t.Run("inside the window", func(t *testing.T) {
		k := armed()
		if k.check(50, 10, armedAt.Add(winsizeKeepFor-time.Millisecond)) || !k.armed.Load() {
			t.Errorf("ASSERTION: a check inside the window found the written size and disarmed the keep: a put-back right after it is lost")
		}
	})
	t.Run("after the window", func(t *testing.T) {
		k := armed()
		if k.check(50, 10, armedAt.Add(winsizeKeepFor)) || k.armed.Load() {
			t.Fatalf("ASSERTION: a check after the window found the written size and left the keep armed: every chunk of output still reads the kernel's size")
		}
		// The trade-off: a put-back later than the window is not caught.
		if k.check(40, 12, armedAt.Add(winsizeKeepFor+time.Millisecond)) {
			t.Errorf("a disarmed keep reported 40x12 as put back")
		}
	})
	t.Run("put back inside the window", func(t *testing.T) {
		k := armed()
		if !k.check(40, 12, armedAt.Add(winsizeKeepFor/2)) || !k.armed.Load() {
			t.Errorf("ASSERTION: 40x12 put back inside the window was not reported")
		}
	})
}

// setKeepArmedAt moves the time the keep was armed at, as a test's stand-in
// for waiting.
func setKeepArmedAt(mu *sync.Mutex, k *winsizeKeep, at time.Time) {
	mu.Lock()
	defer mu.Unlock()
	k.armedAt = at
}

// quietPane starts a pane that prints nothing at 40x12 and resizes it to
// 50x10, which arms its put-back check.
func quietPane(t *testing.T) *PTY {
	t.Helper()
	_, sess := newTestDaemonSession(t)
	pty, err := sess.createPTY(40, 12, ptySpawn{windowID: "w-keep-window", command: []string{"/bin/sh", "-c", "exec sleep 600"}})
	if err != nil {
		t.Fatalf("createPTY: %v", err)
	}
	if err := pty.Resize(50, 10); err != nil {
		t.Fatalf("Resize: %v", err)
	}
	if ws := settledWinsize(t, pty); ws.Col != 50 || ws.Row != 10 {
		t.Fatalf("after Resize the kernel has %dx%d, want 50x10", ws.Col, ws.Row)
	}
	if !pty.winsizeKeep.armed.Load() {
		t.Fatal("the resize from 40x12 to 50x10 left the put-back check disarmed")
	}
	return pty
}

// putBackKernel sets the kernel's size to cols by rows, as a shell that puts
// back the size it read does.
func putBackKernel(t *testing.T, p *PTY, cols, rows uint16) {
	t.Helper()
	fd, ok := p.pty.(interface{ Fd() uintptr })
	if !ok {
		t.Skip("the pane has no local pty")
	}
	if err := unix.IoctlSetWinsize(int(fd.Fd()), unix.TIOCSWINSZ, &unix.Winsize{Col: cols, Row: rows}); err != nil {
		t.Fatalf("TIOCSWINSZ: %v", err)
	}
}

// A pane's put-back check is disarmed by the first check after the window
// that finds the size the daemon wrote, and a put-back inside the window is
// still written over, with a fresh window from that write.
func TestPTYPutBackCheckEndsAfterTheWindow(t *testing.T) {
	t.Run("disarmed after the window", func(t *testing.T) {
		pty := quietPane(t)
		setKeepArmedAt(&pty.winsizeMu, &pty.winsizeKeep, time.Now().Add(-winsizeKeepFor))
		pty.keepWinsize()
		if pty.winsizeKeep.armed.Load() {
			t.Fatalf("ASSERTION: a check after the window found 50x10 and left the check armed: every chunk of output still takes the lock and reads the kernel's size")
		}
		// The trade-off: a put-back later than the window is kept.
		putBackKernel(t, pty, 40, 12)
		pty.flushWinsize()
		if ws := readWinsize(t, pty); ws.Col != 40 || ws.Row != 12 {
			t.Errorf("a put-back after the window was written over: the kernel has %dx%d, want 40x12", ws.Col, ws.Row)
		}
	})
	t.Run("put back inside the window", func(t *testing.T) {
		pty := quietPane(t)
		half := time.Now().Add(-winsizeKeepFor / 2)
		setKeepArmedAt(&pty.winsizeMu, &pty.winsizeKeep, half)
		putBackKernel(t, pty, 40, 12)
		pty.flushWinsize()
		if ws := readWinsize(t, pty); ws.Col != 50 || ws.Row != 10 {
			t.Errorf("ASSERTION: 40x12 put back inside the window was kept: the kernel has %dx%d, want 50x10", ws.Col, ws.Row)
		}
		pty.winsizeMu.Lock()
		at := pty.winsizeKeep.armedAt
		pty.winsizeMu.Unlock()
		if !pty.winsizeKeep.armed.Load() || !at.After(half) {
			t.Errorf("the write over the put-back did not arm the check again from its own time")
		}
	})
}

// A hosted pane's put-back check ends after the window the same way.
func TestHostedPanePutBackCheckEndsAfterTheWindow(t *testing.T) {
	p, err := xpty.NewPty(40, 12)
	if err != nil {
		t.Fatalf("NewPty: %v", err)
	}
	t.Cleanup(func() { _ = p.Close() })
	hp := &hostedPane{id: "hp-keep-window", pty: p}
	if err := hp.resize(50, 10, 500, 200); err != nil {
		t.Fatalf("resize: %v", err)
	}
	if !hp.winsizeKeep.armed.Load() {
		t.Fatal("the resize from 40x12 to 50x10 left the put-back check disarmed")
	}
	setKeepArmedAt(&hp.winsizeMu, &hp.winsizeKeep, time.Now().Add(-winsizeKeepFor))
	hp.keepWinsize()
	if hp.winsizeKeep.armed.Load() {
		t.Errorf("ASSERTION: a check after the window found 50x10 and left the hosted pane's check armed")
	}
}
