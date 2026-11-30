package dockengine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/crashexit"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

// The dock's refresh engine.
//
// The property this file exists to hold is one line long: a dock with no
// interval component arms no timer. Not a cheap timer, none. The scheduler
// below parks on a channel receive when nothing is due, so a default session
// pays nothing for the dock, and BenchmarkIdleTick stays where it is.
//
// A clock that shows seconds needs one frame per second and the meters need
// one per two seconds, not one per frame. Each of them is a component with a
// deadline, the engine wakes for the earliest one, and a value that has not
// moved draws nothing at all.
//
// Custom components are subprocesses, which is the whole of the extension
// contract: environment in, one line of text out. Everything about them that is
// careful is in this file, because a dock cell that hangs the render loop would
// be a catastrophe. They run off the Bubble Tea goroutine, under a timeout,
// reading a bounded amount of output, and a failure hides the cell rather than
// breaking the bar.

// Update is one component's new state, travelling from an engine
// goroutine to the model.
type Update struct {
	Name string

	// Builtin marks this as a due notice rather than a value. A built-in's
	// refresh reads model state (the window list, the CPU history), which only
	// the Bubble Tea goroutine may touch, so the engine says when and the model
	// does the work.
	Builtin bool

	Text string
	Exit int
	Err  string

	// From is the engine that sent the update, set by the listener. A reload
	// replaces the engine, and an update from the old one is not applied to
	// the new one.
	From *Engine
}

// Component is one cell's definition and its live state.
type Component struct {
	Name     string // "cpu", or "custom/git" for a user's own
	Builtin  bool
	Command  string
	OnClick  string
	MaxWidth int
	Refresh  config.DockRefresh

	// MultiLine keeps every line of stdout, newline separated, rather than
	// the first. The rail's custom section draws one row per line; a dock
	// cell has one line to draw.
	MultiLine bool
	// Coalesce keeps one pending re-run for any trigger that lands while the
	// command is running, an interval's included. The rail's rows are about the
	// focused pane, and a focus change dropped mid-run would leave the old
	// pane's text on screen until the next event. Every component refreshed by
	// an event keeps its re-run without this (see fire).
	Coalesce bool

	// Everything below is guarded by Engine.mu.
	text     string
	lastRun  time.Time
	lastExit int
	lastErr  string
	failures int
	nextDue  time.Time
	running  bool
	stopped  bool // gave up after DockCustomFailureLimit consecutive failures
	reported bool // the failure has already been put in front of the user once
	pending  bool // an event landed mid-run; run once more when this one ends

	// revive wakes a push reader that has given up. It is a channel rather than
	// a retry interval because a reader waiting on a timer is a timer, and the
	// whole point of this engine is that nothing holds one without being asked
	// to. A push component that cannot start is revived by refresh-dock and by
	// nothing else.
	revive chan struct{}
}

// Engine schedules the dock's components. One per client: components draw
// in the client, so they run in the client.
type Engine struct {
	mu    sync.Mutex
	comps map[string]*Component
	order []string // definition order, so listings are stable

	updates chan Update

	// wake re-plans the scheduler after the component set or a deadline
	// changes. It is a channel rather than a timer because parking on a receive
	// is what "no timer at idle" means.
	wake chan struct{}

	ctx    context.Context
	cancel context.CancelFunc

	// session and socket are handed to every command, the way hooks are given
	// their context. host is the [hosts] name the client is attached through,
	// or "" for this machine. Guarded by mu because a client may attach
	// elsewhere.
	session string
	socket  string
	host    string

	// rail is the environment the rail section's command runs with: the
	// focused pane and the section's size, read fresh by the model for each
	// run and handed over here, under mu, because runs start on engine
	// goroutines that may not touch the model.
	rail          RailContext
	secondaryRail RailContext

	// folder resolves the rail context's folder, set once by New.
	folder func(RailContext) string

	// wakes counts scheduler firings and pushed lines. The idle guard reads it;
	// nothing else should.
	wakes atomic.Int64

	// eventDue debounces event-driven refreshes: a burst of daemon events
	// re-runs a component once, not once per event.
	eventDue map[string]time.Time
}

// dockEngineUpdateBuffer is how many updates may queue before an engine
// goroutine blocks. A component that pushes faster than the model drains is
// slowed to the model's pace rather than being allowed to grow a backlog.
const dockEngineUpdateBuffer = 64

// dockEventDebounce is how long a component waits after an event before it
// re-runs, so a burst of daemon events costs one execution.
const dockEventDebounce = 200 * time.Millisecond

