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
// already at the normal priority or lower starts cmd unchanged.
func StartWith(cmd *exec.Cmd, start func() error) error { return startWith(cmd, start) }
