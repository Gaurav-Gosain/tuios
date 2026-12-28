package phone

import (
	"cmp"
	"errors"
	"maps"
	"slices"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Target is what a button acts on, as it was when the button showed. The name
// of a project can go to another one, and a daemon that starts again counts its
// messages from one. So an action goes out only while the rest of it is the
// same: App.check looks before a question, and App.confirm asks the machine
// right before the action.
type Target struct {
	Machine string
	// Daemon names the run of the daemon, and is empty when it is not known.
	Daemon string
	// Session is the name of the project then, and SessionID stays the same
	// under each name.
	Session, SessionID string
	// Window is the pane, or empty for the whole project.
	Window string
}

var (
	errEnded  = errors.New("This project ended. Look at the list of projects.")
	errClosed = errors.New("This pane is closed. Look at the other panes of the project.")
	errCard   = errors.New("The card changed. Open it again and check who holds it.")
)

const updateCommand = "tuios update"

type oldDaemon string

func (o oldDaemon) Error() string { return "Update tuios on " + string(o) + " to do this from here." }

func (a *App) tellOld(err error) bool {
	o, ok := errors.AsType[oldDaemon](err)
	if ok {
		a.sayWith(o.Error(), "Copy the command", func() error {
			if a.Hooks.Copy != nil {
				a.later(func() { a.Hooks.Copy(updateCommand) })
			}
			return undone("Copied. Run it on " + string(o) + ".")
		})
	}
	return ok
}

func (t Target) is(ss dc.SessionRow) bool {
	if t.SessionID == "" {
		return ss.Name == t.Session
	}
	return ss.ID == t.SessionID
}

func (t Target) same(o Target) bool {
	return t.Machine == o.Machine && t.is(dc.SessionRow{ID: o.SessionID, Name: o.Session})
}

func (t Target) sameRun(o Target) bool {
	return t.same(o) && (t.Daemon == "" || o.Daemon == "" || t.Daemon == o.Daemon)
}

func (t Target) at(all []dc.SessionRow) (Target, error) {
	i := slices.IndexFunc(all, t.is)
	if i < 0 {
		return t, errEnded
	}
	t.Session, t.SessionID = all[i].Name, all[i].ID
	return t, nil
}

func (a *App) target(r Route) Target {
	t := Target{Machine: r.Machine, Session: r.Session, Window: r.Window}
	if m := a.machineOf(r.Machine); m != nil {
		t.Daemon = m.State.Daemon
		t, _ = t.at(m.State.Sessions)
	}
	return t
}

func (a *App) stageTarget(st *stage, pane string) Target {
	t := a.target(st.at)
	if st.id != "" {
		t.SessionID = st.id
	}
	t.Window = pane
	return t
}

func (a *App) check(t Target) (Target, error) {
	m := a.machineOf(t.Machine)
	switch {
	case m == nil:
		return t, errors.New(t.Machine + " is not paired with this device.")
	case !m.Up():
		return t, errors.New(t.Machine + " does not answer.")
	case !m.State.Fresh():
		return t, errors.New(t.Machine + " still connects. Try again in a moment.")
	case t.Daemon != "" && m.State.Daemon != "" && t.Daemon != m.State.Daemon:
		return t, dc.ErrOtherDaemon
	case t.Window != "" && m.State.Gone[t.Window]:
		return t, errClosed
	}
	t.Daemon = cmp.Or(m.State.Daemon, t.Daemon)
	return t.at(m.State.Sessions)
}

func (a *App) confirm(t Target) (Target, error) {
	if t.SessionID == "" {
		return t, nil
	}
	var out struct{ Sessions []dc.SessionRow }
	if err := a.B.CallAs(t, "list-sessions", nil, &out); err != nil {
		return t, err
	}
	return t.at(out.Sessions)
}

func (a *App) onProject(t Target, act func(now Target) error) (Target, error) {
	for try := 0; ; try++ {
		now, err := a.confirm(t)
		if err != nil {
			return now, err
		}
		err = act(now)
		if t.SessionID == "" || try > 1 || !nameMoved(err) {
			return now, err
		}
	}
}

func nameMoved(err error) bool {
	ce, ok := errors.AsType[*dc.VerbCallError](err)
	return ok && (ce.Code == "session_not_found" || ce.Code == dc.ErrVerbConditionFailed && ce.Hint != nil && ce.Hint.Param == ifSession)
}

const ifSession = "if_session_id"

var hasNoWayBack = []string{"kill-session", "release-task", "finish-task", "block-task", "remove-task", "cancel-queued"}

// conditions says whether the machine of t compares when it runs verbs. An older
// one does not, and gets no verb whose effect stays.
func (a *App) conditions(t Target, verbs ...string) (bool, error) {
	knows, err := a.B.Conditions(t)
	stays := slices.ContainsFunc(verbs, func(v string) bool { return slices.Contains(hasNoWayBack, v) })
	switch {
	case err != nil || !stays:
		return knows, err
	case !knows:
		return false, oldDaemon(t.Machine)
	case t.SessionID == "" && !slices.Contains(verbs, "cancel-queued"):
		return false, errEnded
	}
	return true, nil
}

var namesTheProject = []string{"kill-session", "rename-session", "add-task", "remove-task", "release-task", "finish-task", "set-task-stage", "block-task"}

func (a *App) callOn(now Target, knows bool, verb string, params map[string]any, out any) error {
	params = maps.Clone(params)
	params["session"] = now.Session
	if knows && now.SessionID != "" && slices.Contains(namesTheProject, verb) {
		params[ifSession] = now.SessionID
	}
	return a.B.CallAs(now, verb, params, out)
}

func (a *App) actOn(t Target, verb string, params map[string]any) (Target, error) {
	now, err := a.onProject(t, func(now Target) error {
		knows := false
		if slices.Contains(namesTheProject, verb) {
			var err error
			if knows, err = a.conditions(now, verb); err != nil {
				return err
			}
		}
		return a.callOn(now, knows, verb, params, nil)
	})
	if err == nil {
		a.B.Refresh()
		a.redraw()
	}
	return now, err
}

// onCard returns the card from the last conditional change for Undo.
func (a *App) onCard(t Target, c *appui.Card, steps []appui.VerbCall) (*appui.Card, error) {
	var result *appui.Card
	var card dc.Task
	if c != nil {
		card = c.Task
	}
	_, err := a.onProject(t, func(now Target) error {
		verbs := make([]string, len(steps))
		for i, s := range steps {
			verbs[i] = s.Verb
		}
		knows, err := a.conditions(now, verbs...)
		if err != nil {
			return err
		}
		call := func(verb string, params map[string]any, out any) error {
			return a.callOn(now, knows, verb, params, out)
		}
		if c == nil {
			return appui.Run(call, steps)
		}
		var is dc.Task
		if err := call("get-task", map[string]any{"id": c.ID}, &is); err != nil {
			return err
		}
		if is.Title != card.Title || is.Stage != card.Stage || is.StageAt != card.StageAt || holderOf(is) != holderOf(card) || !sameBlock(is.Blocked, card.Blocked) {
			return errCard
		}
		if !knows {
			return appui.Run(call, steps)
		}
		if err := appui.RunOn(call, &card, &steps); err != nil {
			return err
		}
		result = &appui.Card{Machine: c.Machine, Task: card}
		return nil
	})
	if dc.VerbErrCode(err) == dc.ErrVerbConditionFailed && !nameMoved(err) {
		return nil, errCard
	}
	return result, err
}

func sameBlock(a, b *dc.TaskBlock) bool {
	return a == b || a != nil && b != nil && *a == *b
}

func holderOf(t dc.Task) string {
	if t.Holder == nil {
		return ""
	}
	return t.Holder.Window
}

func (a *App) ended(t Target) bool {
	a.on()
	m := a.machineOf(t.Machine)
	if m == nil || !m.Up() || !m.State.Fresh() {
		return m == nil
	}
	_, err := t.at(m.State.Sessions)
	return err != nil
}

func (a *App) nameOf(t Target) string {
	if m := a.machineOf(t.Machine); m != nil {
		t, _ = t.at(m.State.Sessions)
	}
	return t.Session
}
