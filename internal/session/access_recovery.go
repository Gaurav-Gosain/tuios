package session

import (
	"errors"
	"io/fs"
	"os"
	"runtime"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func lockSaved(path string) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && info.Mode().Perm() == 0 {
		return true
	}
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return os.Chmod(path, 0) == nil
	}
	defer func() { _ = f.Close() }()
	return f.Chmod(0) == nil && f.Sync() == nil
}

func readSaved(path string) (data []byte, doubt bool, err error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, err
	}
	if info.Mode().Perm()&0o200 != 0 {
		data, err = os.ReadFile(path)
		if w, werr := os.OpenFile(path, os.O_RDWR, 0); werr == nil {
			_ = w.Close()
		} else {
			doubt = true
		}
		return data, doubt, err
	}
	if err := os.Chmod(path, 0o400); err != nil && info.Mode().Perm()&0o400 == 0 {
		return nil, true, err
	}
	data, err = os.ReadFile(path)
	if now, serr := os.Stat(path); serr == nil && os.SameFile(info, now) {
		_ = os.Chmod(path, 0)
	} else if serr == nil {
		_ = os.Chmod(path, 0o600)
	}
	return data, true, err
}

func lockTakenAccess(path string, data []byte) bool {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() == 0 {
		return true
	}
	previous, doubt, err := readSaved(path)
	if doubt || errors.Is(err, fs.ErrNotExist) {
		return lockSaved(path)
	}
	var current, old []*accessRecord
	if err != nil || jsonx.Unmarshal(data, &current) != nil {
		return lockSaved(path)
	}
	if jsonx.Unmarshal(previous, &old) != nil {
		return true
	}
	live := make(map[string]bool)
	for _, r := range current {
		if r != nil && r.State == AccessAllowed {
			live[r.ID] = true
		}
	}
	for _, r := range old {
		if r != nil && r.State == AccessAllowed && !live[r.ID] {
			return lockSaved(path)
		}
	}
	return true
}

func (st *SessionState) dropAccess() {
	for i := range st.Windows {
		if w := &st.Windows[i]; w.Host == "" {
			w.Grants, w.LeadAnswers = []string{grantNone}, nil
		}
	}
}

const (
	sessionAccessDropped = "The last access change was not saved, so these panes have no access. In a terminal outside tuios, run: tuios set-pane-grants -w PANE --reset"
	savedAccessDropped   = "The last access change was not saved, so tuios removed the saved access of every pane. Answer Always again when a pane asks."
)

func (d *Daemon) loadSavedSession(name string) (*SessionState, error) {
	state, dropped, err := loadResurrectionState(name)
	if err == nil && dropped {
		logPrintf("Session %q: %s", name, sessionAccessDropped)
		d.attention.noteAccessDropped(name, sessionAccessDropped)
	}
	return state, err
}

func (a *attentionStore) noteAccessDropped(session, summary string) {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{Kind: AttentionErrored, Session: session, Name: "Saved access", Summary: attentionText(summary, attentionMaxSummary)})
}

func (d *Daemon) recordMatchesPane(r *accessRecord) bool {
	if r.State != AccessAllowed || r.Window == "" {
		return true
	}
	switch {
	case r.Set:
		sess := d.sessionHoldingWindow(r.Window)
		if sess == nil {
			return false
		}
		g := sess.recordedGrants(r.Window)
		return g != nil && g.String() == r.Access
	case r.Kind == AccessLead && r.Scope == AccessAlways:
		k, _ := leadKindsFrom([]string{r.Access})
		return d.manager.grants.baseLead(r.Window)&k != 0
	}
	return true
}
