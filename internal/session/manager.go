package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/guestenv"
	"github.com/Gaurav-Gosain/tuios/internal/panescope"
	"github.com/google/uuid"
	"golang.org/x/sync/semaphore"
)

const paneLifeSlots = 1 << 32

type paneLifetime struct{ slots *semaphore.Weighted }

func (p *paneLifetime) RLock()        { _ = p.slots.Acquire(context.Background(), 1) }
func (p *paneLifetime) RUnlock()      { p.slots.Release(1) }
func (p *paneLifetime) TryLock() bool { return p.slots.TryAcquire(paneLifeSlots) }
func (p *paneLifetime) Unlock()       { p.slots.Release(paneLifeSlots) }

func (p *paneLifetime) lockForUpgrade() bool {
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	return p.slots.Acquire(ctx, paneLifeSlots) == nil
}

// Manager manages all persistent sessions for a user.
// It handles session creation, lookup, and lifecycle management.
type Manager struct {
	practice bool
	mu       sync.RWMutex
	sessions map[string]*Session
	byID     map[string]*Session
	aliases  map[string]string

	socketPath          atomic.Value
	scrollbackLines     int
	history             *HistoryPolicy
	inheritCwd          bool
	preferredShell      atomic.Pointer[string]
	rexNewPane          atomic.Pointer[string]
	shellIntegrationOff atomic.Bool
	shellLogin          atomic.Bool
	stayOnEmpty         atomic.Bool
	dragAndDrop         atomic.Bool
	programResume       atomic.Bool
	keepLeftovers       atomic.Bool
	agentMemory         atomic.Uint64
	subagentFade        time.Duration
	saveEvery           time.Duration
	sshAgentFollow      atomic.Bool
	displayFollow       atomic.Bool
	displaySource       atomic.Pointer[func(sessionID string) []string]
	hostGraphicsBits    atomic.Uint32
	cellSource          atomic.Pointer[func(sessionID string) (w, h int, ok bool)]
	dirEnvSource        atomic.Pointer[func(dir string) []string]
	spawnHookSource     atomic.Pointer[spawnHookFunc]
	herdrSocket         atomic.Pointer[string]
	herdrMode           atomic.Pointer[string]
	herdrBin            atomic.Pointer[string]
	askpassBin          atomic.Pointer[string]
	askpassOff          atomic.Bool
	askpassAgentsOn     atomic.Pointer[func() bool]
	paneTokenKey        []byte
	paneProofsMu        sync.Mutex
	paneProofs          map[string][]string
	grants              *paneGrantTable
	rights              rightsClock
	paneLife            paneLifetime
	warm                *warmPool

	onCreate func(*Session)
	onDelete func(*Session)
	onRename func(sess *Session, old string)
}

// SetRenameHook installs the callback RenameSession fires once a session has
// its new name. The daemon uses it to tell every client to list again.
func (m *Manager) SetRenameHook(fn func(sess *Session, old string)) {
	m.mu.Lock()
	m.onRename = fn
	m.mu.Unlock()
}

// SetSessionHooks installs lifecycle callbacks invoked when a session is created
// or deleted. The daemon uses these to install each session's event sink and to
// publish session lifecycle events.
func (m *Manager) SetSessionHooks(onCreate, onDelete func(*Session)) {
	m.mu.Lock()
	m.onCreate = onCreate
	m.onDelete = onDelete
	m.mu.Unlock()
}

// NewManager creates a new session manager.
func NewManager() *Manager {
	m := &Manager{
		paneLife:     paneLifetime{slots: semaphore.NewWeighted(paneLifeSlots)},
		sessions:     make(map[string]*Session),
		byID:         make(map[string]*Session),
		aliases:      make(map[string]string),
		inheritCwd:   true,
		paneTokenKey: newPaneTokenKey(),
		grants:       newPaneGrantTable(),
		warm:         newWarmPool(),
	}
	m.grants.rights = &m.rights
	return m
}

