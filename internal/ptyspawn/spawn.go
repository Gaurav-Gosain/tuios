// Package ptyspawn is the one door every PTY-backed process in tuios goes
// through. Allocating the pty, giving the child its controlling terminal, and
// starting it are one operation here, so both kinds of transient failure
// have one retry limit.
//
// One failure is a transient EPERM from the kernel's controlling-terminal
// grab (ioctl TIOCSCTTY in the forked child). Captured under strace on Linux
// 7.2, the child is a clean session leader (setsid succeeded) holding the
// freshly opened slave at fd 0, no LSM is filtering, and the identical grab on a
// fresh pty succeeds milliseconds later. Every capture involved the just-freed
// lowest pts index while other shells were being SIGKILLed, so this is the pts
// index being recycled out from under a session that is still being torn down.
//
// It is treated the way EINTR is treated: retried, bounded, and never quietly.
// The retry allocates a new pty rather than reusing the refused one, because the
// refusal is about that index. The other failure is a transient
// ENOENT opening the new /dev/pts/N slave. A concurrent lookup can briefly
// hide the new entry in devpts. A persistent error still surfaces at the bound.
//
// The daemon path and the standalone path both call Spawn, so both get the
// same retry. A separate copy per path can miss the refusal, and the result is
// a pane whose shell never starts.
package ptyspawn

import (
	"errors"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/procprio"
	"github.com/charmbracelet/x/xpty"
)

// Attempts bounds the number of attempts to allocate and start a pane. Two retries is
// already one more than any captured refusal needed: in every strace capture
// the second attempt succeeded.
const Attempts = 3

// StartProcess is the seam a test injects the kernel's refusal through. The
// real event cannot be provoked on purpose (it needs a pts index to be
// recycled out from under a dying session at the exact moment of the fork), so
// tests replace this to deliver an EPERM the way the kernel delivers it.
// Production code never assigns to it.
var StartProcess = func(p xpty.Pty, cmd *exec.Cmd) error {
	return p.Start(cmd)
}

// NewGuestPty, when set, replaces the kernel pty with an in-memory one whose
// Start runs a Go program in place of the command. The browser build sets it,
// because there is no kernel pty and no process to exec there, and so do the
// tests of that build, which run natively. Production code on a real machine
// leaves it nil.
var NewGuestPty func(width, height int) (xpty.Pty, error)

// Guest is a pane whose program is Go code in this process and no child
// process. GuestExit blocks until the program ends and returns its exit code.
// GuestProgram is its path and argv, and whether it still runs.
type Guest interface {
	GuestExit() int
	GuestProgram() (exe string, argv []string, running bool)
}

// GuestDir, when set, says whether a folder a pane asks to start in exists.
// The browser build sets it with NewGuestPty, because its panes start in the
// fake shell's folders, which are not on any disk. Production code on a real
// machine leaves it nil, and the disk answers.
var GuestDir func(dir string) bool

// DirExists reports whether dir is a folder a pane can start in.
func DirExists(dir string) bool {
	if GuestDir != nil {
		return GuestDir(dir)
	}
	info, err := os.Stat(dir)
	return err == nil && info.IsDir()
}

func newPty(width, height int, logf func(string, ...any)) (xpty.Pty, error) {
	if NewGuestPty != nil {
		return NewGuestPty(width, height)
	}
	return hostPty(width, height, logf)
}

func missingSlave(err error) bool {
	var e *os.PathError
	if !errors.As(err, &e) || e.Op != "open" || !errors.Is(e, syscall.ENOENT) {
		return false
	}
	name, ok := strings.CutPrefix(e.Path, "/dev/pts/")
	if !ok {
		return false
	}
	_, err = strconv.ParseUint(name, 10, 32)
	return err == nil
}

// Spawn allocates a PTY of the given size, builds the command with build,
// configures it to take that PTY as its controlling terminal, and starts it.
//
// build is called once per attempt and must return a fresh *exec.Cmd every
// time: an exec.Cmd that failed to start cannot be started again. It must not
// set SysProcAttr; Spawn owns that, because that is the part the refusal is
// about.
//
// logf, when non-nil, gets one line per absorbed refusal, so a retry shows up in
// whichever log the calling package already writes. On Windows it also gets
// one line per pane that opens on, or falls back from, a conpty.dll.
//
// On success the caller owns both returned values, including closing the PTY.
// On failure nothing is left open.
func Spawn(width, height int, build func() *exec.Cmd, logf func(string, ...any)) (xpty.Pty, *exec.Cmd, error) {
	return SpawnTTY(width, height, 0, 0, func(string) *exec.Cmd { return build() }, logf)
}

// SpawnTTY is Spawn with the path of the PTY's terminal passed to build, so
// the command can be told which terminal it runs on. The path is empty when
// the PTY has none, as on Windows and in the browser. cellWidth and
// cellHeight are the cell in pixels the pane is drawn with, or zero for the
// fallback cell.
func SpawnTTY(width, height, cellWidth, cellHeight int, build func(tty string) *exec.Cmd, logf func(string, ...any)) (xpty.Pty, *exec.Cmd, error) {
	for attempt := 1; ; attempt++ {
		pty, err := newPty(width, height, logf)
		if err != nil {
			if attempt < Attempts && missingSlave(err) {
				if logf != nil {
					logf("[PTY] %v. Retry with a new PTY after attempt %d.", err, attempt)
				}
				time.Sleep(time.Duration(attempt) * time.Millisecond)
				continue
			}
			return nil, nil, errfmt.Errorf("failed to create PTY: %w", err)
		}
		if ws, ok := pty.(WinsizeSetter); ok {
			xpixel, ypixel := pixelsOr(width, height, width*cellWidth, height*cellHeight)
			_ = ws.SetWinsize(width, height, xpixel, ypixel)
		}

		tty := ""
		if named, ok := pty.(interface{ SlaveName() string }); ok {
			tty = named.SlaveName()
		}
		cmd := build(tty)
		configureCommand(cmd)

		if err = procprio.StartWith(cmd, func() error { return StartProcess(pty, cmd) }); err == nil {
			return pty, cmd, nil
		}
		_ = pty.Close()

		if attempt < Attempts && errors.Is(err, syscall.EPERM) {
			if logf != nil {
				logf("[PTY] transient EPERM starting %s (attempt %d), retrying on a fresh PTY", cmd.Path, attempt)
			}
			time.Sleep(time.Duration(attempt) * time.Millisecond)
			continue
		}
		return nil, nil, errfmt.Errorf("failed to start %s: %w", cmd.Path, err)
	}
}