// RailContext is what the rail section's command is told about where it
// draws and what has the focus.
//
// The pane's folder is carried as the model holds it, not as the command is
// told it. Turning it into a folder means a stat, and the model builds this
// on every message on the update goroutine, where a pane sitting in a hung
// network folder would freeze the client. So the run resolves it when it
// starts, on its own goroutine (RailContext.folder).
type RailContext struct {
	Width, Height int
	PaneID        string
	// PaneDir is the folder the pane last reported (OSC 7), unparsed, or
	// empty when it never reported one.
	PaneDir string
	// PanePgid is the pane's shell, for a local pane that reported no folder:
	// its working directory is the fallback, read at run start.
	PanePgid int
	// Remote says the session is on another machine, so PaneDir is a path
	// there and nothing on this machine can check it.
	Remote bool
}

// New builds the engine for a set of components and starts the
// scheduler. The scheduler goroutine exists even with nothing to schedule: it
// parks on a receive, costing one goroutine and no timer, which is what keeps
// refresh-dock and event refreshes working on a dock that never polls.
//
// folder resolves the focused pane's folder for the rail section's command
// (TUIOS_ACTIVE_PANE_CWD). It is the host's: telling a local folder from a
// remote one is the client's business. It runs on the run's goroutine, and
// nil gives an empty folder.
func New(comps []*Component, folder func(RailContext) string) *Engine {
	ctx, cancel := context.WithCancel(context.Background())
	e := &Engine{
		folder:   folder,
		comps:    make(map[string]*Component, len(comps)),
		updates:  make(chan Update, dockEngineUpdateBuffer),
		wake:     make(chan struct{}, 1),
		ctx:      ctx,
		cancel:   cancel,
		eventDue: map[string]time.Time{},
	}
	for _, c := range comps {
		if _, dup := e.comps[c.Name]; dup {
			continue
		}
		if c.Refresh.Kind == config.DockRefreshPush {
			c.revive = make(chan struct{}, 1)
		}
		e.comps[c.Name] = c
		e.order = append(e.order, c.Name)
	}
	go e.schedule()
	return e
}

// Stop tears the engine down. Every command it started is killed with it: the
// components are UI, and UI that outlives the client that drew it is a leak.
func (e *Engine) Stop() {
	if e == nil {
		return
	}
	e.cancel()
}

// SetContext records the session name, socket path and attached host handed to
// every command.
func (e *Engine) SetContext(session, socket, host string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.session, e.socket, e.host = session, socket, host
	e.mu.Unlock()
}

// SetRailContext records what the next rail run is told. Read under the lock
// in the hold that starts the run, so a run always sees the values the model
// had when it started, and the width it is skipped for is the width it would
// have been told.
func (e *Engine) SetRailContext(ctx RailContext) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.rail = ctx
	e.mu.Unlock()
}

func (e *Engine) SetSecondaryRailContext(ctx RailContext) {
	if e == nil {
		return
	}
	e.mu.Lock()
	e.secondaryRail = ctx
	e.mu.Unlock()
}

// Updates is the channel the model listens on.
func (e *Engine) Updates() <-chan Update {
	if e == nil {
		return nil
	}
	return e.updates
}

// Wakes is how many times the engine has had something to say. The idle guard
// asserts this stays at zero for a dock made only of once, push and event
// components.
func (e *Engine) Wakes() int64 {
	if e == nil {
		return 0
	}
	return e.wakes.Load()
}