// SetWarmShells sets how many started shells each recent request key keeps
// ready, from [shell] warm_shells. Zero stops the pool. See warm_pool.go.
func (m *Manager) SetWarmShells(n int) {
	if n > 0 {
		if dir, err := warmDirFor(m.SocketPath()); err == nil {
			m.warm.setDir(dir)
		} else {
			logPrintf("Warm shells are off: %v", err)
			n = 0
		}
	}
	m.warm.setSize(n)
}

// SetScrollbackLines sets the history depth every session made from now on
// gives its panes. Zero means the emulator's default.
func (m *Manager) SetScrollbackLines(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.scrollbackLines = n
}

// SetHistoryPolicy sets what every session made from now on does with its
// panes' history across a restart.
func (m *Manager) SetHistoryPolicy(p HistoryPolicy) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.history = &p
}

// HistoryPolicy is what SetHistoryPolicy last set, off when nothing did.
func (m *Manager) HistoryPolicy() HistoryPolicy {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.history == nil {
		return HistoryPolicy{}
	}
	return *m.history
}

// SetNewWindowInheritCwd sets whether a window made from now on starts in the
// focused pane's directory.
func (m *Manager) SetNewWindowInheritCwd(v bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.inheritCwd = v
}

// SetPreferredShell sets the shell a pane runs when its session names none.
// Empty means $SHELL and then the platform default.
func (m *Manager) SetPreferredShell(shell string) {
	m.preferredShell.Store(&shell)
}

// SetShellIntegration sets [shell] integration for every session: whether a
// new pane's bash or zsh starts with the prompt marks on.
func (m *Manager) SetShellIntegration(mode string) {
	m.shellIntegrationOff.Store(!config.ShellIntegrationOn(mode))
}

// ShellIntegration is what SetShellIntegration last set, true when nothing
// did.
func (m *Manager) ShellIntegration() bool {
	return !m.shellIntegrationOff.Load()
}

// SetShellLogin sets [shell] login for every session: whether a new pane's
// shell starts as a login shell.
func (m *Manager) SetShellLogin(on bool) { m.shellLogin.Store(on) }

// ShellLogin is what SetShellLogin last set, false when nothing did.
func (m *Manager) ShellLogin() bool { return m.shellLogin.Load() }

// SetReturnWhenEmpty sets workspaces.return_when_empty for every session.
func (m *Manager) SetReturnWhenEmpty(on bool) {
	m.stayOnEmpty.Store(!on)
}

// ReturnWhenEmpty is what SetReturnWhenEmpty last set, true when nothing did.
func (m *Manager) ReturnWhenEmpty() bool {
	return !m.stayOnEmpty.Load()
}

// SetSubagentFade sets how long a finished subagent stays on the list, for
// every session created after it. The daemon calls it once, before any
// session exists.
func (m *Manager) SetSubagentFade(d time.Duration) {
	m.mu.Lock()
	m.subagentFade = d
	m.mu.Unlock()
}

// SetSaveEvery sets the longest a session whose panes printed waits to be
// saved, for every session created after it. The daemon calls it once,
// before any session exists.
func (m *Manager) SetSaveEvery(d time.Duration) {
	m.mu.Lock()
	m.saveEvery = d
	m.mu.Unlock()
}

// SetDragAndDrop sets panes.drag_and_drop for every session.
func (m *Manager) SetDragAndDrop(on bool) { m.dragAndDrop.Store(on) }

// SetProgramResume records daemon.resume_programs for the panes started from
// now on.
func (m *Manager) SetProgramResume(on bool) { m.programResume.Store(on) }

// ProgramResume reports daemon.resume_programs. See SessionConfig.ProgramResume.
func (m *Manager) ProgramResume() bool { return m.programResume.Load() }

// SetKeepLeftovers records the opposite of daemon.stop_leftovers, for the panes
// that close from now on.
func (m *Manager) SetKeepLeftovers(keep bool) { m.keepLeftovers.Store(keep) }

// SetAgentMemory records the memory limit in bytes of the next agent panes that
// an agent opens. Zero is no limit.
func (m *Manager) SetAgentMemory(most uint64) { m.agentMemory.Store(most) }

