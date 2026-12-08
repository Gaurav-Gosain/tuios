package session

import (
	"slices"
)

var sessionActionNames = []string{
	"kill_session_next", "kill_session_quit", "reorder_up", "reorder_down",
	"set_session_accent", "dispatch_pause", "dispatch_resume", "screenshot_window",
}

// IsSessionAction reports whether name is a session, dispatch or screenshot
// action that the daemon runs through the verb of the same work, so the
// caller's scope and link apply to it as they do to the verb.
func IsSessionAction(name string) bool { return slices.Contains(sessionActionNames, name) }

func (d *Daemon) runSessionAction(sess *Session, name string, args []string, base NewWindowOptions) (map[string]any, bool, error) {
	if !IsSessionAction(name) {
		return nil, false, nil
	}
	if name == "set_session_accent" {
		if len(args) != 1 {
			return nil, true, invalidParam("args", "set_session_accent takes the accent, such as blue or #7aa2f7. An empty accent clears it")
		}
	} else if len(args) != 0 {
		return nil, true, invalidParam("args", name+" takes no arguments")
	}
	if base.caller == nil {
		return nil, true, errNeedsClient{verb: "Action " + name}
	}
	out, err := d.sessionAction(sess, name, args, base.caller)
	return out, true, err
}

func (d *Daemon) sessionAction(sess *Session, name string, args []string, caller *connState) (map[string]any, error) {
	switch name {
	case "kill_session_next", "kill_session_quit":
		next := ""
		if name == "kill_session_next" {
			next = d.neighbourSession(sess.Name(), 1)
		}
		if _, verr := d.callVerb(caller, "kill-session", map[string]any{"session": sess.Name()}); verr != nil {
			return nil, verr
		}
		out := map[string]any{"killed": sess.Name()}
		if next != "" {
			out["next"] = next
		}
		return out, nil
	case "reorder_up", "reorder_down":
		step := -1
		if name == "reorder_down" {
			step = 1
		}
		return d.reorderSession(sess, step, caller)
	case "set_session_accent":
		return verbMap(d.callVerb(caller, "set-session-accent", map[string]any{"session": sess.Name(), "accent": args[0]}))
	case "dispatch_pause", "dispatch_resume":
		action := "pause"
		if name == "dispatch_resume" {
			action = "resume"
		}
		return verbMap(d.callVerb(caller, "set-task-dispatch", map[string]any{"session": sess.Name(), "action": action}))
	default:
		id, err := focusedWindowID(sess.GetState())
		if err != nil {
			return nil, err
		}
		return verbMap(d.callVerb(caller, "screenshot", map[string]any{"session": sess.Name(), "window": id}))
	}
}

func verbMap(res any, verr *verbError) (map[string]any, error) {
	if verr != nil {
		return nil, verr
	}
	out, _ := res.(map[string]any)
	return out, nil
}

func (d *Daemon) orderedSessionNames() []string {
	list := d.listSessions()
	names := make([]string, 0, len(list))
	for _, s := range list {
		names = append(names, s.Name)
	}
	return names
}

func (d *Daemon) neighbourSession(name string, step int) string {
	names := d.orderedSessionNames()
	i := slices.Index(names, name)
	if i < 0 || len(names) < 2 {
		return ""
	}
	return names[((i+step)%len(names)+len(names))%len(names)]
}

func (d *Daemon) reorderSession(sess *Session, step int, caller *connState) (map[string]any, error) {
	names := d.orderedSessionNames()
	i := slices.Index(names, sess.Name())
	j := i + step
	if i < 0 || j < 0 || j >= len(names) {
		where := "first"
		if step > 0 {
			where = "last"
		}
		return nil, actionRefused("the session %s is %s in the list already", sess.Name(), where)
	}
	names[i], names[j] = names[j], names[i]
	return verbMap(d.callVerb(caller, "set-session-order", map[string]any{"order": names}))
}
