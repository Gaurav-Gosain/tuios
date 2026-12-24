package session

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// The actions of trusted-repos.
const (
	TrustedReposList   = "list"
	TrustedReposAdd    = "add"
	TrustedReposRemove = "remove"
)

var trustedReposActions = []string{TrustedReposList, TrustedReposAdd, TrustedReposRemove}

// TrustOffer is what a client can offer on an agent's folder trust prompt.
type TrustOffer struct {
	// PromptID names the prompt, for respond.
	PromptID string `json:"prompt_id"`
	// Repo is the main checkout of the repository the folder belongs to, and
	// Name its last element. Both are empty when the folder is in no
	// repository that can be trusted, or when that repository is trusted.
	Repo string `json:"repo,omitempty"`
	Name string `json:"name,omitempty"`
}

// TrustedRepo is a repository whose work folders start trusted in an agent
// that tuios starts.
type TrustedRepo struct {
	Path    string `json:"path"`
	AddedAt int64  `json:"added_at"`
}

type trustedRepoStore struct {
	mu     sync.Mutex
	loaded bool
	repos  []TrustedRepo

	startMu sync.Mutex
	started map[string]*startedTrust
	looks   map[string]*sync.Mutex
}

type startedTrust struct {
	until   time.Time
	settled chan struct{}
	once    sync.Once
}

const (
	startedTrustFor  = 2 * time.Minute
	maxTrustedRepos  = 256
	trustAnswerWait  = 10 * time.Second
	trustAgentWait   = 30 * time.Second
	trustPromptTries = 6
	trustPromptEvery = 250 * time.Millisecond
)

func trustedReposPath() string {
	return filepath.Join(getResurrectionDir(), "trust", "repositories.json")
}

func (t *trustedRepoStore) loadLocked() error {
	if t.loaded {
		return nil
	}
	data, err := os.ReadFile(trustedReposPath())
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			t.loaded = true
			return nil
		}
		return err
	}
	var repos []TrustedRepo
	if err := jsonx.Unmarshal(data, &repos); err != nil {
		return err
	}
	t.repos, t.loaded = repos, true
	return nil
}

func (t *trustedRepoStore) list() ([]TrustedRepo, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	err := t.loadLocked()
	return slices.Clone(t.repos), err
}

func (t *trustedRepoStore) has(repo string) bool {
	repos, err := t.list()
	return err == nil && slices.ContainsFunc(repos, func(r TrustedRepo) bool { return r.Path == repo })
}

func (t *trustedRepoStore) change(f func([]TrustedRepo) []TrustedRepo) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if err := t.loadLocked(); err != nil {
		return err
	}
	next := f(slices.Clone(t.repos))
	data, err := jsonx.Marshal(next)
	if err != nil {
		return err
	}
	if err := atomicfile.WritePrivate(trustedReposPath(), data, true); err != nil {
		return err
	}
	t.repos = next
	return nil
}

func trustableRepo(dir string) (h worktree.Home, why string) {
	h, ok := worktree.OwnerRepo(dir)
	if !ok {
		return h, "it is in no git repository, or git does not list it as a worktree of one"
	}
	for _, p := range []string{h.Dir, h.Root, h.Repo, h.GitDir} {
		if !onlyMineToWrite(p) {
			return h, echoName(p) + " belongs to another user, or others can write in it"
		}
	}
	if reachedByOthers(h.Root) || reachedByOthers(h.Repo) {
		return h, "others can write in a folder above it"
	}
	return h, ""
}

func (d *Daemon) trustedHome(dir string) (worktree.Home, bool) {
	h, why := trustableRepo(dir)
	return h, why == "" && d.trustedRepos.has(h.Repo)
}

type trustUse struct {
	harness string
	home    worktree.Home
	passed  bool
}

func (d *Daemon) withFolderTrust(hid string, argv []string, dir string) ([]string, *trustUse) {
	reg := d.agentMatcher.registry
	if len(argv) == 0 || reg == nil || dir == "" {
		return argv, nil
	}
	if hid == "" {
		hid = d.childHarness(argv)
	}
	m := reg.Lookup(hid)
	if m == nil {
		return argv, nil
	}
	home, ok := d.trustedHome(dir)
	if !ok {
		return argv, nil
	}
	use := &trustUse{harness: hid, home: home}
	at := modeArgsAt(argv)
	if args, ok := m.Launch.TrustFolder(home.Dir, argv[at:]); ok {
		argv, use.passed = slices.Concat(argv[:at], args, argv[at:]), true
	}
	return argv, use
}