// DragAndDrop is what SetDragAndDrop last set, false when nothing did.
func (m *Manager) DragAndDrop() bool { return m.dragAndDrop.Load() }

// PreferredShell is what SetPreferredShell last set, or "".
func (m *Manager) PreferredShell() string {
	if p := m.preferredShell.Load(); p != nil {
		return *p
	}
	return ""
}

// SetRexNewPane sets [rex] new_pane: the Rex server a new pane runs a shell of
// in place of its own shell. Empty starts the shell. See rex_new_pane.go.
func (m *Manager) SetRexNewPane(target string) {
	m.rexNewPane.Store(&target)
}

// RexNewPane is what SetRexNewPane last set, or "".
func (m *Manager) RexNewPane() string {
	if p := m.rexNewPane.Load(); p != nil {
		return *p
	}
	return ""
}

// SetHerdrSocket records the herdr protocol socket the daemon listens on,
// "" for none.
func (m *Manager) SetHerdrSocket(path string) {
	m.herdrSocket.Store(&path)
}

// SetHerdrProtocol sets which panes are told about the herdr protocol
// socket: config.HerdrProtocolAlways, config.HerdrProtocolAgents or
// config.HerdrProtocolOff.
func (m *Manager) SetHerdrProtocol(mode string) {
	m.herdrMode.Store(&mode)
}

// SetHerdrBin records the program a pane is given as HERDR_BIN_PATH: the
// herdr link to this tuios, which answers herdr's command line (see
// internal/herdrcli), or this tuios itself when the link could not be made.
// "" gives no HERDR_BIN_PATH.
func (m *Manager) SetHerdrBin(path string) {
	m.herdrBin.Store(&path)
}

// SetAskpass sets [agents] askpass: "off" gives panes no SSH_ASKPASS.
func (m *Manager) SetAskpass(mode string) {
	m.askpassOff.Store(strings.EqualFold(strings.TrimSpace(mode), config.AskpassOff))
}

// SetAskpassAgentsOn gives the manager the daemon's agent switch. A pane gets
// no SSH_ASKPASS while the agent features are off.
func (m *Manager) SetAskpassAgentsOn(on func() bool) {
	m.askpassAgentsOn.Store(&on)
}

// SetAskpassBin records the tuios-askpass link a pane's SSH_ASKPASS names.
// "" gives no SSH_ASKPASS.
func (m *Manager) SetAskpassBin(path string) {
	m.askpassBin.Store(&path)
}

// AskpassEnv is what a pane is started with so that ssh, and git through
// it, ask for a passphrase through tuios's askpass program: SSH_ASKPASS
// naming the tuios-askpass link, and SSH_ASKPASS_REQUIRE=force, so ssh runs
// it even with no display and with a terminal. The program asks on the
// terminal itself when the asking ssh is the terminal's foreground job, so a
// person who types ssh in a shell pane is asked there as before
// (cmd/tuios/askpass.go). Nil when [agents] askpass is off or there is no
// link.
func (m *Manager) AskpassEnv() []string {
	p := m.askpassBin.Load()
	if p == nil || *p == "" || m.askpassOff.Load() || runtime.GOOS == "windows" {
		return nil
	}
	if on := m.askpassAgentsOn.Load(); on != nil && !(*on)() {
		return nil
	}
	return []string{"SSH_ASKPASS=" + *p, "SSH_ASKPASS_REQUIRE=force"}
}

