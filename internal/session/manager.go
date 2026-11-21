package session

import (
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
	"github.com/google/uuid"
)

// Manager manages all persistent sessions for a user.
// It handles session creation, lookup, and lifecycle management.
type Manager struct {
	mu       sync.RWMutex
	sessions map[string]*Session // Sessions by name
	byID     map[string]*Session // Sessions by ID (for quick lookup)
	// aliases maps a name a session was renamed from to that session's ID. A
	// pane started before a rename keeps TUIOS_SESSION set to the old name,
	// and a running process cannot be given a new environment, so a verb that
	// names the old session still reaches it through here. A live session of
	// that name always wins, and an alias goes when its session does.
	aliases map[string]string

	// Configuration
	// socketPath is the pinned socket, a string. Atomic: the daemon pins it
	// in Start while its goroutines may already read it.
	socketPath atomic.Value
	// scrollbackLines is stamped into every session made here, so each pane
	// keeps the history depth the daemon was configured with.
	scrollbackLines int
	// history is what sessions made from now on do with their panes' history
	// across a restart. Nil saves nothing. Guarded by mu.
	history *HistoryPolicy
	// inheritCwd is appearance.new_window_inherit_cwd, stamped into every
	// session this manager makes.
	inheritCwd bool
	// preferredShell is appearance.preferred_shell. Every session this manager
	// makes reads it at spawn time through PreferredShell, so a config reload
	// reaches the next pane of a session that already exists. It is atomic so
	// a spawn never needs m.mu.
	preferredShell atomic.Pointer[string]
	// shellIntegrationOff is [shell] integration = "off". The zero value is
	// the default, auto. Every session reads it through ShellIntegration.
	shellIntegrationOff atomic.Bool
	// shellLogin is [shell] login: a new pane's shell starts as a login
	// shell.
	shellLogin atomic.Bool
	// stayOnEmpty is workspaces.return_when_empty turned off. The zero value
	// is the default, on. Every session reads it through ReturnWhenEmpty.
	stayOnEmpty atomic.Bool
	// dragAndDrop is [panes] drag_and_drop. Every session reads it through
	// DragAndDrop. See dnd_registration.go.
	dragAndDrop atomic.Bool
	// programResume is daemon.resume_programs, read by every session
	// through SessionConfig.ProgramResume.
	programResume atomic.Bool
	// subagentFade is daemon.subagent_fade_seconds, stamped on every
	// session's config. Zero is the default.
	subagentFade time.Duration
	// saveEvery is daemon.save_seconds, stamped on every session's config.
	// Zero is resurrectionInterval.
	saveEvery time.Duration
	// sshAgentFollow is [daemon] ssh_agent = "follow": a new pane gets
	// SSH_AUTH_SOCK naming its session's agent link. See ssh_agent_follow.go.
	sshAgentFollow atomic.Bool
	// displayFollow is [daemon] display = "follow" on a daemon with no
	// display of its own. displaySource gives a new pane its session's
	// display. See display_follow.go.
	displayFollow atomic.Bool
	displaySource atomic.Pointer[func(sessionID string) []string]
	// hostGraphicsBits are the graphics of the daemon's most recent client,
	// for a session no client has attached to. See noteHostGraphics.
	hostGraphicsBits atomic.Uint32
	// cellSource gives a new pane its session's cell in pixels. See
	// Daemon.newPaneCellSize.
	cellSource atomic.Pointer[func(sessionID string) (w, h int, ok bool)]
	// herdrSocket is the herdr protocol socket the daemon listens on, "" when
	// it does not. herdrMode is [agents] herdr_protocol. Both are read at
	// spawn time through HerdrEnv. See herdr_compat.go.
	herdrSocket atomic.Pointer[string]
	herdrMode   atomic.Pointer[string]
	// herdrBin is HERDR_BIN_PATH, this tuios. See SetHerdrBin.
	herdrBin atomic.Pointer[string]
	// askpassBin is the tuios-askpass link, and askpassOff is [agents]
	// askpass turned off. See AskpassEnv.
	askpassBin atomic.Pointer[string]
	askpassOff atomic.Bool
	// askpassAgentsOn reports whether the agent features are on: the
	// prompts go to the Inbox, which is one. Nil counts as on.
	askpassAgentsOn atomic.Pointer[func() bool]
	// paneTokenKey signs the TUIOS_PANE_TOKEN every pane is started with. It
	// is picked at random for each manager and never leaves memory. See
	// pane_token.go.
	paneTokenKey []byte
	// grants holds what every local pane may do through tuios, and the
	// [agents.permissions] default. It is stamped into every session made
	// here. See pane_grants.go.
	grants *paneGrantTable
	// paneLife is held for reading while a pane starts or closes, and for
	// writing by a handoff. See SessionConfig.paneLife.
	paneLife sync.RWMutex

	// Lifecycle hooks (set by the daemon). onCreate fires after a session is
	// registered; onDelete fires after it is removed but before it is stopped.
	// Both run outside m.mu so a hook may safely call back into the manager.
	onCreate func(*Session)
	onDelete func(*Session)
	// onRename fires after a rename, outside m.mu, with the old name.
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
	return &Manager{
		sessions: make(map[string]*Session),
		byID:     make(map[string]*Session),
		aliases:  make(map[string]string),
		// The default matches config.DefaultSettings: a daemon nobody
		// configured still opens windows where the user is looking.
		inheritCwd:   true,
		paneTokenKey: newPaneTokenKey(),
		grants:       newPaneGrantTable(),
	}
}

