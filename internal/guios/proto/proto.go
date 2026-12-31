// Package proto is the wire protocol between kerod, the daemon that owns
// every session's pseudo-terminal, and its clients: the app and the kero
// CLI.
//
// A client connects to the daemon's Unix socket and sends one JSON line,
// a Hello. A control connection then exchanges JSON lines: requests,
// their responses, and, once subscribed, events. An attach connection
// streams one session's terminal as binary frames (see frame.go).
package proto

import (
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// Version changes whenever the protocol changes in a way the other side
// can't ignore: a client refuses a daemon of another version, which it
// offers to restart. A new optional field, which the other side leaves
// out or skips, doesn't change it.
const Version = 3

// Hello opens a connection.
type Hello struct {
	Kind    string `json:"kind"` // "control" or "attach"
	Version int    `json:"version"`
	// Attach only.
	Session string `json:"session,omitempty"`
	Cols    int    `json:"cols,omitempty"`
	Rows    int    `json:"rows,omitempty"`
	// Who connects, which `kero __bridge` adds to the Hello of a remote
	// client's stream, for `kero clients`: the SSH client's address, how it
	// came (ssh, wsl), and what the client said it is (MuxHello.Client).
	Peer   string `json:"peer,omitempty"`
	Via    string `json:"via,omitempty"`
	Client string `json:"client,omitempty"`
}

// Welcome answers a Hello.
type Welcome struct {
	Version int   `json:"version"`
	PID     int   `json:"pid"`
	Started int64 `json:"started"` // unix ms
	// App is the version of Kero that kerod runs (App.Version): after an
	// update it is the version before, until kerod restarts.
	App string `json:"app,omitempty"`
	// Build fingerprints the code kerod runs (build.Daemon): an update
	// that leaves it as it was needs no restart. An earlier kerod, or the
	// server build's, tells none.
	Build string `json:"build,omitempty"`
	Error string `json:"error,omitempty"`
	// Attach only: the size of the snapshot that follows.
	Cols int `json:"cols,omitempty"`
	Rows int `json:"rows,omitempty"`
}

// Request is a call on a control connection.
type Request struct {
	ID     int64  `json:"id"`
	Method string `json:"method"`
	Params any    `json:"params,omitempty"`
}

// Message is what the daemon writes on a control connection: a response
// (ID set) or an event (Event set).
type Message struct {
	ID     int64  `json:"id,omitempty"`
	Result any    `json:"result,omitempty"`
	Error  string `json:"error,omitempty"`

	Event string `json:"event,omitempty"` // "state", "notice", "daemon"
	State *State `json:"state,omitempty"`
	// Notice is a program's desktop notification, to show as it is.
	Notice *Notice `json:"notice,omitempty"`
	// Daemon is a tuios daemon event the agent cockpit reads, with Event
	// "daemon": an agent's state, the Inbox, a transcript, mail or a task
	// card changed.
	Daemon *DaemonEvent `json:"daemon,omitempty"`
}

// DaemonEvent is one event of the tuios daemon's subscribe stream.
type DaemonEvent struct {
	Type    string `json:"type"`
	Session string `json:"session,omitempty"`
	Window  string `json:"window,omitempty"`
	// Key and Value are an option-set's option path and value.
	Key   string `json:"key,omitempty"`
	Value string `json:"value,omitempty"`
	// TML is a tml-surface's change: a surface opened, its state or tree
	// changed, or it closed.
	TML *TMLChange `json:"tml,omitempty"`
	// PluginUI is a plugin-ui event's body: the native plugins that wait
	// for approval and their dock cells, or one notice of a plugin.
	PluginUI json.RawMessage `json:"plugin_ui,omitempty"`
}

// TMLChange is one change of a TML surface, as the daemon's tml-surface
// event says it. A view that holds Version - 1 applies Ops; any other reads
// the surface again.
type TMLChange struct {
	Surface    string          `json:"surface"`
	Version    uint64          `json:"version"`
	DocVersion uint64          `json:"doc_version"`
	Ops        json.RawMessage `json:"ops,omitempty"`
	Closed     bool            `json:"closed,omitempty"`
}

// Notice is a desktop notification a program in a session sent.
type Notice struct {
	Session string `json:"session"`
	// Pane is the pane whose program sent it.
	Pane  string `json:"pane,omitempty"`
	Title string `json:"title,omitempty"`
	Body  string `json:"body"`
}

// Status is what a session is doing, as the sidebar shows it.
type Status string

const (
	// Idle: at a prompt, or a program waiting quietly.
	Idle Status = "idle"
	// Working: a program is busy, as an agent thinking or a build.
	Working Status = "working"
	// Waiting: a program needs the user: it asked a question, rang the
	// bell or posted a notification.
	Waiting Status = "waiting"
	// Failed: a program reported it failed and stopped (OSC 7501 error),
	// until the user looks or types.
	Failed Status = "error"
	// Exited: the session's shell ended.
	Exited Status = "exited"
)

// Record is a program's report of its status, as OSC 7501 (program
// status) sends it: one per id, the root's id "".
type Record struct {
	ID    string `json:"id,omitempty"`
	State string `json:"state"`          // idle, working, done, blocked, error
	Kind  string `json:"kind,omitempty"` // blocked: permission, question, auth
	// Progress is 0–100, or -1 when unknown.
	Progress int    `json:"progress"`
	App      string `json:"app,omitempty"`
	Title    string `json:"title,omitempty"`
	Msg      string `json:"msg,omitempty"`
	Updated  int64  `json:"updated"`
}

// State is everything the daemon knows, which it sends whole on every
// change: there are tens of sessions, not thousands.
type State struct {
	Projects []Project `json:"projects"`
	Sessions []Session `json:"sessions"`
	// Viewed is the session a client shows in a focused window.
	Viewed  string `json:"viewed,omitempty"`
	Started int64  `json:"started"` // unix ms, the daemon's start
	// Conversations counts the changes to the conversations kerod
	// remembers that show in the sidebar, for the app to ask for them
	// anew (the conversations method) rather than have them in every
	// state.
	Conversations uint64 `json:"conversations,omitempty"`
}

// Project groups sessions, usually those of one repository.
type Project struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Dir  string `json:"dir,omitempty"`
}

