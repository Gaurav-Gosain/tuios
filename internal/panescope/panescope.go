// Package panescope puts each pane of a daemon that runs as a systemd user
// service in a transient scope unit of its own.
//
// As a service, every process the daemon starts lives in the daemon's unit.
// When the kernel's OOM killer takes one of them, systemd's default
// OOMPolicy=stop then stops the whole unit: one pane's runaway grep takes
// the daemon and every other pane with it. install-service writes
// OOMPolicy=continue for that, and this package goes further: each pane's
// process tree gets a scope of its own (tuios-pane-<daemon>-<pid>.scope, in
// the daemon's slice, where <daemon> stands for the daemon's socket), so its
// memory is counted and its OOM handled on its own.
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
//
// A process keeps the scope of its pane when it leaves the pane's terminal
// and process tree, and also after a live upgrade or a restart of the daemon.
// MayHold reads it for that. It is a sign and no proof: a terminal that the
// person started from a pane has the scope too, and a process can ask the
// user manager to move it out.
package panescope

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
)

// Env is set in a pane that Place will put in a scope of its own. Marker has
// the values.
const Env = envvars.PaneScope

const (
	namePrefix = "tuios-pane-"
	nameSuffix = ".scope"
)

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

var owner atomic.Pointer[string]

// Own names the daemon that this process is, by the path of its socket. The
// scopes that Place makes carry a short mark of it, so the daemon that takes
// over the socket after an upgrade or a restart still knows them. Call it
// before the first Place.
func Own(socketPath string) {
	sum := sha256.Sum256([]byte(socketPath))
	mark := hex.EncodeToString(sum[:4])
	owner.Store(&mark)
}

// Name is the scope that Place makes for a pane with the first process pid.
func Name(pid int) string { return scopeName(ownMark(), pid) }

func ownMark() string {
	if mark := owner.Load(); mark != nil {
		return *mark
	}
	return ""
}

func scopeName(mark string, pid int) string {
	if mark != "" {
		mark += "-"
	}
	return namePrefix + mark + strconv.Itoa(pid) + nameSuffix
}

func isScopeOf(name string, pid int) bool {
	return strings.HasPrefix(name, namePrefix) && strings.HasSuffix(name, "-"+strconv.Itoa(pid)+nameSuffix)
}

type place struct {
	mark    string
	service bool
	unit    string
}

func (p place) mayHold(path string, known bool) bool {
	if !known {
		return p.service
	}
	for part := range strings.SplitSeq(path, "/") {
		rest, ok := strings.CutPrefix(part, namePrefix)
		if !ok {
			continue
		}
		if rest, ok = strings.CutSuffix(rest, nameSuffix); !ok {
			continue
		}
		mark, _, marked := strings.Cut(rest, "-")
		if (marked && mark == p.mark) || (!marked && p.service) {
			return true
		}
	}
	if p.unit != "" && (path == p.unit || strings.HasPrefix(path, p.unit+"/")) {
		return true
	}
	return p.service && !inUnit(path)
}

func inUnit(path string) bool {
	in := false
	for part := range strings.SplitSeq(path, "/") {
		switch {
		case strings.HasPrefix(part, "user@") && strings.HasSuffix(part, ".service"):
			in = false
		case strings.HasSuffix(part, ".service"), strings.HasSuffix(part, nameSuffix):
			in = true
		}
	}
	return in
}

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
	enqueue(pid, slice, logf)
}

// MayHold says whether the process pid may have started in a pane of this
// daemon. It is true for a process in the scope of one of its panes, open or
// closed. For a daemon that runs as a systemd user service it is also true
// for a process that the daemon's own unit holds, for one in a scope of an
// older tuios, whose name has no daemon in it, for one whose cgroup cannot be
// read, and for one in a cgroup that is no unit of systemd. A coding agent can
// run its commands in such a cgroup. A terminal from the desktop and a login
// over SSH are always in a unit.
//
// False means only that nothing says so. That is always the case where Place
// does nothing: on a system other than Linux, in a container, and for a
// daemon that is no service.
func MayHold(pid int) bool { return mayHold(pid) }

// EndRest stops what a pane leaves behind when it is idle. Call it while the
// pane with the first process pid is open, and call what it returns after the
// pane closed. That takes more than 10 minutes, so call it in a goroutine. It
// looks at the programs in the scope of the pane six times, sleeps between,
// and stops the scope at the end. It touches no other scope.
//
// It leaves the programs alone when one of them may still be wanted: it ran
// since the last look, it listens on a socket or a port, it has a network
// connection, or it is connected to a program outside the pane. A tuios daemon
// among them may go only when it answers and has no sessions, which sessions
// counts for the daemon on a socket. EndRest also leaves what it cannot judge.
//
// With a reason in keep it stops nothing. AllLeft shows the reason, and the one
// that EndRest finds itself. logf gets one line when programs were left.
func EndRest(pid int, keep string, sessions func(socket string) (int, error), logf func(string, ...any)) func() {
	return endRest(pid, keep, sessions, logf)
}

// Limit sets a memory limit of most bytes, and a quarter of it for swap, on the
// scope of the pane with the first process pid. It waits up to 15 seconds for
// the scope, so call it in a goroutine. When the scope uses all of it, the
// kernel ends the program in it that uses most. tell then gets the number of
// programs that ended. It must not block. logf gets a line when the limit
// cannot be set.
func Limit(pid int, most uint64, tell func(ended uint64), logf func(string, ...any)) {
	limit(pid, most, tell, logf)
}

// Left is what one pane left: programs that run in its scope after its first
// process ended.
type Left struct {
	Scope    string   `json:"scope"`
	Programs int      `json:"programs"`
	Names    []string `json:"names"`
	Memory   uint64   `json:"memory_bytes"`
	// Reason says why tuios did not stop them.
	Reason string `json:"reason"`
}

// AllLeft lists what the panes of the daemon that Own names left, and what
// the panes of an older tuios left, whose scopes name no daemon.
func AllLeft() []Left { return left() }
