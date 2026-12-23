package session

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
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

var (
	errSavedLocked = errors.New("tuios locked this file because it could not save a change of access. The next start of tuios restores the session without access")
	unlockSavedMu  sync.Mutex
)

const (
	unlockSavedWait  = 5 * time.Second
	unlockSavedRetry = time.Millisecond
)

func readSaved(path string, unlock bool) (data []byte, doubt bool, err error) {
	for range 5 {
		var info os.FileInfo
		if info, err = os.Stat(path); err != nil {
			return nil, false, err
		}
		perm := info.Mode().Perm()
		if unlock && perm&0o600 != 0o600 {
			data, err = readLocked(path)
			return data, true, err
		}
		if perm&0o400 == 0 {
			return nil, true, errSavedLocked
		}
		if data, err = os.ReadFile(path); errors.Is(err, fs.ErrPermission) {
			continue
		}
		doubt = perm&0o200 == 0
		if w, werr := os.OpenFile(path, os.O_RDWR, 0); werr == nil {
			_ = w.Close()
		} else {
			doubt = true
		}
		return data, doubt, err
	}
	return nil, true, err
}

func readLocked(path string) ([]byte, error) {
	unlockSavedMu.Lock()
	defer unlockSavedMu.Unlock()
	release, err := holdSavedDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer release()
	_ = os.Chmod(path, 0o400)
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer func() {
		if info, err := f.Stat(); err == nil && info.Mode().Perm()&0o200 == 0 {
			_ = f.Chmod(0)
		}
		_ = f.Close()
	}()
	return io.ReadAll(f)
}

func holdSavedDir(dir string) (release func(), err error) {
	if runtime.GOOS == "windows" {
		return func() {}, nil
	}
	f, err := os.Open(dir)
	if err != nil {
		return nil, err
	}
	for end := time.Now().Add(unlockSavedWait); ; time.Sleep(unlockSavedRetry) {
		err = lockFileExclusive(f)
		if err == nil {
			return func() { _ = f.Close() }, nil
		}
		if !errors.Is(err, ErrDaemonStarting) {
			_ = f.Close()
			return nil, err
		}
		if time.Now().After(end) {
			_ = f.Close()
			return nil, errSavedLocked
		}
	}
}

func lockTakenAccess(path string, data []byte) bool {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() == 0 {
		return true
	}
	previous, doubt, err := readSaved(path, true)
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
			started := w.StartedBy != nil
			agent := isAgentWindow(*w) || w.AgentSessionID != "" || w.AgentLaunch != nil || w.AgentFlags != nil
			w.AccessDropped = w.AccessDropped || w.Grants == nil && w.ByPerson && !started && !agent
			w.Grants, w.LeadAnswers = []string{grantNone}, nil
		}
	}
}

const (
	sessionAccessDropped = "The last access change was not saved, so these panes have no access. In a terminal outside tuios, run: tuios set-pane-grants -w PANE --reset"
	savedAccessDropped   = "The last access change was not saved, so tuios removed the saved access of every pane. Answer Always again when a pane asks."
)

func (d *Daemon) loadSavedSession(name string) (*SessionState, error) {
	state, dropped, err := loadResurrectionState(name, true)
	if err == nil && dropped {
		logPrintf("Session %q: %s", name, sessionAccessDropped)
		if len(droppedPanes(state)) == 0 {
			d.attention.noteAccessDropped(name, sessionAccessDropped)
		}
	}
	return state, err
}

func droppedPanes(state *SessionState) (panes []WindowState) {
	for _, w := range state.Windows {
		if w.AccessDropped {
			panes = append(panes, w)
		}
	}
	return panes
}

const (
	restoreAccessYes      = "Yes"
	restoreAccessMaxNamed = 8
)

func (d *Daemon) offerDroppedAccess() {
	for _, sess := range d.manager.AllSessions() {
		panes := droppedPanes(sess.GetState())
		if len(panes) == 0 || d.attention.offersAccess(sess.Name()) {
			continue
		}
		names := make([]string, 0, len(panes))
		for _, w := range panes {
			names = append(names, cmp.Or(shownAccessName(windowLabelOf(w)), "pane")+" ("+shortWindowID(w.ID)+")")
		}
		if more := len(names) - restoreAccessMaxNamed; more > 0 {
			names = append(names[:restoreAccessMaxNamed], strconv.Itoa(more)+" more")
		}
		who := "your " + strconv.Itoa(len(panes)) + " " + plural.Word(len(panes), "pane", "panes")
		_, err := d.attention.openAskEnding(AttentionItem{
			Session: sess.Name(), Name: "Saved access",
			Summary: "Give " + who + " the usual access again?",
			Options: []string{"No", restoreAccessYes},
			Access: &AccessAsk{
				Kind: AccessRestore, Who: strings.Join(names, ", "), Wants: "use tuios commands again",
				Meaning: []string{
					"The last access change was not saved, so every pane of this session has no access.",
					"Yes gives these panes the default access.",
					"The other panes stay without access, such as agents and panes that you did not open yourself. For one of them, run this in a terminal outside tuios: tuios set-pane-grants -w PANE --reset",
				},
				Warning: "Did you limit one of these panes just before? Then limit it again after you say Yes.",
			},
		}, false, func(_ string, out askOutcome) { d.restoreAccessEnded(sess, panes, out) })
		if err != nil {
			d.attention.noteAccessDropped(sess.Name(), sessionAccessDropped)
		}
	}
}

func (a *attentionStore) offersAccess(session string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, it := range a.items {
		if it.Session == session && it.RequestID != "" && it.Access != nil && it.Access.Kind == AccessRestore {
			return true
		}
	}
	return false
}

func (d *Daemon) restoreAccessEnded(sess *Session, panes []WindowState, out askOutcome) {
	if out.Reason != AskAnswered {
		return
	}
	for _, offered := range panes {
		w, ok := findWindowState(sess.GetState(), offered.ID)
		if !ok || !w.AccessDropped {
			continue
		}
		if out.Answer == restoreAccessYes {
			d.resetGrants(w.ID)
			LogBasic("Pane %s has the default access again, given by %s", shortWindowID(w.ID), out.By)
			continue
		}
		_ = sess.mutateState(func(st *SessionState) error {
			for i := range st.Windows {
				if st.Windows[i].ID == w.ID {
					st.Windows[i].AccessDropped = false
				}
			}
			return nil
		})
	}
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