// Pane is a terminal the daemon keeps running: a shell in a
// pseudo-terminal, one of a session's; or, with a URL, a browser, which
// the app shows and the daemon only keeps the place and page of.
type Pane struct {
	ID    string `json:"id"`
	Title string `json:"title,omitempty"` // set by the program (OSC 0/2), or the page
	// URL is the page a browser pane shows, as the app last told: set,
	// the pane runs no shell.
	URL string `json:"url,omitempty"`
	// Surface is the TML surface a pane of kind tml draws, which the app
	// draws with its own widgets (cmd/guios/tml_view.go). Empty for any
	// other pane.
	Surface string `json:"surface,omitempty"`
	// ScratchName names the scratch group a pane of Session.Scratch is
	// in: config.DefaultScratchName for the built-in one, or a command
	// entry's name. Empty for any other pane.
	ScratchName string `json:"scratch_name,omitempty"`
	// PopupWidth and PopupHeight are a popup's size, as cells or a share
	// such as "80%". Empty for any pane not in Session.Popups.
	PopupWidth  string `json:"popup_width,omitempty"`
	PopupHeight string `json:"popup_height,omitempty"`
	Dir         string `json:"dir,omitempty"` // the shell's working directory
	// Host is the linked machine a pane of this machine's session runs its
	// program on (tuios new-window --host), "" for this machine.
	Host    string   `json:"host,omitempty"`
	Command []string `json:"command,omitempty"`
	// Process is the foreground program, "" while the shell is. A pane
	// named by the person or its program has that name here too, for its
	// label: Running tells whether a program runs.
	Process string `json:"process,omitempty"`
	// Running says a program other than the shell runs in the foreground,
	// one that a close of the pane ends.
	Running bool `json:"running,omitempty"`
	// ProcessDir is the foreground program's working directory, as a
	// worktree a coding agent went into, while it is not the shell's.
	ProcessDir string `json:"processDir,omitempty"`
	// Agent names the coding agent running in the foreground, when known.
	Agent string `json:"agent,omitempty"`
	// Named says the pane's title is a name given to the pane (set-window
	// --name, or start-agent's name), not one its program set.
	Named bool `json:"named,omitempty"`
	// Runtime names the interpreter of a foreground script, as "node",
	// when Process is the script's name.
	Runtime string `json:"runtime,omitempty"`
	// Shell is the name of the pane's shell, as "fish".
	Shell string `json:"shell,omitempty"`
	// LastCommand is the last command run in the pane when idle at its prompt.
	LastCommand string `json:"lastCommand,omitempty"`
	// Stack names the stack the pane is in, and StackIndex its place there:
	// panes that share one tile, one open and the others title rows.
	Stack      string `json:"stack,omitempty"`
	StackIndex int    `json:"stackIndex,omitempty"`
	// Workspace is the tuios workspace the pane is on, set for the panes
	// of Session.Others.
	Workspace int `json:"workspace,omitempty"`

	Status Status `json:"status"`
	// Unread: something happened that the user has not seen: the work
	// ended, the program asked something, or the shell exited.
	Unread bool `json:"unread,omitempty"`
	// Message is the last notification's text, while Waiting, or what a
	// program reported with its status.
	Message string `json:"message,omitempty"`
	// Kind is what a program waits for (OSC 7501): permission, question
	// or auth.
	Kind string `json:"kind,omitempty"`
	// AgentState is the agent state the daemon shows for the pane, in its
	// wire spelling ("unknown" for a silent one), AgentReason why it is not
	// the state the agent gave ("silent"), and AgentAt when the agent last
	// set it (unix ns). The agents view's rows take them from each state, so
	// that the list is never older than the rail.
	AgentState  string `json:"agentState,omitempty"`
	AgentReason string `json:"agentReason,omitempty"`
	AgentAt     int64  `json:"agentAt,omitempty"`
	// Progress is a program's progress, 0–100, or -1 when unknown.
	Progress int `json:"progress"`
	// Records are the status reports of the programs (OSC 7501), when
	// they sent some, by id.
	Records []Record `json:"records,omitempty"`
	// Since is when the status last changed (unix ms).
	Since int64 `json:"since"`
	// Activity is when the program last wrote (unix ms).
	Activity int64 `json:"activity"`
	Created  int64 `json:"created"`
	ExitCode int   `json:"exitCode,omitempty"`
	// CommandExit is the exit status of the command the pane started
	// with, once it ended and the pane went on with its shell.
	CommandExit *int `json:"commandExit,omitempty"`
	// AgentSession is the coding agent's own session, as its hook told
	// (kero hook), while the agent runs: what a restore resumes.
	AgentSession *AgentSession `json:"agentSession,omitempty"`
	// Restored: the daemon restarted (as after a reboot) and this pane's
	// shell was started again in its directory, under its old scrollback.
	Restored bool `json:"restored,omitempty"`
	Cols     int  `json:"cols"`
	Rows     int  `json:"rows"`
	PID      int  `json:"pid,omitempty"`
	// Git is the git worktree the pane works in (WorkDir), nil for none,
	// or while the configuration's git-status is off.
	Git *GitInfo `json:"git,omitempty"`
	// Turn is where the pane's agent last started working: a snapshot of
	// its worktree, which its changes since are of.
	Turn *Turn `json:"turn,omitempty"`
}

