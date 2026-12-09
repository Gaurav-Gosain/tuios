package session

import (
	"encoding/base64"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/progstatus"
)

func (d *Daemon) syncRexPaneStatus() {
	type copyTo struct {
		sess   *Session
		window string
		recs   []ProgramStatusRecord
	}
	var todo []copyTo
	dir := &d.rexDir
	dir.mu.Lock()
	byBlock := map[string]map[string][]ProgramStatusRecord{}
	for _, w := range dir.watches {
		if w.endpoint == "" || w.status != "up" {
			continue
		}
		m := map[string][]ProgramStatusRecord{}
		for _, s := range w.sessions {
			for _, b := range s.Blocks {
				m[b.ID] = b.Status
			}
		}
		byBlock[w.endpoint] = m
	}
	if dir.shown == nil {
		dir.shown = map[string]string{}
	}
	for window := range dir.shown {
		if dir.panes[window] == nil {
			delete(dir.shown, window)
		}
	}
	for window, link := range dir.panes {
		m, ok := byBlock[link.Endpoint]
		if !ok {
			continue
		}
		recs, ok := m[link.Block]
		if !ok {
			continue
		}
		sig := rexStatusSig(recs)
		if dir.shown[window] == sig {
			continue
		}
		sess := d.sessionHoldingWindow(window)
		if sess == nil {
			continue
		}
		dir.shown[window] = sig
		todo = append(todo, copyTo{sess, window, recs})
	}
	dir.mu.Unlock()
	for _, c := range todo {
		showRexStatus(c.sess, c.window, c.recs)
	}
}

func rexStatusSig(recs []ProgramStatusRecord) string {
	if len(recs) == 0 {
		return "-"
	}
	b, _ := jsonx.Marshal(recs)
	return string(b)
}

func showRexStatus(sess *Session, window string, recs []ProgramStatusRecord) {
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, window)
	if err != nil {
		return
	}
	pty := sess.GetPTY(state.Windows[idx].PTYID)
	if pty == nil {
		return
	}
	bodies := make([]string, 0, len(recs)+1)
	bodies = append(bodies, "state=clear")
	for _, r := range recs {
		bodies = append(bodies, rexStatusBody(r))
	}
	pty.terminalMu.Lock()
	for _, body := range bodies {
		if r, ok := progstatus.Parse([]byte(body), len(programStatusIntro)+len(body)+2); ok {
			pty.noteProgramStatus(progstatus.Event{Report: r})
		}
	}
	pty.terminalMu.Unlock()
	pty.flushProgramStatus()
}

func rexStatusBody(r ProgramStatusRecord) string {
	parts := []string{"state=" + r.State}
	if r.ID != "" {
		parts = append(parts, "id="+r.ID)
	}
	if r.Kind != "" {
		parts = append(parts, "kind="+r.Kind)
	}
	if r.Progress >= 0 {
		parts = append(parts, "progress="+strconv.Itoa(r.Progress))
	}
	if r.App != "" {
		parts = append(parts, "app="+r.App)
	}
	if r.Title != "" {
		parts = append(parts, "title="+base64.StdEncoding.EncodeToString([]byte(r.Title)))
	}
	if r.Msg != "" {
		parts = append(parts, "msg="+base64.StdEncoding.EncodeToString([]byte(r.Msg)))
	}
	return strings.Join(parts, ":")
}
