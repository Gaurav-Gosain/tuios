package session

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// The kinds of artifact.
const (
	ArtifactTML        = "tml"
	ArtifactScreenshot = "screenshot"
)

const (
	artifactsPerPane = 20
	artifactPanes    = 128
)

type artifactRec struct {
	id, kind, title string
	at              time.Time
	window          string
	sessions        []string
	target          string
	open            bool
	reason          string
	value           any
	hasValue        bool
	doc             json.RawMessage
	state           json.RawMessage
	path, format    string
}

type artifactLog struct {
	mu       sync.Mutex
	byWindow map[string][]*artifactRec
	touched  map[string]time.Time
}

func (l *artifactLog) add(rec *artifactRec) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.byWindow == nil {
		l.byWindow, l.touched = map[string][]*artifactRec{}, map[string]time.Time{}
	}
	list := append(l.byWindow[rec.window], rec)
	if over := len(list) - artifactsPerPane; over > 0 {
		list = slices.Delete(list, 0, over)
	}
	l.byWindow[rec.window] = list
	l.touched[rec.window] = rec.at
	for len(l.byWindow) > artifactPanes {
		oldest, at := "", time.Time{}
		for w, t := range l.touched {
			if oldest == "" || t.Before(at) {
				oldest, at = w, t
			}
		}
		delete(l.byWindow, oldest)
		delete(l.touched, oldest)
	}
}

func (l *artifactLog) moveWindow(window, sessionID string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.byWindow[window] {
		if r.open && !slices.Contains(r.sessions, sessionID) {
			r.sessions = append(r.sessions, sessionID)
		}
	}
}

func (d *Daemon) artifactInScope(own string, r *artifactRec) bool {
	for _, id := range r.sessions {
		sess := d.manager.GetSessionByID(id)
		if sess == nil || !d.sessionInScope(own, sess.Name()) {
			return false
		}
	}
	return len(r.sessions) > 0
}

func (l *artifactLog) update(window, id string, fn func(*artifactRec)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, r := range l.byWindow[window] {
		if r.id == id {
			fn(r)
			return
		}
	}
}

func (d *Daemon) recordTMLOpened(s *tmlSurface, target string) {
	if s.caller == "" {
		return
	}
	sess := d.sessionHoldingWindow(s.caller)
	if sess == nil {
		return
	}
	d.artifacts.add(&artifactRec{id: s.id, kind: ArtifactTML, title: s.title, at: time.Now(), window: s.caller,
		sessions: []string{sess.ID}, target: target, open: true})
}

func (d *Daemon) recordTMLClosed(s *tmlSurface) {
	if s.caller == "" {
		return
	}
	state, _ := jsonx.Marshal(s.store.State())
	d.artifacts.update(s.caller, s.id, func(r *artifactRec) {
		r.open, r.reason, r.value, r.hasValue = false, s.reason, s.value, s.hasValue
		r.title, r.doc, r.state = s.title, s.docJSON, state
	})
}

func (d *Daemon) recordScreenshot(cs *connState, path, format string) {
	ref := d.callerPaneRef(cs)
	if ref == nil {
		return
	}
	sess := d.sessionHoldingWindow(ref.Window)
	if sess == nil {
		return
	}
	d.artifacts.add(&artifactRec{id: "shot-" + newTMLSurfaceID()[4:], kind: ArtifactScreenshot, title: filepath.Base(path),
		at: time.Now(), window: ref.Window, sessions: []string{sess.ID}, path: path, format: format})
}

func (d *Daemon) verbArtifactList(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Window string `json:"window"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Window == "" {
		return nil, invalidParam("window", "window is the id of the pane whose artifacts to list")
	}
	pa := d.paneAuthority(cs)
	if pa != nil && (pa.window == p.Window || pa.grants.Has(GrantAdmin)) {
		pa = nil
	}
	if pa != nil && !pa.grants.Has(GrantRead) {
		return nil, d.grantForbidden("artifact-list", pa, "artifact-list for another pane needs the read grant")
	}
	d.artifacts.mu.Lock()
	recs := make([]artifactRec, 0, len(d.artifacts.byWindow[p.Window]))
	for _i := len(d.artifacts.byWindow[p.Window]) - 1; _i >= 0; _i-- {
		r := d.artifacts.byWindow[p.Window][_i]
		recs = append(recs, *r)
	}
	d.artifacts.mu.Unlock()
	hold := func(own string, deny func(why string) *verbError) *verbError {
		recs = sortx.DeleteFunc(recs, func(r artifactRec) bool { return !d.artifactInScope(own, &r) })
		if len(recs) > 0 {
			return nil
		}
		sess := d.sessionHoldingWindow(p.Window)
		if sess == nil {
			return deny("the pane is gone, and it showed nothing in the pane's own session or its fan group")
		}
		if !d.sessionInScope(own, sess.Name()) {
			return deny("the pane is in session " + echoName(sess.Name()) + ", which is not the pane's own session or in its fan group")
		}
		return nil
	}
	if pa != nil {
		if verr := hold(pa.session, func(why string) *verbError { return d.grantForbidden("artifact-list", pa, why) }); verr != nil {
			return nil, verr
		}
	}
	if sc := d.heldToSession(cs); sc != nil && sc.window != p.Window {
		if verr := hold(d.sessionNameByID(sc.sessionID), func(why string) *verbError { return scopeForbidden("artifact-list", why) }); verr != nil {
			return nil, verr
		}
	}
	list := make([]map[string]any, 0, len(recs))
	for _, r := range recs {
		item := map[string]any{"id": r.id, "kind": r.kind, "title": r.title, "at": r.at.UnixNano(), "window_id": r.window}
		switch r.kind {
		case ArtifactTML:
			item["surface"], item["target"], item["open"] = r.id, r.target, r.open
			doc, state := r.doc, r.state
			if r.open {
				d.tml.mu.Lock()
				if s := d.tml.surfaces[r.id]; s != nil && !s.closed {
					doc = s.docJSON
					state, _ = jsonx.Marshal(s.store.State())
					item["title"] = s.title
				} else {
					item["open"] = false
				}
				d.tml.mu.Unlock()
			} else {
				item["reason"] = r.reason
				if r.hasValue {
					item["value"] = r.value
				}
			}
			if doc != nil {
				item["doc"], item["state"] = doc, state
			}
		case ArtifactScreenshot:
			item["path"], item["format"] = r.path, r.format
		}
		list = append(list, item)
	}
	return map[string]any{"type": "artifact_list", "window_id": p.Window, "artifacts": list}, nil
}