// GitInfo is a git worktree's branch and changes, as kerod last found
// them. kerod replaces it whole, never changing one it sent.
type GitInfo struct {
	Root     string `json:"root"`             // the worktree's top level
	Branch   string `json:"branch,omitempty"` // "" when detached
	Head     string `json:"head,omitempty"`   // the commit, "" before the first
	Upstream string `json:"upstream,omitempty"`
	Ahead    int    `json:"ahead,omitempty"`
	Behind   int    `json:"behind,omitempty"`
	// Default is the repository's default branch: origin's HEAD, else
	// main or master.
	Default string `json:"default,omitempty"`
	// Files changed since HEAD, untracked ones too, and the lines they
	// add and remove.
	Files   int `json:"files,omitempty"`
	Added   int `json:"added,omitempty"`
	Removed int `json:"removed,omitempty"`
	// State is an operation in progress: merge, rebase, cherry-pick or
	// revert.
	State string `json:"state,omitempty"`
}

// Turn is a snapshot of a worktree, as an agent's turn started from it.
type Turn struct {
	Tree string `json:"tree"` // the tree's id
	Root string `json:"root"` // the worktree's
	At   int64  `json:"at"`   // unix ms
}

// AgentSession is a coding agent's session: Claude Code's or Codex's,
// by its id.
type AgentSession struct {
	Agent string `json:"agent"` // "claude", "codex", "pi" or "opencode"
	ID    string `json:"id"`
}

// Conversation is a coding agent's conversation that ran in one of
// kerod's panes, as kerod remembers it after the pane is gone, to resume
// (kero history, kero resume).
type Conversation struct {
	Agent string `json:"agent"` // as AgentSession's
	ID    string `json:"id"`
	Dir   string `json:"dir,omitempty"` // where the agent worked
	// Project is the project of the session it ran in, Name that
	// session's name, the user's or an agent's, and Title what the
	// agent titled the conversation.
	Project string `json:"project,omitempty"`
	Name    string `json:"name,omitempty"`
	Title   string `json:"title,omitempty"`
	Started int64  `json:"started"` // unix ms
	Updated int64  `json:"updated"` // when it last ran
	// Session and Pane run it now; "" when none does.
	Session string `json:"session,omitempty"`
	Pane    string `json:"pane,omitempty"`
	// Archived: the user moved it to the sidebar's Archived, until it
	// runs again.
	Archived bool `json:"archived,omitempty"`
}

// Label is what to call a conversation: its session's name, else its
// title, else its directory's name.
func (c *Conversation) Label() string {
	switch {
	case c.Name != "":
		return c.Name
	case c.Title != "":
		return c.Title
	case c.Dir != "":
		return DirName(c.Dir)
	}
	return c.Agent
}

// AgentNames are the coding agents' names as they show them.
var AgentNames = map[string]string{"claude": "Claude Code", "codex": "Codex", "pi": "Pi", "opencode": "OpenCode"}

// Session is a row of the sidebar: one task, with its terminals, its
// panes, side by side. Its Pane fields are those of its lead pane, the
// one that most needs the user (see Lead), so that a session reads as one.
type Session struct {
	Pane
	ID      string `json:"id"` // the session's, not the lead pane's
	Project string `json:"project"`
	Name    string `json:"name,omitempty"` // set by the user, or an agent
	// Accent is the session's color as the daemon records it: a terminal
	// color name or a #rrggbb literal, "" for none.
	Accent string `json:"accent,omitempty"`
	// AgentNamed tells a Name an agent gave, for its conversation: the
	// next conversation in the session's first pane names it anew.
	AgentNamed bool `json:"agentNamed,omitempty"`
	// Panes are the session's terminals; Layout arranges them, nil for
	// the first alone.
	Panes  []Pane  `json:"panes"`
	Layout *Layout `json:"layout,omitempty"`
	// Lead is the pane the session's status comes from; Focus the pane
	// the user was in last; Zoomed the pane that fills the session, or "".
	Lead   string `json:"lead,omitempty"`
	Focus  string `json:"focus,omitempty"`
	Zoomed string `json:"zoomed,omitempty"`
	// Worktree is the linked git worktree kero made for the session to
	// work in, nil for none.
	Worktree *Worktree `json:"worktree,omitempty"`
	// Checkout is the git checkout the session's folder is in, as the
	// daemon groups sessions by (tuios ls --json's worktree), nil outside
	// git or from a daemon that does not say.
	Checkout *Checkout `json:"checkout,omitempty"`
	// Workspace is the tuios workspace the session shows (1 to 9), whose
	// panes Panes are; Workspaces are those that hold panes, and the shown
	// one, in the session's order.
	Workspace  int         `json:"workspace,omitempty"`
	Workspaces []Workspace `json:"workspaces,omitempty"`
	// Others are the session's panes on its other workspaces, which the
	// command palette goes to.
	Others []Pane `json:"others,omitempty"`
	// Minimized are the shown workspace's minimized panes, in the order they
	// were minimized, oldest first: the TUI dock's order, which its restore
	// digits count in.
	Minimized []Pane `json:"minimized,omitempty"`
	// Stacked are the shown workspace's panes that are title rows of a
	// stack: hidden in the tile of the stack's open member (Pane.Stack).
	Stacked []Pane `json:"stacked,omitempty"`
	// Scratch are the panes of the session's scratch terminals: the TUI's
	// toggle_scratch group and the groups command entries open, each on a
	// scratch workspace, in no list, shown over the panes as the scratch
	// dropdown while the focus is on one.
	Scratch []Pane `json:"scratch,omitempty"`
	// Box is the scratch terminal on the screen, nil while all are hidden. It
	// is a small session of its own: its Name is the scratch name, its
	// Workspace the scratch workspace, and its panes have their own layout,
	// focus and zoom. While it shows, Focus of the session under it is the
	// pane that takes the keyboard when the box hides.
	Box *Session `json:"box,omitempty"`
	// Popups are the shown workspace's popups (tuios popup, tml show
	// --popup), oldest first, drawn over the panes at their size.
	Popups []Pane `json:"popups,omitempty"`
	// RailPane is the session's rail pane, the program the TUI's rail shows
	// as its pane section (appearance.sidebar.pane), and RailKey the command
	// line that keys it: a client that wants another line gets another pane.
	RailPane *Pane  `json:"railPane,omitempty"`
	RailKey  string `json:"railKey,omitempty"`
	// TUI tells that a tuios TUI client shows the session, which runs the
	// keymap actions only a TUI has.
	TUI bool `json:"tui,omitempty"`
	// LayoutMode is the shown workspace's layout: "bsp", "master-stack",
	// "scrolling" or "floating". Layout is the split tree of bsp; Arrange
	// places the panes of the others by rectangles, and the panes that
	// float over any layout.
	LayoutMode string   `json:"layoutMode,omitempty"`
	Arrange    *Arrange `json:"arrange,omitempty"`
}