// HerdrEnv is the herdr environment a pane that runs command (nil for the
// user's shell) is started with, nil for none: HERDR_ENV, HERDR_SOCKET_PATH
// naming tuios's own socket, HERDR_PANE_ID, HERDR_TAB_ID and
// HERDR_WORKSPACE_ID naming the pane, its workspace and its session in
// herdr's form (herdr_ids.go), and HERDR_BIN_PATH naming the herdr link, for
// a tool that runs herdr's CLI rather than the socket. workspace is the tab
// key of the tuios workspace the pane starts on, which is herdr's tab (see
// herdrTabFor); 0 gives no HERDR_TAB_ID. A pane gets it when the daemon listens on the socket and
// [agents] herdr_protocol is not off: every pane by default, as in herdr, or
// with "agents" only a pane that starts a harness known to report this way.
// See herdr_compat.go.
func (m *Manager) HerdrEnv(sessionID, windowID string, workspace int, command []string) []string {
	sock := ""
	if p := m.herdrSocket.Load(); p != nil {
		sock = *p
	}
	mode := config.HerdrProtocolAlways
	if p := m.herdrMode.Load(); p != nil {
		mode = config.NormalizeHerdrProtocol(*p)
	}
	if sock == "" || windowID == "" || mode == config.HerdrProtocolOff {
		return nil
	}
	if mode != config.HerdrProtocolAlways && !guestenv.SpeaksHerdrProtocol(command) {
		return nil
	}
	env := []string{"HERDR_ENV=1", "HERDR_SOCKET_PATH=" + sock, "HERDR_PANE_ID=" + herdrPaneID(sessionID, windowID)}
	if sessionID != "" {
		if workspace > 0 {
			env = append(env, "HERDR_TAB_ID="+herdrTabID(sessionID, workspace))
		}
		env = append(env, "HERDR_WORKSPACE_ID="+herdrWorkspaceID(sessionID))
	}
	if p := m.herdrBin.Load(); p != nil && *p != "" {
		env = append(env, "HERDR_BIN_PATH="+*p)
	}
	return env
}

// HostName is the name this machine gives itself, for TUIOS_HOST: the
// hostname the operating system reports, or "" when it reports none.
func (m *Manager) HostName() string {
	h, err := os.Hostname()
	if err != nil {
		return ""
	}
	return h
}

// SetSocketPath pins the socket path. The daemon pins the one it listens on,
// also when it takes over in a live upgrade. The scopes of its panes carry a
// mark of that path.
func (m *Manager) SetSocketPath(path string) {
	m.socketPath.Store(path)
	panescope.Own(path)
}

// SocketPath returns the configured socket path.
func (m *Manager) SocketPath() string {
	if p, _ := m.socketPath.Load().(string); p != "" {
		return p
	}
	path, _ := GetSocketPath()
	return path
}

// CreateSession creates a new session with the given name.
func (m *Manager) CreateSession(name string, cfg *SessionConfig, width, height int) (*Session, error) {
	if err := ValidateSessionName(name); err != nil {
		return nil, err
	}

	m.mu.Lock()

	if name != "" {
		if _, exists := m.sessions[name]; exists {
			m.mu.Unlock()
			return nil, errfmt.Errorf("session '%s' already exists", name)
		}
	}

	if cfg == nil {
		cfg = &SessionConfig{}
	}
	if cfg.SocketPath == "" {
		cfg.SocketPath = m.SocketPath()
	}
	if cfg.ScrollbackLines == 0 {
		cfg.ScrollbackLines = m.scrollbackLines
	}
	if cfg.HostName == "" {
		cfg.HostName = m.HostName()
	}
	cfg.InheritCwd = m.inheritCwd
	if cfg.PreferredShell == nil {
		cfg.PreferredShell = m.PreferredShell
	}
	if cfg.PaneToken == nil {
		cfg.PaneToken = m.PaneToken
		cfg.savedProofs = m.savedProofs
	}
	if cfg.ReturnWhenEmpty == nil {
		cfg.ReturnWhenEmpty = m.ReturnWhenEmpty
	}
	if cfg.ShellIntegration == nil {
		cfg.ShellIntegration = m.ShellIntegration
	}
	if cfg.ShellLogin == nil {
		cfg.ShellLogin = m.ShellLogin
	}
	if cfg.KeepLeftovers == nil {
		cfg.KeepLeftovers = m.keepLeftovers.Load
	}
	if cfg.AgentMemory == nil {
		cfg.AgentMemory = m.agentMemory.Load
	}
	if cfg.ProgramResume == nil {
		cfg.ProgramResume = m.ProgramResume
	}
	if cfg.DragAndDrop == nil {
		cfg.DragAndDrop = m.DragAndDrop
	}
	if cfg.SubagentFade == 0 {
		cfg.SubagentFade = m.subagentFade
	}
	if cfg.SaveEvery == 0 {
		cfg.SaveEvery = m.saveEvery
	}
	if cfg.HerdrEnv == nil {
		cfg.HerdrEnv = m.HerdrEnv
	}
	if cfg.AskpassEnv == nil {
		cfg.AskpassEnv = m.AskpassEnv
	}
	if cfg.AgentEnv == nil {
		cfg.AgentEnv = m.agentEnv
	}
	if cfg.DisplayEnv == nil {
		cfg.DisplayEnv = m.displayEnv
	}
	if cfg.DirEnv == nil {
		cfg.DirEnv = m.dirEnv
		cfg.SpawnHook = m.spawnHook
	}
	if cfg.HostGraphics == nil {
		cfg.HostGraphics = m.hostGraphics
	}
	if cfg.CellSize == nil {
		cfg.CellSize = m.cellSize
	}
	if cfg.history == nil {
		cfg.history = m.history
	}
	if cfg.grants == nil {
		cfg.grants = m.grants
	}
	cfg.practice = m.practice
	cfg.paneLife = &m.paneLife
	if cfg.warm == nil {
		cfg.warm = m.warm
	}

	if cfg.restoreID != "" {
		if _, err := uuid.Parse(cfg.restoreID); err != nil || m.byID[cfg.restoreID] != nil {
			cfg.restoreID = ""
		}
	}

	session, err := NewSession(name, cfg, width, height)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}

	name = session.Name()

	m.sessions[name] = session
	delete(m.aliases, name)
	m.byID[session.ID] = session
	onCreate := m.onCreate
	m.mu.Unlock()

	if onCreate != nil {
		onCreate(session)
	}
	return session, nil
}