func (d *Daemon) noteTrustUse(sess *Session, windowID string, use *trustUse) {
	if use == nil {
		return
	}
	d.trustedRepos.expect(windowID)
	if use.passed {
		d.recordTrustUse(sess, windowID, use.harness, use.home, "started trusted")
	}
	if w, ok := findWindowState(sess.GetState(), windowID); ok && w.AgentState == AgentStateNeedsInput {
		go d.trustPromptLook(windowID)
	}
}

func (d *Daemon) recordTrustUse(sess *Session, windowID, hid string, home worktree.Home, what string) {
	LogBasic("Pane %s: %s %s in %s, because the person trusts the work folders of %s", shortWindowID(windowID), hid, what, home.Dir, home.Repo)
	d.activity.add(sess.ID, sess.Name(), windowID, AgentActivityEntry{
		Kind:   ActivityTrust,
		Target: attentionText(printableLine(home.Dir), activityTextMax),
		Text:   attentionText(what+", work folder of "+printableLine(home.Repo), activityTextMax),
	}, true)
}

func (t *trustedRepoStore) expect(window string) {
	t.startMu.Lock()
	defer t.startMu.Unlock()
	if t.started == nil {
		t.started = make(map[string]*startedTrust)
	}
	now := time.Now()
	for id, s := range t.started {
		if now.After(s.until) {
			s.settle()
			delete(t.started, id)
		}
	}
	t.started[window] = &startedTrust{until: now.Add(startedTrustFor), settled: make(chan struct{})}
}

func (t *trustedRepoStore) lookAt(window string) (done func()) {
	t.startMu.Lock()
	if t.looks == nil {
		t.looks = make(map[string]*sync.Mutex)
	}
	mu := t.looks[window]
	if mu == nil {
		mu = new(sync.Mutex)
		t.looks[window] = mu
	}
	t.startMu.Unlock()
	mu.Lock()
	return mu.Unlock
}

func (t *trustedRepoStore) windowClosed(window string) {
	t.forget(window)
	t.startMu.Lock()
	defer t.startMu.Unlock()
	delete(t.looks, window)
}

func (d *Daemon) trustAnswerDue(window string) <-chan struct{} {
	if s := d.trustedRepos.expected(window); s != nil {
		return s.settled
	}
	return nil
}

func agentFolder(sess *Session, w WindowState) string {
	if pty := sess.GetPTY(w.PTYID); pty != nil && w.Host == "" {
		if dir, ok := pty.ProcessCwd(); ok {
			return dir
		}
	}
	return ""
}

func (s *startedTrust) settle() { s.once.Do(func() { close(s.settled) }) }

func (t *trustedRepoStore) expected(window string) *startedTrust {
	t.startMu.Lock()
	defer t.startMu.Unlock()
	s := t.started[window]
	if s == nil || time.Now().After(s.until) {
		return nil
	}
	return s
}

func (t *trustedRepoStore) forget(window string) {
	t.startMu.Lock()
	defer t.startMu.Unlock()
	if s := t.started[window]; s != nil {
		s.settle()
		delete(t.started, window)
	}
}

func (d *Daemon) trustPromptLook(window string) bool {
	defer d.trustedRepos.lookAt(window)()
	unknownUntil := time.Now().Add(trustAgentWait)
	for tries := 0; tries < trustPromptTries; {
		sess := d.sessionHoldingWindow(window)
		if sess == nil {
			return false
		}
		w, ok := findWindowState(sess.GetState(), window)
		if !ok || w.Host != "" || w.AgentState != AgentStateNeedsInput {
			return false
		}
		if w.CompletionSeq != 0 {
			d.trustedRepos.forget(window)
			return false
		}
		if w.AgentHarness != "" || time.Now().After(unknownUntil) {
			tries++
		}
		look, verr := d.lookAtPrompt(sess, window)
		if verr != nil {
			d.trustedRepos.forget(window)
			return false
		}
		if look.found {
			if !look.prompt.FolderTrust || !look.prompt.Answerable() {
				d.trustedRepos.forget(window)
				return false
			}
			if answered, done := d.trustPromptFound(sess, look); done {
				return answered
			}
		}
		select {
		case <-d.ctx.Done():
			return false
		case <-time.After(trustPromptEvery):
		}
	}
	d.trustedRepos.forget(window)
	return false
}

