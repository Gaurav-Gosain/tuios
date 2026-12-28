package session

import (
	"cmp"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func lockSaved(path string) bool { return lockSavedFile(path, true) }

func lockSavedFile(path string, sync bool) bool {
	if runtime.GOOS == "windows" {
		return false
	}
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return true
	}
	if err != nil {
		return false
	}
	if info.Mode().Perm() == 0 {
		return !sync || syncSaved(path) == nil
	}
	if !info.Mode().IsRegular() {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return os.Chmod(path, 0) == nil && (!sync || syncSaved(path) == nil)
	}
	defer func() { _ = f.Close() }()
	return f.Chmod(0) == nil && (!sync || atomicfile.SyncFile(f) == nil)
}

var (
	errSavedLocked = errors.New("tuios locked this file because it could not save a change of access. The next start of tuios restores the session without access")
	unlockSavedMu  sync.Mutex
	readSavedFile  = os.ReadFile
)

const (
	unlockSavedWait  = 5 * time.Second
	unlockSavedRetry = time.Millisecond
)

func readSaved(path string, unlock bool) (data []byte, doubt bool, err error) {
	held := false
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
		if data, err = readSavedFile(path); errors.Is(err, fs.ErrPermission) {
			held = perm&0o200 == 0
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
	if held {
		return nil, true, errSavedLocked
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

func lockTakenAccess(path string, data []byte, sync bool) bool {
	if info, err := os.Stat(path); err == nil && info.Mode().Perm() == 0 {
		return lockSavedFile(path, sync)
	}
	previous, doubt, err := readSaved(path, true)
	if doubt || errors.Is(err, fs.ErrNotExist) {
		return lockSavedFile(path, sync)
	}
	var current, old []*accessRecord
	if err != nil || jsonx.Unmarshal(data, &current) != nil {
		return lockSavedFile(path, sync)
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
			return lockSavedFile(path, sync)
		}
	}
	return true
}

func (st *SessionState) dropAccess() {
	for i := range st.Windows {
		w := &st.Windows[i]
		if w.Host != "" {
			continue
		}
		none := grantNamesPtr(new(Grants))
		if w.LostGrants == nil && !slices.Equal(w.Grants, none) {
			if w.LostGrants = w.Grants; w.Grants == nil {
				w.LostGrants = []string{grantsLostDefault}
			}
		}
		w.Grants, w.LeadAnswers = none, nil
	}
}

const (
	sessionAccessDropped = "The last access change was not saved, so every pane of this session starts without access."
	savedAccessDropped   = "The last access change was not saved, so tuios removed the saved access of every pane. Answer Always again when a pane asks."
	grantsLostDefault    = "default"
	grantsByPerson       = "person"
	grantsByOpener       = "opener"
	grantsByBefore       = "before"
	giveAccessYes        = "Yes"
)

func (d *Daemon) loadSavedSession(name string) (*SessionState, error) {
	state, dropped, err := loadResurrectionState(name, true)
	if err == nil && dropped {
		logPrintf("Session %q: %s", name, sessionAccessDropped)
	}
	return state, err
}

func (d *Daemon) lostAccessItem(sess *Session) (AttentionItem, bool) {
	var names []string
	var first WindowState
	for _, w := range sess.GetState().Windows {
		if _, live := d.manager.grants.lookup(w.ID); !live || w.LostGrants == nil {
			continue
		}
		if names = append(names, cmp.Or(shownAccessName(windowLabelOf(&w)), "pane")+" ("+shortWindowID(w.ID)+")"); len(names) == 1 {
			first = w
		}
	}
	if len(names) == 0 {
		return AttentionItem{}, false
	}
	summary, had := "Give "+names[0]+" its access again?", "the default access"
	if len(names) > 1 {
		summary += " Also without access: "
		for i, n := range names[1:] {
			if left := strconv.Itoa(len(names)-1-i) + " more"; len(summary)+len(n)+len(left) > attentionMaxSummary-8 {
				summary += left + ", "
				break
			}
			summary += n + ", "
		}
		summary = strings.TrimSuffix(summary, ", ") + "."
	}
	if g := lostGrants(first); g != nil {
		had = g.String()
	}
	return AttentionItem{
		Session: sess.Name(), Window: first.ID, Name: first.CustomName, Summary: summary,
		Options: []string{"No", giveAccessYes},
		Access: &AccessAsk{
			Kind: AccessRestore, Access: had, Who: d.paneWho(&first), Wants: "have its access again",
			Meaning: []string{
				"The last access change was not saved, so this pane started without access.",
				"Yes gives it what the saved file says: " + had + ".",
				"No leaves it without access. You can change that with tuios set-pane-grants, in a terminal outside tuios.",
			},
			Warning: "Did you limit this pane just before? Then say No.",
		},
	}, true
}

func lostGrants(w WindowState) *Grants {
	if slices.Equal(w.LostGrants, []string{grantsLostDefault}) {
		return nil
	}
	return savedGrants(w.LostGrants)
}

func (d *Daemon) offerLostAccess(sess *Session) {
	d.access.mu.Lock()
	defer d.access.mu.Unlock()
	item, lost := d.lostAccessItem(sess)
	if d.attention.keepsLostAccess(sess.Name(), item) || !lost {
		return
	}
	if _, err := d.attention.openAskEnding(item, false, func(_ string, out askOutcome) { d.lostAccessEnded(sess, item.Window, out) }); err != nil {
		logPrintf("Session %q: the Inbox is full, so it does not offer the lost access. Use tuios set-pane-grants", sess.Name())
	}
}

func (a *attentionStore) keepsLostAccess(session string, want AttentionItem) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	for id, it := range a.items {
		if it.Session != session || it.Access == nil || it.Access.Kind != AccessRestore || it.RequestID == "" {
			continue
		}
		if it.Summary == want.Summary && it.Window == want.Window {
			return true
		}
		a.closeLocked(id, AttentionClosedSuperseded)
	}
	return false
}

func (d *Daemon) lostAccessEnded(sess *Session, window string, out askOutcome) {
	switch out.Reason {
	case AskAnswered, AttentionClosedDismissed:
		w, ok := findWindowState(sess.GetState(), window)
		if !ok || w.LostGrants == nil {
			break
		}
		g := new(Grants)
		if out.Reason == AskAnswered && out.Answer == giveAccessYes {
			g = lostGrants(w)
		}
		d.birthMu.Lock()
		given := d.setGrantsLocked(sess, window, g, grantsByPerson)
		d.birthMu.Unlock()
		if given {
			LogBasic("Pane %s lost its access in a failed save. %s answered %q", shortWindowID(window), out.By, out.Answer)
		}
	case AttentionClosedWindow:
	default:
		return
	}
	d.offerLostAccess(sess)
}

func (a *attentionStore) noteAccessDropped() {
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{Kind: AttentionErrored, Name: "Saved access", Summary: savedAccessDropped})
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