// GetSession returns a session by name.
func (m *Manager) GetSession(name string) *Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.sessions[name]
}

// GetSessionByID returns a session by ID.
func (m *Manager) GetSessionByID(id string) *Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.byID[id]
}

// ResolveSession returns the session a name addresses: the live session of
// that name, or else the session renamed away from it. renamed is true only
// in the second case, so a caller that must not follow a rename, such as an
// attach by name, can tell the two apart.
func (m *Manager) ResolveSession(name string) (sess *Session, renamed bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if s := m.sessions[name]; s != nil {
		return s, false
	}
	if id, ok := m.aliases[name]; ok {
		if s := m.byID[id]; s != nil {
			return s, true
		}
	}
	return nil, false
}

func (m *Manager) dropAliasesLocked(id string) {
	for alias, target := range m.aliases {
		if target == id {
			delete(m.aliases, alias)
		}
	}
}

// RenameSession gives the session named old the name newName. The name is the
// session's only name: the session map key, the state file, what ls and every
// client list, and what TUIOS_SESSION holds in panes started from now on. It
// also clears the session's display label, so every view shows the new name.
//
// Panes that already run keep TUIOS_SESSION=old. The old name stays an alias
// for this session (see ResolveSession) until the session goes or a new
// session takes that name.
func (m *Manager) RenameSession(old, newName string) (*Session, error) {
	return m.renameSessionIf(old, newName, "")
}

var errAnotherSession = errors.New("another session has this name now")