// Arrange is the layout engine's ArrangeView (internal/session/arrange_types.go).
type Arrange = session.ArrangeView

// MasterLine is the layout engine's MasterLine (internal/session/arrange_types.go).
type MasterLine = session.MasterLine

// Rect is the layout engine's ArrangeRect (internal/session/arrange_types.go).
type Rect = session.ArrangeRect

// GridParams is the app's pane area in cells: the box the client lays
// panes out in while no TUI shows the session.
type GridParams struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
	// BoxCols and BoxRows are the inside of the scratch box, 0 while no box
	// is on the screen.
	BoxCols int `json:"boxCols,omitempty"`
	BoxRows int `json:"boxRows,omitempty"`
}

// BoxID is the id of the scratch box on workspace ws of the session id.
func BoxID(id string, ws int) string { return id + "#" + strconv.Itoa(ws) }

// BoxOwner is the id of the session under the scratch box id, or id when it
// is no box.
func BoxOwner(id string) string {
	owner, _, _ := strings.Cut(id, "#")
	return owner
}

// ArrangeResult is the layout engine's ArrangeResult (internal/session/arrange_types.go).
type ArrangeResult = session.ArrangeResult

// ArrangeParams is the layout engine's ArrangeParams (internal/session/arrange_types.go).
type ArrangeParams = session.ArrangeParams

// Workspace is one of a tuios session's workspaces: its number, its name
// when it has one, how many panes it holds, its pane layout map, and the
// most urgent status of its panes.
type Workspace struct {
	N     int    `json:"n"`
	Name  string `json:"name,omitempty"`
	Panes int    `json:"panes"`
	// Minimized counts the workspace's minimized panes, among Panes.
	Minimized int      `json:"minimized,omitempty"`
	Status    Status   `json:"status,omitempty"`
	Unread    bool     `json:"unread,omitempty"`
	Layout    *Layout  `json:"layout,omitempty"`
	PaneIDs   []string `json:"paneIds,omitempty"`
	Focus     string   `json:"focus,omitempty"`
	// PaneStatus is the status of each pane, the minimized ones too.
	PaneStatus map[string]Status `json:"paneStatus,omitempty"`
}

// SameWorkspace reports whether two workspace records describe the same
// state and layout map.
func SameWorkspace(a, b Workspace) bool {
	if a.N != b.N || a.Name != b.Name || a.Panes != b.Panes ||
		a.Minimized != b.Minimized || a.Status != b.Status ||
		a.Unread != b.Unread || a.Focus != b.Focus {
		return false
	}
	if len(a.PaneIDs) != len(b.PaneIDs) || len(a.PaneStatus) != len(b.PaneStatus) {
		return false
	}
	for i := range a.PaneIDs {
		if a.PaneIDs[i] != b.PaneIDs[i] {
			return false
		}
	}
	for k, v := range a.PaneStatus {
		if b.PaneStatus[k] != v {
			return false
		}
	}
	return sameLayoutTree(a.Layout, b.Layout)
}

// SameWorkspaces reports whether two workspace slices hold the same records.
func SameWorkspaces(a, b []Workspace) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !SameWorkspace(a[i], b[i]) {
			return false
		}
	}
	return true
}

func sameLayoutTree(a, b *Layout) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Pane != b.Pane || a.Row != b.Row || a.Ratio != b.Ratio {
		return false
	}
	return sameLayoutTree(a.A, b.A) && sameLayoutTree(a.B, b.B)
}

// WorkspaceParams shows a session's workspace, or with Pane moves that
// pane to it.
type WorkspaceParams struct {
	Follow    bool   `json:"follow,omitempty"`
	Session   string `json:"session"`
	Pane      string `json:"pane,omitempty"`
	Workspace int    `json:"workspace"`
}

// VerbParams calls one of the tuios daemon's verbs with Args, on the
// session Session names (an id) when it is set. The result comes back as
// the verb's JSON.
type VerbParams struct {
	Verb    string         `json:"verb"`
	Session string         `json:"session,omitempty"`
	Args    map[string]any `json:"args,omitempty"`
}

// NameWorkspaceParams names one of a session's workspaces; an empty Name
// clears it.
type NameWorkspaceParams struct {
	Session   string `json:"session"`
	Workspace int    `json:"workspace"`
	Name      string `json:"name"`
}

// NoteParams sets a session's note, or a pane's with Pane; an empty Note
// clears it.
type NoteParams struct {
	Session string `json:"session"`
	Pane    string `json:"pane,omitempty"`
	Note    string `json:"note"`
}

// CommandParams runs a tuios keymap action, as `tuios run-command` does,
// in a session.
type CommandParams struct {
	Session string `json:"session"`
	Command string `json:"command"`
}

// Worktree is a linked git worktree kero made for a session: Path checks
// out Branch, which started from Base, in the repository whose main
// checkout is Main.
type Worktree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	Base   string `json:"base,omitempty"`
	Main   string `json:"main"`
}