func (d *Daemon) trustPromptFound(sess *Session, look promptLook) (answered, done bool) {
	window := look.window.ID
	home, why := trustableRepo(agentFolder(sess, look.window))
	trusted := why == "" && d.trustedRepos.has(home.Repo)
	if d.trustedRepos.expected(window) != nil {
		defer d.trustedRepos.forget(window)
		if trusted && d.answerTrust(sess, look, home) {
			return true, true
		}
	}
	offer := &TrustOffer{PromptID: look.id}
	if why == "" && !trusted {
		offer.Repo, offer.Name = home.Repo, filepath.Base(home.Repo)
	}
	return false, d.attention.setTrustOffer(sess.Name(), window, offer)
}

func (d *Daemon) answerTrust(sess *Session, look promptLook, home worktree.Home) bool {
	window := look.window.ID
	slot := d.responds.slot(sess.ID + "\x00" + window)
	defer d.responds.release(slot)
	slot.mu.Lock()
	defer slot.mu.Unlock()
	now, verr := d.lookAtPrompt(sess, window)
	if verr != nil || !now.found || now.id != look.id || !now.prompt.FolderTrust || slot.answered == look.id {
		return false
	}
	reply, err := now.prompt.Resolve(harness.ActionApprove, "")
	pty := sess.GetPTY(now.window.PTYID)
	if err != nil || pty == nil || len(reply.Keys) == 0 {
		return false
	}
	if d.moveToAnswer(sess, pty, now, harness.ActionApprove, "", reply, trustAnswerWait) != nil {
		return false
	}
	if _, err := pty.Write(reply.Keys); err != nil {
		return false
	}
	slot.answered = look.id
	d.recordTrustUse(sess, window, now.window.AgentHarness, home, "trust prompt answered")
	settled, _ := d.waitPromptAnswered(sess, window, look, trustAnswerWait)
	return settled != respondSettledTimeout
}