func (m *Manager) renameSessionIf(old, newName, id string) (*Session, error) {
	if newName == "" {
		return nil, errfmt.Errorf("a session name cannot be empty")
	}
	if err := ValidateSessionName(newName); err != nil {
		return nil, err
	}

	sess := m.GetSession(old)
	if sess == nil {
		return nil, errfmt.Errorf("session '%s' not found", old)
	}
	if id != "" && sess.ID != id {
		return nil, errAnotherSession
	}
	if old == newName {
		return sess, nil
	}
	sess.persistMu.Lock()
	defer sess.persistMu.Unlock()

	if !m.practice {
		if path, err := getResurrectionPath(newName); err != nil {
			return nil, err
		} else if _, err := os.Stat(path); err == nil && m.GetSession(newName) == nil {
			return nil, errfmt.Errorf("a saved session is named '%s'. Restore it with 'tuios resurrect %s', or pick another name", newName, newName)
		}
	}

	m.mu.Lock()
	if m.sessions[old] != sess {
		m.mu.Unlock()
		return nil, errfmt.Errorf("session '%s' not found", old)
	}
	if _, exists := m.sessions[newName]; exists {
		m.mu.Unlock()
		return nil, errfmt.Errorf("session '%s' already exists", newName)
	}
	delete(m.sessions, old)
	m.sessions[newName] = sess
	delete(m.aliases, newName)
	m.aliases[old] = sess.ID
	sess.setName(newName)
	others := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		if s != sess {
			others = append(others, s)
		}
	}
	onRename := m.onRename
	m.mu.Unlock()

	_ = sess.mutateState(func(st *SessionState) error {
		st.Name = newName
		st.DisplayName = ""
		return nil
	})

	for _, s := range others {
		if wt := s.Worktree(); wt != nil && wt.LaunchedFrom == old {
			moved := *wt
			moved.LaunchedFrom = newName
			_ = s.SetWorktree(&moved)
		}
		s.renameHolders(old, newName)
	}
	for _, s := range append(others, sess) {
		s.renameStartedBy(old, newName)
	}
	if onRename != nil {
		onRename(sess, old)
	}

	if !m.practice {
		if st := sess.ResurrectionState(); st != nil {
			if err := SaveSessionForResurrection(st); err != nil {
				LogError("Resurrection save for renamed session %q failed: %v", newName, err)
			}
		}
		moveHistory(old, newName)
		RemoveResurrectionState(old)
	}
	m.rights.bump()
	return sess, nil
}

// GetOrCreateSession returns an existing session or creates a new one.
func (m *Manager) GetOrCreateSession(name string, cfg *SessionConfig, width, height int) (*Session, bool, error) {
	m.mu.RLock()
	session, exists := m.sessions[name]
	m.mu.RUnlock()

	if exists {
		return session, false, nil
	}

	session, err := m.CreateSession(name, cfg, width, height)
	if err != nil {
		return nil, false, err
	}

	return session, true, nil
}

// DeleteSession removes and stops a session.
func (m *Manager) DeleteSession(name string) error { return m.deleteSessionIf(name, "") }

func (m *Manager) deleteSessionIf(name, id string) error {
	m.mu.Lock()
	session, exists := m.sessions[name]
	if !exists {
		m.mu.Unlock()
		return errfmt.Errorf("session '%s' not found", name)
	}
	if id != "" && session.ID != id {
		m.mu.Unlock()
		return errAnotherSession
	}
	delete(m.sessions, name)
	delete(m.byID, session.ID)
	m.dropAliasesLocked(session.ID)
	onDelete := m.onDelete
	m.mu.Unlock()

	if onDelete != nil {
		onDelete(session)
	}
	m.rights.bump()

	session.discardHistory.Store(true)
	session.Stop()
	if !m.practice {
		RemoveResurrectionState(name)
	}
	return nil
}

func (m *Manager) orderedSessions() []*Session {
	ordered := m.AllSessions()
	ranks := make(map[*Session]int, len(ordered))
	for _, session := range ordered {
		ranks[session] = session.rank()
	}
	sort.Slice(ordered, func(i, j int) bool {
		ri, rj := ranks[ordered[i]], ranks[ordered[j]]
		if ri != rj {
			if ri == 0 || rj == 0 {
				return rj == 0
			}
			return ri < rj
		}
		if ordered[i].Created.Equal(ordered[j].Created) {
			return ordered[i].Name() < ordered[j].Name()
		}
		return ordered[i].Created.Before(ordered[j].Created)
	})
	return ordered
}

// ListSessions returns information about all sessions.
func (m *Manager) ListSessions() []SessionInfo {
	ordered := m.orderedSessions()
	infos := make([]SessionInfo, 0, len(ordered))
	for _, session := range ordered {
		infos = append(infos, session.Info())
	}
	return infos
}