// Checkout is a session's git checkout: its repository's name and main
// checkout, its branch, its own root, and whether it is a linked worktree
// (a checkout of the repository made apart from its main one).
type Checkout struct {
	Repo     string `json:"repo"`
	RepoRoot string `json:"repoRoot"`
	Branch   string `json:"branch"`
	Path     string `json:"path"`
	Linked   bool   `json:"linked,omitempty"`
	// Locked says git worktree lock holds the checkout, and LockStale that no
	// live process holds the lock.
	Locked    bool `json:"locked,omitempty"`
	LockStale bool `json:"lockStale,omitempty"`
}

// Losses writes what removing the worktree would lose, in English, as
// "3 files changed"; "" for nothing. Its branch stays unless merged, and
// keeps its commits.
func (wc *WorktreeCheck) Losses() string {
	switch {
	case wc.Files == 1:
		return "1 file changed"
	case wc.Files > 1:
		return fmt.Sprintf("%d files changed", wc.Files)
	}
	return ""
}

// PaneByID returns a pane of the session, or nil.
func (s *Session) PaneByID(id string) *Pane {
	for i := range s.Panes {
		if s.Panes[i].ID == id {
			return &s.Panes[i]
		}
	}
	return nil
}

// FocusPane returns the pane the user was in last, else the first, else
// nil: the workspace a tuios session shows can hold no pane.
func (s *Session) FocusPane() *Pane {
	if p := s.PaneByID(s.Focus); p != nil {
		return p
	}
	if len(s.Panes) > 0 {
		return &s.Panes[0]
	}
	return nil
}

// WorkDir is where a new pane or session beside this one should start: the
// focused pane's directory, else the session's own. A tuios session shows
// one workspace, which can hold no pane at all.
func (s *Session) WorkDir() string {
	if p := s.FocusPane(); p != nil {
		return p.WorkDir()
	}
	return s.Pane.WorkDir()
}

// WorktreeDir returns the selected folder only when the daemon hosts the pane.
func (s *Session) WorktreeDir() string {
	p := s.FocusPane()
	if p == nil || p.Host != "" {
		return ""
	}
	return p.WorkDir()
}

func urgency(p *Pane) int {
	switch {
	case p.Status == Waiting:
		return 5
	case p.Status == Failed:
		return 4
	case p.Status == Exited && p.Unread:
		return 3
	case p.Unread:
		return 2
	case p.Status == Working:
		return 1
	}
	return 0
}

// Lead returns the pane a session's status comes from: the one that most
// needs the user, the focused one among equals.
func Lead(panes []Pane, focus string) int {
	best := -1
	for i := range panes {
		if best < 0 || urgency(&panes[i]) > urgency(&panes[best]) ||
			urgency(&panes[i]) == urgency(&panes[best]) && panes[i].ID == focus {
			best = i
		}
	}
	return best
}

