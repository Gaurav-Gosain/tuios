package session

import (
	"encoding/json"

	"github.com/Gaurav-Gosain/tuios/internal/timemarks"
	"tuios.dev/vt"
)

const timeMarkCap = 2000

func (p *PTY) addTimeMark(t vt.SemanticMarkerType, atMilli int64) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil || p.terminal.IsAltScreen() {
		return
	}
	list := p.terminal.SemanticMarkers()
	if list == nil {
		return
	}
	pos := p.terminal.CursorPosition()
	list.Add(vt.SemanticMarker{
		Type:     t,
		AbsLine:  p.terminal.ScrollbackLen() + pos.Y,
		Col:      pos.X,
		ExitCode: -1,
		At:       atMilli,
	})
}

func (p *PTY) timeMarks() (marks []timemarks.Mark, scrollback int, alt bool) {
	p.terminalMu.RLock()
	defer p.terminalMu.RUnlock()
	if p.terminal == nil {
		return nil, 0, false
	}
	scrollback, alt = p.terminal.ScrollbackLen(), p.terminal.IsAltScreen()
	list := p.terminal.SemanticMarkers()
	if list == nil {
		return nil, scrollback, alt
	}
	all := list.All()
	return timemarks.FromMarkers(all[max(len(all)-timeMarkCap, 0):]), scrollback, alt
}

func (d *Daemon) verbTimeMarks(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Window == "" {
		return nil, invalidParam("window", "window names the pane to read the time marks of")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, p.Window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	pty := sess.GetPTY(state.Windows[idx].PTYID)
	if pty == nil {
		return map[string]any{"marks": []timemarks.Mark{}, "scrollback": 0, "alt_screen": false}, nil
	}
	marks, scrollback, alt := pty.timeMarks()
	if marks == nil {
		marks = []timemarks.Mark{}
	}
	return map[string]any{"marks": marks, "scrollback": scrollback, "alt_screen": alt}, nil
}