// SessionNames returns the names of all live sessions in listing order without
// collecting per-pane summaries or reading process working directories.
func (m *Manager) SessionNames() []string {
	ordered := m.orderedSessions()
	names := make([]string, len(ordered))
	for i, session := range ordered {
		names[i] = session.Name()
	}
	return names
}

// HelloCounts returns the number of live sessions and working agent panes
// without collecting per-pane summaries or reading process working directories.
func (m *Manager) HelloCounts() (sessions, working int) {
	all := m.AllSessions()
	for _, s := range all {
		working += s.workingPaneCount()
	}
	return len(all), working
}

// AllSessions returns every live session. It backs the daemon's agent-state
// stall monitor, which needs the session objects themselves rather than the
// SessionInfo summaries ListSessions returns.
func (m *Manager) AllSessions() []*Session {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		out = append(out, s)
	}
	return out
}

// MostRecentSession returns the most recently active session, or nil when
// there is none. It is the session every command that leaves its session out
// acts on.
func (m *Manager) MostRecentSession() *Session {
	return mostRecentSession(m.AllSessions(), false)
}

// LastUsedSession returns the session the person used last, or nil when there
// is none. It is the one a bare attach lands on. A session the person never
// used ranks below every one they did, and sessions tied there are ranked as
// MostRecentSession ranks them.
func (m *Manager) LastUsedSession() *Session {
	return mostRecentSession(m.AllSessions(), true)
}

func mostRecentSession(sessions []*Session, byUse bool) *Session {
	var best *Session
	var bestUsed, bestActive time.Time
	for _, s := range sessions {
		var used time.Time
		if byUse {
			used = s.LastUsed()
		}
		active := s.LastActive()
		if best == nil || newerPick(used, bestUsed, active, bestActive, s, best) {
			best, bestUsed, bestActive = s, used, active
		}
	}
	return best
}

func newerPick(used, bestUsed, active, bestActive time.Time, s, best *Session) bool {
	switch {
	case !used.Equal(bestUsed):
		return used.After(bestUsed)
	case !active.Equal(bestActive):
		return active.After(bestActive)
	case !s.Created.Equal(best.Created):
		return s.Created.After(best.Created)
	}
	return s.Name() < best.Name()
}

// GetDefaultSession returns the session the person used last, creating one if
// none exist. The bool reports whether it created the session. It used to
// return the first session a range over the map gave, which Go randomises,
// so a bare attach landed on any session at all.
func (m *Manager) GetDefaultSession(cfg *SessionConfig, width, height int) (*Session, bool, error) {
	if session := m.LastUsedSession(); session != nil {
		return session, false, nil
	}

	name := m.GenerateSessionName()
	session, err := m.CreateSession(name, cfg, width, height)
	if err != nil {
		return nil, false, err
	}
	return session, true, nil
}

// Shutdown stops all sessions and cleans up.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	sessions := make([]*Session, 0, len(m.sessions))
	for _, s := range m.sessions {
		sessions = append(sessions, s)
	}
	m.sessions = make(map[string]*Session)
	m.byID = make(map[string]*Session)
	m.aliases = make(map[string]string)
	m.mu.Unlock()

	m.warm.Close()
	for _, session := range sessions {
		session.Stop()
	}
}

// GenerateSessionName generates a unique session name in session-N format.
func (m *Manager) GenerateSessionName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	for i := 0; ; i++ {
		name := fmt.Sprintf("session-%d", i)
		if _, exists := m.sessions[name]; !exists {
			return name
		}
	}
}

const (
	hostKittyGraphics = 1 << iota
	hostSixelGraphics
)

func (m *Manager) noteHostGraphics(kitty, sixel bool) {
	var bits uint32
	if kitty {
		bits |= hostKittyGraphics
	}
	if sixel {
		bits |= hostSixelGraphics
	}
	m.hostGraphicsBits.Store(bits)
}

func (m *Manager) hostGraphics() (kitty, sixel bool) {
	bits := m.hostGraphicsBits.Load()
	return bits&hostKittyGraphics != 0, bits&hostSixelGraphics != 0
}