// IsShellName reports whether name is a bare login or interactive shell.
func IsShellName(name string) bool {
	s := strings.ToLower(strings.TrimPrefix(strings.TrimSpace(name), "-"))
	if i := strings.LastIndexAny(s, `/\`); i >= 0 {
		s = s[i+1:]
	}
	switch s {
	case "sh", "bash", "zsh", "fish", "dash", "ksh", "tcsh", "csh", "nu", "pwsh", "cmd", "login":
		return true
	}
	return false
}

// HarnessDisplayName returns the human-facing name of a coding agent harness.
func HarnessDisplayName(harness string) string {
	h := strings.TrimSpace(harness)
	switch strings.ToLower(h) {
	case "claude", "claude-code":
		return "Claude Code"
	case "codex":
		return "Codex"
	case "gemini", "gemini-cli":
		return "Gemini"
	case "opencode":
		return "OpenCode"
	case "pi":
		return "Pi"
	case "amp":
		return "Amp"
	case "cursor", "cursor-agent":
		return "Cursor"
	case "copilot":
		return "Copilot"
	case "qwen":
		return "Qwen"
	case "kimi":
		return "Kimi"
	case "cline":
		return "Cline"
	case "":
		return "Agent"
	}
	if n, ok := AgentNames[strings.ToLower(h)]; ok {
		return n
	}
	return strings.ToUpper(h[:1]) + h[1:]
}

// AgentDisplayName returns the name shown for an agent across lists, boards,
// pane headers, review footers, and notices. When name is empty or looks like
// a raw terminal title, shell name, or path, it formats "<Kind> in <folder>".
func AgentDisplayName(name, harness, cwd string) string {
	t := CleanTitle(name)
	if t != "" && !looksLikePath(t) && !strings.HasPrefix(t, "Terminal ") && !IsShellName(t) {
		return t
	}
	kind := HarnessDisplayName(harness)
	dir := strings.TrimSpace(cwd)
	if dir == "" && strings.Contains(t, "@") {
		if _, after, ok := strings.Cut(t, ":"); ok {
			dir = strings.TrimSpace(after)
		}
	}
	folder := ""
	if dir != "" {
		if dir == Home() || dir == "~" {
			folder = "~"
		} else {
			folder = DirName(dir)
		}
	}
	if folder != "" {
		return kind + " in " + folder
	}
	return kind
}

// ShortCommand reduces a shell command line to a short label (such as
// "go test" or "log_stream.sh") for pane headers and sidebar rows.
func ShortCommand(cmdline string) string {
	s := strings.TrimSpace(cmdline)
	if s == "" {
		return ""
	}
	parts := strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == '|' || r == '&' })
	for _, seg := range parts {
		fields := strings.Fields(seg)
		for len(fields) > 0 && strings.Contains(fields[0], "=") && !strings.HasPrefix(fields[0], "=") {
			fields = fields[1:]
		}
		if len(fields) == 0 {
			continue
		}
		exe := DirName(fields[0])
		low := strings.ToLower(exe)
		if low == "clear" || low == "cd" || low == "export" || low == "true" || low == "false" || IsShellName(exe) {
			continue
		}
		if low == "echo" || low == "printf" {
			if len(parts) > 1 {
				continue
			}
		}
		if len(fields) > 1 && !strings.HasPrefix(fields[1], "-") && !strings.ContainsAny(fields[1], "/\\.") {
			switch low {
			case "go", "git", "npm", "pnpm", "yarn", "cargo", "docker", "kubectl", "just", "make", "tuios", "gh", "nix":
				return exe + " " + fields[1]
			}
		}
		return exe
	}
	return ""
}

// PaneName is the name to show for a pane: its explicit name, an agent's kind
// and folder, the running program, the last command, or its folder.
func (p *Pane) PaneName() string {
	if p.Browser() {
		if t := strings.TrimSpace(p.Title); t != "" {
			return t
		}
		if p.URL == BlankURL {
			return "browser"
		}
		return URLHost(p.URL)
	}
	if p.Named {
		if t := strings.TrimSpace(p.Title); t != "" {
			return t
		}
	}
	isAgent := p.Agent != "" || p.AgentState == "needs_input" || p.AgentState == "working" || p.AgentState == "errored"
	if isAgent {
		return AgentDisplayName(p.Title, p.Agent, p.WorkDir())
	}
	if p.Process != "" && !IsShellName(p.Process) {
		if t := CleanTitle(p.Title); t != "" && !looksLikePath(t) && !p.defaultTitle(t) && !IsShellName(t) {
			return t
		}
		return p.Process
	}
	if cmd := ShortCommand(p.LastCommand); cmd != "" {
		return cmd
	}
	if t := CleanTitle(p.Title); t != "" && !looksLikePath(t) && !p.defaultTitle(t) && !IsShellName(t) {
		return t
	}
	if d := p.WorkDir(); d != "" {
		if d == Home() {
			return "~"
		}
		return DirName(d)
	}
	if p.Shell != "" {
		return p.Shell
	}
	return "shell"
}

func (p *Pane) defaultTitle(t string) bool {
	return len(p.ID) >= 8 && t == "Terminal "+p.ID[:8]
}

// Browser reports whether the pane is a browser's, not a terminal's.
func (p *Pane) Browser() bool { return p.URL != "" }

// PasteDialect is the quoting of a path that is pasted in the pane, which runs
// on goos. Off Windows it names no shell: the shell at the prompt can be another
// one than the session's, and Process can be a name that a person or a program
// gave the pane. A running agent counts, because no shell reads its prompt.
func (p *Pane) PasteDialect(goos string) pastequote.Dialect {
	if p.Host != "" {
		goos = ""
	}
	t := pastequote.Target{GOOS: goos, Dir: p.Dir}
	running := pastequote.DialectOf(p.Process)
	if p.Running && p.Agent != "" && (running == pastequote.Agent || running == pastequote.Unknown) {
		return pastequote.Agent
	}
	switch {
	case t.Dialect() != pastequote.Windows:
	case p.Running:
		t.Program = p.Process
	default:
		t.Program = p.Shell
	}
	return t.Dialect()
}

// WorkDir is where the pane works: the foreground program's directory,
// else the shell's.
func (p *Pane) WorkDir() string {
	if p.ProcessDir != "" {
		return p.ProcessDir
	}
	return p.Dir
}

// What names a session the user or an agent didn't (settings'
// session-name): the folder of which pane.
const (
	// NameFocused: the pane the user is in, else the lead.
	NameFocused = "focused"
	NameLead    = "lead"   // the pane that most needs the user
	NameFolder  = "folder" // the first pane
)

// DisplayName is the name to show for a session: the user's or an agent's,
// else its folder's name; from, one of the Name constants, picks the pane
// the folder comes from. A program's title or name never names a session
// (QA-071): it shows in the session's detail line, and a title that
// changes as a program runs (an editor's file) would rename the session
// under the person.
func (s *Session) DisplayName(from string) string {
	if s.Name != "" {
		return s.Name
	}
	p := &s.Pane
	switch from {
	case NameFolder:
		if len(s.Panes) > 0 {
			p = &s.Panes[0]
		}
	case NameLead:
	default:
		if f := s.FocusPane(); f != nil {
			p = f
		}
	}
	if p.Browser() && !s.hasTerminal() {
		return p.PaneName()
	}
	if p.Dir != "" {
		if p.Dir == Home() {
			return "~"
		}
		return DirName(p.Dir)
	}
	return "shell"
}

func (s *Session) hasTerminal() bool {
	for i := range s.Panes {
		if !s.Panes[i].Browser() {
			return true
		}
	}
	return false
}

// CleanTitle strips the status glyphs agents put before their titles:
// spinners (braille, stars) and bullets.
func CleanTitle(t string) string {
	t = strings.TrimSpace(t)
	for {
		r, size := firstRune(t)
		if size == 0 || !isTitleGlyph(r) {
			break
		}
		t = strings.TrimSpace(t[size:])
	}
	return t
}

func firstRune(s string) (rune, int) {
	for _, r := range s {
		return r, len(string(r))
	}
	return 0, 0
}

func isTitleGlyph(r rune) bool {
	switch {
	case r >= 0x2800 && r <= 0x28FF:
		return true
	case r >= 0x2700 && r <= 0x27BF:
		return true
	case r >= 0x25A0 && r <= 0x25FF:
		return true
	case r >= 0x2600 && r <= 0x26FF:
		return true
	case strings.ContainsRune("·•*✦✧⏺⏵>»", r):
		return true
	}
	return false
}

// DirName is a directory's last element, whichever system's it is: the
// app shows a Windows host's C:\src\kero as kero on a Mac, where
// filepath.Base doesn't split at a backslash.
func DirName(dir string) string {
	t := strings.TrimRight(dir, `/\`)
	if i := strings.LastIndexAny(t, `/\`); i >= 0 && i < len(t)-1 && !strings.HasSuffix(t, ":") {
		return t[i+1:]
	}
	if t != "" && !strings.HasSuffix(t, ":") {
		return t
	}
	return dir
}

func looksLikePath(t string) bool {
	return strings.HasPrefix(t, "/") || strings.HasPrefix(t, "~") || strings.Contains(t, "@") && strings.Contains(t, ":") ||
		windowsPath(t) || consoleTitle(t)
}

func windowsPath(t string) bool {
	return len(t) > 2 && t[1] == ':' && (t[2] == '\\' || t[2] == '/')
}

func consoleTitle(t string) bool {
	i := strings.Index(t, `:\`)
	if i < 1 || !windowsPath(t[i-1:]) {
		return false
	}
	if prefix := strings.TrimSpace(t[:i-1]); prefix != "" && !strings.HasSuffix(prefix, ":") {
		return false
	}
	exe, _, _ := strings.Cut(t[i-1:], " - ")
	return strings.HasSuffix(strings.ToLower(exe), ".exe")
}

// ShortDir writes a directory with ~ for the home directory.
func ShortDir(dir string) string {
	home := Home()
	if home != "" && Within(dir, home) {
		return "~" + dir[len(home):]
	}
	return dir
}

// Within reports whether path is dir or in it. Windows' paths are of any
// case.
func Within(path, dir string) bool {
	if len(path) < len(dir) || dir == "" {
		return false
	}
	head := path[:len(dir)]
	if runtime.GOOS == "windows" {
		if !strings.EqualFold(head, dir) {
			return false
		}
	} else if head != dir {
		return false
	}
	rest := path[len(dir):]
	return rest == "" || os.IsPathSeparator(rest[0]) || os.IsPathSeparator(dir[len(dir)-1])
}

// Home returns the user's home directory.
func Home() string {
	h, _ := os.UserHomeDir()
	return h
}

// IsDev reports whether this is a development build. The default reads
// MYGO_ENV. An app sets it to its UI toolkit's check, which also knows about
// production builds, before it reads Name, Dir or the listen port.
var IsDev = func() bool { return os.Getenv("MYGO_ENV") != "production" }

// Name names kero's directories: "kero", or "kero-dev" for a development
// build, so that it runs a daemon, sessions and settings of its own beside
// the installed Kero.
func Name() string {
	if IsDev() {
		return "guios-dev"
	}
	return "guios"
}

// Dir returns the guios directory: $GUIOS_HOME, else the user config
// directory (~/Library/Application Support on macOS, ~/.config on Linux,
// %AppData% on Windows) joined with Name. The app, the daemon and the CLI of
// a build share it.
func Dir() string {
	if d := os.Getenv("GUIOS_HOME"); d != "" {
		return d
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = filepath.Join(Home(), ".config")
	}
	return filepath.Join(base, Name())
}

// Params of the control methods.
type (
	CreateParams struct {
		// Split, a session or a pane, makes a pane beside that pane (the
		// session's focused one) instead of a session; Direction is
		// where: right (the default), down, left or up, and Ratio the
		// share of the new pane, 0.5 when zero.
		Split     string  `json:"split,omitempty"`
		Direction string  `json:"direction,omitempty"`
		Ratio     float64 `json:"ratio,omitempty"`

		Project string   `json:"project,omitempty"` // id or name; "" the first
		Name    string   `json:"name,omitempty"`
		Dir     string   `json:"dir,omitempty"` // "" the project's, else home
		Command []string `json:"command,omitempty"`
		Env     []string `json:"env,omitempty"`
		// URL makes a browser pane showing it, instead of a shell.
		URL   string `json:"url,omitempty"`
		After string `json:"after,omitempty"` // put it after this session
		Cols  int    `json:"cols,omitempty"`
		Rows  int    `json:"rows,omitempty"`
		// Worktree starts the session in a linked git worktree of its own
		// of Dir's repository, on a new branch of this name from Base: the
		// repository's default branch when "", "HEAD" for Dir's. An
		// existing branch no worktree has is checked out as it is.
		Worktree string `json:"worktree,omitempty"`
		Base     string `json:"base,omitempty"`
		// Host runs a split's pane on a machine the daemon links: the
		// pane stays in this session, its program runs there.
		Host string `json:"host,omitempty"`
	}
	IDParams struct {
		ID string `json:"id"`
	}
	// CloseParams closes a session; RemoveWorktree removes the worktree
	// kero made for it too, unless another session works in it, and
	// unless changes it would lose (WorktreeCheck.Files) need Force.
	CloseParams struct {
		ID             string `json:"id"`
		RemoveWorktree bool   `json:"removeWorktree,omitempty"`
		Force          bool   `json:"force,omitempty"`
	}
	// WorktreeCheck is what removing a session's worktree would lose:
	// Files changed, untracked ones too, and Unpushed commits on neither
	// its base nor a remote. Merged: its base has its branch, which goes
	// with it. Shared: another session works in it, which keeps it.
	WorktreeCheck struct {
		Worktree
		Files    int  `json:"files"`
		Unpushed int  `json:"unpushed"`
		Merged   bool `json:"merged"`
		Shared   bool `json:"shared"`
	}
	RenameParams struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		// By is the pane the rename comes from, when one does: a name
		// from a pane running an agent is the agent's.
		By string `json:"by,omitempty"`
	}
	MoveParams struct {
		ID      string `json:"id"`
		Project string `json:"project,omitempty"`
		Index   int    `json:"index"` // within the project; -1 last
	}
	SendParams struct {
		ID   string `json:"id"`
		Data string `json:"data"`
	}
	ReadParams struct {
		ID         string `json:"id"`
		Scrollback bool   `json:"scrollback,omitempty"`
		Lines      int    `json:"lines,omitempty"`
	}
	ViewParams struct {
		ID string `json:"id"` // "" when no window shows a session
	}
	DoParams struct {
		Action string            `json:"action"`
		Args   map[string]string `json:"args,omitempty"`
	}
	FocusParams struct {
		Session string `json:"session"`
		Pane    string `json:"pane"`
	}
	// ScratchParams start a session's scratch terminal (scratch), in Dir:
	// the TUI's toggle_scratch group, on a scratch workspace. Name is the
	// scratch name of a command entry, and Title its label.
	ScratchParams struct {
		Session string   `json:"session"`
		Name    string   `json:"name,omitempty"`
		Title   string   `json:"title,omitempty"`
		Width   string   `json:"width,omitempty"`
		Height  string   `json:"height,omitempty"`
		Command []string `json:"command,omitempty"`
		Dir     string   `json:"dir,omitempty"`
		// From is the pane whose folder the daemon reads now, which it
		// takes over Dir when it can read it.
		From string `json:"from,omitempty"`
	}
	// PageParams tell the page a browser pane shows, as the app's user
	// went to it (pane.page).
	PageParams struct {
		ID    string `json:"id"`
		URL   string `json:"url"`
		Title string `json:"title,omitempty"`
	}
	NotifyParams struct {
		ID    string `json:"id"`
		Title string `json:"title,omitempty"`
		Body  string `json:"body,omitempty"`
	}
	WaitParams struct {
		ID string `json:"id"`
		// Status waits for one of these; empty waits for the session to
		// stop working: idle, waiting or exited.
		Status []Status `json:"status,omitempty"`
		// Exit waits instead for the command the pane started with to
		// end (CommandExit), or for its shell to.
		Exit    bool  `json:"exit,omitempty"`
		Timeout int64 `json:"timeout,omitempty"` // ms; 0 waits as long as it takes
	}
	// ReportParams carry a program's status report to pane ID, as the
	// body of an OSC 7501 after "7501;": kero report sends it so when it
	// has no terminal to write it to, as under an agent's shell tool.
	ReportParams struct {
		ID     string `json:"id"`
		Report string `json:"report"`
	}
	// AgentSessionParams tell a pane's agent's session (kero hook).
	// The pane is the one whose shell runs PID, the hook's process, else
	// the one that can only be the agent's: an agent's service that panes
	// share, as Codex's app server, runs hooks under none.
	AgentSessionParams struct {
		PID     int    `json:"pid"`
		Agent   string `json:"agent"`
		Session string `json:"session"`
		Dir     string `json:"dir,omitempty"` // the agent's, to tell its pane by
	}
	// ConversationParams names a conversation (Conversation), to resume
	// in a session after After, of Cols and Rows, to forget, or to
	// archive or not, as Archived.
	ConversationParams struct {
		Agent    string `json:"agent"`
		ID       string `json:"id"`
		After    string `json:"after,omitempty"`
		Cols     int    `json:"cols,omitempty"`
		Rows     int    `json:"rows,omitempty"`
		Archived bool   `json:"archived,omitempty"`
	}
	// AgentSessionResult is the pane told of, and its session; Away: the
	// agent runs under none of kero's shells, and so do its commands.
	AgentSessionResult struct {
		Pane    string `json:"pane"`
		Session string `json:"session"`
		Away    bool   `json:"away,omitempty"`
	}
	ProjectParams struct {
		ID   string `json:"id,omitempty"`
		Name string `json:"name,omitempty"`
		Dir  string `json:"dir,omitempty"`
	}
	MoveProjectParams struct {
		ID    string `json:"id"`
		Index int    `json:"index"`
	}
	ReadResult struct {
		Text string `json:"text"`
	}

	// GitParams ask about a pane's worktree, since a base: "turn" (its
	// Turn), "head" or "branch" (where HEAD left the default branch).
	// Path and OldPath name a file, slash-separated from the worktree's
	// root, the file of a rename was OldPath in the base.
	GitParams struct {
		Pane    string `json:"pane"`
		Base    string `json:"base"`
		Path    string `json:"path,omitempty"`
		OldPath string `json:"oldPath,omitempty"`
		// Known is the hash of the file's text the client has (GitText),
		// which git.file then sends again only when it changed.
		Known string `json:"known,omitempty"`
	}
	// GitChanges are the files changed since a base.
	GitChanges struct {
		Root string `json:"root"`
		// BaseName is what the base is to show: "HEAD", or the default
		// branch's name for "branch"; "" for a turn.
		BaseName string    `json:"baseName,omitempty"`
		Files    []GitFile `json:"files"`
	}
	GitFile struct {
		Path    string `json:"path"`
		OldPath string `json:"oldPath,omitempty"`
		// Status is added, modified, deleted, renamed, or type (a file
		// that became a link, or one that stopped being one).
		Status  string `json:"status"`
		Added   int    `json:"added,omitempty"`
		Removed int    `json:"removed,omitempty"`
		Binary  bool   `json:"binary,omitempty"`
	}
	// GitText is a file's text in the base and now. Same: as Known, so
	// nothing else is sent.
	GitText struct {
		Old    string `json:"old,omitempty"`
		New    string `json:"new,omitempty"`
		Hash   string `json:"hash"`
		Same   bool   `json:"same,omitempty"`
		Binary bool   `json:"binary,omitempty"`
		Large  bool   `json:"large,omitempty"`
		Patch  string `json:"patch,omitempty"`
	}
	// GitWriteParams write a file of a pane's worktree back as it was in
	// part (git.revert): Text, when its content still hashes to Hash.
	GitWriteParams struct {
		Pane string `json:"pane"`
		Base string `json:"base"`
		Path string `json:"path"`
		Hash string `json:"hash"`
		Text string `json:"text"`
	}
)

// RailPaneParams asks for a session's rail pane running Command, Cols by
// Rows cells, started in Dir. A pane the session has for that command line
// is kept, and one for another line is replaced.
type RailPaneParams struct {
	Session string `json:"session"`
	Command string `json:"command"`
	Cols    int    `json:"cols"`
	Rows    int    `json:"rows"`
	Dir     string `json:"dir,omitempty"`
}
