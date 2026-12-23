package session

import (
	"fmt"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/layout"
	"github.com/Gaurav-Gosain/tuios/internal/layouttmpl"
)

func (d *Daemon) runPaneAction(sess *Session, name string, base NewWindowOptions, onExit func(ptyID string)) (map[string]any, bool, error) {
	if side, ok := directionOf(name, "join_marked_"); ok {
		out, err := d.headlessJoinMarked(sess, base.caller, side)
		return out, true, err
	}
	if side, ok := directionOf(name, "preselect_"); ok {
		return headlessPreselect(sess, side), true, nil
	}
	switch name {
	case "mark_pane":
		out, err := headlessMarkPane(sess)
		return out, true, err
	case "new_window_ssh":
		out, err := d.headlessSSHWindow(sess, nil, base, onExit)
		return out, true, err
	case "split_ssh_horizontal", "split_ssh_vertical":
		side := layout.SideDown
		if name == "split_ssh_vertical" {
			side = layout.SideRight
		}
		out, err := d.headlessSSHWindow(sess, &side, base, onExit)
		return out, true, err
	case "next_saved_layout":
		out, err := d.headlessCycleLayout(sess, base.caller, 1)
		return out, true, err
	case "prev_saved_layout":
		out, err := d.headlessCycleLayout(sess, base.caller, -1)
		return out, true, err
	}
	return nil, false, nil
}

func actionRefused(format string, args ...any) error {
	return newVerbError(ErrVerbCommandFailed, fmt.Sprintf(format, args...))
}

func headlessMarkPane(sess *Session) (map[string]any, error) {
	marked := ""
	err := sess.mutateState(func(st *SessionState) error {
		id, err := focusedWindowID(st)
		if err != nil {
			return err
		}
		if st.MarkedPane == id {
			st.MarkedPane = ""
		} else {
			st.MarkedPane = id
		}
		marked = st.MarkedPane
		return nil
	})
	if err != nil {
		return nil, err
	}
	return map[string]any{"marked_pane": marked}, nil
}

func clearMark(sess *Session) {
	_ = sess.mutateState(func(st *SessionState) error {
		st.MarkedPane = ""
		return nil
	})
}

func (d *Daemon) headlessJoinMarked(sess *Session, caller *connState, side layout.Side) (map[string]any, error) {
	st := sess.GetState()
	focused, err := focusedWindowID(st)
	if err != nil {
		return nil, err
	}
	if _, err := findWindowStateIndex(st.Windows, st.MarkedPane); st.MarkedPane == "" || err != nil {
		if st.MarkedPane != "" {
			clearMark(sess)
		}
		return nil, actionRefused("no pane is marked. Mark a pane with mark_pane first")
	}
	if st.MarkedPane == focused {
		return nil, actionRefused("the marked pane is the focused pane. Focus the pane to join it to")
	}
	mode := st.LayoutMode
	if m, ok := st.WorkspaceLayoutModes[st.CurrentWorkspace]; ok {
		mode = m
	}
	if !st.AutoTiling || mode != "" && mode != ArrangeModeBSP {
		return nil, actionRefused("a pane joins another only in the BSP layout. Turn on BSP tiling first")
	}
	out, verr := d.movePaneBeside(caller, sess, st.MarkedPane, focused, sideName(side), 0)
	if verr != nil {
		return nil, verr
	}
	clearMark(sess)
	res, _ := out.(map[string]any)
	return res, nil
}

func headlessPreselect(sess *Session, side layout.Side) map[string]any {
	sess.preselect.Store(int32(side) + 1)
	return map[string]any{"preselect": sideName(side)}
}

func (d *Daemon) takePreselect(sess *Session) *SplitPlacement {
	v := sess.preselect.Swap(0)
	if v == 0 || d.hasTUIClient(sess) {
		return nil
	}
	st := sess.GetState()
	id, err := focusedWindowID(st)
	if err != nil {
		return nil
	}
	i, err := findWindowStateIndex(st.Windows, id)
	if err != nil || !st.AutoTiling || !tiledPane(&st.Windows[i]) || st.Windows[i].Workspace != st.CurrentWorkspace {
		return nil
	}
	return &SplitPlacement{Target: id, Side: layout.Side(v - 1), Place: true}
}

func (d *Daemon) headlessSSHWindow(sess *Session, side *layout.Side, base NewWindowOptions, onExit func(ptyID string)) (map[string]any, error) {
	st := sess.GetState()
	id, err := focusedWindowID(st)
	if err != nil {
		return nil, err
	}
	opts := base
	opts.Focus = true
	argv, env, why, ok := sess.sshFollowArgv(id)
	if ok {
		opts.Command, opts.Env = argv, append(opts.Env, env...)
	}
	if side != nil {
		i, err := findWindowStateIndex(st.Windows, id)
		if err != nil {
			return nil, err
		}
		if !st.AutoTiling || !tiledPane(&st.Windows[i]) {
			return nil, actionRefused("%s", errSplitNotTiled.Error())
		}
		opts.Split = &SplitPlacement{Target: id, Side: *side, Place: !d.hasTUIClient(sess)}
	}
	win, err := d.startWindow(d.openerOf(opts.caller), sess, opts, onExit)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"window_id": win.ID, "ssh": ok}
	if why != "" {
		out["notice"] = why
	}
	return out, nil
}

func (d *Daemon) headlessCycleLayout(sess *Session, caller *connState, step int) (map[string]any, error) {
	if caller == nil {
		return nil, errNeedsClient{verb: "Action saved layout"}
	}
	ts, err := layouttmpl.List()
	if err != nil {
		return nil, errfmt.Errorf("read the layouts folder: %w", err)
	}
	if len(ts) == 0 {
		return nil, actionRefused("there are no saved layouts. Save one with layout-template save")
	}
	n := len(ts)
	i := int(sess.layoutCycle.Load())
	i = ((i+step)%n + n) % n
	sess.layoutCycle.Store(int32(i))
	if _, verr := d.loadLayoutTemplate(caller, sess, ts[i]); verr != nil {
		return nil, verr
	}
	return map[string]any{"name": ts[i].Name, "index": i + 1, "count": n}, nil
}

// IsPaneAction reports whether name is one of the pane actions the daemon
// runs for any client: mark_pane, join_marked_SIDE, preselect_SIDE,
// new_window_ssh, split_ssh_horizontal and split_ssh_vertical, and
// next_saved_layout and prev_saved_layout.
func IsPaneAction(name string) bool {
	switch name {
	case "mark_pane", "new_window_ssh", "split_ssh_horizontal", "split_ssh_vertical", "next_saved_layout", "prev_saved_layout":
		return true
	}
	for _, pre := range []string{"join_marked_", "preselect_"} {
		if _, ok := directionOf(name, pre); ok {
			return true
		}
	}
	return false
}

func isMarkAction(name string) bool {
	return name == "mark_pane" || strings.HasPrefix(name, "join_marked_")
}
