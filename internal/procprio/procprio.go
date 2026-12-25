// Package procprio starts the daemon's children at the normal CPU and I/O
// priority.
//
// A child inherits the priority of the process that forks it. A daemon that
// runs at a raised priority, such as nice -4 from a process manager rule
// that matched the login shell the service started it through, would hand
// that priority to every pane shell, and every build and test run in a pane
// would compete with the daemon itself. The daemon keeps its own priority.
// Its children start at the normal one.
//
// On Linux the priority is per thread, so the child is forked from a thread
// whose priority is first reset, and that thread then ends: the goroutine
// exits with the thread still locked. The child never runs at the raised
// priority. Two children are reset right after they start instead. A child
// with Pdeathsig gets its signal when the thread that forked it ends, so it
// cannot come from a thread that is thrown away. The main thread never ends:
// the runtime parks it forever, so a reset there would be kept. On other
// systems every child is reset right after it starts.
//
// On Linux it also makes the daemon a less likely choice of the kernel's OOM
// killer than its panes. The daemon calls Protect, which lowers its own
// oom_score_adj as far as an unprivileged process may. After each start it
// gives a higher one to the child and to what the child started until then. A
// process born later inherits it. The value adds to what a process uses, so it
// moves the odds and sets no order.
package procprio

import (
	"os/exec"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/testknob"
)

// Normal is the nice value a child starts at when the daemon's is lower
// (a higher priority). It is 0, or the pane_nice test knob, so a test can
// raise the daemon's priority relative to it without privileges.
func Normal() int {
	if n, err := strconv.Atoi(testknob.String("pane_nice")); err == nil {
		return n
	}
	return 0
}

// Start is cmd.Start with the child at the normal priority.
func Start(cmd *exec.Cmd) error { return StartWith(cmd, cmd.Start) }

// StartWith runs start, which must start cmd before it returns, such as a
// pty's Start, so that the child begins at the normal priority. A daemon
// already at the normal priority or lower starts cmd unchanged. After Protect,
// the child has its higher score when StartWith returns, and what it started
// before that gets it a moment later, as Raise gives it.
func StartWith(cmd *exec.Cmd, start func() error) error {
	if err := startWith(cmd, start); err != nil {
		return err
	}
	if cmd.Process != nil {
		raiseSoon(cmd.Process.Pid)
	}
	return nil
}

// Protect makes this process, the daemon, a less likely choice of the OOM
// killer than the children it starts from now on. It returns the
// oom_score_adj of the daemon and the one its children are to get. ok is
// false where there is no such score, and nothing changes there. logf gets one
// line for the first value the system refuses, now or later.
func Protect(logf func(string, ...any)) (own, child int, ok bool) { return protect(logf) }

// Raise gives each of pids and its descendants the score of a child. It also
// finds the processes in the session or the process group of one of pids whose
// parent has ended, and what is in the systemd scope of one of pids. When the
// daemon is the main process of a systemd service, Raise also takes the programs
// in that unit that lost their parent, but no tuios program and nothing that the
// daemon started for itself. Without such a service, it does not find a program
// that left the session, the group and the parent before Raise looked. A process
// with a higher score keeps it. Raise looks again until it finds no process to
// change. It does nothing before Protect.
func Raise(pids ...int) { raise(pids) }
