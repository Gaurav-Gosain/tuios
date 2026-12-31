package session

import (
	"encoding/json"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const slowCommandsKept = 50

// SlowCommand is a shell command that ran longer than [shell]
// slow_command_seconds, as list-slow-commands returns it.
type SlowCommand struct {
	// Session and Window are the pane the command ran in. Name is what the
	// pane was called when the command ended.
	Session string `json:"session"`
	Window  string `json:"window"`
	Name    string `json:"name,omitempty"`
	// Cmdline is the command line, cut and with likely secrets masked.
	Cmdline string `json:"cmdline"`
	// DurationMS is how long it ran. ExitCode is nil when the shell sent no
	// status.
	DurationMS int64 `json:"duration_ms"`
	ExitCode   *int  `json:"exit_code,omitempty"`
	// At is when it ended, in unix nanoseconds.
	At int64 `json:"at"`
}

type slowCommands struct {
	after atomic.Int64
	mu    sync.Mutex
	rows  []SlowCommand
}

func (c *slowCommands) setAfter(d time.Duration) { c.after.Store(int64(max(d, 0))) }

func (c *slowCommands) slow(ms int64) bool {
	after := c.after.Load()
	return after > 0 && ms*int64(time.Millisecond) >= after
}

func (c *slowCommands) add(r SlowCommand) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.rows) >= slowCommandsKept {
		c.rows = slices.Delete(c.rows, 0, len(c.rows)-slowCommandsKept+1)
	}
	c.rows = append(c.rows, r)
}

func (c *slowCommands) list() []SlowCommand {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := slices.Clone(c.rows)
	slices.Reverse(out)
	return out
}

func (d *Daemon) noteCommandFinished(s *Session, ev SessionEvent) {
	if ev.fullScreen || ev.Cmdline == "" || ev.Window == "" || !d.slowCmds.slow(ev.DurationMS) {
		return
	}
	d.goTracked(func() { d.noteSlowCommand(s, ev) })
}

func (d *Daemon) noteSlowCommand(s *Session, ev SessionEvent) {
	w, ok := findWindowState(s.GetState(), ev.Window)
	if !ok || isAgentWindow(w) {
		return
	}
	row := SlowCommand{
		Session:    s.Name(),
		Window:     ev.Window,
		Name:       attentionText(windowLabelOf(&w), attentionMaxSummary),
		Cmdline:    attentionText(ev.Cmdline, attentionMaxSummary),
		DurationMS: ev.DurationMS,
		At:         time.Now().UnixNano(),
	}
	if ev.ExitCode != nil {
		code := *ev.ExitCode
		row.ExitCode = &code
	}
	d.slowCmds.add(row)
	d.attention.openCommand(AttentionItem{
		Kind:      AttentionCommand,
		Session:   row.Session,
		Window:    row.Window,
		Workspace: w.Workspace,
		Name:      row.Name,
		Summary:   SlowCommandText(row.Cmdline, row.DurationMS, row.ExitCode),
	})
}

// SlowCommandFailed is in the text of a slow command that ended with a
// status other than 0.
const SlowCommandFailed = " failed after "

// SlowCommandFinished precedes the duration when the shell reports no failure.
const SlowCommandFinished = " finished in "

// SlowCommandText says how a slow command ended, as a toast and the Inbox
// show it: "make finished in 1m 12s", or "make failed after 40s, exit 2".
func SlowCommandText(cmdline string, ms int64, exit *int) string {
	took := units.Duration(time.Duration(ms) * time.Millisecond)
	status := SlowCommandFinished + took
	if exit != nil && *exit != 0 {
		status = SlowCommandFailed + took + ", exit " + strconv.Itoa(*exit)
	}
	return attentionText(cmdline, attentionMaxSummary-len(status)) + status
}

func (a *attentionStore) openCommand(it AttentionItem) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionItemKey(&it), AttentionClosedResolved)
	a.upsertLocked(it)
}

func (a *attentionStore) commandSeen(session, window string) {
	if a == nil || window == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(attentionKey(AttentionCommand, session, window, 0), AttentionClosedSeen)
}

func (d *Daemon) verbListSlowCommands(_ *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	rows := d.slowCmds.list()
	if p.Session != "" {
		rows = sortx.DeleteFunc(rows, func(r SlowCommand) bool { return r.Session != p.Session })
	}
	return map[string]any{
		"commands":      rows,
		"after_seconds": d.slowCmds.after.Load() / int64(time.Second),
	}, nil
}