// Text is a component's current cell text.
func (e *Engine) Text(name string) string {
	if e == nil {
		return ""
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if c, ok := e.comps[name]; ok {
		return c.text
	}
	return ""
}

// Component returns a copy of one component's definition and state.
func (e *Engine) Component(name string) (Component, bool) {
	if e == nil {
		return Component{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.comps[name]
	if !ok {
		return Component{}, false
	}
	return *c, true
}

// Snapshot copies every component in definition order, for list-dock-components.
func (e *Engine) Snapshot() []Component {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make([]Component, 0, len(e.order))
	for _, name := range e.order {
		if c, ok := e.comps[name]; ok {
			out = append(out, *c)
		}
	}
	return out
}

// Names lists the components the engine holds, sorted.
func (e *Engine) Names() []string {
	if e == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	out := append([]string(nil), e.order...)
	sort.Strings(out)
	return out
}

// Start runs the initial fill and spawns the push readers. It is separate from
// construction so a test can build an engine and inspect its plan without any
// subprocess running.
func (e *Engine) Start() {
	if e == nil {
		return
	}
	e.mu.Lock()
	var initial, pushes []*Component
	for _, name := range e.order {
		c := e.comps[name]
		switch c.Refresh.Kind {
		case config.DockRefreshPush:
			pushes = append(pushes, c)
		case config.DockRefreshInterval:
			c.nextDue = e.alignedDeadline(c, time.Now())
			initial = append(initial, c)
		default:
			initial = append(initial, c)
		}
	}
	e.mu.Unlock()

	for _, c := range pushes {
		go e.readPushed(c)
	}
	for _, c := range initial {
		// The first value is fetched off-goroutine like every later one, so a
		// slow component delays its own cell and nothing else. The bar draws
		// without it and gains it when it arrives.
		if !c.Builtin {
			go e.runOnce(c)
		}
	}
	e.Replan()
}

// alignedDeadline is when a component next comes due. An interval that divides
// a second or a minute is aligned to it, so a clock showing 15:04 changes at the
// top of the minute rather than at some offset from when the session started.
func (e *Engine) alignedDeadline(c *Component, now time.Time) time.Time {
	d := c.Refresh.Interval
	if d <= 0 {
		return now
	}
	if d == time.Second || d == time.Minute {
		return now.Truncate(d).Add(d)
	}
	return now.Add(d)
}

// Replan nudges the scheduler to recompute the earliest deadline. Non-blocking:
// the channel holds one, and one pending nudge is as good as ten.
func (e *Engine) Replan() {
	if e == nil {
		return
	}
	select {
	case e.wake <- struct{}{}:
	default:
	}
}

// dockWallCheck is the longest the scheduler sleeps before it reads the wall
// clock again.
//
// A Go timer counts time the machine is awake. A clock that shows minutes is
// due at the top of the next minute by the wall clock, and its timer is armed
// for up to 59 s. Suspend the machine during that wait and the timer still
// has the rest of it to run after the wake, so the clock showed the time of
// the suspend for up to 59 s. Waking every dockWallCheck to compare with the
// wall clock bounds that to 15 s, for 4 wakeups a minute where the clock needs
// 1. The wake reads the time and sleeps again: no message, no frame.
const dockWallCheck = 15 * time.Second

// schedule is the single-timer loop. When no component has a deadline it parks
// on a receive and no timer exists at all, which is the invariant this whole
// design is built to hold.
func (e *Engine) schedule() {
	defer crashexit.Recover()
	for {
		next, due := e.earliest()
		if next == nil {
			select {
			case <-e.wake:
				continue
			case <-e.ctx.Done():
				return
			}
		}

		timer := time.NewTimer(min(time.Until(due), dockWallCheck))
		select {
		case <-timer.C:
			// A wake for dockWallCheck only: read the wall clock again and
			// sleep on if the component is not due yet.
			if time.Until(due) > 0 {
				continue
			}
			e.fire(next)
		case <-e.wake:
			timer.Stop()
		case <-e.ctx.Done():
			timer.Stop()
			return
		}
	}
}

// earliest is the component due soonest and when, or nil when nothing polls.
// Event components appear here only while their debounce is pending, which is
// what makes an event refresh cost one wake rather than a standing timer.
func (e *Engine) earliest() (*Component, time.Time) {
	e.mu.Lock()
	defer e.mu.Unlock()

	var best *Component
	var bestAt time.Time
	consider := func(c *Component, at time.Time) {
		if best == nil || at.Before(bestAt) {
			best, bestAt = c, at
		}
	}
	for _, name := range e.order {
		c := e.comps[name]
		if c.stopped {
			continue
		}
		if c.Refresh.Kind == config.DockRefreshInterval && !c.nextDue.IsZero() {
			consider(c, c.nextDue)
		}
		if at, pending := e.eventDue[name]; pending {
			consider(c, at)
		}
	}
	return best, bestAt
}

// fire runs whatever came due. A built-in is reported to the model, which owns
// the state its refresh reads; a custom one is executed here, off the render
// goroutine, and never alongside a run that has not finished.
func (e *Engine) fire(c *Component) {
	e.mu.Lock()
	delete(e.eventDue, c.Name)
	if c.Refresh.Kind == config.DockRefreshInterval {
		c.nextDue = e.alignedDeadline(c, time.Now())
	}
	builtin, running := c.Builtin, c.running
	if running && !builtin && (c.Coalesce || c.Refresh.Kind == config.DockRefreshEvent) {
		// Not dropped: the run that is going reads the state from before this
		// event, so one more run after it is the only way the value catches up.
		// One, whatever the burst, because the re-run reads the state as it is
		// then. Set under the same lock hold that saw the run in flight, so the
		// run cannot end between the check and the flag and lose the re-run.
		c.pending = true
	}
	e.mu.Unlock()

	if builtin {
		e.emit(Update{Name: c.Name, Builtin: true})
		return
	}
	if running {
		// No second process. A component slower than its own interval polls at
		// the rate it can manage instead of stacking them, and an event waits
		// for the end of the run in the flag set above.
		return
	}
	go e.runOnce(c)
}

// NotifyEvent marks every component watching this event type as due, debounced.
// Cost at idle is zero: events only arrive when something happened, and
// something happening is when the frame redraws anyway.
func (e *Engine) NotifyEvent(eventType string) {
	if e == nil || eventType == "" {
		return
	}
	at := time.Now().Add(dockEventDebounce)
	changed := false
	e.mu.Lock()
	for _, name := range e.order {
		c := e.comps[name]
		if c.stopped || c.Refresh.Kind != config.DockRefreshEvent {
			continue
		}
		matched := slices.Contains(c.Refresh.Events, eventType)
		if !matched {
			continue
		}
		if _, pending := e.eventDue[name]; pending {
			continue // already coming; that is the debounce
		}
		e.eventDue[name] = at
		changed = true
	}
	e.mu.Unlock()
	if changed {
		e.Replan()
	}
}

// Refresh re-runs one component now, whatever its refresh mode says, and clears
// a give-up so a fixed script recovers without a restart. This is what the
// refresh-dock verb calls, and it is what makes a component scriptable from a
// hook, from cron, and from an agent.
func (e *Engine) Refresh(name string) error {
	if e == nil {
		return errfmt.Errorf("no dock components are loaded")
	}
	e.mu.Lock()
	c, ok := e.comps[name]
	if !ok {
		e.mu.Unlock()
		return errfmt.Errorf("no dock component named %q", name)
	}
	c.stopped, c.failures, c.reported = false, 0, false
	builtin, push := c.Builtin, c.Refresh.Kind == config.DockRefreshPush
	e.mu.Unlock()

	switch {
	case builtin:
		e.emit(Update{Name: name, Builtin: true})
	case push:
		// A push component's value is whatever its process last wrote; there is
		// nothing to re-run without killing the process the user asked to keep
		// running. Waking its reader is what revives one that gave up.
		select {
		case c.revive <- struct{}{}:
		default:
		}
	default:
		go e.runOnce(c)
	}
	return nil
}

// Rerun asks for one more run of a component, debounced and fired the way an
// event is, so a run in flight keeps it as the one pending re-run rather than
// dropping it. Unlike Refresh it leaves a give-up alone: it is the client
// asking, not a person, and only a person asking clears a stop. The rail calls
// it when it opens, because the runs it skipped while shut left its rows
// behind the focus.
func (e *Engine) Rerun(name string) {
	if e == nil {
		return
	}
	e.mu.Lock()
	c, ok := e.comps[name]
	_, due := e.eventDue[name]
	wake := ok && !c.stopped && !due
	if wake {
		e.eventDue[name] = time.Now().Add(dockEventDebounce)
	}
	e.mu.Unlock()
	if wake {
		e.Replan()
	}
}

// RefreshAll re-runs every component. Used by the verb with no argument and by
// a config reload that kept the same component set.
func (e *Engine) RefreshAll() {
	for _, name := range e.Names() {
		_ = e.Refresh(name)
	}
}

// emit sends an update, counting the wake. It never blocks forever: a model
// that has stopped draining is a model that is shutting down.
func (e *Engine) emit(u Update) {
	e.wakes.Add(1)
	select {
	case e.updates <- u:
	case <-e.ctx.Done():
	}
}

// CommandEnv is the environment a component's command runs in: the session's
// own, plus the three variables that tell the command what it is and how to
// talk back. Same shape as a hook, deliberately, because a component is a hook
// that draws.
func (e *Engine) CommandEnv(name string, extra ...string) []string {
	env := append(e.baseEnv(), "TUIOS_DOCK_COMPONENT="+strings.TrimPrefix(name, config.DockCustomPrefix))
	return append(env, extra...)
}

// baseEnv is the client's own environment with the session and the socket,
// which every command the engine runs is given.
func (e *Engine) baseEnv() []string {
	e.mu.Lock()
	session, socket, host := e.session, e.socket, e.host
	e.mu.Unlock()
	// TUIOS_ATTACHED_HOST is set, and empty, on this machine too, so a
	// script that reads it never picks up the value of an outer client.
	return append(os.Environ(), envvars.Session+"="+session, envvars.Socket+"="+socket, "TUIOS_ATTACHED_HOST="+host)
}

// dockKillGrace bounds how long a wait may go on after the kill.
//
// Killing the group is what normally ends a timed out component, and it ends it
// in microseconds. This is the backstop for the child that got out of the group
// anyway, by calling setsid or by being handed to a helper that does. When the
// grace passes, os/exec closes the pipes itself and the wait returns, so an
// escaped grandchild costs one stale process and not a stuck cell.
const dockKillGrace = 250 * time.Millisecond

// dockSupervise ties a component's command to its deadline.
//
// Three parts, and each covers what the others cannot. Setpgid gives the command
// a group. Cancel kills that group when the deadline passes, so the shell's
// children die with it and release the stdout pipe. WaitDelay bounds the wait
// for anything that escaped the group.
//
// The plain os/exec default does none of this: it kills the direct child and
// then waits for EOF on a pipe that child's children still hold. See
// dock_process_unix.go for why that is the normal case and not a rare one.
func dockSupervise(cmd *exec.Cmd) {
	dockGroupCommand(cmd)
	cmd.Cancel = func() error { return dockKillGroup(cmd) }
	cmd.WaitDelay = dockKillGrace
}

// railCommandEnv is the environment the rail section's command runs in: the
// client's own, the session and socket every component gets, and the five
// variables that say where the rows go and what has the focus. The names of
// the last two are the command keys' names (command_keys.go), so a script
// written for one works for the other.
//
// rail is the context runOnce read when it started the run. It runs on the
// run's goroutine, and the folder is resolved after the lock is let go: the
// stat that checks it can block, and only this run waits.
func (e *Engine) railCommandEnv(rail RailContext) []string {
	env := e.baseEnv()
	folder := ""
	if e.folder != nil {
		folder = e.folder(rail)
	}
	return append(env,
		"TUIOS_RAIL_SECTION="+config.SidebarSectionCustom,
		"TUIOS_RAIL_WIDTH="+strconv.Itoa(rail.Width),
		"TUIOS_RAIL_HEIGHT="+strconv.Itoa(rail.Height),
		"TUIOS_ACTIVE_PANE_ID="+rail.PaneID,
		"TUIOS_ACTIVE_PANE_CWD="+folder,
	)
}

// runOnce executes a component's command and reports its first line of stdout.
//
// The four ways a subprocess misbehaves are all handled here and all end the
// same way, with an empty cell and a recorded reason: it can be slow (the
// context timeout kills it), it can fail (a nonzero exit is not a value), it can
// never exit (the timeout again, which kills the whole process group), and it
// can write without stopping (the read is bounded, and only the first line is
// used anyway).
//
// Output a component wrote before it hung is dropped, not shown. A cell that
// timed out is a failed cell, and a half written value is the confidently wrong
// reading ApplyUpdate blanks a failure to avoid.
func (e *Engine) runOnce(c *Component) {
	defer crashexit.Recover()
	e.mu.Lock()
	if c.running {
		e.mu.Unlock()
		return
	}
	var rail RailContext
	if c.Name == RailComponent || c.Name == RailSecondaryComponent {
		rail = e.rail
		if c.Name == RailSecondaryComponent {
			rail = e.secondaryRail
		}
		if rail.Width <= 0 {
			// The rail is folded or hidden and draws no rows. A command run
			// here is told a width of zero, and a script that wraps to the
			// width fails on it, so five triggers while the rail is shut
			// would stop the section for good. Skipped instead, with no
			// update: the rows and the failure count stay as they were, and
			// the rail runs it again when it opens (syncRailContext).
			e.mu.Unlock()
			return
		}
	}
	c.running = true
	command := c.Command
	e.mu.Unlock()

	ctx, cancel := context.WithTimeout(e.ctx, config.DockCustomTimeout)
	defer cancel()

	// #nosec G204 - the command is the user's own config, run as the user, on
	// the same footing as [hooks]. There is no new trust boundary here.
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	if c.Name == RailComponent || c.Name == RailSecondaryComponent {
		cmd.Env = e.railCommandEnv(rail)
	} else {
		cmd.Env = e.CommandEnv(c.Name)
	}
	cmd.Stdin = nil
	cmd.Stderr = nil
	dockSupervise(cmd)

	// The output goes through a capped writer, not cmd.Output. Output reads
	// everything the command writes and cuts it afterwards, so `yes` filled
	// gigabytes of heap in the three seconds before the timeout. The writer
	// keeps one byte past the cap, which is how it knows the cap was passed,
	// and kills the group the moment it is. A writer rather than a reader on
	// StdoutPipe, because os/exec then does the copying and WaitDelay still
	// bounds the wait when a grandchild that escaped the group holds the pipe.
	out := &dockCappedWriter{limit: config.DockCustomMaxOutput + 1, kill: func() { _ = dockKillGroup(cmd) }}
	cmd.Stdout = out
	err := cmd.Run()

	// A MultiLine component keeps every line of the bounded read and the rest
	// keep the first.
	text := FirstLine
	if c.MultiLine {
		text = Lines
	}
	update := Update{Name: c.Name}
	switch {
	case out.overflowed:
		// What is used is in the buffer: the first line, or for a MultiLine
		// component the lines the cap kept. The kill is ours, so its error is
		// not the component's failure.
		update.Text = text(out.buf[:min(len(out.buf), config.DockCustomMaxOutput)])
	case ctx.Err() == context.DeadlineExceeded:
		update.Exit = -1
		update.Err = fmt.Sprintf("timed out after %s", config.DockCustomTimeout)
	case err != nil:
		update.Exit = 1
		if exit, ok := err.(*exec.ExitError); ok {
			update.Exit = exit.ExitCode()
		}
		update.Err = err.Error()
	default:
		update.Text = text(out.buf)
	}

	e.mu.Lock()
	c.running = false
	rerun := c.pending
	c.pending = false
	e.mu.Unlock()

	if e.ctx.Err() != nil {
		return
	}
	e.emit(update)
	if rerun {
		go e.runOnce(c)
	}
}

// dockCappedWriter keeps at most limit bytes of a command's output. The first
// write that would pass the limit marks it overflowed, kills the command and
// fails, which ends the copy os/exec runs and closes the pipe behind it.
type dockCappedWriter struct {
	limit      int
	buf        []byte
	overflowed bool
	kill       func()
}

var errDockOutputCap = errors.New("dock component output passed the cap")

func (w *dockCappedWriter) Write(p []byte) (int, error) {
	if w.overflowed {
		return 0, errDockOutputCap
	}
	room := w.limit - len(w.buf)
	if len(p) <= room {
		w.buf = append(w.buf, p...)
		return len(p), nil
	}
	w.buf = append(w.buf, p[:room]...)
	w.overflowed = true
	w.kill()
	return room, errDockOutputCap
}

// readPushed keeps a persistent command running and turns each line it writes
// into an update. This is the native answer to "wake me when X changes": the
// component author brings their own inotifywait or upower --monitor, and the
// dock just reads a pipe. Wakes are driven by the fd, never by a clock.
//
// A command that exits is restarted with exponential backoff, and after enough
// consecutive immediate failures it is left alone: a script that cannot start is
// not made more likely to start by being started faster.
func (e *Engine) readPushed(c *Component) {
	defer crashexit.Recover()
	backoff := 500 * time.Millisecond
	failures := 0

	for e.ctx.Err() == nil {
		e.mu.Lock()
		command, stopped := c.Command, c.stopped
		e.mu.Unlock()
		if stopped {
			// Park until somebody asks for it again. No timer: a reader that
			// gave up costs one blocked goroutine and nothing else.
			select {
			case <-c.revive:
				continue
			case <-e.ctx.Done():
				return
			}
		}

		// #nosec G204 - the user's own config, as above.
		cmd := exec.CommandContext(e.ctx, "sh", "-c", command)
		cmd.Env = e.CommandEnv(c.Name)
		cmd.Stderr = nil
		// Same tree, same rule. Stop promises that every command the engine
		// started dies with it; without the group a push script that forks
		// leaves the fork holding the pipe, and the reader parks on it forever.
		dockSupervise(cmd)
		pipe, err := cmd.StdoutPipe()
		lines := 0
		if err == nil && cmd.Start() == nil {
			lines = e.drainPushed(c, pipe)
			_ = cmd.Wait()
		} else if err != nil {
			e.emit(Update{Name: c.Name, Exit: -1, Err: err.Error()})
		}

		if lines > 0 {
			// It ran and said something, so the next restart starts patient
			// again. A component that emits once and exits is a "once" that
			// was written as a push; it should keep working.
			backoff, failures = 500*time.Millisecond, 0
		} else {
			failures++
			if failures >= config.DockCustomFailureLimit {
				e.mu.Lock()
				c.stopped = true
				c.lastErr = fmt.Sprintf("exited %d times without output; not restarting", failures)
				e.mu.Unlock()
				e.emit(Update{Name: c.Name, Exit: -1, Err: "exited without output; not restarting"})
				continue
			}
		}

		select {
		case <-time.After(backoff):
		case <-e.ctx.Done():
			return
		}
		if backoff < 8*time.Second {
			backoff *= 2
		}
	}
}

// drainPushed reads lines from a running component, one update each, and
// reports how many it saw. The reader is bounded per line: a process that writes
// forever without a newline fills a cell's worth and no more.
func (e *Engine) drainPushed(c *Component, pipe io.Reader) int {
	buf := make([]byte, 4096)
	acc := make([]byte, 0, 4096)
	lines := 0
	for {
		n, err := pipe.Read(buf)
		if n > 0 {
			acc = append(acc, buf[:n]...)
			for {
				idx := indexByte(acc, '\n')
				if idx < 0 {
					break
				}
				line := string(acc[:idx])
				acc = acc[idx+1:]
				lines++
				e.emit(Update{Name: c.Name, Text: Sanitize(line)})
			}
			if len(acc) > config.DockCustomMaxOutput {
				// No newline in a very long run of bytes. Keep the tail so a
				// line arriving later is still parsed, and drop the rest.
				acc = acc[len(acc)-config.DockCustomMaxOutput:]
			}
		}
		if err != nil {
			return lines
		}
		if e.ctx.Err() != nil {
			return lines
		}
	}
}

func indexByte(b []byte, c byte) int {
	for i, x := range b {
		if x == c {
			return i
		}
	}
	return -1
}

// ApplyUpdate folds one update into the component's state and reports whether
// the cell text moved and whether this is a failure the user has not been told
// about yet.
//
// The render gate lives here: a poll whose value has not changed produces no
// frame. A one-second component watching a number that moves every five minutes
// costs sixty executions an hour and about zero frames.
func (e *Engine) ApplyUpdate(u Update) (changed, newFailure bool) {
	if e == nil {
		return false, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()

	c, ok := e.comps[u.Name]
	if !ok {
		return false, false
	}
	c.lastRun = time.Now()
	c.lastExit = u.Exit
	c.lastErr = u.Err

	text := u.Text
	if u.Err != "" {
		// A component that failed shows nothing rather than showing stale
		// truth. A cell that keeps displaying a value its command can no longer
		// produce is worse than an absent one: it is confidently wrong.
		text = ""
		c.failures++
		if c.failures == 1 && !c.reported {
			c.reported, newFailure = true, true
		}
		if c.failures >= config.DockCustomFailureLimit && c.Refresh.Kind != config.DockRefreshPush {
			c.stopped = true
		}
	} else {
		c.failures, c.reported = 0, false
	}
	// The rail's rows are cut to width by the renderer, which knows the rail's
	// columns on the frame it draws; the engine has no width to cut to.
	trimmed := text
	if !c.MultiLine {
		trimmed = TruncateCell(text, c.MaxWidth)
	}
	if trimmed != c.text {
		c.text, changed = trimmed, true
	}
	return changed, newFailure
}

// SetBuiltinText records a built-in's rendered value, so the change gate and
// list-dock-components see built-ins exactly as they see custom cells.
func (e *Engine) SetBuiltinText(name, text string) bool {
	if e == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	c, ok := e.comps[name]
	if !ok {
		return false
	}
	c.lastRun = time.Now()
	if c.text == text {
		return false
	}
	c.text = text
	return true
}

// FirstLine is the first line of a command's stdout, laundered.
func FirstLine(out []byte) string {
	s := strings.TrimRight(string(out), "\r\n")
	line, _, _ := strings.Cut(s, "\n")
	return Sanitize(strings.TrimRight(line, "\r"))
}

// Lines is every line of a command's stdout, laundered one line at a
// time and joined with newlines. A rail row keeps its OSC 8 links as well as
// its colour, so a row can name what a click on it opens (issue #2179). Split first and sanitise after, because
// Sanitize drops control characters and a newline is one; a line's
// worth of SGR is kept the same way a cell's is. Trailing blank lines go,
// so a command that ends with a newline does not draw an empty row.
func Lines(out []byte) string {
	s := strings.TrimRight(string(out), "\r\n")
	if s == "" {
		return ""
	}
	lines := strings.Split(s, "\n")
	for i, line := range lines {
		lines[i] = sanitize(strings.TrimRight(line, "\r"), true)
	}
	return strings.Join(lines, "\n")
}

// Sanitize keeps printable text and SGR colour, and drops every other
// control sequence.
//
// Colour survives because a meter without it is a worse meter, and because
// polybar and waybar components have always been written with it. Everything
// else goes: a cursor move, a scroll region or an erase written into a dock cell
// would be a component redrawing somebody else's screen. Cell text is drawn on
// the dock's own Panel ground afterwards, so a reset inside it cannot punch a
// transparent hole through the bar.
//
// Below the escape layer it works on runes. The C1 controls, U+0080 to U+009F,
// go: U+009B is a one-byte CSI to a terminal that reads them, and the rest are
// controls of the same family. A byte that is not UTF-8 goes too, since a raw
// 0x9B is that same CSI. The invisible characters go through internal/invisible,
// as everywhere else tuios shows another program's text: a bidi override would
// reorder the bar around the cell, and a zero-width character hides text a
// person cannot see. Printable text, wide characters and emoji stay.
func Sanitize(s string) string {
	return sanitize(s, false)
}

// osc8Open and osc8Close are the one form a kept link is written in: no
// parameters, ST as the terminator.
const (
	osc8Open  = "\x1b]8;;"
	osc8Close = "\x1b]8;;\x1b\\"
)

// sanitize is Sanitize, and with links it also keeps OSC 8 hyperlinks. A link
// is rewritten in one form, without its parameters, and only when its address
// is clean: no control character and no space, the rule OpenLink applies too.
// An unterminated one goes with the rest of the line, as any string sequence
// does. A link left open at the end of the line is closed there, so it cannot
// run into the padding, the next row or a cut the renderer makes.
func sanitize(s string, links bool) string {
	s = invisible.Strip(s)
	open := false
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); {
		c := s[i]
		if c == 0x1b {
			if i+1 < len(s) && s[i+1] == '[' {
				j := i + 2
				for j < len(s) && (s[j] == ';' || (s[j] >= '0' && s[j] <= '9')) {
					j++
				}
				if j < len(s) && s[j] == 'm' {
					b.WriteString(s[i : j+1])
					i = j + 1
					continue
				}
				// Some other CSI: skip it and its final byte.
				for j < len(s) && (s[j] < 0x40 || s[j] > 0x7e) {
					j++
				}
				if j < len(s) {
					j++
				}
				i = j
				continue
			}
			// A string sequence: OSC, DCS, APC, PM, SOS. These carry a payload
			// that runs to a terminator, and dropping only the introducer would
			// leave the payload on the bar as text. A component setting the
			// window title is the case that found this.
			if i+1 < len(s) && strings.IndexByte("]P_^X", s[i+1]) >= 0 {
				j := i + 2
				end := -1 // where the payload ends, -1 while unterminated
				for j < len(s) {
					if s[j] == 0x07 { // BEL
						end = j
						j++
						break
					}
					if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' { // ST
						end = j
						j += 2
						break
					}
					j++
				}
				if links && s[i+1] == ']' && end >= 0 {
					if uri, ok := osc8Address(s[i+2 : end]); ok {
						switch {
						case uri != "":
							b.WriteString(osc8Open)
							b.WriteString(uri)
							b.WriteString("\x1b\\")
							open = true
						case open:
							b.WriteString(osc8Close)
							open = false
						}
					}
				}
				i = j
				continue
			}
			// Any other two-byte escape (a charset selection, a save/restore).
			i += 2
			continue
		}
		if c < 0x20 || c == 0x7f {
			i++
			continue
		}
		if c < utf8.RuneSelf {
			b.WriteByte(c)
			i++
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		if (r == utf8.RuneError && size == 1) || (r >= 0x80 && r <= 0x9f) {
			i += size
			continue
		}
		b.WriteString(s[i : i+size])
		i += size
	}
	if open {
		b.WriteString(osc8Close)
	}
	return b.String()
}

// osc8Address reads the address of an OSC 8 payload ("8;params;uri"). ok is
// false for any other OSC, and for an address with a control character, a
// space or a byte that is not UTF-8. An empty address is a link's end.
func osc8Address(payload string) (string, bool) {
	rest, found := strings.CutPrefix(payload, "8;")
	if !found {
		return "", false
	}
	_, uri, found := strings.Cut(rest, ";")
	if !found || !utf8.ValidString(uri) {
		return "", false
	}
	for _, r := range uri {
		if r <= 0x20 || r == 0x7f || (r >= 0x80 && r < 0xa0) {
			return "", false
		}
	}
	return uri, true
}

// RailComponent and RailSecondaryComponent are the engine names of the
// rail's and the secondary rail's custom section commands. They are not under
// the dock's custom/ prefix, so neither is ever drawn as a bar cell, and
// tuios refresh-dock rail/custom reaches the first.
const (
	RailComponent          = "rail/custom"
	RailSecondaryComponent = "rail/secondary/custom"
)

// TruncateCell caps a cell at maxWidth cells, measured as rendered rather
// than in bytes so a component emitting wide runes or colour is cut where it
// looks cut.
func TruncateCell(text string, maxWidth int) string {
	if text == "" {
		return ""
	}
	if maxWidth <= 0 {
		maxWidth = config.DockCustomDefaultMaxWidth
	}
	return overlay.Truncate(text, maxWidth)
}

// Output is the component's last text, LastExit and LastErr how its last run
// ended, and Stopped whether the engine gave up on it. They read a copy, such
// as Snapshot's.
func (c Component) Output() string  { return c.text }
func (c Component) LastExit() int   { return c.lastExit }
func (c Component) LastErr() string { return c.lastErr }
func (c Component) Stopped() bool   { return c.stopped }

// LastRun is when the component last ran.
func (c Component) LastRun() time.Time { return c.lastRun }

// Done is closed when the engine stops.
func (e *Engine) Done() <-chan struct{} { return e.ctx.Done() }
