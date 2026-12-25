// Package panescope puts each pane of a daemon that runs as a systemd user
// service in a transient scope unit of its own.
//
// As a service, every process the daemon starts lives in the daemon's unit.
// When the kernel's OOM killer takes one of them, systemd's default
// OOMPolicy=stop then stops the whole unit: one pane's runaway grep takes
// the daemon and every other pane with it. install-service writes
// OOMPolicy=continue for that, and this package goes further: each pane's
// process tree gets a scope of its own (tuios-pane-<pid>.scope, in the
// daemon's slice), so its memory is counted and its OOM handled on its own.
// The scope has OOMPolicy=continue too, so an OOM kill takes the one process
// and the pane's shell stays.
//
// The scope is made with one StartTransientUnit call to the user manager,
// over its private socket ($XDG_RUNTIME_DIR/systemd/private), else the user
// bus. A small D-Bus client is written out here, so no D-Bus library is
// linked in. The calls run in one goroutine after the pane's process started,
// so a pane does not start later for them. A process that the pane started
// before its scope stands is moved after it. A program that starts a large
// process at once, as tuios agent-proto does, waits for the scope with Await
// first, for a short time. Env tells it that a scope is on its way.
//
// A user manager that does not answer is asked again, less and less often, and
// the panes that wait get their scope when it does.
//
// It does nothing when the daemon is not a service of a user manager (its
// cgroup is not a .service under user@), or on a system without one. A manager
// that is not there or that refuses is logged once and turns it off for the
// daemon's life, so a machine without a user manager pays one failed connect.
package panescope

import (
	"context"
	"os"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
)

// Env is set in a pane that Place will put in a scope of its own. Marker has
// the values.
const Env = envvars.PaneScope

const (
	soon  = "1"
	later = "later"
)

// AwaitLimit is how long a pane's first process waits for its scope.
const AwaitLimit = 500 * time.Millisecond

var off, silent atomic.Bool

// Marker is the value of Env for the next pane. It is empty when Place puts no
// pane in a scope: the daemon is no service, there is no user manager, or it
// refused. A manager that does not answer now gives a value that tells the
// pane not to wait. Marker does not wait for the manager itself.
func Marker() string {
	if off.Load() {
		return ""
	}
	if _, ok := serviceSlice(); !ok || !managerThere() {
		return ""
	}
	if silent.Load() {
		return later
	}
	return soon
}

// Await reads and removes Env in a pane's first process. When a scope is on its
// way, it waits until this process is in it, for at most AwaitLimit or until ctx
// ends. It returns false when the scope does not stand yet. Place then moves
// the pane later, with what it started.
func Await(ctx context.Context) bool {
	marker := os.Getenv(Env)
	_ = os.Unsetenv(Env)
	switch marker {
	case "":
		return true
	case later:
		return false
	}
	return await(ctx, AwaitLimit)
}

// Unit is the cgroup of the daemon when systemd started the daemon as the main
// process of a service. It holds what left a pane before the scope of the pane
// stood. It is empty for a daemon that was started in the unit of another
// program, such as a terminal.
func Unit() string { return unit() }

// Scopes are the cgroups of the scopes of the panes with the first processes
// pids. A pane without a scope has none.
func Scopes(pids ...int) []string { return scopes(pids) }

// Place puts the process pid, a pane's first process, in a scope of its own
// when the daemon runs as a systemd user service, and with it what it started
// before the scope stood. It returns at once. A pane that has its scope only
// gets the processes that are still in the daemon's unit. logf gets one line for
// the first scope made and one for each first kind of failure.
func Place(pid int, logf func(string, ...any)) {
	if pid <= 1 || off.Load() {
		return
	}
	slice, ok := serviceSlice()
	if !ok {
		return
	}
	place(pid, slice, logf)
}