func (a *attentionStore) setTrustOffer(sessionName, window string, offer *TrustOffer) bool {
	if a == nil {
		return true
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	id, ok := a.byKey[attentionKey(AttentionApproval, sessionName, window, 0)]
	if !ok {
		return false
	}
	it := a.items[id]
	if sameTrustOffer(it.TrustOffer, offer) {
		return true
	}
	a.rev++
	it.TrustOffer, it.Seq = offer, a.rev
	a.publish(attentionEvent(AttentionUpdated, *it))
	a.changedLocked()
	return true
}

func sameTrustOffer(a, b *TrustOffer) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (d *Daemon) verbTrustedRepos(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Action     string `json:"action"`
		Repo       string `json:"repo"`
		Session    string `json:"session"`
		Window     string `json:"window"`
		HumanNonce string `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	var sess *Session
	if p.Window != "" || p.Session != "" {
		var verr *verbError
		if p.Session == "" {
			sess = d.sessionHoldingWindow(p.Window)
		}
		if sess == nil {
			if sess, verr = d.resolveVerbSession(cs, p.Session); verr != nil {
				return nil, verr
			}
		}
	}
	sessionID := ""
	if sess != nil {
		sessionID = sess.ID
	}
	if !d.callerIsPerson(cs, p.HumanNonce, sessionID) {
		return nil, hintedVerbError(ErrVerbForbidden, "trusted-repos is for the person: the caller runs inside a pane of this daemon or over a link", &VerbHint{
			Detail: "Nothing was changed, and no grant allows it. The person runs tuios trusted-repos in a terminal outside tuios, or uses the Inbox or the settings page.",
		})
	}
	if p.Action == "" {
		p.Action = TrustedReposList
	}
	if p.Action != TrustedReposList && cs != nil && cs.viaLink {
		return nil, hintedVerbError(ErrVerbForbidden, "a machine that connects over a link cannot change which repositories this one trusts", &VerbHint{
			Detail: "Nothing was changed. The person runs tuios trusted-repos on this machine.",
		})
	}
	if p.Action != TrustedReposAdd && p.Window != "" {
		return nil, invalidParam("window", "window goes with the action add")
	}
	out := map[string]any{"type": "trusted_repos"}
	switch p.Action {
	case TrustedReposList:
	case TrustedReposAdd:
		repo, window, verr := d.addTrustedRepo(sess, p.Repo, p.Window)
		if verr != nil {
			return nil, verr
		}
		out["repo"] = repo
		if window != "" {
			out["answered"] = d.answerTrustNow(sess, window, repo)
		}
	case TrustedReposRemove:
		repo, verr := d.removeTrustedRepo(p.Repo)
		if verr != nil {
			return nil, verr
		}
		out["repo"] = repo
	default:
		return nil, invalidParam("action", echoName(p.Action)+" is not an action", trustedReposActions...)
	}
	repos, err := d.trustedRepos.list()
	if err != nil {
		return nil, trustStoreError(err)
	}
	if repos == nil {
		repos = []TrustedRepo{}
	}
	out["repos"] = repos
	return out, nil
}

func trustStoreError(err error) *verbError {
	return newVerbError(ErrVerbCommandFailed, "the list of trusted repositories could not be read or written, so nothing was changed: "+err.Error())
}

func (d *Daemon) addTrustedRepo(sess *Session, repo, window string) (string, string, *verbError) {
	dir := pathroot.ExpandHome(strings.TrimSpace(repo))
	param := "repo"
	if window != "" {
		windows := sess.GetState().Windows
		i, err := findWindowStateIndex(windows, window)
		if err != nil {
			return "", "", mapResolveErr(err, sess)
		}
		win := windows[i]
		window, dir, param = win.ID, agentFolder(sess, win), "window"
	}
	if dir == "" || !filepath.IsAbs(dir) {
		return "", "", invalidParam(param, "name the repository by an absolute path, or by a window whose agent runs in it")
	}
	home, why := trustableRepo(dir)
	if why != "" {
		return "", "", invalidParam(param, echoName(dir)+" cannot be trusted: "+why)
	}
	if window != "" && repo != "" && repo != home.Repo {
		return "", "", invalidParam("repo", "the window now runs in "+echoName(home.Repo)+", which is not the repository repo names. Nothing was changed")
	}
	full := false
	err := d.trustedRepos.change(func(repos []TrustedRepo) []TrustedRepo {
		if slices.ContainsFunc(repos, func(r TrustedRepo) bool { return r.Path == home.Repo }) {
			return repos
		}
		if full = len(repos) >= maxTrustedRepos; full {
			return repos
		}
		return append(repos, TrustedRepo{Path: home.Repo, AddedAt: time.Now().UnixNano()})
	})
	if err != nil {
		return "", "", trustStoreError(err)
	}
	if full {
		return "", "", invalidParam(param, "the list holds its limit of repositories. Remove one first")
	}
	LogBasic("The person trusts the work folders of %s", home.Repo)
	return home.Repo, window, nil
}

func (d *Daemon) answerTrustNow(sess *Session, window, repo string) bool {
	look, verr := d.lookAtPrompt(sess, window)
	if verr != nil || !look.found || !look.prompt.FolderTrust || !look.prompt.Answerable() {
		return false
	}
	home, ok := d.trustedHome(agentFolder(sess, look.window))
	return ok && home.Repo == repo && d.answerTrust(sess, look, home)
}

func (d *Daemon) removeTrustedRepo(repo string) (string, *verbError) {
	path := pathroot.ExpandHome(strings.TrimSpace(repo))
	if path == "" {
		return "", invalidParam("repo", "name the repository to remove")
	}
	names := []string{filepath.Clean(path)}
	if h, ok := worktree.OwnerRepo(path); ok {
		names = append(names, h.Repo)
	}
	found := ""
	repos, err := d.trustedRepos.list()
	if err != nil {
		return "", trustStoreError(err)
	}
	have := make([]string, 0, len(repos))
	for _, r := range repos {
		have = append(have, r.Path)
		if slices.Contains(names, r.Path) {
			found = r.Path
		}
	}
	if found == "" {
		return "", invalidParam("repo", echoName(path)+" is not in the list of trusted repositories", have...)
	}
	err = d.trustedRepos.change(func(repos []TrustedRepo) []TrustedRepo {
		return sortx.DeleteFunc(repos, func(r TrustedRepo) bool { return r.Path == found })
	})
	if err != nil {
		return "", trustStoreError(err)
	}
	LogBasic("The person no longer trusts the work folders of %s", found)
	return found, nil
}