// GetSocketPath and GetPidFilePath are defined in platform-specific files:
// - manager_unix.go for Unix/Linux/macOS
// - manager_windows.go for Windows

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

// DragAndDrop is what SetDragAndDrop last set, false when nothing did.
func (m *Manager) DragAndDrop() bool { return m.dragAndDrop.Load() }

// PreferredShell is what SetPreferredShell last set, or "".
func (m *Manager) PreferredShell() string {
	if p := m.preferredShell.Load(); p != nil {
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
	// On Windows the program cannot tell a person's ssh at a terminal from
	// an agent's, so a shell pane's ssh would ask in a dialog. It is off
	// there until that is solved.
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

// SetSocketPath pins the socket path. The daemon pins the one it listens on.
func (m *Manager) SetSocketPath(path string) {
	m.socketPath.Store(path)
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
	// Validated before the session exists, so a name that could never be saved
	// is refused rather than producing a session that runs and never persists.
	if err := ValidateSessionName(name); err != nil {
		return nil, err
	}

	m.mu.Lock()

	// Check if name already exists
	if name != "" {
		if _, exists := m.sessions[name]; exists {
			m.mu.Unlock()
			return nil, errfmt.Errorf("session '%s' already exists", name)
		}
	}

	// Stamp the daemon socket path so shells spawned in this session can find the
	// daemon (exported as TUIOS_SOCKET) without every caller having to know it.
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
	// Read directly, not through a helper: m.mu is already held here, and the
	// fields above are read the same way for the same reason.
	cfg.InheritCwd = m.inheritCwd
	if cfg.PreferredShell == nil {
		cfg.PreferredShell = m.PreferredShell
	}
	if cfg.PaneToken == nil {
		cfg.PaneToken = m.PaneToken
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
	cfg.paneLife = &m.paneLife

	// A restored id is kept only when it is a well-formed id no live session
	// holds. Anything else gets a new one, as before ids were saved.
	if cfg.restoreID != "" {
		if _, err := uuid.Parse(cfg.restoreID); err != nil || m.byID[cfg.restoreID] != nil {
			cfg.restoreID = ""
		}
	}

	// Create the session
	session, err := NewSession(name, cfg, width, height)
	if err != nil {
		m.mu.Unlock()
		return nil, err
	}

	// If no name was provided, one was auto-generated
	name = session.Name()

	// Register the session. A name that used to be an alias now names this
	// session, so the alias stops pointing at the one renamed away from it.
	m.sessions[name] = session
	delete(m.aliases, name)
	m.byID[session.ID] = session
	onCreate := m.onCreate
	m.mu.Unlock()

	// Fire the create hook outside the lock so it may install the event sink and
	// publish a session-created event without risking a manager re-entry deadlock.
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

// dropAliasesLocked forgets every old name of the session with this ID. The
// caller holds m.mu.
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
	if old == newName {
		return sess, nil
	}
	// Held from before the name changes until the state file has moved, so no
	// save of this session can land in between. See Session.persist. It is
	// taken before m.mu, never while m.mu is held, so a slow save of this
	// session never stalls every other lookup in the daemon.
	sess.persistMu.Lock()
	defer sess.persistMu.Unlock()

	// A saved session that is not running still owns its state file. Taking
	// its name would overwrite that file, and the saved session would be lost.
	if path, err := getResurrectionPath(newName); err != nil {
		return nil, err
	} else if _, err := os.Stat(path); err == nil && m.GetSession(newName) == nil {
		return nil, errfmt.Errorf("a saved session is named '%s'. Restore it with 'tuios resurrect %s', or pick another name", newName, newName)
	}

	m.mu.Lock()
	if m.sessions[old] != sess {
		// Renamed or killed while this call waited for the save.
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

	// Through mutateState, so every attached client gets the new name on the
	// same push as any other daemon-side change, and adopts it.
	_ = sess.mutateState(func(st *SessionState) error {
		st.Name = newName
		st.DisplayName = ""
		return nil
	})

	// Sessions a fan started from this one record it by name.
	for _, s := range others {
		if wt := s.Worktree(); wt != nil && wt.LaunchedFrom == old {
			moved := *wt
			moved.LaunchedFrom = newName
			_ = s.SetWorktree(&moved)
		}
	}
	// So do the panes a pane of this session started, in any session.
	for _, s := range append(others, sess) {
		s.renameStartedBy(old, newName)
	}

	// The new file is written before the old one goes, so a crash between
	// the two leaves the session saved under one name or both, never none.
	if st := sess.ResurrectionState(); st != nil {
		if err := SaveSessionForResurrection(st); err != nil {
			LogError("Resurrection save for renamed session %q failed: %v", newName, err)
		}
	}
	// Before the old state goes, which takes the old name's history with it.
	moveHistory(old, newName)
	RemoveResurrectionState(old)

	if onRename != nil {
		onRename(sess, old)
	}
	return sess, nil
}

// GetOrCreateSession returns an existing session or creates a new one.
func (m *Manager) GetOrCreateSession(name string, cfg *SessionConfig, width, height int) (*Session, bool, error) {
	// First try to get existing session
	m.mu.RLock()
	session, exists := m.sessions[name]
	m.mu.RUnlock()

	if exists {
		return session, false, nil
	}

	// Create new session
	session, err := m.CreateSession(name, cfg, width, height)
	if err != nil {
		return nil, false, err
	}

	return session, true, nil
}

// DeleteSession removes and stops a session.
func (m *Manager) DeleteSession(name string) error {
	m.mu.Lock()
	session, exists := m.sessions[name]
	if !exists {
		m.mu.Unlock()
		return errfmt.Errorf("session '%s' not found", name)
	}
	delete(m.sessions, name)
	delete(m.byID, session.ID)
	m.dropAliasesLocked(session.ID)
	onDelete := m.onDelete
	m.mu.Unlock()

	// Fire the delete hook outside the lock (publishes a session-closed event).
	if onDelete != nil {
		onDelete(session)
	}

	// Stop the session (outside lock to avoid deadlock). Stop performs a final
	// resurrection save, so remove the state file afterwards: an explicit kill
	// is a deliberate teardown and must not leave the session resurrectable.
	session.discardHistory.Store(true)
	session.Stop()
	RemoveResurrectionState(name)
	return nil
}

// ListSessions returns information about all sessions.
func (m *Manager) ListSessions() []SessionInfo {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Order the sessions themselves, not their Info snapshots: Info truncates
	// Created to whole seconds, so two sessions made in the same second tied and
	// took the map's random iteration order. The placed sessions come first,
	// by rank (set-session-order), then the rest on the full-precision
	// timestamp, with the name as a final tiebreak, so the list is stable
	// everywhere it is read (sidebar, switcher, palette) and is the same order
	// on every client.
	ordered := make([]*Session, 0, len(m.sessions))
	ranks := make(map[*Session]int, len(m.sessions))
	for _, session := range m.sessions {
		ordered = append(ordered, session)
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

	infos := make([]SessionInfo, 0, len(ordered))
	for _, session := range ordered {
		infos = append(infos, session.Info())
	}
	return infos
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

// mostRecentSession picks the session with the latest LastActive, or with
// byUse the latest LastUsed and then the latest LastActive. It compares the
// full-precision times: SessionInfo truncates them to whole seconds, so two
// sessions used in the same second tied and the pick fell to list order. A
// tie that remains goes to the newer session, then to the lower name, so the
// answer never depends on map order.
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

// newerPick reports whether s, used and active at the times given, ranks
// above best: the later use, then the later activity, then the newer
// session, then the lower name.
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

	// No sessions, create default with generated name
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

	// Stop all sessions (outside lock)
	for _, session := range sessions {
		session.Stop()
	}
}

// GenerateSessionName generates a unique session name in session-N format.
func (m *Manager) GenerateSessionName() string {
	m.mu.RLock()
	defer m.mu.RUnlock()

	// Find the lowest available number using "session-N" format
	for i := 0; ; i++ {
		name := fmt.Sprintf("session-%d", i)
		if _, exists := m.sessions[name]; !exists {
			return name
		}
	}
}

// Bits of Manager.hostGraphicsBits.
const (
	hostKittyGraphics = 1 << iota
	hostSixelGraphics
)

// noteHostGraphics records the graphics of the client that attached or
// reported them last, on any session. A session no client has attached to
// tells its new shells these (see Session.GraphicsCapabilities): a session
// an agent made with new --detach, or one a restore brought back, has no
// client of its own and told every shell TERM_PROGRAM=TUIOS.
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

// hostGraphics returns what noteHostGraphics last recorded.
func (m *Manager) hostGraphics() (kitty, sixel bool) {
	bits := m.hostGraphicsBits.Load()
	return bits&hostKittyGraphics != 0, bits&hostSixelGraphics != 0
}
