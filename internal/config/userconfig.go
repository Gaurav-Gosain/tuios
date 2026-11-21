package config

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/hints"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/scrollclear"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/adrg/xdg"
	"github.com/pelletier/go-toml/v2"
)

// UserConfig represents the user's custom configuration
type UserConfig struct {
	Appearance    AppearanceConfig    `toml:"appearance"`
	Motion        MotionConfig        `toml:"motion"`
	Notifications NotificationsConfig `toml:"notifications"`
	Keybindings   KeybindingsConfig   `toml:"keybindings"`
	Daemon        DaemonConfig        `toml:"daemon"`
	Startup       StartupConfig       `toml:"startup"`
	Tape          TapeConfig          `toml:"tape"`
	Mouse         MouseConfig         `toml:"mouse"`
	Hooks         HooksConfig         `toml:"hooks"`
	Debug         DebugConfig         `toml:"debug"`
	// Screenshot is the [screenshot] table: how a capture renders and where
	// the file lands. See screenshot.go.
	Screenshot ScreenshotConfig `toml:"screenshot"`
	// Screensaver is the [screensaver] table: whether the screen animates
	// itself after a spell of quiet, and with what. See screensaver.go.
	Screensaver ScreensaverConfig `toml:"screensaver"`
	// Spotlight is the [spotlight] table: the beam that lights one part of the
	// screen and dims the rest. Client-local appearance, like the theme. See
	// spotlight.go.
	Spotlight SpotlightConfig `toml:"spotlight"`
	// Hints is the [hints] table: what hints mode labels on a pane. See
	// hints.go.
	Hints HintsConfig `toml:"hints"`
	// Links is the [links] table: rules that turn plain text, such as a
	// ticket ID, into links. See links.go.
	Links LinksConfig `toml:"links"`
	// Panes is the [panes] table: the keys display_panes labels the panes
	// with. See panes.go.
	Panes PanesConfig `toml:"panes"`
	// PathPicker is the [path_picker] table: what the path picker lists.
	// See path_picker.go.
	PathPicker PathPickerConfig `toml:"path_picker"`
	// Scratch is the [scratch] table: the size of the scratch terminal that
	// toggle_scratch shows in a popup. See scratch.go.
	Scratch ScratchConfig `toml:"scratch"`
	// PiP is the [pip] table: the size and corner of the picture-in-picture
	// view that toggle_pip pins. Client-local, like the spotlight. See pip.go.
	PiP PiPConfig `toml:"pip"`
	// QuickLook is the [quick_look] table: the previewers quick look runs.
	// See quicklook.go.
	QuickLook QuickLookConfig `toml:"quick_look"`

	// Profile is a set of defaults: "simple" or "keyboard", the default. See
	// profile.go.
	Profile string `toml:"profile,omitempty"`

	// SSH is the [ssh] table: the limits of the tuios ssh server. See ssh.go.
	SSH SSHConfig `toml:"ssh"`

	// Mermaid is the [mermaid] table: the colours of tuios mermaid. See mermaid.go.
	Mermaid MermaidConfig `toml:"mermaid"`
	// Launcher is the [launcher] table: how the app launcher starts a
	// graphical program. See launcher.go.
	Launcher LauncherConfig `toml:"launcher"`
	// Workspaces is the [workspaces] table: what happens when the workspace
	// on screen loses its last pane. See workspaces.go.
	Workspaces WorkspacesConfig `toml:"workspaces"`

	// PasteBuffers is the [paste_buffers] table: how many yanks tuios keeps
	// to paste again. See paste_buffers.go.
	PasteBuffers PasteBuffersConfig `toml:"paste_buffers"`

	// Worktree is the [worktree] table: where the worktrees tuios makes go.
	// See worktree.go.
	Worktree WorktreeConfig `toml:"worktree"`

	// Review is the [review] table: how the review overlay opens. See
	// review.go.
	Review ReviewConfig `toml:"review"`

	// Files is the [files] table: the programs the rail's files section opens
	// a file with. See files_open.go.
	Files FilesConfig `toml:"files"`

	// Shell is the [shell] table: whether tuios turns on prompt marks in the
	// shells it starts. See shell_integration.go.
	Shell ShellConfig `toml:"shell"`

	// YieldedDefaults are the new default bindings left off because the key
	// was already the user's for another action in the same table. It is
	// worked out on load and never written. See yieldingDefaults.
	YieldedDefaults []YieldedDefault `toml:"-"`
	// RetiredKeybinds are the user's bindings dropped on load: to an action
	// tuios no longer has, or a key another action took as its default. See
	// migrateInboxKeys and dropStaleDuplicateKeys.
	RetiredKeybinds []RetiredKeybind `toml:"-"`
	// LoadWarnings say what the load of a config split over several files
	// skipped: an included file that is not there, or an include cycle. It is
	// worked out on load and never written. See include.go.
	LoadWarnings []string `toml:"-"`
	// FirstRun is true when this load wrote a new config.toml: the first
	// start. The welcome screen asks its question then. Never written.
	FirstRun bool `toml:"-"`
	// DroppedKeys are the keys the load took out because tuios cannot read
	// them. Worked out on load and never written. See DropUnreadableKeys.
	DroppedKeys []DroppedKey `toml:"-"`
	// baseline is this config as TOML when it was parsed, or when it was last
	// saved. A save writes the difference from it to now and nothing else.
	baseline []byte
	// layers are the files the config was read from, when known. They say
	// where a key binding is set (BindingSource).
	layers *LayeredConfig
	// holds are the options set without saving, which every save leaves
	// alone. See hold.go.
	holds *optionHolds
	// Dock is the [dock] table: the bar as ordered lists of named components.
	// It sits outside the option registry for the same reason [hooks] and
	// [keybindings] do, being file-plane config rather than a settable option.
	Dock DockConfig `toml:"dock"`
	// Actions are the [[actions]] entries: user actions a key, a menu or
	// tuios actions run starts. See user_actions.go.
	Actions []UserAction `toml:"actions,omitempty"`
	// Menus are the [menus.NAME] tables, every menu a person declares: the
	// which-key menus a key opens, and the shipped right-click menus they
	// change. See menus_config.go.
	Menus map[string]MenuSpec `toml:"menus,omitempty"`

	// foldedMenus names the Keybindings.Menus the loader made from
	// [menus.NAME], which a save leaves out, and shadowedMenus keeps the
	// [keybindings.menus.NAME] one of them took the place of, which a save
	// keeps.
	foldedMenus   map[string]bool
	shadowedMenus map[string]MenuConfig
	// Hosts is the [hosts.NAME] set: the other machines this daemon may ask for
	// listings. Outside the option registry for the same reason as the tables
	// above. See hosts.go.
	Hosts map[string]HostConfig `toml:"hosts,omitempty"`
	// Tailscale is the [tailscale] table: which machines on your tailnet are
	// offered as addresses when adding a host. It changes suggestions only;
	// nothing is added on its own. See tailscale.go.
	Tailscale TailscaleConfig `toml:"tailscale,omitempty"`
	// Agents is the [agents] table: how tuios treats the coding agents in its
	// panes. Outside the option registry for the same reason as the tables
	// above. See agents.go.
	Agents AgentsConfig `toml:"agents,omitempty"`
	// Tasks is the [tasks] table: which stages the task board shows, and
	// whether the daemon moves cards on its own. See tasks.go.
	Tasks TasksConfig `toml:"tasks,omitempty"`
	// Notify is the [notify] table: push notifications for the Inbox, sent
	// by the daemon. Outside the option registry for the same reason as
	// [hosts]. See notify.go.
	Notify NotifyConfig `toml:"notify,omitempty"`
	// Plugins is the [plugins] table: the herdr plugins tuios runs. Outside
	// the option registry for the same reason as [hosts]. See plugins.go.
	Plugins PluginsConfig `toml:"plugins,omitempty"`
}

// MachineOfferOn reports whether notifications.machine_offer is on. Absent is
// on.
func (n NotificationsConfig) MachineOfferOn() bool {
	return n.MachineOffer == nil || *n.MachineOffer
}

// NotificationsConfig holds how long a dock message stays up.
//
// Durations are in seconds and are a floor, not a cap: a caller that asks for
// longer than the severity's default still gets what it asked for. Zero or
// absent means "use the built-in default", which is the value documented on the
// corresponding package var in constants.go.
type NotificationsConfig struct {
	// RateLimitMS and BellRateLimitMS drop a guest notification or bell that
	// follows another within that many milliseconds. 0 keeps every one
	// (defaults: 500 and 200, max: 10000).
	RateLimitMS     int `toml:"rate_limit_ms"`
	BellRateLimitMS int `toml:"bell_rate_limit_ms"`

	// Duration is how long an info or success message stays up, in seconds.
	Duration int `toml:"duration"`

	// WarningDuration is how long a warning stays up, in seconds.
	WarningDuration int `toml:"warning_duration"`

	// ErrorDuration is how long an error stays up, in seconds, when
	// error_sticky is false.
	ErrorDuration int `toml:"error_duration"`

	// ErrorSticky makes errors wait for esc instead of expiring (default true).
	ErrorSticky *bool `toml:"error_sticky"`

	// Bell is what a pane's BEL does: toast, forward, both or off. See
	// BellModes.
	Bell string `toml:"bell"`

	// Style is how a dock message looks: full or plain. See
	// NotificationStyles.
	Style string `toml:"style"`

	// Level is the least severe message the dock shows: info, warning or
	// error. See NotificationLevels.
	Level string `toml:"level"`

	// LogHidden keeps a message below Level in the log viewer (default
	// true). Off, it is dropped. Warnings and errors are logged either way.
	LogHidden *bool `toml:"log_hidden"`

	// MachineOffer shows a message with Add, Not now and Never when a pane
	// logs in with ssh or mosh to a machine that no [hosts] entry reaches
	// (default true).
	MachineOffer *bool `toml:"machine_offer"`

	// Agent is the [notifications.agent] table: what happens when a pane's
	// agent state changes. See agent_alerts.go.
	Agent AgentAlertsConfig `toml:"agent"`

	// Mail is the [notifications.mail] table: what happens when agent mail
	// arrives for the person. A key it leaves out follows the same key in
	// Agent. See mail_alerts.go.
	Mail MailAlertsConfig `toml:"mail"`
}

// DebugConfig holds diagnostic settings. These are off by default so a normal
// session is unaffected; they exist to diagnose input and rendering problems.
type DebugConfig struct {
	// ShowKeyEvents enables the on-screen showkeys overlay, a bottom-right
	// keycast that shows the last several keypresses as styled pills in both
	// window management and terminal mode. The same overlay is toggled by the
	// --show-keys flag, the settings entry, the command palette, and the
	// leader-D-k keybinding. Default false.
	ShowKeyEvents bool `toml:"show_key_events"`
	// ShowKeyCount is how many keypresses the overlay keeps (default: 5, min: 1, max: 20).
	ShowKeyCount int `toml:"show_key_count"`
}

// StartupConfig holds settings that only take effect when a session starts.
//
// Tiled and Daemon ship on: a fresh install comes up tiled, in a daemon-backed
// session, on an empty screen the user opens the first window on. The two are
// booleans with no fill-missing pass, so a config file that does not name them
// reads them as false and an existing install keeps the floating, standalone
// session it already had.
type StartupConfig struct {
	OpenDefaultWindow   bool `toml:"open_default_window"`    // Open one terminal window automatically when a session starts with none (default: false)
	Tiled               bool `toml:"tiled"`                  // Start a new session with tiling enabled instead of floating (default: true)
	StartInTerminalMode bool `toml:"start_in_terminal_mode"` // Start focused in terminal mode so typing goes straight to the shell, when a window is present (default: false)
	// Layout is the tiling scheme a new session arranges its panes with: bsp,
	// master-stack or scrolling. It only ever decides where a session starts.
	// Once one is running the scheme is the session's own and travels in its
	// state, so attaching to a session laid out one way never re-arranges it to
	// match the config of whoever attached.
	Layout string `toml:"layout"`
	// Daemon makes a bare "tuios" attach to a daemon-backed session instead of
	// running a standalone one, so a session survives the terminal window it was
	// started in without anybody typing "tuios attach" (default: true).
	//
	// It changes bare "tuios" and nothing else: every subcommand already says
	// which it wants, and a session already running is a separate process this
	// cannot reach. TUIOS_NO_DAEMON=1 and --standalone both override it, and a
	// bare "tuios" whose daemon will not start runs standalone for that one run
	// and says so, so this never leaves the user without a terminal.
	Daemon bool `toml:"daemon"`
	// Session is the session a bare "tuios" attaches to, made when it is gone,
	// as "tuios attach NAME -c" does. Empty keeps the old choice: the most
	// recent session. A name needs the daemon, so a set Session takes the
	// daemon route even with Daemon off; --standalone and TUIOS_NO_DAEMON=1
	// still win. Any subcommand names its own session and ignores this.
	Session string `toml:"session"`
	// Window is the pane a bare "tuios" focuses in Session before it attaches,
	// by id or name as "tuios focus-window" resolves it. It needs Session. A
	// name no pane has leaves the focus where it was and creates nothing.
	Window string `toml:"window"`
}

// TapeConfig holds settings for per-directory project tapes (.tuios.tape).
//
// Autorun is the master switch for detecting a project tape when the focused
// window's shell enters a directory that carries one:
//   - "off":  no detection, no indicator, the feature is invisible.
//   - "ask":  detection on; an encountered tape surfaces a passive indicator
//     (a dock badge and a non-focus-stealing notification) showing its trust
//     status. Nothing runs without the user's explicit action.
//   - "auto": a trusted, unedited tape runs automatically on entry; an untrusted
//     or changed tape falls back to the "ask" behavior and never auto-runs.
//
// In "ask" the passive indicator plus the review dialog (leader T t, or the
// command palette) are the only path to running a tape; nothing executes without
// the user opening the dialog and choosing Run. "auto" is the only mode that
// runs anything without a keypress, and only content the user already read and
// trusted. The default is "ask", which is safe by construction. A tape edited
// since it was trusted reverts to untrusted (hash mismatch) and re-prompts.
//
// AutoReview (default false) is an opt-in convenience: when true, entering a
// directory with a reviewable tape opens the review/trust dialog automatically
// instead of only surfacing the passive banner and badge, saving the keypress
// that opens it. It never weakens the trust boundary: the user still chooses Run
// once / Trust and run / Never / Not now, and it never auto-opens for a denied
// tape, an already-handled directory this session, or (in auto mode) a
// trusted-unedited tape that runs on its own.
// MouseConfig is the [mouse] table: how the pointer's gestures are read.
type MouseConfig struct {
	// DoubleClickMS is how long after a click a second one still counts as a
	// double click, in milliseconds (default: 300, min: 100, max: 1000).
	DoubleClickMS int `toml:"double_click_ms"`
	// DragThreshold is how far the pointer moves, in cells, before a press is
	// a drag and not a click (default: 5, min: 1, max: 50).
	DragThreshold int `toml:"drag_threshold"`
}

type TapeConfig struct {
	Autorun    string `toml:"autorun"`     // off | ask | auto (default: ask)
	AutoReview bool   `toml:"auto_review"` // auto-open the review dialog on detection (default: false)
	// ShowStatus draws the RUNNING pill and the "running a tape" message while
	// a tape plays. Nil means shown. A recording made with a tape turns it off,
	// so the frames show the app and not the player.
	ShowStatus *bool `toml:"show_status"`
	// BannerMS is how long the "project tape found" banner stays on screen, and
	// DoneLingerMS how long the DONE indicator stays after a tape finishes, in
	// milliseconds (defaults: 8000 and 2000).
	BannerMS     int `toml:"banner_ms"`
	DoneLingerMS int `toml:"done_linger_ms"`
}

// TapeStatusShown reports whether a playing tape shows its status pill.
func (c TapeConfig) TapeStatusShown() bool {
	return c.ShowStatus == nil || *c.ShowStatus
}

// DaemonConfig holds daemon-related settings
type DaemonConfig struct {
	LogLevel string `toml:"log_level"` // Debug log level: off, errors, basic, messages, verbose, trace (default: off)
	// AgentAutoDetect toggles automatic detection of a pane's foreground AI-agent
	// CLI (claude, codex, aider, ...), which sets the pane's agent-state glyph
	// without set-agent-state. Nil means enabled (the default); set to false to
	// turn it off.
	AgentAutoDetect *bool `toml:"agent_autodetect"`
	// AgentDetectSeconds overrides how often the auto-detector polls each pane, in
	// seconds. Zero uses the default (2s); a negative value disables detection.
	AgentDetectSeconds int `toml:"agent_detect_seconds"`
	// AgentStallSeconds is how long a working agent may print nothing before
	// it shows as unknown. Zero uses 30; a negative value turns it off.
	AgentStallSeconds int `toml:"agent_stall_seconds"`
	// SubagentFadeSeconds is how long a finished subagent stays in the list.
	// Zero uses 60.
	SubagentFadeSeconds int `toml:"subagent_fade_seconds"`
	// CleanupSeconds is how often the daemon releases what pane output leaves
	// behind and expires routed requests. Zero uses 30.
	CleanupSeconds int `toml:"cleanup_seconds"`
	// PRPollSeconds is how often the daemon checks the pull requests of the
	// worktrees it shows. Zero uses 60.
	PRPollSeconds int `toml:"pr_poll_seconds"`
	// TransferKeepSeconds is how long a finished file transfer stays in the
	// list. Zero uses 1800.
	TransferKeepSeconds int `toml:"transfer_keep_seconds"`
	// DispatchReadySeconds is how long a dispatched task waits for its agent
	// to be ready, at most 600. Zero uses the start-agent wait.
	DispatchReadySeconds int `toml:"dispatch_ready_seconds"`
	// SaveSeconds is the longest a session whose panes printed waits to be
	// saved, which keeps each pane's folder current for a restore. Zero
	// uses 30, and less than 10 reads as 10.
	SaveSeconds int `toml:"save_seconds"`
	// ExecTimeoutSeconds is how long a command run with tuios exec may take
	// when the caller names no timeout. Zero uses 30.
	ExecTimeoutSeconds int `toml:"exec_timeout_seconds"`
	// HostHeartbeatSeconds is how long a link to another machine may carry
	// nothing before the daemon pings it. Zero uses 15.
	HostHeartbeatSeconds int `toml:"host_heartbeat_seconds"`
	// HostHeartbeatTimeoutSeconds is how long one ping waits for its reply.
	// Zero uses 5.
	HostHeartbeatTimeoutSeconds int `toml:"host_heartbeat_timeout_seconds"`
	// HostCallTimeoutSeconds is how long one listing over a live link may
	// take before the link is torn down and dialed again. Zero uses 8.
	HostCallTimeoutSeconds int `toml:"host_call_timeout_seconds"`
	// ReconnectSeconds is how long a client waits for a restarted daemon
	// before it gives up. Zero uses 15.
	ReconnectSeconds int `toml:"reconnect_seconds"`
	// AgentBinaries lists extra binary names to treat as agents, merged with the
	// built-in defaults (not replacing them).
	AgentBinaries []string `toml:"agent_binaries"`
	// RespondFromShell lets `tuios respond`, run from a shell outside every
	// pane, answer an agent's prompt without an attached client. Off by default:
	// respond is then for the person at the Inbox of an attached client. A
	// caller inside a pane is refused either way.
	RespondFromShell bool `toml:"respond_from_shell"`
	// ResumeAgents is what a daemon restart does with the agent conversations
	// the restored panes were running: "ask" (the default) puts one Inbox item
	// per pane that the person answers, "auto" types each harness's resume
	// command into its restored shell, and "off" does neither. The processes
	// themselves never survive a restart; this brings back the conversation.
	ResumeAgents string `toml:"resume_agents"`
	// ResumePrograms lets the programs in a pane say how to bring them
	// back after a daemon restart (OSC 7577, the Program Resume Protocol).
	// Each pane's first process gets a token of its own, and a restore
	// offers the command its program reported as resume_agents says. Nil
	// means on, the default. Off, a new pane gets no token and a restore
	// offers no program.
	ResumePrograms *bool `toml:"resume_programs"`
	// PersistScrollback saves each pane's history with its session, and a
	// restore after a daemon restart or a reboot shows it again above the new
	// shell. Nil means on, the default. The files hold whatever the panes
	// printed, secrets included, so false is for the person who does not want
	// that on disk; turning it off deletes what was saved when the daemon
	// next starts.
	PersistScrollback *bool `toml:"persist_scrollback"`
	// ClientFollowsUpgrade makes a client on this machine follow a live
	// upgrade of its daemon to a newer build: once the new image takes the
	// session back, the client runs the binary the upgrade named, as tuios
	// attach on the same terminal. Nil means on, the default. Off, the
	// client keeps its build and says so, as before.
	ClientFollowsUpgrade *bool `toml:"client_follows_upgrade"`
	// PersistScrollbackLines is the most history lines one pane saves, the
	// screen not counted. Zero means 1000.
	PersistScrollbackLines int `toml:"persist_scrollback_lines"`
	// PersistScrollbackKB is the most one pane's saved history takes on
	// disk, compressed, in KiB. Zero means 2048. A pane over it saves fewer
	// lines.
	PersistScrollbackKB int `toml:"persist_scrollback_kb"`
	// WindowSize decides the size of a session with more than one client
	// attached, as tmux's window-size option does: "latest" (the default, as
	// in tmux since 3.1) takes the client that last had input, "smallest" the
	// smallest client, and "largest" the largest. A client smaller than the
	// session shows the part of it around the focused pane's cursor, and a
	// client larger than it fills the rest with a dotted pattern.
	WindowSize string `toml:"window_size"`
	// SingleClient keeps one client per session, like tmux's attach -d on
	// every attach: a client that attaches takes the other clients off the
	// session, and each of them exits with a message. Off by default.
	SingleClient bool `toml:"single_client"`
	// SSHAgent is "follow" to keep, for each session, a link to the ssh
	// agent socket of the client that attached or used it last, and give
	// new panes SSH_AUTH_SOCK naming the link. "off", the default, or empty
	// leaves SSH_AUTH_SOCK as the daemon has it.
	SSHAgent string `toml:"ssh_agent"`
	// Display is "follow", the default, to give the panes of a daemon that
	// has no WAYLAND_DISPLAY or DISPLAY of its own the display of the local
	// client that attached or used the session last. "off" leaves the
	// panes with the daemon's environment. See
	// internal/session/display_follow.go.
	Display string `toml:"display"`
	// KeepAwake keeps the machine from sleeping: "on" while the daemon runs,
	// "agents" while an agent pane on this machine works, and "off", the
	// default, never. The display can still dim and lock. See
	// internal/session/keep_awake.go.
	KeepAwake string `toml:"keep_awake"`
}

// ProgramResumeOn reports whether programs may report how to resume them.
// See DaemonConfig.ResumePrograms.
func (d DaemonConfig) ProgramResumeOn() bool {
	return d.ResumePrograms == nil || *d.ResumePrograms
}

// FollowsUpgrade reports whether a local client follows a live upgrade of its
// daemon. See DaemonConfig.ClientFollowsUpgrade.
func (d DaemonConfig) FollowsUpgrade() bool {
	return d.ClientFollowsUpgrade == nil || *d.ClientFollowsUpgrade
}

// Resume modes. See DaemonConfig.ResumeAgents.
const (
	ResumeAgentsOff  = "off"
	ResumeAgentsAsk  = "ask"
	ResumeAgentsAuto = "auto"
)

// ResumeAgentsModes lists the valid values for daemon.resume_agents.
var ResumeAgentsModes = []string{ResumeAgentsAsk, ResumeAgentsAuto, ResumeAgentsOff}

// SSH agent modes. See DaemonConfig.SSHAgent.
const (
	SSHAgentOff    = "off"
	SSHAgentFollow = "follow"
)

// SSHAgentModes lists the valid values for daemon.ssh_agent.
var SSHAgentModes = []string{SSHAgentOff, SSHAgentFollow}

// Display modes. See DaemonConfig.Display.
const (
	DisplayOff    = "off"
	DisplayFollow = "follow"
)

// DisplayModes lists the valid values for daemon.display.
var DisplayModes = []string{DisplayFollow, DisplayOff}

// DisplayFollows reports whether a daemon.display value follows the client's
// display. Empty is the default, follow. An unknown value is off, so a typo
// never turns the option on.
func DisplayFollows(value string) bool {
	v := strings.TrimSpace(value)
	return v == "" || v == DisplayFollow
}

// Keep awake modes. See DaemonConfig.KeepAwake.
const (
	KeepAwakeOff    = "off"
	KeepAwakeOn     = "on"
	KeepAwakeAgents = "agents"
)

// KeepAwakeModes lists the valid values for daemon.keep_awake.
var KeepAwakeModes = []string{KeepAwakeOff, KeepAwakeAgents, KeepAwakeOn}

// ResolveKeepAwake is the mode a daemon.keep_awake value means. Empty is the
// default, off, and so is an unknown value, so a typo never keeps a machine
// awake.
func ResolveKeepAwake(value string) string {
	v := strings.TrimSpace(value)
	if slices.Contains(KeepAwakeModes, v) {
		return v
	}
	return KeepAwakeOff
}

// Window size policies. See DaemonConfig.WindowSize.
const (
	WindowSizeSmallest = "smallest"
	WindowSizeLargest  = "largest"
	WindowSizeLatest   = "latest"
)

// WindowSizeModes lists the valid values for daemon.window_size.
var WindowSizeModes = []string{WindowSizeSmallest, WindowSizeLargest, WindowSizeLatest}

// KeepsScrollbackOnClear reports whether ED 3, which clear sends, keeps a
// pane's scrollback. Unset means true. See internal/scrollclear.
func (a AppearanceConfig) KeepsScrollbackOnClear() bool {
	return a.ScrollbackKeepOnClear == nil || *a.ScrollbackKeepOnClear
}

// AppearanceConfig holds appearance-related settings
type AppearanceConfig struct {
	BorderStyle              string                  `toml:"border_style"`                 // Border style: rounded, normal, thick, double, hidden, block, ascii, outer-half-block, inner-half-block, glyphs
	FramePanels              bool                    `toml:"frame_panels"`                 // Frame overlay panels in the border style at every colour depth (default: false)
	PaneOverlays             bool                    `toml:"pane_overlays"`                // Draw dialogs and panels like pane windows (default: false)
	OverlayBorderColor       string                  `toml:"overlay_border_color"`         // Colour of every overlay frame; empty keeps the overlay's own, or the focused border under pane_overlays
	ZenMode                  string                  `toml:"zen_mode"`                     // Zen mode: disabled, always, mouse (default: disabled)
	Links                    string                  `toml:"links"`                        // Links tuios acts on: off, marked, all (default: all)
	LinkClick                string                  `toml:"link_click"`                   // The click that opens a link: both, ctrl, shift, off (default: both)
	LinkHover                string                  `toml:"link_hover"`                   // The hover highlight: safe (skips a pane whose guest tracks the mouse) or always (default: safe)
	LinkLabel                string                  `toml:"link_label"`                   // The label under a hovered link: on or off (default: on)
	LinkOpener               string                  `toml:"link_opener"`                  // Command that opens a web link; empty uses $BROWSER, then the system opener
	HideWindowButtons        bool                    `toml:"hide_window_buttons"`          // Hide window control buttons (minimize, maximize, close)
	WindowButtonStyle        string                  `toml:"window_button_style"`          // Window control style: pill, dots (default: dots)
	WindowButtonPosition     string                  `toml:"window_button_position"`       // Which end of the title bar the window controls sit on: right, left (default: left)
	HideScrollbar            bool                    `toml:"hide_scrollbar"`               // Hide the window scrollbar thumb on the border
	ScrollbackLines          int                     `toml:"scrollback_lines"`             // Number of lines to keep in scrollback buffer (default: 10000, min: 100, max: 1000000)
	ScrollbackKeepOnClear    *bool                   `toml:"scrollback_keep_on_clear"`     // Keep the scrollback when a program sends ED 3, as clear does (default: true)
	ScrollLines              int                     `toml:"scroll_lines"`                 // Lines scrolled per mouse wheel notch (default: 3, min: 1, max: 50)
	CopyOnSelect             *bool                   `toml:"copy_on_select"`               // Copy a mouse selection to the clipboard on release (default: true)
	NvimNavigation           *bool                   `toml:"nvim_navigation"`              // Let the Neovim navigator plugin hand terminal focus keys back to TUIOS (default: false)
	FocusWrap                *bool                   `toml:"focus_wrap"`                   // A focus key at the edge of a tiled layout moves to the pane on the far side (default: false)
	FocusFollowsMouse        *bool                   `toml:"focus_follows_mouse"`          // Focus the pane under the cursor as the mouse moves (default: false)
	FocusFollowsMousePause   string                  `toml:"focus_follows_mouse_pause"`    // The key that pauses focus_follows_mouse while held: ctrl, alt, off (default: off)
	PastePreview             *bool                   `toml:"paste_preview"`                // Show a pasted image in a card at the cursor for a few seconds (default: true)
	AltDrag                  *bool                   `toml:"alt_drag"`                     // Alt + left-drag moves a pane (default: true)
	RightClickOpensMenu      *bool                   `toml:"right_click_opens_menu"`       // A plain right-click on a pane in terminal mode opens the pane menu (default: false)
	KittyPlaceholders        string                  `toml:"kitty_placeholders"`           // Draw kitty Unicode placeholder images: auto, on, off (default: auto)
	ImageSymbols             string                  `toml:"image_symbols"`                // Draw pane images as block glyphs on a terminal without graphics: auto, octant, sextant, quadrant, half, off (default: auto)
	NewWindowInheritCwd      *bool                   `toml:"new_window_inherit_cwd"`       // A new window starts in the focused pane's working directory (default: true)
	NewWindowFollowSSH       *bool                   `toml:"new_window_follow_ssh"`        // A split or new window of a pane that runs ssh runs the same ssh (default: false)
	AutoEnterTerminalOnFocus AutoEnterTerminalPolicy `toml:"auto_enter_terminal_on_focus"` // When a keyboard focus command should start typing in that pane: off, targeted, all (default: off)
	ClickToType              string                  `toml:"click_to_type"`                // What a click on a pane's content does in window-management mode: single, double, off (default: double)
	WordCharacters           *string                 `toml:"word_characters"`              // Punctuation that counts as part of a word for double-click selection (default: "@-./_~?&=%+#")
	DockbarPosition          string                  `toml:"dockbar_position"`             // Dockbar position: bottom, top, hidden (default: top)
	PreferredShell           string                  `toml:"preferred_shell"`              // Preferred shell: if empty, auto-detect based on platform.
	AnimationsEnabled        *bool                   `toml:"animations_enabled,omitempty"` // Deprecated: folded into motion on load (false is none)
	Motion                   string                  `toml:"motion"`                       // How much moves: none, basic (window slides, copy sweep), full (also fades and the working shimmer) (default: full)
	Calm                     *bool                   `toml:"calm"`                         // Calm mode: no motion or blinking, and only messages that need you reach the dock (default: false)
	ModalDim                 *int                    `toml:"modal_dim"`                    // Percent the screen behind a modal overlay is darkened; 0 is off (default: 30)
	PopupDim                 *int                    `toml:"popup_dim"`                    // Percent the screen behind a popup is darkened; 0 is off (default: 0)
	ConfirmClose             string                  `toml:"confirm_close"`                // When closing a pane by hand (a key, its menu, its close control) asks first: never, busy (it runs something besides its shell) or always (default: never)
	ConfirmQuit              *bool                   `toml:"confirm_quit"`                 // Always show quit confirmation dialog (default: false). When false, only shown if foreground processes are running.
	WhichKeyEnabled          *bool                   `toml:"whichkey_enabled"`             // Show which-key popup after pressing leader key (default: true)
	WhichKeyPosition         string                  `toml:"whichkey_position"`            // Which-key popup position: bottom-right, bottom-left, top-right, top-left, center (default: bottom-right)
	WrapLists                *bool                   `toml:"wrap_lists"`                   // Up on a list's first row goes to its last, and down on the last to the first (default: true)
	WindowTitlePosition      string                  `toml:"window_title_position"`        // Window title position: bottom, top, hidden (default: top). Shows CustomName if set, else terminal title.
	WindowTitleStyle         string                  `toml:"window_title_style"`           // Title shape: pill, tab, plain (default: pill)
	WindowTitleAlign         string                  `toml:"window_title_align"`           // Title place on its row: auto, left, center, right (default: auto)
	HideClock                bool                    `toml:"hide_clock"`                   // Hide the clock overlay (deprecated, use show_clock)
	ShowClock                bool                    `toml:"show_clock"`                   // Show the clock overlay (default: false)
	ShowCPU                  bool                    `toml:"show_cpu"`                     // Show CPU graph in dock (default: false)
	ShowRAM                  bool                    `toml:"show_ram"`                     // Show RAM usage in dock (default: false)
	Theme                    string                  `toml:"theme"`                        // Color theme name (e.g., dracula, nord, my-custom-theme)
	ThemeLight               string                  `toml:"theme_light"`                  // Theme while the terminal is light; theme is then the dark one (default: empty, theme for both)
	SharedBorders            *bool                   `toml:"shared_borders"`               // Share borders between adjacent tiled windows (default: false)
	// Customization
	BorderFocusedColor string `toml:"border_focused_color"` // Hex color for focused pane border (e.g., "#89b4fa")
	// BorderFocusedColorWindow and BorderFocusedColorTerminal are the focused
	// border in one mode. Each wins over BorderFocusedColor in its mode.
	BorderFocusedColorWindow   string `toml:"border_focused_color_window"`
	BorderFocusedColorTerminal string `toml:"border_focused_color_terminal"`
	// BorderFocusedGradient is two or more colours the focused border steps
	// through, separated by spaces or commas. Empty draws one colour.
	BorderFocusedGradient string `toml:"border_focused_gradient"`
	// BorderGradientAngle is the gradient's direction in degrees.
	BorderGradientAngle  *int   `toml:"border_gradient_angle"`
	BorderUnfocusedColor string `toml:"border_unfocused_color"`  // Hex color for unfocused pane border (e.g., "#585b70")
	WindowTitleFormat    string `toml:"window_title_format"`     // Format string for window titles: {title}, {index}, {cwd}
	HostTitle            string `toml:"host_title"`              // Format string for the host terminal's title: {title}, {index}, {cwd}, {session}, {workspace}
	ZoomMaxWidth         int    `toml:"zoom_max_width"`          // Max width in cells for zoom mode (0 = fullscreen, e.g. 120 centers at 120 cols)
	NiriReverseScroll    bool   `toml:"niri_reverse_scroll"`     // Reverse mouse scroll direction in niri scrolling mode (default: false)
	SearchMaxMatches     int    `toml:"copy_search_max_matches"` // Matches one copy mode search keeps (default: 1000, min: 100, max: 100000)
	MultiCopyDim         int    `toml:"multi_copy_dim"`          // Percent a pane multi copy mode parked is dimmed (default: 45, min: 0, max: 90)
	IdleFPS              int    `toml:"idle_fps"`                // Polls per second while nothing is moving (default: 10, min: 1, max: 60)
	WhichKeyDelayMS      int    `toml:"whichkey_delay_ms"`       // Milliseconds after the leader before which-key opens (default: 500, min: 0, max: 5000)
	TooltipDelayMS       int    `toml:"tooltip_delay_ms"`        // Milliseconds the pointer rests on a control before its tooltip shows (default: 350, min: 0, max: 5000)
	ZenRevealMS          int    `toml:"zen_reveal_ms"`           // Milliseconds the pointer sits still before zen mode (mouse) hides the borders (default: 2000, min: 200, max: 30000)
	ChordTimeoutMS       int    `toml:"chord_timeout_ms"`        // Milliseconds the first key of a two-key chord (gg) waits for the second (default: 500, min: 100, max: 3000)
	PastePreviewMS       int    `toml:"paste_preview_ms"`        // Milliseconds the paste card stays up (default: 6000, min: 500, max: 60000)
	NiriScrollCells      int    `toml:"niri_scroll_cells"`       // Cells the niri viewport moves per mouse wheel event (default: 8, min: 1, max: 200)
	NiriScrollSnap       bool   `toml:"niri_scroll_snap"`        // Snap the strip to the nearest column when a wheel or a drag stops (default: false)
	// PrefixRepeatTime is how long the prefix stays armed after a repeatable
	// prefix command, in milliseconds, so ctrl+b then left left left walks
	// three columns. Zero turns it off. This is tmux's repeat-time.
	PrefixRepeatTime       *int     `toml:"prefix_repeat_time"`
	MaxFPS                 FPSLimit `toml:"max_fps"`                   // Maximum render FPS: 0 uses 60, "auto" follows the display, otherwise 10 to 240
	CellFrames             string   `toml:"cell_frames"`               // Which clients write their frames as diffed cells: served, all or off (default: served)
	DockWorkspaceTabs      *bool    `toml:"dock_workspace_tabs"`       // Clickable workspace strip in the dock (default: true)
	DockWorkspaceTabFormat string   `toml:"dock_workspace_tab_format"` // Format string for workspace tabs: {index}, {name} (default: "{name}")
	DockWorkspaceTooltip   *bool    `toml:"dock_workspace_tooltip"`    // Show the workspace name on hover when the pill cuts or omits it (default: true)
	DockWorkspaceLabelMax  *int     `toml:"dock_workspace_label_max"`  // Cell cap on a workspace pill's label; 0 draws the whole name (default: 12)
	DockPrefixIndicator    string   `toml:"dock_prefix_indicator"`     // Where an armed leader shows: pill (default) or badge
	DockModePill           string   `toml:"dock_mode_pill"`            // What the mode pill shows while tiling is on: tiling (default) or input
	WindowModeIndicator    string   `toml:"window_mode_indicator"`     // What else shows window mode: bar (the dock alone, default), border or tint
	DockPillCaps           *bool    `toml:"dock_pill_caps"`            // Rounded caps on every dock pill (default: true; false draws flat pills)
	DockModeSplitLetter    *bool    `toml:"dock_mode_split_letter"`    // V or H after the tiling icon in the mode pill (default: true)
	DockModeIconWindow     *string  `toml:"dock_mode_icon_window"`     // Mode pill icon in window mode; "" draws none (default: the glyph set's)
	DockModeIconTerminal   *string  `toml:"dock_mode_icon_terminal"`   // Mode pill icon in terminal mode; "" draws none (default: the glyph set's)
	DockModeIconTiling     *string  `toml:"dock_mode_icon_tiling"`     // Mode pill icon while tiling is on; "" draws none (default: the glyph set's)
	DockCompact            bool     `toml:"dock_compact"`              // One-row dock with no rule (default: false)
	SessionColors          *bool    `toml:"session_colors"`            // Give each session its own colour on the rail and the switcher (default: true)
	SessionBorder          *bool    `toml:"session_border"`            // Carry that colour on every pane border too (default: false)
	GlobalSession          *bool    `toml:"global_session"`            // Offer a session that holds panes from several machines (default: true)
	NiriClickReveals       *bool    `toml:"niri_click_reveals"`        // Bring a clicked column fully on screen in the scrolling layout (default: true)
	NiriHoverReveals       *bool    `toml:"niri_hover_reveals"`        // With focus-follows-mouse on, bring the hovered column fully on screen (default: true)
	ZoomAnimation          *bool    `toml:"zoom_animation"`            // Slide a pane between its tile and the zoom box (default: true)
	AnimationSpeed         int      `toml:"animation_speed"`           // Percent window animations run at: 100 as shipped, 200 twice as fast (default: 100)
	ThemeTransition        string   `toml:"theme_transition"`          // How a theme change is shown: none, circle or fade (default: none)
	WorkspaceTransition    string   `toml:"workspace_transition"`      // Old name of motion.workspace; folded on load
	WorkspaceTransitionMs  *int     `toml:"workspace_transition_ms"`   // Old name of motion.workspace_ms; folded on load
	ThemeTransitionMs      int      `toml:"theme_transition_duration"` // Milliseconds a theme transition takes, 100 to 2000 (default: 450)
	ZoomBorderless         bool     `toml:"zoom_borderless"`           // A zoomed pane fills the whole pane region with no border (default: false)
	ZoomFollowsFocus       *bool    `toml:"zoom_follows_focus"`        // Hand the zoom to the pane the focus lands on (default: true)
	WindowButtonZoom       *bool    `toml:"window_button_zoom"`        // Carry the zoom control on a tiled pane's title bar (default: true)
	SidebarGitDirty        *bool    `toml:"git_dirty"`                 // Count changed and untracked paths in the rail's git section (default: true)
	Glyphs                 string   `toml:"glyphs"`                    // Chrome glyph set: default, unicode, heavy, ascii, or one from ~/.config/tuios/glyphs
	Gap                    int      `toml:"gap"`                       // Cells of empty space kept between neighbouring tiled panes (default: 0)
	DropPreview            string   `toml:"drop_preview"`              // What a BSP drag shows where the pane would land: fill, outline, off (default: outline)
	DropPreviewDelay       string   `toml:"drop_preview_delay"`        // How long the pointer rests on a drop zone before it shows: a duration such as 120ms, or 0 (default: 120ms)
	// TilingScheme is the BSP insertion scheme a workspace starts with the
	// first time it is tiled: spiral, longest_side, alternate or smart_split.
	// See TilingSchemes. A workspace that already has a tree keeps its own
	// scheme, set here, by a layout template, or by cycle_tiling_scheme;
	// changing this later does not move it. See GetOrCreateBSPTree.
	TilingScheme string `toml:"tiling_scheme"` // Default BSP insertion scheme for a new workspace (default: spiral)
	// MasterRatio and ScrollColumnWidth are percentages rather than fractions
	// because that is what a settings stepper and a CLI argument can carry: the
	// option registry holds ints, and "50" is a value a person types. The model
	// keeps the master ratio as the fraction the tilers want.
	MasterRatio       int `toml:"master_ratio"`        // Master pane width in the master-stack layout, percent of the screen (default: 50)
	ScrollColumnWidth int `toml:"scroll_column_width"` // New column width in the scrolling layout, percent of the screen (default: 55)
	ScrollColumnMax   int `toml:"scroll_column_max"`   // Highest that width may be set to, percent of the screen (default: 90, up to 100)
	// ScrollColumnPresets are the widths scroll_cycle_width steps through, in
	// percent of the screen, like niri's preset-column-widths. Empty keeps the
	// built-in 33, 50, 55, 67, 90 and 100.
	ScrollColumnPresets []int  `toml:"scroll_column_presets,omitempty"` // Widths scroll_cycle_width steps through, percent of the screen (default: built-in presets)
	ZoomSize            int    `toml:"zoom_size"`                       // How much of the screen a zoomed pane takes, percent (default: 95)
	PanelPadding        int    `toml:"panel_padding"`                   // Columns of surface padding inside every overlay panel (default: 2)
	ClockFormat         string `toml:"clock_format"`                    // Go time layout the clock overlay is drawn with (default: 15:04)
	DimUnfocused        int    `toml:"dim_unfocused"`                   // Percent an unfocused pane's content is carried toward its own ground (default: 0)
	DimMultifocus       bool   `toml:"dim_multifocus"`                  // Dim the panes in the multifocus set too (default: false)

	// DimForeground is a pointer because it defaults to true.
	DimForeground *bool `toml:"dim_foreground"` // Let dim_unfocused dim the pane's text too, not only its background (default: true)

	// MasterPosition, MasterCount and MasterGrid shape the master-stack layout
	// for a workspace nobody has changed at run time. The actions that change
	// them (cycle_master_position, add_master, remove_master and the rest) act
	// on the current workspace only, and the session keeps what they set.
	MasterPosition string `toml:"master_position"` // Side the master panes take: left, right, top, bottom or center (default: left)
	MasterCount    int    `toml:"master_count"`    // How many panes are masters (default: 1)
	MasterGrid     *bool  `toml:"master_grid"`     // With one master on the left, show four or more panes as a grid (default: true)
	// The backgrounds tuios paints on cells that have none of their own. Each
	// takes off, theme or #RRGGBB. background is the default for every
	// surface; a surface's own key overrides it, and empty follows it. See
	// ResolveBackground.
	Background             string `toml:"background"`               // Ground for every surface not set on its own (default: off)
	PaneBackground         string `toml:"pane_background"`          // Ground behind pane content (default: empty, follows background)
	DesktopBackground      string `toml:"desktop_background"`       // Ground behind and between panes (default: empty, follows background)
	WindowChromeBackground string `toml:"window_chrome_background"` // Ground under pane borders and title bars (default: empty, follows background)
	DockBackground         string `toml:"dock_background"`          // Ground under the dock (default: empty, follows background)

	// Legacy flat sidebar keys, superseded by the [appearance.sidebar] table.
	// migrateLegacySidebar folds them into it and clears them, so they are read
	// from an old file but never written back to a new one.
	SidebarEnabled     *bool  `toml:"sidebar_enabled,omitempty"`
	SidebarPosition    string `toml:"sidebar_position,omitempty"`
	SidebarWidth       int    `toml:"sidebar_width,omitempty"`
	SidebarShowWindows *bool  `toml:"sidebar_show_windows,omitempty"`
	SidebarShowGlyphs  *bool  `toml:"sidebar_show_glyphs,omitempty"`
	SidebarShowCounts  *bool  `toml:"sidebar_show_counts,omitempty"`

	// The tables are last so the TOML encoder emits them after every scalar key
	// of [appearance]; a table written mid-section would swallow the keys that
	// follow it.
	Scrollbar ScrollbarConfig `toml:"scrollbar"`
	// Selection is the [appearance.selection] table: the colours a pane uses to
	// mark text. See SelectionConfig.
	Selection SelectionConfig `toml:"selection"`
	Sidebar   SidebarConfig   `toml:"sidebar"`
}

// Click-to-type policies. See AppearanceConfig.ClickToType.
const (
	// ClickToTypeSingle enters terminal mode when a click on a pane's content
	// is released without a drag.
	ClickToTypeSingle = "single"
	// ClickToTypeDouble focuses on a single click and enters terminal mode only
	// on the second click of a double click.
	ClickToTypeDouble = "double"
	// ClickToTypeOff never changes mode from a click: the pane takes focus and
	// the keyboard stays with the window manager.
	ClickToTypeOff = "off"
)

// ClickToTypeModes lists the valid values for appearance.click_to_type.
var ClickToTypeModes = []string{ClickToTypeSingle, ClickToTypeDouble, ClickToTypeOff}

// Focus-follows-mouse pause keys. See AppearanceConfig.FocusFollowsMousePause.
const (
	// FocusFollowsMousePauseOff never pauses: hover always moves focus. The
	// empty string means the same.
	FocusFollowsMousePauseOff = "off"
	// FocusFollowsMousePauseCtrl pauses hover focus while Ctrl is held.
	FocusFollowsMousePauseCtrl = "ctrl"
	// FocusFollowsMousePauseAlt pauses hover focus while Alt is held.
	FocusFollowsMousePauseAlt = "alt"
)

// FocusFollowsMousePauseKeys lists the valid values for
// appearance.focus_follows_mouse_pause. Shift is left out on purpose: most
// terminals keep Shift plus the mouse for their own selection and never
// report it.
var FocusFollowsMousePauseKeys = []string{FocusFollowsMousePauseOff, FocusFollowsMousePauseCtrl, FocusFollowsMousePauseAlt}

// AutoEnterTerminalPolicy is appearance.auto_enter_terminal_on_focus.
// A leftover true/false from the unreleased bool shape unmarshals here
// rather than failing the whole config file: true becomes all, false off.
type AutoEnterTerminalPolicy string

// UnmarshalText accepts the three policies and the two bool leftovers.
func (p *AutoEnterTerminalPolicy) UnmarshalText(text []byte) error {
	switch s := string(text); s {
	case "true":
		*p = AutoEnterTerminalAll
	case "false":
		*p = AutoEnterTerminalOff
	default:
		*p = AutoEnterTerminalPolicy(s)
	}
	return nil
}

const (
	// AutoEnterTerminalOff never changes mode from a keyboard focus command.
	AutoEnterTerminalOff AutoEnterTerminalPolicy = "off"
	// AutoEnterTerminalTargeted enters terminal mode when a command picks a
	// pane (numbered select, directional arrows, scrolling left/right), not
	// when Tab or prefix n/p cycle through them.
	AutoEnterTerminalTargeted AutoEnterTerminalPolicy = "targeted"
	// AutoEnterTerminalAll enters terminal mode on every covered focus
	// command that actually moves focus, including next/prev window.
	AutoEnterTerminalAll AutoEnterTerminalPolicy = "all"
)

// AutoEnterTerminalModes lists the valid values for
// appearance.auto_enter_terminal_on_focus. off is first: it is the default,
// and the settings cycler draws the first accepted value for an unset enum.
var AutoEnterTerminalModes = []string{
	string(AutoEnterTerminalOff),
	string(AutoEnterTerminalTargeted),
	string(AutoEnterTerminalAll),
}

// BSP tiling insertion schemes. See AppearanceConfig.TilingScheme. The
// strings match layout.AutoScheme.String() and layout.ParseAutoScheme, which
// also parse a layout template's own tiling_scheme.
const (
	// TilingSchemeSpiral alternates the split axis by the depth of the window
	// being split, bspwm-style (default).
	TilingSchemeSpiral = "spiral"
	// TilingSchemeLongestSide splits across a window's longer side.
	TilingSchemeLongestSide = "longest_side"
	// TilingSchemeAlternate alternates the split axis by the tree's total
	// split count.
	TilingSchemeAlternate = "alternate"
	// TilingSchemeSmartSplit picks the axis from the target window's aspect
	// ratio, falling back to depth parity when neither side dominates.
	TilingSchemeSmartSplit = "smart_split"
)

// TilingSchemes lists the valid values for appearance.tiling_scheme, in the
// order cycle_tiling_scheme steps through them.
var TilingSchemes = []string{
	TilingSchemeSpiral,
	TilingSchemeLongestSide,
	TilingSchemeAlternate,
	TilingSchemeSmartSplit,
}

// Zen-mode policies. See AppearanceConfig.ZenMode.
const (
	// ZenModeDisabled keeps window borders always visible (default).
	ZenModeDisabled = "disabled"
	// ZenModeAlways hides window borders at all times.
	ZenModeAlways = "always"
	// ZenModeMouse hides window borders while the mouse is idle, revealing
	// them while the pointer is moving or any mouse button is held.
	ZenModeMouse = "mouse"
)

// ZenModeModes lists the valid values for appearance.zen_mode.
var ZenModeModes = []string{ZenModeDisabled, ZenModeAlways, ZenModeMouse}

// Link policies. See AppearanceConfig.Links.
//
// The three values answer one question: what counts as a link the pointer may
// pick up. A program that emits OSC 8 has said outright that a run of cells is
// a link and where it points, so "marked" trusts only that. Almost no program
// does, though, and the links a person actually reads in a pane are plain text,
// so "all" also finds bare URLs (http, https, ftp, file, ssh, git) in plain
// text, with the detector hints mode uses. "off" is for anyone who
// wants the pointer to leave pane content alone.
const (
	// LinksOff finds no links at all.
	LinksOff = "off"
	// LinksMarked finds only OSC 8 hyperlinks.
	LinksMarked = "marked"
	// LinksAll also finds bare URLs in plain text.
	LinksAll = "all"
)

// LinkModes lists the valid values for appearance.links.
var LinkModes = []string{LinksOff, LinksMarked, LinksAll}

// Link clicks. See AppearanceConfig.LinkClick.
//
// The click has to reach tuios to do anything, and the outer terminal decides
// that. Every common terminal keeps shift+click for itself while a program
// tracks the mouse (it is the xterm "bypass" modifier), so shift+click alone
// opened links only in terminals that pass it on. Ctrl+click reaches tuios in
// most terminals, which is why both is the default.
const (
	// LinkClickBoth opens a link on ctrl+click and on shift+click.
	LinkClickBoth = "both"
	// LinkClickCtrl opens a link on ctrl+click only.
	LinkClickCtrl = "ctrl"
	// LinkClickShift opens a link on shift+click only.
	LinkClickShift = "shift"
	// LinkClickOff never opens a link from a click. Hints still can.
	LinkClickOff = "off"
)

// LinkClickModes lists the valid values for appearance.link_click.
var LinkClickModes = []string{LinkClickBoth, LinkClickCtrl, LinkClickShift, LinkClickOff}

// Link hover policies. See AppearanceConfig.LinkHover.
//
// A pane whose program tracks the mouse owns plain clicks over its content, so
// the default keeps the hover underline off there: an underline a plain click
// would not honour is a promise tuios does not keep. "always" draws the hover
// anyway, for a setup where the guest tracks the mouse and the links are meant
// for the modifier click.
const (
	// LinkHoverSafe keeps the hover off where the guest owns the pointer.
	LinkHoverSafe = "safe"
	// LinkHoverAlways draws the hover wherever the pointer finds a link.
	LinkHoverAlways = "always"
)

// LinkHoverModes lists the valid values for appearance.link_hover.
var LinkHoverModes = []string{LinkHoverSafe, LinkHoverAlways}

// Link labels. See AppearanceConfig.LinkLabel. Off hides the label that
// names the address and the click. The underline and the click stay.
const (
	// LinkLabelOn shows the label under a hovered link.
	LinkLabelOn = "on"
	// LinkLabelOff hides it.
	LinkLabelOff = "off"
)

// LinkLabelModes lists the valid values for appearance.link_label.
var LinkLabelModes = []string{LinkLabelOn, LinkLabelOff}

// Window control styles. See AppearanceConfig.WindowButtonStyle.
const (
	// WindowButtonStylePill draws the controls as black glyphs on a filled pill
	// in the border's colour, capped with powerline half circles.
	WindowButtonStylePill = "pill"
	// WindowButtonStyleDots draws them as macOS traffic lights: three unlabelled
	// discs in red, yellow and green, sitting straight on the border, showing
	// their symbols while the pointer is on them.
	WindowButtonStyleDots = "dots"
)

// WindowButtonStyles lists the valid values for appearance.window_button_style.
var WindowButtonStyles = []string{WindowButtonStylePill, WindowButtonStyleDots}

// Which end of the title bar the controls sit on. See
// AppearanceConfig.WindowButtonPosition.
const (
	// WindowButtonPositionRight puts them against the border's trailing corner,
	// which is where Windows and most Linux desktops put them.
	WindowButtonPositionRight = "right"
	// WindowButtonPositionLeft puts them against the leading corner, the way
	// macOS does.
	WindowButtonPositionLeft = "left"
)

// WindowButtonPositions lists the valid values for
// appearance.window_button_position.
var WindowButtonPositions = []string{WindowButtonPositionRight, WindowButtonPositionLeft}

// Scrollbar styles. See ScrollbarConfig.Style.
const (
	// ScrollbarStyleThin floats a hairline thumb over the pane's last content
	// column and draws nothing else.
	ScrollbarStyleThin = "thin"
	// ScrollbarStyleTrack draws a full-height track behind a block thumb
	// positioned to the half cell, after opentui's ScrollBar.
	ScrollbarStyleTrack = "track"
)

// ScrollbarStyles lists the valid values for appearance.scrollbar.style.
var ScrollbarStyles = []string{ScrollbarStyleThin, ScrollbarStyleTrack}

// Scrollbar tints. See ScrollbarConfig.Tint.
const (
	// ScrollbarTintQuiet draws the bar in the pane's own ink dimmed toward the
	// pane's own background: a mid-grey thumb on a dark theme, a mid-grey thumb
	// on a light one, and no hue of its own either way.
	ScrollbarTintQuiet = "quiet"
	// ScrollbarTintBorder draws the focused pane's bar in the colour its border
	// is drawn in, or in its accent when it has one.
	ScrollbarTintBorder = "border"
	// ScrollbarTintMuted draws every bar in the unfocused border grey.
	ScrollbarTintMuted = "muted"
)

// ScrollbarTints lists the keyword values for appearance.scrollbar.tint; a
// #RRGGBB literal is also accepted.
var ScrollbarTints = []string{ScrollbarTintQuiet, ScrollbarTintBorder, ScrollbarTintMuted}

// Backgrounds. See AppearanceConfig.Background and ResolveBackground.
const (
	// BackgroundOff paints nothing: a cell left on the default background
	// shows the host terminal through it. The default.
	BackgroundOff = "off"
	// BackgroundTheme paints the active theme's background, and the theme's
	// foreground on text left in the default colour. With no theme set there
	// is no background to paint, so it behaves as off.
	BackgroundTheme = "theme"
)

// Backgrounds lists the keyword values every background option takes; a
// #RRGGBB literal is also accepted, and a surface's own option also takes
// empty, which follows appearance.background.
var Backgrounds = []string{BackgroundOff, BackgroundTheme}

// PaneBackgroundOff is the pane background's name from before the other
// surfaces had one. It is the same value as BackgroundOff.
const PaneBackgroundOff = BackgroundOff

// ScrollbarTrackNone is the track value that draws no track at all, which is
// what the thin style looked like before it grew one.
const ScrollbarTrackNone = "none"

// ScrollbarConfig is the pane scrollbar's own table. hide_scrollbar predates it
// and stays where it is, so existing files keep working. Every key here is
// optional and an absent one takes the style's own default, so a file written
// before the table grew renders exactly what the release documents.
type ScrollbarConfig struct {
	Style string `toml:"style"` // thin, track (default: track)
	Thumb string `toml:"thumb"` // one-cell glyph (default: thin ▐, track █, ASCII |)
	Track string `toml:"track"` // one-cell glyph or none (default: thin ▕, track the surface fill, ASCII none)
	Tint  string `toml:"tint"`  // quiet, border, muted, #RRGGBB (default: quiet)
}

// SelectionConfig holds the [appearance.selection] table: the colours a pane
// paints over its own output to mark text.
//
// All four were fixed hex literals in the render loop. They are the one part
// of a pane's colours tuios chooses rather than the program running in it, so
// they are the one part a person cannot fix by changing their theme, and the
// selection colour in particular sat over every pane in a violet nothing else
// on screen used.
//
// A background is a colour literal. A foreground may also be empty, which
// leaves the text the colour the program wrote it in and tints only the
// background behind it, the way a browser or an editor marks a selection.
type SelectionConfig struct {
	// Bg and Fg are the selection in copy mode's visual state.
	Bg string `toml:"bg"`
	Fg string `toml:"fg"`
	// Bold draws selected text bold as well. Off by default: the background
	// already says what is selected, and reweighting the text moves it.
	Bold *bool `toml:"bold"`
	// SearchBg is every match of a search, and MatchBg is the one the cursor
	// is on. Two colours because "where are the matches" and "which one am I
	// on" are two questions, and one colour answers only the first.
	SearchBg string `toml:"search_bg"`
	SearchFg string `toml:"search_fg"`
	MatchBg  string `toml:"match_bg"`
	MatchFg  string `toml:"match_fg"`
	// CursorBg is the block copy mode draws where its cursor is.
	CursorBg string `toml:"cursor_bg"`
	CursorFg string `toml:"cursor_fg"`
	// Flash sweeps a band of light over text that was just copied. Copying is
	// the one gesture in a terminal with no result to look at: the text does
	// not change and the selection usually disappears.
	Flash *bool `toml:"flash"`
	// FlashMs is how long one sweep takes, and FlashColor is the light.
	FlashMs    int    `toml:"flash_ms,omitempty"`
	FlashColor string `toml:"flash_color,omitempty"`
	// FlashStyle is the shape the sweep takes: diagonal, diagonal-reverse,
	// horizontal or vertical. Which one reads best depends on what is usually
	// copied, so it is a choice rather than a constant.
	FlashStyle string `toml:"flash_style,omitempty"`
	// MultiFormat is the format multi copy mode yanks in until the format
	// key changes it: plain, markdown or json.
	MultiFormat string `toml:"multi_format,omitempty"`
	// CopyEntry is where copy mode puts its cursor when it starts: "cursor"
	// (the terminal cursor, as tmux does) or "center" (the middle row).
	CopyEntry string `toml:"copy_entry,omitempty"`
	// OSC52Write says what happens when a program in a pane sets the
	// clipboard with OSC 52: off, ask, focused or on. See OSC52WriteModes.
	OSC52Write string `toml:"osc52_write,omitempty"`
	// CopyCommand is a command every copy-mode yank pipes the selection
	// through, as tmux's copy-command. Empty copies the selection as it is.
	CopyCommand string `toml:"copy_command,omitempty"`
}

// SidebarConfig holds the [appearance.sidebar] table: everything about the
// vertical session rail. Each toggle is a pointer so nil can mean "unset, use
// the default" and an explicit false survives a reload.
type SidebarConfig struct {
	Enabled        *bool  `toml:"enabled"`          // Show the rail (default: true)
	PerSession     *bool  `toml:"per_session"`      // Each session keeps its own shown or hidden rail; off, a toggle applies to every session (default: false)
	Position       string `toml:"position"`         // Edge: left, right, hidden (default: right)
	Width          int    `toml:"width"`            // Preferred width in columns for a wide screen (default: 24)
	MarqueePauseMS int    `toml:"marquee_pause_ms"` // Milliseconds a hovered row holds still before its title moves (default: 900, min: 0, max: 10000)
	MarqueeStepMS  int    `toml:"marquee_step_ms"`  // Milliseconds each one-cell step of the marquee is held (default: 220, min: 20, max: 2000)
	GitRefreshMS   int    `toml:"git_refresh_ms"`   // Milliseconds between the git section's looks at a directory it shows (default: 2000, min: 500, max: 60000)
	ShowWindows    *bool  `toml:"show_windows"`     // The terminals section (default: true)
	ShowGlyphs     *bool  `toml:"show_glyphs"`      // Agent-state glyph on each row (default: true)
	ShowCounts     *bool  `toml:"show_counts"`      // Window count on each session row (default: true)
	ShowNumbers    *bool  `toml:"show_numbers"`     // Switch number ahead of each session name (default: false)
	ShowAgents     *bool  `toml:"show_agents"`      // Agents section at the rail's bottom (default: true)
	// Workspaces named the workspace chip band, which the rail no longer draws:
	// panes say which workspace they are on with a tag of their own, and
	// switching stays on the dock and alt+1..9. Still parsed so an existing
	// config file loads unchanged; validation warns once and nothing reads it.
	Workspaces string `toml:"workspaces"`
	Marquee    *bool  `toml:"marquee"`  // Scroll a hovered row's overflowing title (default: true)
	Tooltips   *bool  `toml:"tooltips"` // Label the collapsed strip on hover (default: true)
	// Peek shows a session's panes in the terminals section while the pointer
	// or the rail cursor rests on that session's row (default: true).
	Peek *bool `toml:"peek"`
	// Sections is the rail's layout: which sections it stacks, in what order,
	// and the share of it each may claim. See SidebarDefaultSections.
	Sections string `toml:"sections"`
	// FileIcons draws a nerd font icon per file type in the files section
	// (default: true).
	FileIcons *bool `toml:"file_icons"`
	// FileIconColors draws each of those icons in its file type's own colour
	// (default: true).
	FileIconColors *bool `toml:"file_icon_colors"`
	// FilesGitStatus marks the files git sees as changed in the files
	// section (default: true).
	FilesGitStatus *bool `toml:"files_git_status"`
	// FolderClick is what a click on a folder row does: navigate, cd or both
	// (default: navigate).
	FolderClick string `toml:"folder_click"`
	// FileDrag lets a row of the files section be dragged into a pane to
	// paste its path (default: true).
	FileDrag *bool `toml:"file_drag"`
	// FilesStyle is how the files section draws: list or tree (default:
	// list). See SidebarFilesStyles.
	FilesStyle string `toml:"files_style"`
	// HeaderCase is how the rail's section headers read: lowercase or uppercase
	// (default: lowercase). See RailHeaderCases.
	HeaderCase string `toml:"header_case"`
	// RowStyle is how the row you are on is marked: bar, marker, underline or
	// pill (default: bar). See RailRowStyles.
	RowStyle string `toml:"row_style"`
	// HeaderStyle is how a section header is drawn: auto, plain, rule, pill
	// or icon (default: auto). See RailHeaderStyles.
	HeaderStyle string `toml:"header_style"`
	// Density is the space between the rail's sections: normal or roomy
	// (default: normal). See RailDensities.
	Density string `toml:"density"`
	// Editor is the terminal editor command for files (default: $EDITOR,
	// $VISUAL or vi).
	Editor string `toml:"editor"`
	// FileActions lets the files section create, rename, delete, copy, cut and
	// paste (default: true).
	FileActions *bool `toml:"file_actions"`
	// FileDelete is where a delete sends the file: trash or permanent
	// (default: trash).
	FileDelete string `toml:"file_delete"`
	// Background is the ground painted under the rail: off, theme or
	// #RRGGBB, and empty follows appearance.background (default: empty).
	Background string `toml:"background"`
	// CursorBackground is the ground of the row under the rail's cursor
	// while the rail has the keyboard: a colour, and empty keeps the
	// palette's own (default: empty).
	CursorBackground string `toml:"cursor_background"`
	// AgentRow is the [appearance.sidebar.agent_row] table: the tokens an
	// agent row draws and the value rules that colour them. Decoded as generic
	// TOML and read by ParseSidebarAgentRow, so a wrong value in it is a
	// warning rather than a config file that will not load.
	AgentRow map[string]any `toml:"agent_row"`
	// AgentRestFold is how long an agent row rests before the rail folds it
	// into one line: a duration, or off (default: 1h).
	AgentRestFold string `toml:"agent_rest_fold"`
	// SubagentRows is how an agent row shows its subagents: rows, one row
	// each under it, or count, the count alone (default: rows).
	SubagentRows string `toml:"subagent_rows"`
	// SubagentCollapse is whether a heading line over an agent's subagents
	// folds them: off, expanded or collapsed (default: off). See
	// sidebar_subagents.go for these and the three keys after it.
	SubagentCollapse string `toml:"subagent_collapse"`
	// SubagentFields is the fields each subagent row draws, a comma list of
	// mark, name, type, time and note (default: mark,name,time,note).
	SubagentFields string `toml:"subagent_fields"`
	// SubagentMaxRows is the most lines one agent's subagents take, the
	// "+N more" line included. Zero is no limit (default: 0).
	SubagentMaxRows int `toml:"subagent_max_rows"`
	// SubagentHideFinished hides a finished subagent's row this long after it
	// ended: a duration, or off (default: off).
	SubagentHideFinished string `toml:"subagent_hide_finished"`
	// GroupMain gives each repository a row of its own, with its main checkout
	// (the session whose directory is the repository itself, usually on main or
	// master) under that row with the worktrees. By default the main checkout's
	// row is the repository's row and the worktrees hang off it (default: false).
	GroupMain *bool `toml:"group_main"`
	// Custom is the [appearance.sidebar.custom] table: the command whose
	// output the custom section draws, its heading, and when it runs. Read
	// from the file only; see SidebarCustomConfig for why.
	Custom SidebarCustomConfig `toml:"custom"`
	// Pane is the [appearance.sidebar.pane] table: the program the pane
	// section runs, its heading and its height. Read from the file only, for
	// the reason Custom is. See sidebar_pane.go.
	Pane SidebarPaneConfig `toml:"pane"`
	// Left and Right independently configure rails on the two screen edges.
	// When absent, the existing rail still lives at Position with its existing
	// settings. A new edge must be explicitly enabled; see sidebar_edges.go.
	Left  *SidebarEdgeConfig `toml:"left,omitempty"`
	Right *SidebarEdgeConfig `toml:"right,omitempty"`
}

// Tape autorun modes. See TapeConfig.Autorun.
const (
	TapeAutorunOff  = "off"
	TapeAutorunAsk  = "ask"
	TapeAutorunAuto = "auto"
)

// TapeAutorunModes lists the valid values for tape.autorun.
var TapeAutorunModes = []string{TapeAutorunOff, TapeAutorunAsk, TapeAutorunAuto}

// HooksConfig holds shell command hooks for events.
type HooksConfig map[string]any

// KeybindingsConfig holds all keybinding configurations
type KeybindingsConfig struct {
	// Preset is the keys of another multiplexer, applied over the tuios
	// defaults: "tuios" (or empty), "tmux". See preset.go.
	Preset    string `toml:"preset,omitempty"`
	LeaderKey string `toml:"leader_key"` // Leader key for prefix commands (default: ctrl+b, or the preset's)
	// LeaderTwice is what the leader pressed two times does: "send" (the
	// default) sends the leader to the pane in terminal mode and cancels in
	// window mode; "last_workspace" goes back to the last workspace, as
	// screen's C-a C-a does. send_prefix sends the leader either way. A
	// prefix_mode binding on the leader key wins over both (issue #866).
	LeaderTwice string `toml:"leader_twice,omitempty"`
	// KeyboardLayout is the layout tuios assumes for a key the terminal does
	// not describe: "us" (the default when empty) or "other". With "us" a
	// binding on opt+shift+7 also matches opt+&, because & is Shift+7 on a US
	// keyboard. "other" turns that off, for AZERTY, QWERTZ and other layouts
	// where those keys sit elsewhere (issue #575). A terminal that reports the
	// layout under the Kitty protocol is read from that report either way.
	KeyboardLayout string `toml:"keyboard_layout,omitempty"`
	// OptionGlyphs is what a character composed with macOS Option does.
	// "alt" runs the Option binding it stands for on a US layout only when the
	// terminal reports the Alt bit with it, and sends a bare character to the
	// pane: £ is Shift and 3 on a UK keyboard (issue #746). "bind" also runs
	// it for a bare character, which Terminal.app and iTerm2 send as they
	// ship. "type" always sends it to the pane, for a user who composes with
	// Option on purpose (issue #566). "auto" (the default when empty) is
	// "bind" when keyboard_layout is "us" or, with keyboard_layout unset, the
	// Mac's input source is US or ABC, and "alt" otherwise.
	OptionGlyphs string `toml:"option_glyphs,omitempty"`
	// Lock is zellij's locked mode. When true, terminal mode gives every key
	// to the focused pane except the leader: no terminal_mode key, no global
	// key, no workspace chord and no hold key. The leader unlocks for one
	// action, and tuios locks again when it is done. A repeatable action (see
	// Repeat) keeps its menu open until esc, and that menu takes only the
	// repeatable actions. Unset is false, or the preset's.
	Lock *bool `toml:"lock,omitempty"`
	// WindowMode false turns window-management mode off (discussion #2249).
	// The client stays in terminal mode with a pane in focus: every action
	// goes through the leader, the palette, the mouse and the dock, and the
	// keys that enter window mode only say once that it is off. Unset is
	// true. See WindowModeOn and app/window_mode_off.go.
	WindowMode *bool `toml:"window_mode,omitempty"`
	// NestExitKey is the key that ends nest mode, the mode the nest
	// action turns on, in which the focused pane gets every key, the leader
	// included, as tmux-matryoshka's prefix Enter does. Empty is
	// DefaultNestExitKey.
	NestExitKey string `toml:"nest_exit_key,omitempty"`
	// Repeat lists the actions that stay armed after the leader, as tmux's
	// bind -r does: the same key pressed again inside
	// appearance.prefix_repeat_time runs the action again without the leader.
	// Unset is DefaultPrefixRepeat. An empty list turns repeat off for every
	// action. A name that is no action does nothing.
	Repeat           []string            `toml:"repeat,omitempty"`
	WindowManagement map[string][]string `toml:"window_management"`
	Workspaces       map[string][]string `toml:"workspaces"`
	Layout           map[string][]string `toml:"layout"`
	ModeControl      map[string][]string `toml:"mode_control"`
	System           map[string][]string `toml:"system"`
	Navigation       map[string][]string `toml:"navigation"`
	RestoreMinimized map[string][]string `toml:"restore_minimized"`
	PrefixMode       map[string][]string `toml:"prefix_mode"`
	WindowPrefix     map[string][]string `toml:"window_prefix"`
	MinimizePrefix   map[string][]string `toml:"minimize_prefix"`
	WorkspacePrefix  map[string][]string `toml:"workspace_prefix"`
	DebugPrefix      map[string][]string `toml:"debug_prefix"`
	TapePrefix       map[string][]string `toml:"tape_prefix"`
	LayoutPrefix     map[string][]string `toml:"layout_prefix"`
	// TuiosPrefix is the tuios menu, the leader then prefix_tuios's key. A
	// preset puts the tuios features whose keys it takes here. Empty without
	// a preset.
	TuiosPrefix map[string][]string `toml:"tuios_prefix,omitempty"`
	// Menus are the which-key menus, each opened by binding the action
	// open_menu:NAME in any section, so menus nest as deep as the config
	// does. None ships: see menus.go. The loader adds the [menus.NAME]
	// tables with keyed rows (menus_config.go); [keybindings.menus.NAME] is
	// the older spelling of a menu, read as it was.
	Menus map[string]MenuConfig `toml:"menus,omitempty"`
	// Modes are the key modes, each turned on by binding the action
	// enter_mode:NAME in any section. None ships: see key_modes.go.
	Modes        map[string]ModeConfig `toml:"modes,omitempty"`
	TerminalMode map[string][]string   `toml:"terminal_mode"` // Direct keybinds in terminal mode (no prefix required)
	// Global binds are consulted in window mode and in terminal mode alike, so
	// the palette and the launcher answer to one key wherever the user is. They
	// are a section of their own rather than entries in terminal_mode because
	// they are not terminal-mode-only, and rather than literals in the input
	// path because a key nobody can rebind is a key nobody can inspect.
	Global map[string][]string `toml:"global"`
	// Command is the [[keybindings.command]] entries: a key that runs a
	// command the user writes. See command_keys.go.
	Command []CommandBinding `toml:"command,omitempty"`
	// CopyPipe is the [[keybindings.copy_pipe]] entries: a copy-mode key
	// that pipes the selection through a command. See copy_pipe.go.
	CopyPipe []CopyPipeBinding `toml:"copy_pipe,omitempty"`
	// Script binds are live only while a .tape is playing back. Its own section
	// because it is its own keyboard context: sharing ctrl+p with the palette by
	// default is not a conflict, since only one of the two contexts is ever
	// active.
	Script map[string][]string `toml:"script"`
	// Lists binds the keys that move the cursor in every list: the palette,
	// the pickers, the launcher and the settings page. An action named here
	// replaces its default keys, and one set to [] has none. A single printable
	// character is a letter key, read only by a list with no filter to type
	// into. See getDefaultListsKeybinds.
	Lists map[string][]string `toml:"lists"`
	// Sidebar binds are looked up only while the rail owns the keyboard
	// (SidebarFocused), through Action(TableSidebar). They are deliberately kept out
	// of buildMappings: that flattens sections into the global keymap, which would
	// leak rail keys (j/k/h/l/enter) onto panes.
	Sidebar map[string][]string `toml:"sidebar"`
	// SidebarFiles binds are looked up before Sidebar, and only while the rail's
	// cursor is on a row of the files section. See
	// getDefaultSidebarFilesKeybinds for why they are not in Sidebar.
	SidebarFiles map[string][]string `toml:"sidebar_files"`
	// SidebarAgents binds are looked up before Sidebar, and only while the
	// rail's cursor is on an agent row. See getDefaultSidebarAgentsKeybinds.
	SidebarAgents map[string][]string `toml:"sidebar_agents"`
	// QuickLook binds are looked up before the rail's own while the file preview
	// is open, and QuickLookInside while the keyboard is inside the file. See
	// getDefaultQuickLookKeybinds.
	QuickLook       map[string][]string `toml:"quick_look"`
	QuickLookInside map[string][]string `toml:"quick_look_inside"`
	// Inbox binds are live while the Inbox is open and its selector line is
	// not, through Action(TableInbox). The digits 1 to 9 are not in it: they
	// answer a held approval or a question by its number, which is the number
	// the prompt itself shows. See getDefaultInboxKeybinds.
	Inbox map[string][]string `toml:"inbox"`
	// InboxPeek binds are live while a prompt is open over the Inbox and its
	// text line is not. A scope of its own because d dismisses in the list and
	// denies in the peek.
	InboxPeek map[string][]string `toml:"inbox_peek"`
	// Mail binds are live while the mailbox is open and no reply is being
	// written.
	Mail map[string][]string `toml:"mail"`
	// Transfers binds are live while the Copies panel is open: the copies
	// between machines. See getDefaultTransfersKeybinds.
	Transfers map[string][]string `toml:"transfers"`
	// Files binds are live while the Files view is open and no line is being
	// typed in it. See getDefaultFilesKeybinds.
	Files map[string][]string `toml:"files"`
	// CopyMode binds are live while a pane is in copy mode, in normal and
	// visual selection. Copy mode's vim motions are fixed keys and are not
	// here. See getDefaultCopyModeKeybinds.
	CopyMode map[string][]string `toml:"copy_mode"`
	// Review binds are live while the review overlay is open and no note is
	// being typed: its hunk and file motions. See getDefaultReviewKeybinds.
	Review map[string][]string `toml:"review"`
	// GUI binds are read only by a native GUI client (tuios-gpui), through
	// the GUI bridge's keybinds event. They are desktop chords that need no
	// leader, such as ctrl+shift+t. The terminal client never looks them up,
	// so they take no key from it. See gui_keybinds.go.
	GUI map[string][]string `toml:"gui"`
}

// DefaultConfig returns the default configuration
func DefaultConfig() *UserConfig {
	cfg := &UserConfig{
		Motion: MotionConfig{
			Workspace: WorkspaceTransitionSlide, WorkspaceMs: new(WorkspaceTransitionMsDefault),
			Layout: MotionSwitchOn, LayoutMs: new(int(DefaultAnimationDuration.Milliseconds())),
			Zoom: MotionSwitchOn, ZoomMs: new(int(FastAnimationDuration.Milliseconds())),
			Overlays: MotionSwitchOn, OverlaysMs: new(int(OverlayFadeDuration.Milliseconds())),
			Sidebar: MotionSwitchOn,
			Scroll:  MotionSwitchOn, ScrollMs: new(int(DefaultAnimationDuration.Milliseconds())),
			Copy: MotionSwitchOn, Confetti: MotionSwitchOn,
		},
		Appearance: AppearanceConfig{
			BorderStyle:              "rounded",
			CellFrames:               CellFramesAll,
			ZenMode:                  ZenModeDisabled,
			Links:                    LinksAll,
			LinkClick:                LinkClickBoth,
			LinkHover:                LinkHoverSafe,
			LinkLabel:                LinkLabelOn,
			DropPreview:              DropPreviewOutline,
			DropPreviewDelay:         DefaultDropPreviewDelay.String(),
			HideWindowButtons:        false,
			WindowButtonStyle:        WindowButtonStyleDots,
			WindowButtonPosition:     WindowButtonPositionLeft,
			ScrollbackLines:          10000,
			ScrollLines:              3,
			DockbarPosition:          DefaultDockbarPosition,
			DockPrefixIndicator:      DefaultDockPrefixIndicator,
			DockModePill:             DefaultDockModePill,
			WindowModeIndicator:      DefaultWindowModeIndicator,
			WindowTitlePosition:      DefaultWindowTitlePosition,
			WindowTitleStyle:         DefaultWindowTitleStyle,
			WindowTitleAlign:         DefaultWindowTitleAlign,
			PreferredShell:           "",
			ClickToType:              ClickToTypeDouble,
			FocusFollowsMousePause:   FocusFollowsMousePauseOff,
			KittyPlaceholders:        KittyPlaceholdersAuto,
			ImageSymbols:             ImageSymbolsAuto,
			AutoEnterTerminalOnFocus: AutoEnterTerminalOff,
			Glyphs:                   theme.GlyphSetNone,
			Motion:                   MotionFull,
			ModalDim:                 new(ModalDimDefault),
			PopupDim:                 new(PopupDimDefault),
			PanelPadding:             overlay.DefaultPanelPadding,
			ClockFormat:              DefaultClockFormat,
			TilingScheme:             TilingSchemeSpiral,
			MasterRatio:              MasterRatioDefault,
			MasterPosition:           MasterPositionLeft,
			MasterCount:              MasterCountDefault,
			ScrollColumnWidth:        ScrollColumnWidthDefault,
			ScrollColumnMax:          ScrollColumnWidthMax,
			ZoomSize:                 ZoomSizeDefault,
			AnimationSpeed:           AnimationSpeedDefault,
			ThemeTransition:          ThemeTransitionNone,
			ConfirmClose:             ConfirmCloseNever,
			ThemeTransitionMs:        ThemeTransitionMsDefault,
			NiriScrollCells:          NiriScrollCellsDefault,
			IdleFPS:                  IdleFPSDefault,
			MultiCopyDim:             MultiCopyDimDefault,
			SearchMaxMatches:         SearchMaxMatchesDefault,
			WhichKeyDelayMS:          WhichKeyDelayMSDefault,
			TooltipDelayMS:           TooltipDelayMSDefault,
			ZenRevealMS:              ZenRevealMSDefault,
			PastePreviewMS:           PastePreviewMSDefault,
			ChordTimeoutMS:           ChordTimeoutMSDefault,
			PrefixRepeatTime:         new(PrefixRepeatTimeDefault),
			Scrollbar:                ScrollbarConfig{Style: ScrollbarStyleTrack, Tint: ScrollbarTintQuiet},
			Background:               BackgroundOff,
			Selection: SelectionConfig{
				Bg: DefaultSelectionBg, Fg: DefaultSelectionFg,
				SearchBg: DefaultSearchBg, SearchFg: DefaultSearchFg,
				MatchBg: DefaultMatchBg, MatchFg: DefaultMatchFg,
				CursorBg: DefaultCopyCursorBg, CursorFg: DefaultCopyCursorFg,
				Flash: new(true), FlashMs: CopyFlashMsDefault,
				FlashColor: DefaultCopyFlashColor, FlashStyle: DefaultCopyFlashStyle,
				MultiFormat: MultiCopyFormatPlain, CopyEntry: CopyEntryCursor,
				OSC52Write: OSC52WriteFocused,
			},
			NvimNavigation: new(false),
			FocusWrap:      new(false),
			Sidebar: SidebarConfig{
				// A fresh pointer per call, so a caller that flips it in place
				// cannot change the next DefaultConfig.
				Enabled:        new(true),
				Position:       DefaultSidebarPosition,
				Width:          SidebarDefaultWidth,
				GitRefreshMS:   SidebarGitRefreshMSDefault,
				MarqueePauseMS: MarqueePauseMSDefault,
				MarqueeStepMS:  MarqueeStepMSDefault,
				Sections:       SidebarDefaultSections,
				FolderClick:    SidebarFolderClickNavigate,
				FilesStyle:     SidebarFilesList,
				HeaderCase:     RailHeaderLowercase,
				RowStyle:       RailRowBar,
				HeaderStyle:    RailHeaderAuto,
				Density:        RailDensityNormal,
				FileDelete:     SidebarFileDeleteTrash,
				AgentRestFold:  "1h",
				SubagentRows:   SidebarSubagentRowsRows,
				// The other subagent keys as they ship: no heading line, the
				// row's four fields, no cap and no early hide.
				SubagentCollapse:     SidebarSubagentCollapseOff,
				SubagentFields:       DefaultSubagentFields,
				SubagentHideFinished: SubagentHideOff,
			},
		},
		Daemon: DaemonConfig{
			LogLevel:                    "off",
			ResumeAgents:                ResumeAgentsAsk,
			WindowSize:                  WindowSizeLatest,
			Display:                     DisplayFollow,
			KeepAwake:                   KeepAwakeOff,
			AgentDetectSeconds:          2,
			AgentStallSeconds:           30,
			SubagentFadeSeconds:         60,
			CleanupSeconds:              30,
			PRPollSeconds:               60,
			TransferKeepSeconds:         1800,
			SaveSeconds:                 DefaultSaveSeconds,
			ExecTimeoutSeconds:          DefaultExecTimeoutSeconds,
			HostHeartbeatSeconds:        DefaultHostHeartbeatSeconds,
			HostHeartbeatTimeoutSeconds: DefaultHostHeartbeatTimeoutSeconds,
			HostCallTimeoutSeconds:      DefaultHostCallTimeoutSeconds,
			ReconnectSeconds:            DefaultReconnectSeconds,
		},
		Startup: StartupConfig{
			OpenDefaultWindow:   false,
			Tiled:               true,
			StartInTerminalMode: false,
			Layout:              LayoutModeBSP,
			Daemon:              true,
		},
		Mouse:         MouseConfig{DoubleClickMS: MouseDoubleClickDefault, DragThreshold: MouseDragThresholdDefault},
		Debug:         DebugConfig{ShowKeyCount: ShowKeyCountDefault},
		Notifications: NotificationsConfig{RateLimitMS: NotifyRateLimitMSDefault, BellRateLimitMS: BellRateLimitMSDefault},
		Dock:          DockConfig{MeterIntervalMS: DockMeterIntervalMSDefault},
		Tape: TapeConfig{
			BannerMS:     TapeBannerMSDefault,
			DoneLingerMS: TapeDoneLingerMSDefault,
			Autorun:      TapeAutorunAsk,
			AutoReview:   false,
		},
		Screenshot:   defaultScreenshotConfig(),
		Screensaver:  defaultScreensaverConfig(),
		Spotlight:    defaultSpotlightConfig(),
		Hints:        defaultHintsConfig(),
		Scratch:      defaultScratchConfig(),
		PiP:          defaultPiPConfig(),
		SSH:          defaultSSHConfig(),
		Mermaid:      MermaidConfig{Theme: "tuios", Background: "theme"},
		Panes:        defaultPanesConfig(),
		PasteBuffers: defaultPasteBuffersConfig(),
		Review:       defaultReviewConfig(),
		Agents: AgentsConfig{
			ViewList:          AgentsViewListColumn,
			Mermaid:           AgentsMermaidAuto,
			NameHint:          NameHintOn,
			Askpass:           NameHintOn,
			CardPreview:       CardPreviewAuto,
			AskWaitSeconds:    DefaultAskWaitSeconds,
			UndoWindowSeconds: DefaultUndoWindowSeconds,
		},
		Tasks: TasksConfig{
			AttachmentMaxMiB: AttachmentMaxMiBDefault, AttachmentsPerCard: AttachmentsPerCardDefault,
			AttachmentSessionMiB: AttachmentSessionMiBDefault,
		},
		Shell: ShellConfig{Integration: ShellIntegrationAuto},
		Files: FilesConfig{
			OpenCopyAskMB:    DefaultOpenCopyAskMB,
			OpenCopyMaxMB:    DefaultOpenCopyMaxMB,
			OpenCopyKeepDays: DefaultOpenCopyKeepDays,
			DropKeepHours:    DefaultDropKeepHours,
			DropKeepMB:       DefaultDropKeepMB,
		},
		Keybindings: KeybindingsConfig{
			LeaderKey: "ctrl+b",
			WindowManagement: map[string][]string{
				"new_window": {"n"},
				// Capital N, one shift away from the n that makes a window.
				// Making a session was reachable from a one-cell "+" on a rail
				// heading and from nowhere else a keyboard could find, which
				// made the first thing anybody does the least reachable thing
				// in the interface. It asks which machine when there is more
				// than one, and offers a global session alongside them.
				"new_session":       {"N"},
				"close_window":      {"w", "x"},
				"rename_window":     {"r"},
				"minimize_window":   {"m"},
				"restore_all":       {"M"},
				"toggle_zoom":       {"z"},
				"start_screensaver": {"S"},
				// p pins the focused pane as the picture-in-picture view and
				// unpins it again. p for pin. It was free in window mode.
				"toggle_pip": {"p"},
				// P gives the keyboard to the rail's pane section, next to
				// the p that pins a pane in the corner.
				"focus_rail_pane": {"P"},
				// Finishing a mouse selection has always told the user to press
				// 'c' to copy it. Until this binding existed, nothing was
				// listening.
				"copy_selection": {"c"},
				"next_window":    {"tab"},
				"prev_window":    {"shift+tab"},
				// tmux's last-pane key. Alternating presses flip between the
				// last two panes, which is how a jump lands back where it left.
				// 'l' was the other candidate and is snap_right.
				"last_pane":       {";"},
				"select_window_1": {"1"},
				"select_window_2": {"2"},
				"select_window_3": {"3"},
				"select_window_4": {"4"},
				"select_window_5": {"5"},
				"select_window_6": {"6"},
				"select_window_7": {"7"},
				"select_window_8": {"8"},
				"select_window_9": {"9"},
				// Enter the sidebar rail's keyboard scope; s is free in window mode.
				"focus_sidebar": {"s"},
				// Walking sessions is a chord, not a letter, so it also works while
				// typing in a shell (see TerminalSafeAction). Spell the shift out:
				// "alt+N" normalizes to alt+n, which is already next-window.
				"next_session": {"alt+shift+n"},
				"prev_session": {"alt+shift+p"},
				// Walking agent panes, on the vim pair, terminal-safe for the
				// same reason. On macOS Option+Shift+j and k compose Ô and ,
				// which the glyph table maps back to these chords.
				"next_agent": {"alt+shift+j"},
				"prev_agent": {"alt+shift+k"},
			},
			Workspaces: getDefaultWorkspaceKeybinds(),
			Layout:     getDefaultLayoutKeybinds(),
			ModeControl: map[string][]string{
				"enter_terminal_mode": {"i", "enter"},
				"enter_window_mode":   {"esc"},
				"toggle_help":         {"?"},
				"quit":                {"q"},
				// "," is resize_master_shrink_left by default too. mode_control is
				// consulted after layout, so settings wins and the doctor reports
				// the resize bind as dead, which is the honest description of what
				// the input path was already doing behind a literal.
				"open_settings": {","},
				// U opens the keybind preset picker. The welcome screen shows
				// it, so a tmux or screen user finds their keys on day one.
				"open_keybind_presets": {"U"},
				// hold_window_mode is deliberately absent rather than present and
				// empty. An empty list is how a user says they took a key away
				// (see keybind_unbind.go), and a default must not say that on
				// their behalf: it would show up in the keybind manager as a
				// binding they had removed. Holding a modifier key is only
				// reportable under the
				// Kitty protocol's report-all-keys mode, which turns every
				// keystroke in the session into an escape code, so it is not
				// something everyone should pay for. The config header says how
				// to turn it on.
			},
			System: map[string][]string{
				// The log viewer and the cache stats are reached through the
				// debug submenu (leader, D) rather than a key of their own.
				//
				// The spotlight is not a debug command, and it is switched on
				// while somebody is watching the screen, so it is one key. B for
				// beam, capital because the lower case b started words people
				// typed into window mode by mistake ("bash", "build"), and the
				// beam that came on dimmed the screen with no visible way out.
				// Esc turns it off in window mode; leader, B in either mode.
				"toggle_spotlight": {"B"},
			},
			// The arrow keys belong to whatever overlay is up, and each overlay
			// takes them by key before any binding is consulted. The section
			// stays so a file that names it still parses.
			Navigation: map[string][]string{},
			RestoreMinimized: map[string][]string{
				"restore_minimized_1": {"shift+1", "!"},
				"restore_minimized_2": {"shift+2", "@"},
				"restore_minimized_3": {"shift+3", "#"},
				"restore_minimized_4": {"shift+4", "$"},
				"restore_minimized_5": {"shift+5", "%"},
				"restore_minimized_6": {"shift+6", "^"},
				"restore_minimized_7": {"shift+7", "&"},
				"restore_minimized_8": {"shift+8", "*"},
				"restore_minimized_9": {"shift+9", "("},
			},
			PrefixMode: map[string][]string{
				"new_window":           {"c"},
				"close_window":         {"x"},
				"prefix_rename_window": {"r"},
				"open_settings":        {","},
				"prefix_keybinds":      {"k"},
				"prefix_next_window":   {"n", "tab"},
				"prefix_prev_window":   {"p", "shift+tab"},
				// Walking panes from the prefix, on the arrows, which is what
				// tmux binds and what every tmux user reaches for first.
				//
				// They matter most on macOS. The direct chords for this are
				// alt+left and alt+right, and those are the two a macOS
				// terminal is most likely to rewrite into the readline word
				// motions before tuios ever sees them, so the prefix is the
				// path that works with no terminal settings at all.
				//
				// The arrows rather than hjkl: j is the jump-to-message key
				// and k opens the keybindings, both already bound here, and
				// taking either would be trading one familiar thing for
				// another. The arrows were free.
				//
				// One prefix press covers a run of them; see the repeat window
				// in internal/input/prefix_repeat.go.
				"terminal_focus_left":  {"left"},
				"terminal_focus_right": {"right"},
				"focus_up":             {"up"},
				"focus_down":           {"down"},
				// Stepping through sessions, which tmux puts on the same pair
				// of brackets. The direct chords are alt+shift+n and
				// alt+shift+p, and the first of those is dead on macOS: the
				// Option+Shift glyph for n is the dead tilde, so it is left
				// out of the glyph table on purpose and nothing matches it.
				"next_session": {")"},
				"prev_session": {"("},
				// Stepping through agent panes, shifted j and k as on the
				// direct chords. Lower j and k are taken here.
				"next_agent": {"J"},
				"prev_agent": {"K"},
				// The launcher's direct chord is alt+space, which macOS turns
				// into a non-breaking space that matches nothing. This is the
				// way in that does not depend on the terminal.
				"launcher":             {"a"},
				"prefix_select_0":      {"0"},
				"prefix_select_1":      {"1"},
				"prefix_select_2":      {"2"},
				"prefix_select_3":      {"3"},
				"prefix_select_4":      {"4"},
				"prefix_select_5":      {"5"},
				"prefix_select_6":      {"6"},
				"prefix_select_7":      {"7"},
				"prefix_select_8":      {"8"},
				"prefix_select_9":      {"9"},
				"prefix_toggle_tiling": {"space"},
				"prefix_workspace":     {"w"},
				"prefix_minimize":      {"m"},
				"prefix_window":        {"t"},
				"prefix_detach":        {"d"},
				// Capital X, one shift away from the x that closes a single pane.
				// The two verbs sound alike and only one of them is recoverable, so
				// the slip that matters costs a pane and never the session.
				"prefix_close_session": {"X"},
				"prefix_exit_mode":     {"esc"},
				"prefix_selection":     {"["},
				"toggle_help":          {"?"},
				"prefix_debug":         {"D"},
				"prefix_tape":          {"T"},
				"prefix_quit":          {"q"},
				"prefix_fullscreen":    {"z"},
				"split_horizontal":     {"-"},
				"split_vertical":       {"|", "\\"},
				"rotate_split":         {"R"},
				"equalize_splits":      {"="},
				"prefix_scrollback":    {"s"},
				// s is the scrollback browser, so the capture takes capital C,
				// one shift away from the c that creates a window. Nothing here
				// is destructive either way.
				"prefix_screenshot":        {"C"},
				"command_palette":          {"P"},
				"prefix_file_search":       {"f"},
				"prefix_toggle_sidebar":    {"b"},
				"prefix_toggle_other_rail": {"H"},
				// B turns the spotlight on and off from either mode. In
				// terminal mode it is the way out of the beam, since esc
				// belongs to the program in the pane there.
				"toggle_spotlight":        {"B"},
				"prefix_session_switcher": {"S"},
				// + adds a task card from anywhere. N, the design's first
				// pick, is the last message.
				"prefix_new_task":           {"+"},
				"prefix_workspace_switcher": {"W"},
				// G for go to, one shift from the g that shows the scratch
				// terminal.
				"goto_picker": {"G"},
				// U makes a worktree of the focused pane's repository, herdr's
				// leader+G. G is the go-to picker here, ctrl+g is the zellij
				// preset's leader, and the multifocus docs suggest Y. U is
				// free in every preset.
				"new_worktree": {"U"},
				// /, which searches everywhere else too. tmux puts its tree on
				// s, which is the scrollback browser here.
				"choose_tree":       {"/"},
				"prefix_layout":     {"L"},
				"prefix_explore":    {"e"}, // the same key goes to the rail and comes back
				"prefix_jump_notif": {"j"}, // the keyboard twin of clicking a message
				// N for notification. It reopens the newest message the dock
				// showed, in full, also after it has gone from the dock.
				"prefix_last_message": {"N"},
				// Capital M: m is the minimize prefix, and a slip into it costs
				// nothing. It opens the Inbox on its mail filter, one key (m)
				// from the whole mailbox.
				"prefix_mail": {"M"},
				// i for the Inbox, the key the rail already uses for mail. The
				// Inbox is everything waiting for the person in every session.
				"prefix_inbox": {"i"},
				// o for the oldest item that needs you. a would have been the
				// obvious letter and is the launcher's, which on macOS is the
				// only way into it. The prefix stays armed after it, so o o o
				// walks everything waiting.
				"prefix_next_attention": {"o"},
				// v reviews what the focused pane's agent changed. O is o's
				// twin: the newest finished turn nobody has seen, and the
				// prefix stays armed so O O O walks back through them.
				"prefix_review":        {"v"},
				"prefix_next_finished": {"O"},
				// A opens the settings page on its Agents tab, where each
				// harness's integration is shown, installed and updated.
				"prefix_agents_settings": {"A"},
				// F, as in tmux-fingers. f searches files.
				"hints": {"F"},
				// . as in the current folder: the path picker lists it.
				"pick_path": {"."},
				// enter, as tmux-matryoshka's prefix Enter. Free in every
				// preset.
				"nest": {"enter"},
				// Q, as in tmux's display-panes, which is q there. q is the
				// quit menu here, and the slip from Q to q opens a menu that
				// asks first.
				"display_panes": {"Q"},
				// g shows or hides the scratch terminal in a popup. It was
				// free here, and f is kept free for the reason above.
				"toggle_scratch": {"g"},
				// Z for calm (zen): no motion, no blinking, and only the
				// messages that need you. z zooms, and the slip from Z to z
				// costs nothing.
				"toggle_calm": {"Z"},
				// V pastes the clipboard's image into the pane as the path of a
				// file on the pane's machine. Capital, one shift from the v
				// that reviews.
				"paste_image": {"V"},
				// ] pastes the newest paste buffer, as in tmux. tmux lists
				// the buffers on =, which is equalize splits here, so the
				// list takes #, the key tmux gives list-buffers.
				"paste_buffer":  {"]"},
				"choose_buffer": {"#"},
				// u for the copies between machines. f searches files, c
				// makes a window and t is the window prefix. y is the key the
				// multifocus docs tell people to bind, so it stays free.
				"prefix_transfers": {"u"},
				// E opens the scrollback in the editor, one shift from the e
				// that focuses the rail. Copy mode has it on ctrl+g.
				ActionEditScrollback: {"E"},
				// I writes the session's return note. i is the Inbox.
				"set_note": {"I"},
			},
			WindowPrefix: map[string][]string{
				"new_window":           {"n"},
				"close_window":         {"x"},
				"window_prefix_rename": {"r"},
				"prefix_next_window":   {"tab"},
				"prefix_prev_window":   {"shift+tab"},
				"toggle_tiling":        {"t"},
				"window_prefix_float":  {"f"},
				"prefix_cancel":        {"esc"},
				// The swap and resize keys of window mode, under the leader,
				// so a config with window mode off (keybindings.window_mode)
				// can still move and size a pane from the keyboard. The same
				// letters as in window mode.
				"swap_left":            {"H"},
				"swap_down":            {"J"},
				"swap_up":              {"K"},
				"swap_right":           {"L"},
				"resize_master_shrink": {"<", "shift+,"},
				"resize_master_grow":   {">", "shift+."},
				"resize_height_shrink": {"{", "shift+["},
				"resize_height_grow":   {"}", "shift+]"},
			},
			MinimizePrefix: map[string][]string{
				"minimize_prefix_focused":    {"m"},
				"minimize_prefix_restore_1":  {"1"},
				"minimize_prefix_restore_2":  {"2"},
				"minimize_prefix_restore_3":  {"3"},
				"minimize_prefix_restore_4":  {"4"},
				"minimize_prefix_restore_5":  {"5"},
				"minimize_prefix_restore_6":  {"6"},
				"minimize_prefix_restore_7":  {"7"},
				"minimize_prefix_restore_8":  {"8"},
				"minimize_prefix_restore_9":  {"9"},
				"restore_all":                {"M"},
				"minimize_prefix_focus_only": {"f"},
				"prefix_cancel":              {"esc"},
			},
			WorkspacePrefix: map[string][]string{
				"workspace_prefix_switch_1": {"1"},
				"workspace_prefix_switch_2": {"2"},
				"workspace_prefix_switch_3": {"3"},
				"workspace_prefix_switch_4": {"4"},
				"workspace_prefix_switch_5": {"5"},
				"workspace_prefix_switch_6": {"6"},
				"workspace_prefix_switch_7": {"7"},
				"workspace_prefix_switch_8": {"8"},
				"workspace_prefix_switch_9": {"9"},
				"workspace_prefix_move_1":   {"!"},
				"workspace_prefix_move_2":   {"@"},
				"workspace_prefix_move_3":   {"#"},
				"workspace_prefix_move_4":   {"$"},
				"workspace_prefix_move_5":   {"%"},
				"workspace_prefix_move_6":   {"^"},
				"workspace_prefix_move_7":   {"&"},
				"workspace_prefix_move_8":   {"*"},
				"workspace_prefix_move_9":   {"("},
				"workspace_prefix_rename":   {"r"},
				"prefix_cancel":             {"esc"},
			},
			DebugPrefix: map[string][]string{
				"debug_prefix_logs":       {"l"},
				"debug_prefix_cache":      {"c"},
				"debug_prefix_animations": {"a"},
				"debug_prefix_showkeys":   {"k"},
				"prefix_cancel":           {"esc"},
			},
			TapePrefix: map[string][]string{
				"toggle_tape_manager": {"m"},
				"tape_prefix_review":  {"t"},
				"tape_prefix_record":  {"r"},
				"tape_prefix_stop":    {"s"},
				"prefix_cancel":       {"esc"},
			},
			LayoutPrefix: map[string][]string{
				"layout_prefix_load": {"l"},
				"layout_prefix_save": {"s"},
				"prefix_cancel":      {"esc"},
				// Corner snapping lives here rather than on the bare digits in
				// window mode, where it would shadow select_window_1 through
				// _4. See getDefaultLayoutKeybinds for why it lost that contest.
				"snap_corner_1": {"1"},
				"snap_corner_2": {"2"},
				"snap_corner_3": {"3"},
				"snap_corner_4": {"4"},
				// Percentage resizing of the focused pane: a digit sizes the
				// width, shift+digit the height. The action names
				// carry the percent, so any of them can be rebound or bound to
				// another key entirely; alt+1..9 are already the workspaces.
				"resize_width_50":  {"5"},
				"resize_width_60":  {"6"},
				"resize_width_70":  {"7"},
				"resize_width_80":  {"8"},
				"resize_width_90":  {"9"},
				"resize_height_50": {"shift+5"},
				"resize_height_60": {"shift+6"},
				"resize_height_70": {"shift+7"},
				"resize_height_80": {"shift+8"},
				"resize_height_90": {"shift+9"},
				// The master-stack keys, after dwm and Hyprland's master
				// layout: o for orientation, enter for dwm's zoom, i and d for
				// dwm's incnmaster and decnmaster.
				"cycle_master_position": {"o"},
				"swap_with_master":      {"enter"},
				"focus_master":          {"m"},
				"add_master":            {"i"},
				"remove_master":         {"d"},
			},
			TerminalMode:    getDefaultTerminalModeKeybinds(),
			Sidebar:         getDefaultSidebarKeybinds(),
			SidebarFiles:    getDefaultSidebarFilesKeybinds(),
			SidebarAgents:   getDefaultSidebarAgentsKeybinds(),
			QuickLook:       getDefaultQuickLookKeybinds(),
			QuickLookInside: getDefaultQuickLookInsideKeybinds(),
			Inbox:           getDefaultInboxKeybinds(),
			InboxPeek:       getDefaultInboxPeekKeybinds(),
			Mail:            getDefaultMailKeybinds(),
			Transfers:       getDefaultTransfersKeybinds(),
			Files:           getDefaultFilesKeybinds(),
			CopyMode:        getDefaultCopyModeKeybinds(),
			Review:          getDefaultReviewKeybinds(),
			GUI:             getDefaultGUIKeybinds(),
			Global: map[string][]string{
				// ctrl+p is fish's history-back and vim's keyword completion, and
				// alt+space is readline's set-mark. Both are taken on purpose and
				// both live here rather than in the input path so a user who wants
				// them back can have them: set the action to [] and the key is
				// forwarded again.
				"command_palette": {"ctrl+p"},
				"launcher":        {"alt+space"},
			},
			Script: map[string][]string{
				"script_pause": {"ctrl+p"},
			},
			Lists: getDefaultListsKeybinds(),
		},
	}
	// Written out so the file shows the key and its default.
	cfg.Notifications.Bell = BellToast
	cfg.Notifications.Style = NotificationStyleFull
	cfg.Notifications.Level = NotificationLevelInfo
	return cfg
}

// The actions that move the cursor in a list, named once so the input path
// and the defaults cannot drift apart.
const (
	ActionListUp       = "list_up"
	ActionListDown     = "list_down"
	ActionListPageUp   = "list_page_up"
	ActionListPageDown = "list_page_down"
	ActionListFirst    = "list_first"
	ActionListLast     = "list_last"
)

// getDefaultListsKeybinds returns the keys that move every list. A single
// printable character is a letter key: a list with a filter keeps its letters
// for the filter, so it reads only the other keys.
func getDefaultListsKeybinds() map[string][]string {
	return map[string][]string{
		ActionListUp:       {"up", "ctrl+p", "k"},
		ActionListDown:     {"down", "ctrl+n", "j"},
		ActionListPageUp:   {"pgup"},
		ActionListPageDown: {"pgdown"},
		ActionListFirst:    {"home", "g"},
		ActionListLast:     {"end", "G"},
	}
}

// getDefaultSidebarKeybinds returns the rail's scope-local keybindings, active
// only while the rail owns the keyboard (SidebarFocused). Each mirrors a mouse
// affordance so the two devices reach the same OS mutation. Case matters: J/K
// reorder, j/k move the cursor.
func getDefaultSidebarKeybinds() map[string][]string {
	return map[string][]string{
		"cursor_down":  {"j", "down"},
		"cursor_up":    {"k", "up"},
		"first":        {"g", "home"},
		"last":         {"G", "end"},
		"expand":       {"l", "right"},
		"collapse":     {"h", "left"},
		"activate":     {"enter"},
		"reorder_down": {"J", "shift+down"},
		"reorder_up":   {"K", "shift+up"},
		"section":      {"tab", "shift+tab"},
		"switch_edge":  {"e"}, // switch keyboard focus between two visible rails
		// The agents section's own two controls, which is why they are single
		// letters rather than a chord: they are the section's shape, and changing
		// it is a browse, not a command.
		"agents_filter": {"f"},
		"agents_sort":   {"o"},
		// The mailbox for the pane under the cursor: i as in inbox.
		"mail": {"i"},
		// The rail lists; the palette searches. "/" is what searches everywhere
		// else, and the rail is the one scope with nothing else to spend it on.
		"palette":     {"/"},
		"file_search": {"ctrl+f"},
		"narrow":      {"<"},
		"widen":       {">"},
		"jump_1":      {"1"},
		"jump_2":      {"2"},
		"jump_3":      {"3"},
		"jump_4":      {"4"},
		"jump_5":      {"5"},
		"jump_6":      {"6"},
		"jump_7":      {"7"},
		"jump_8":      {"8"},
		"jump_9":      {"9"},
		"new_session": {"n"},
		"new_window":  {"t"},
		"rename":      {"r"},
		"accent":      {"c"},
		"kill":        {"x"},
		"menu":        {"m"},
		"help":        {"?"},
		"exit":        {"esc", "s"},
	}
}

// The actions of the Inbox, the prompt open over it and the mailbox, named
// once so the input path, the key hints and the defaults cannot drift apart.
const (
	ActionInboxDown     = "inbox_down"
	ActionInboxUp       = "inbox_up"
	ActionInboxPageDown = "inbox_page_down"
	ActionInboxPageUp   = "inbox_page_up"
	ActionInboxFirst    = "inbox_first"
	ActionInboxLast     = "inbox_last"
	ActionInboxGo       = "inbox_go"
	ActionInboxPeek     = "inbox_peek"
	ActionInboxDismiss  = "inbox_dismiss"
	ActionInboxReply    = "inbox_reply"
	ActionInboxResume   = "inbox_resume"
	ActionInboxPassOn   = "inbox_pass_on"
	ActionInboxFilter   = "inbox_filter"
	ActionInboxSelect   = "inbox_select"
	ActionInboxMailbox  = "inbox_mailbox"
	ActionInboxClose    = "inbox_close"
	// ActionInboxWrite opens the reply editor for the selected agent: tab,
	// where the next words go. It took tab from inbox_agents, which
	// switched the Inbox to the agents view before the Inbox became it.
	ActionInboxWrite = "inbox_write"
	ActionInboxSort  = "inbox_sort"
	// ActionInboxViewPane zooms the selected agent's pane, out of the
	// agents view, and ctrl+b i comes back.
	ActionInboxViewPane = "inbox_view_pane"

	// The Inbox's review, triage and approval keys.
	ActionInboxReview      = "inbox_review"
	ActionInboxSnooze      = "inbox_snooze"
	ActionInboxUndo        = "inbox_undo"
	ActionInboxShowSnoozed = "inbox_show_snoozed"
	ActionInboxDenyReason  = "inbox_deny_reason"
	ActionInboxNewAgent    = "inbox_new_agent"
	// ActionInboxSettle settles the selected agent, or every marked one: it
	// goes to the Settled shelf until it needs the person again.
	ActionInboxSettle = "inbox_settle"
	// ActionInboxCompare opens the comparison of the attempts of the fan
	// under the cursor.
	ActionInboxCompare = "inbox_compare"
	// ActionInboxBoard groups the fleet by task stage, or by agent state
	// again; ActionInboxTake claims the card under the cursor for the
	// focused pane.
	ActionInboxBoard = "inbox_board"
	ActionInboxTake  = "inbox_take"
	// ActionInboxShip is Ready to merge on a card in review: commit, push or
	// open the pull request of the work its agent did.
	ActionInboxShip = "inbox_ship"
	// ActionInboxStagePrev and ActionInboxStageNext move the card under the
	// cursor to the stage before or after its own. ActionInboxBoardLayout
	// switches the board between its columns and the list.
	ActionInboxStagePrev   = "inbox_stage_prev"
	ActionInboxStageNext   = "inbox_stage_next"
	ActionInboxBoardLayout = "inbox_board_layout"
	// ActionInboxDispatchMode turns the shown board's task dispatch from
	// manual to pull to auto. ActionInboxDispatchPause pauses all dispatch, or
	// starts it again after a pause or a stop. Both are chords, so a
	// printable key never changes what agents are given.
	ActionInboxDispatchMode  = "inbox_dispatch_mode"
	ActionInboxDispatchPause = "inbox_dispatch_pause"
	// ActionInboxViewList folds the list column into a strip of chips above
	// the focus, or opens it into the column again ([agents] view_list).
	ActionInboxViewList = "inbox_view_list"
	// ActionInboxArtifact opens what the agent under the cursor has shown,
	// such as a TML form, on its Artifacts tab, and gives it the keys.
	ActionInboxArtifact   = "inbox_artifact"
	ActionInboxDetailDown = "inbox_detail_down"
	ActionInboxDetailUp   = "inbox_detail_up"
	// The approval card's keys, the keys that open and close the focus on a
	// narrow screen, help, and the bulk marks.
	ActionInboxAllow       = "inbox_allow"
	ActionInboxAllowAlways = "inbox_allow_always"
	// ActionInboxReject rejects the held approval, or keeps a plan
	// planning. It took the reject from inbox_reply, so r always replies.
	ActionInboxReject  = "inbox_reject"
	ActionInboxOpen    = "inbox_open"
	ActionInboxBack    = "inbox_back"
	ActionInboxHelp    = "inbox_help"
	ActionInboxMark    = "inbox_mark"
	ActionInboxMarkAll = "inbox_mark_all"
	// The focus\'s tabs, every line of every thread card, and the group fold.
	ActionInboxTabPrev = "inbox_tab_prev"
	ActionInboxTabNext = "inbox_tab_next"
	ActionInboxExpand  = "inbox_expand"
	ActionInboxFold    = "inbox_fold"
	// ActionInboxPin pins the agent under the cursor to the top of its
	// group, or unpins it.
	ActionInboxPin = "inbox_pin"
	// Wrap the long lines of the thread's code blocks, or cut them again.
	ActionInboxCodeWrap = "inbox_code_wrap"
	// ActionInboxCodeLeft and ActionInboxCodeRight scroll the lowest code
	// block on screen that is wider than the thread.
	ActionInboxCodeLeft  = "inbox_code_left"
	ActionInboxCodeRight = "inbox_code_right"
	// ActionInboxCodeCopy copies the lowest code block on screen.
	ActionInboxCodeCopy = "inbox_code_copy"
	// ActionInboxBlockSource shows the lowest picture on screen, a drawn
	// Mermaid or TML block, as its source, or its source as the picture.
	ActionInboxBlockSource = "inbox_block_source"
	// ActionInboxBlockPicture draws the lowest Mermaid block on screen as a
	// picture, or as text.
	ActionInboxBlockPicture = "inbox_block_picture"
	// The thread's previous and next prompt, the marks on its ruler.
	ActionInboxPromptPrev = "inbox_prompt_prev"
	ActionInboxPromptNext = "inbox_prompt_next"
	// The step through the agents the thread's cards started or talked
	// to, and the way back from a jump to one.
	ActionInboxChild    = "inbox_child"
	ActionInboxJumpBack = "inbox_jump_back"
	// The view's regions: the list, the focus, the reply and the side
	// column. tab and shift+tab step them, esc goes one step back (out of
	// a region, then a search, then the view), and N goes to the next
	// agent that needs the person.
	ActionInboxRegionNext = "inbox_region_next"
	ActionInboxRegionPrev = "inbox_region_prev"
	ActionInboxEscape     = "inbox_escape"
	ActionInboxNextNeeds  = "inbox_next_needs"
	// The layout keys: the list's width, the side column, and the zoom of
	// the focused region.
	ActionInboxListNarrower = "inbox_list_narrower"
	ActionInboxListWider    = "inbox_list_wider"
	ActionInboxSide         = "inbox_side"
	ActionInboxZoom         = "inbox_zoom"
	ActionAgentUnread       = "agent_unread"
	ActionAgentSnooze       = "agent_snooze"
	ActionAgentReply        = "agent_reply"
	ActionAgentReview       = "agent_review"
	ActionAgentCancelQueued = "agent_cancel_queued"
	// ActionAgentSubagents opens or shuts the subagent rows under the agent
	// row, when appearance.sidebar.subagent_collapse draws their heading.
	ActionAgentSubagents = "agent_subagents"

	// The prefix keys of the review and triage work (ctrl+b v, ctrl+b O).
	ActionPrefixReview       = "prefix_review"
	ActionPrefixNextFinished = "prefix_next_finished"

	ActionPeekApprove       = "peek_approve"
	ActionPeekApproveAlways = "peek_approve_always"
	ActionPeekDeny          = "peek_deny"
	ActionPeekType          = "peek_type"
	ActionPeekReadAgain     = "peek_read_again"
	ActionPeekGo            = "peek_go"
	ActionPeekBack          = "peek_back"

	ActionMailDown      = "mail_down"
	ActionMailUp        = "mail_up"
	ActionMailPageDown  = "mail_page_down"
	ActionMailPageUp    = "mail_page_up"
	ActionMailOpen      = "mail_open"
	ActionMailReply     = "mail_reply"
	ActionMailFocusPane = "mail_focus_pane"
	ActionMailNew       = "mail_new"
	ActionMailBack      = "mail_back"
)

// getDefaultInboxKeybinds returns the Inbox's keys, live while it is open.
// They were literals in the input path, so the one list KEYBINDINGS.md said
// could all be rebound had a part that could not.
func getDefaultInboxKeybinds() map[string][]string {
	return map[string][]string{
		// ctrl+p is the palette's, over the view too, so the moves are
		// the letters and the arrows only.
		ActionInboxDown:     {"j", "down"},
		ActionInboxUp:       {"k", "up"},
		ActionInboxPageDown: {"pgdown"},
		ActionInboxPageUp:   {"pgup"},
		ActionInboxFirst:    {"g", "home"},
		ActionInboxLast:     {"G", "end"},
		ActionInboxGo:       {"enter"},
		ActionInboxPeek:     {"space"},
		ActionInboxDismiss:  {"d", "delete"},
		ActionInboxReply:    {"r"},
		ActionInboxResume:   {"y"},
		ActionInboxPassOn:   {"p"},
		ActionInboxFilter:   {"f"},
		ActionInboxSelect:   {"/"},
		ActionInboxMailbox:  {"m"},
		// esc goes back one step, q closes at once. tab steps the
		// regions; i and r open the reply.
		ActionInboxClose:        {"q"},
		ActionInboxEscape:       {"esc"},
		ActionInboxWrite:        {"i"},
		ActionInboxRegionNext:   {"tab"},
		ActionInboxRegionPrev:   {"shift+tab"},
		ActionInboxNextNeeds:    {"N"},
		ActionInboxListNarrower: {"<"},
		ActionInboxListWider:    {">"},
		ActionInboxSide:         {"w"},
		ActionInboxZoom:         {"Z"},
		ActionInboxSort:         {"s"},
		ActionInboxViewPane:     {"ctrl+]"},
		// Review, triage and approvals. z snoozes and waits for a digit; u
		// undoes a dismiss or snooze made a moment ago; S shows what is
		// snoozed; R rejects with a reason, after the a A X R of the
		// approval card, where 3 stays the plain reject; n starts a new
		// agent; J and K scroll a long detail such as a plan. r always
		// replies: on a held approval it says which keys answer.
		ActionInboxReview:        {"v"},
		ActionInboxSnooze:        {"z"},
		ActionInboxUndo:          {"u"},
		ActionInboxShowSnoozed:   {"S"},
		ActionInboxSettle:        {"D"},
		ActionInboxDenyReason:    {"R"},
		ActionInboxNewAgent:      {"n"},
		ActionInboxCompare:       {"c"},
		ActionInboxBoard:         {"b"},
		ActionInboxTake:          {"t"},
		ActionInboxShip:          {"M"},
		ActionInboxStagePrev:     {"H", "shift+left"},
		ActionInboxStageNext:     {"L", "shift+right"},
		ActionInboxBoardLayout:   {"B"},
		ActionInboxDispatchMode:  {"ctrl+t"},
		ActionInboxDispatchPause: {"ctrl+x"},
		ActionInboxViewList:      {"\\"},
		ActionInboxArtifact:      {"o"},
		ActionInboxDetailDown:    {"J", "ctrl+d"},
		ActionInboxDetailUp:      {"K", "ctrl+u"},
		ActionInboxAllow:         {"a"},
		ActionInboxAllowAlways:   {"A"},
		ActionInboxReject:        {"X"},
		ActionInboxOpen:          {"l", "right"},
		ActionInboxBack:          {"h", "left"},
		ActionInboxHelp:          {"?"},
		ActionInboxMark:          {"x"},
		ActionInboxMarkAll:       {"*"},
		ActionInboxTabPrev:       {"["},
		ActionInboxTabNext:       {"]"},
		ActionInboxExpand:        {"e"},
		ActionInboxFold:          {"F"},
		ActionInboxPin:           {"P"},
		ActionInboxCodeWrap:      {"W"},
		ActionInboxCodeLeft:      {"("},
		ActionInboxCodeRight:     {")"},
		ActionInboxCodeCopy:      {"C"},
		ActionInboxBlockSource:   {"V"},
		ActionInboxBlockPicture:  {"T"},
		// [ and ] step the tabs, so the prompt jumps take the braces.
		ActionInboxPromptPrev: {"{"},
		ActionInboxPromptNext: {"}"},
		ActionInboxChild:      {"."},
		// ctrl+o is vim's jump back.
		ActionInboxJumpBack: {"ctrl+o"},
	}
}

// The actions of the Copies panel, named once so the input path, the key
// hints and the defaults cannot drift apart.
const (
	ActionTransfersDown   = "transfers_down"
	ActionTransfersUp     = "transfers_up"
	ActionTransfersPause  = "transfers_pause"
	ActionTransfersCancel = "transfers_cancel"
	ActionTransfersRetry  = "transfers_retry"
	ActionTransfersClear  = "transfers_clear"
	ActionTransfersAnswer = "transfers_answer"
	ActionTransfersClose  = "transfers_close"
)

// getDefaultTransfersKeybinds returns the Copies panel's keys, live while it
// is open. p pauses and resumes, x cancels after it asks, r tries a failed
// copy again, c clears the copies that ended, and enter answers a copy that
// waits for an answer.
func getDefaultTransfersKeybinds() map[string][]string {
	return map[string][]string{
		ActionTransfersDown:   {"j", "down"},
		ActionTransfersUp:     {"k", "up"},
		ActionTransfersPause:  {"p"},
		ActionTransfersCancel: {"x"},
		ActionTransfersRetry:  {"r"},
		ActionTransfersClear:  {"c"},
		ActionTransfersAnswer: {"enter"},
		ActionTransfersClose:  {"esc", "q"},
	}
}

// The actions of the Files view, named once so the input path, the key
// hints and the defaults cannot drift apart.
const (
	ActionFilesDown        = "files_down"
	ActionFilesUp          = "files_up"
	ActionFilesPageDown    = "files_page_down"
	ActionFilesPageUp      = "files_page_up"
	ActionFilesTop         = "files_top"
	ActionFilesBottom      = "files_bottom"
	ActionFilesOpen        = "files_open"
	ActionFilesParent      = "files_parent"
	ActionFilesHome        = "files_home"
	ActionFilesGoTo        = "files_go_to"
	ActionFilesFind        = "files_find"
	ActionFilesFilter      = "files_filter"
	ActionFilesQuickLook   = "files_quick_look"
	ActionFilesFill        = "files_fill"
	ActionFilesHidden      = "files_hidden"
	ActionFilesSort        = "files_sort"
	ActionFilesSortReverse = "files_sort_reverse"
	ActionFilesEdit        = "files_edit"
	ActionFilesOpenSystem  = "files_open_system"
	ActionFilesInsertPath  = "files_insert_path"
	ActionFilesCopyPath    = "files_copy_path"
	ActionFilesClose       = "files_close"
	ActionFilesMark        = "files_mark"
	ActionFilesMarkAll     = "files_mark_all"
	ActionFilesCopy        = "files_copy"
	ActionFilesMove        = "files_move"
	ActionFilesYank        = "files_yank"
	ActionFilesPaste       = "files_paste"
	ActionFilesPasteMove   = "files_paste_move"
	ActionFilesRename      = "files_rename"
	ActionFilesNew         = "files_new"
	ActionFilesTrash       = "files_trash"
	ActionFilesUndo        = "files_undo"
	ActionFilesTwoSides    = "files_two_sides"
	ActionFilesOtherSide   = "files_other_side"
	ActionFilesPrevTab     = "files_prev_tab"
	ActionFilesNextTab     = "files_next_tab"
	ActionFilesNewTab      = "files_new_tab"
	ActionFilesCloseTab    = "files_close_tab"
	ActionFilesNarrow      = "files_narrow"
	ActionFilesWiden       = "files_widen"
	ActionFilesZoom        = "files_zoom"
	ActionFilesMachine     = "files_machine"
	ActionFilesReview      = "files_review"
	ActionFilesTab1        = "files_tab_1"
	ActionFilesTab2        = "files_tab_2"
	ActionFilesTab3        = "files_tab_3"
	ActionFilesTab4        = "files_tab_4"
	ActionFilesTab5        = "files_tab_5"
	ActionFilesTab6        = "files_tab_6"
	ActionFilesTab7        = "files_tab_7"
	ActionFilesTab8        = "files_tab_8"
	ActionFilesTab9        = "files_tab_9"
)

// getDefaultFilesKeybinds returns the Files view's keys, live while it is
// open. They follow the rail's files section and quick look where the meaning
// is the same: space shows quick look, I types the path into a pane, Y copies
// it, o opens it with the system.
func getDefaultFilesKeybinds() map[string][]string {
	return map[string][]string{
		ActionFilesDown:        {"j", "down"},
		ActionFilesUp:          {"k", "up"},
		ActionFilesPageDown:    {"pgdown", "ctrl+d"},
		ActionFilesPageUp:      {"pgup", "ctrl+u"},
		ActionFilesTop:         {"g", "home"},
		ActionFilesBottom:      {"G", "end"},
		ActionFilesOpen:        {"l", "enter", "right"},
		ActionFilesParent:      {"h", "backspace", "left"},
		ActionFilesHome:        {"~"},
		ActionFilesGoTo:        {":"},
		ActionFilesFind:        {"ctrl+f"},
		ActionFilesFilter:      {"/"},
		ActionFilesQuickLook:   {"space"},
		ActionFilesFill:        {"f"},
		ActionFilesHidden:      {"."},
		ActionFilesSort:        {"s"},
		ActionFilesSortReverse: {"S"},
		ActionFilesEdit:        {"e"},
		ActionFilesOpenSystem:  {"o"},
		ActionFilesInsertPath:  {"I"},
		ActionFilesCopyPath:    {"Y"},
		ActionFilesClose:       {"q"},
		ActionFilesMark:        {"x"},
		ActionFilesMarkAll:     {"*"},
		ActionFilesCopy:        {"c"},
		ActionFilesMove:        {"m"},
		ActionFilesYank:        {"y"},
		ActionFilesPaste:       {"p"},
		ActionFilesPasteMove:   {"P"},
		ActionFilesRename:      {"r"},
		ActionFilesNew:         {"a"},
		ActionFilesTrash:       {"d"},
		ActionFilesUndo:        {"u"},
		ActionFilesTwoSides:    {"\\"},
		ActionFilesOtherSide:   {"tab"},
		ActionFilesPrevTab:     {"["},
		ActionFilesNextTab:     {"]"},
		ActionFilesNewTab:      {"+"},
		ActionFilesCloseTab:    {"ctrl+w"},
		ActionFilesNarrow:      {"<"},
		ActionFilesWiden:       {">"},
		ActionFilesZoom:        {"Z"},
		ActionFilesMachine:     {"M"},
		ActionFilesReview:      {"v"},
		ActionFilesTab1:        {"1"},
		ActionFilesTab2:        {"2"},
		ActionFilesTab3:        {"3"},
		ActionFilesTab4:        {"4"},
		ActionFilesTab5:        {"5"},
		ActionFilesTab6:        {"6"},
		ActionFilesTab7:        {"7"},
		ActionFilesTab8:        {"8"},
		ActionFilesTab9:        {"9"},
	}
}

// getDefaultSidebarAgentsKeybinds returns the keys of the rail's agent rows,
// live only while the rail owns the keyboard and the cursor is on an agent
// row. They are consulted before the rail's own, like the files section's, so
// r and x mean the agent on an agent row and keep their rail meaning (rename,
// the destructive menu) everywhere else.
func getDefaultSidebarAgentsKeybinds() map[string][]string {
	return map[string][]string{
		ActionAgentUnread:       {"u"},
		ActionAgentSnooze:       {"z"},
		ActionAgentReply:        {"r"},
		ActionAgentReview:       {"v"},
		ActionAgentCancelQueued: {"x"},
		ActionAgentSubagents:    {"space"},
	}
}

// getDefaultInboxPeekKeybinds returns the keys of the prompt open over the
// Inbox. A digit chooses that option and is not bindable, for the reason the
// Inbox's digits are not.
func getDefaultInboxPeekKeybinds() map[string][]string {
	return map[string][]string{
		ActionPeekApprove:       {"a"},
		ActionPeekApproveAlways: {"A"},
		ActionPeekDeny:          {"d"},
		ActionPeekType:          {"tab"},
		ActionPeekReadAgain:     {"r"},
		ActionPeekGo:            {"enter"},
		ActionPeekBack:          {"esc", "q", "space"},
	}
}

// getDefaultMailKeybinds returns the mailbox's keys, live while it is open and
// no reply is being written.
func getDefaultMailKeybinds() map[string][]string {
	return map[string][]string{
		ActionMailDown:      {"j", "down", "ctrl+n"},
		ActionMailUp:        {"k", "up", "ctrl+p"},
		ActionMailPageDown:  {"pgdown"},
		ActionMailPageUp:    {"pgup"},
		ActionMailOpen:      {"enter"},
		ActionMailReply:     {"r"},
		ActionMailFocusPane: {"o"},
		ActionMailNew:       {"n"},
		ActionMailBack:      {"esc", "q"},
	}
}

// getDefaultSidebarFilesKeybinds returns the files section's own keys, live
// only while the rail owns the keyboard and the cursor is on a row of the
// listing.
//
// They are neo-tree's keys and yeetui's: a adds, r renames, d deletes, y
// copies, x cuts, p pastes. Both tools agree on five of the six and the
// maintainer wrote one of them, so this is the set his hands already know.
//
// A section of their own, and not entries in [keybindings.sidebar], because
// three of them collide with a rail key that already exists: r renames a pane
// or a session, x opens a row's destructive menu, and a makes nothing yet. One
// map cannot hold two actions on one key, so the two maps are consulted in
// order instead, and the row under the cursor decides which one answers. That
// is the same rule the rail's own rename already follows, where r means the
// pane on a pane row and the session on a session row.
//
// D is the permanent delete. It is a key of its own rather than a second answer
// inside the dialog, because a file on another disk cannot go to the home trash
// at all, and somebody who means it should not have to edit a config file.
func getDefaultSidebarFilesKeybinds() map[string][]string {
	return map[string][]string{
		"file_create":         {"a"},
		"file_rename":         {"r"},
		"file_delete":         {"d"},
		"file_delete_forever": {"D"},
		"file_copy":           {"y"},
		"file_cut":            {"x"},
		"file_paste":          {"p"},
		// enter is what already opens a listing row through the rail's own
		// activate binding, so this names what that row does rather than adding
		// a second way to do it: the menu's Open row shows the key the user is
		// already pressing. The files scope is consulted first, so on a listing
		// row this answers and everywhere else activate does, unchanged.
		"file_open": {"enter"},
		"file_edit": {"shift+enter"},
		// Enter on a folder opens it, so a folder's path needs a key of its
		// own. Y is yank with shift, next to y for the file itself.
		"file_copy_path": {"Y"},
		// S sends the file or folder to another machine. Capital, because it
		// starts a copy over a link, and one shift from nothing else here.
		"file_send": {"S"},
		// I pastes the path into the focused pane, quoted for its shell: the
		// keyboard form of dragging the row onto the pane.
		"file_insert_path": {"I"},
		// space previews the row, as Finder and yazi do. Free in the rail:
		// nothing else in the rail's scope takes it.
		"file_quick_look": {"space"},
		// o opens the row with a program on the desktop, as yazi and ranger
		// do. The rail binds o to agents_sort, and this one answers first only
		// on a file row, where sorting the agents has nothing to do.
		"file_open_system": {"o"},
	}
}

// getDefaultQuickLookKeybinds returns the keys that move inside a file while
// its preview is open and the keyboard is still on the list. j and k stay with
// the list, so these are the capitals and chords nothing else on a file row
// uses. J and K are reorder keys, which do nothing on a file row.
func getDefaultQuickLookKeybinds() map[string][]string {
	return map[string][]string{
		"seek_down": {"J", "shift+down"},
		"seek_up":   {"K", "shift+up"},
		"half_down": {"ctrl+d", "pgdown"},
		"half_up":   {"ctrl+u", "pgup"},
		"go_inside": {"tab"},
		"full_size": {"f"},
		"filmstrip": {"t"},
		"next_view": {"v"},
		// A picture zooms with the keys image viewers use, free on the
		// rail. A zoom moves the keyboard inside the file, where 1 shows
		// 100%: here 1 stays the rail's jump.
		"zoom_in":  {"+", "="},
		"zoom_out": {"-"},
		"zoom_fit": {"0"},
	}
}

// getDefaultQuickLookInsideKeybinds returns the keys while the keyboard is
// inside the file: plain keys act on the file, and the scope takes every key,
// so d here cannot reach the rail's delete.
func getDefaultQuickLookInsideKeybinds() map[string][]string {
	return map[string][]string{
		"line_down":    {"j", "down"},
		"line_up":      {"k", "up"},
		"column_left":  {"h", "left"},
		"column_right": {"l", "right"},
		"open_details": {"enter"},
		// v and V start a selection at the text's cursor, as in vim, so
		// the next view is o inside the file. Outside it stays v.
		"select_text":    {"v"},
		"select_lines":   {"V"},
		"next_view":      {"o"},
		"half_down":      {"d", "ctrl+d", "J", "pgdown"},
		"half_up":        {"u", "ctrl+u", "K", "pgup"},
		"start":          {"g", "home"},
		"end":            {"G", "end"},
		"go_back":        {"esc", "tab"},
		"full_size":      {"f"},
		"find":           {"/"},
		"find_next":      {"n"},
		"find_prev":      {"N"},
		"go_to":          {":"},
		"wrap":           {"w"},
		"filmstrip":      {"t"},
		ActionCopyMode:   {"["},
		"open_editor":    {"e"},
		"parent":         {"backspace"},
		"reveal_in_rail": {"r"},
		"zoom_in":        {"+", "="},
		"zoom_out":       {"-"},
		"zoom_fit":       {"0"},
		"zoom_actual":    {"1"},
	}
}

// getDefaultTerminalModeKeybinds returns platform-specific terminal mode keybindings
// These are direct keybinds that work in terminal mode without the prefix key
func getDefaultTerminalModeKeybinds() map[string][]string {
	if isMacOS() {
		return map[string][]string{
			"terminal_next_window":      {"opt+tab", "alt+n"},
			"terminal_prev_window":      {"opt+shift+tab", "alt+p"},
			"terminal_exit_mode":        {"opt+esc"},
			"terminal_focus_left":       {"alt+left"},
			"terminal_focus_right":      {"alt+right"},
			"focus_up":                  {"alt+up"},
			"focus_down":                {"alt+down"},
			"terminal_scroll_up":        {"shift+up"},
			"terminal_scroll_down":      {"shift+down"},
			"terminal_scroll_page_up":   {"shift+pgup"},
			"terminal_scroll_page_down": {"shift+pgdown"},
			"terminal_paste_host":       {"ctrl+shift+v", "super+v", "shift+super+v", "middle"},
			"pick_path":                 {"opt+;"},
		}
	}
	return map[string][]string{
		"terminal_next_window": {"alt+n"},
		"terminal_prev_window": {"alt+p"},
		"terminal_exit_mode":   {"alt+esc"},
		// alt+left and alt+right are word-wise cursor movement in readline, fish
		// and zsh, and taking them costs a user that. They are bound because
		// directional focus on the arrows is what zellij and most tiling window
		// managers do, and because each of the four is a separate action a user
		// can set to [] to hand back. See docs/KEYBINDINGS.md.
		"terminal_focus_left":       {"alt+left"},
		"terminal_focus_right":      {"alt+right"},
		"focus_up":                  {"alt+up"},
		"focus_down":                {"alt+down"},
		"terminal_scroll_up":        {"shift+up"},
		"terminal_scroll_down":      {"shift+down"},
		"terminal_scroll_page_up":   {"shift+pgup"},
		"terminal_scroll_page_down": {"shift+pgdown"},
		// Plain ctrl+v is deliberately not here: it has to reach the pane as 0x16
		// for vim's visual block, which is the tmux and zellij convention.
		//
		// The third spelling is "shift+super+v". Written "super+shift+v" it is
		// dead: a key event names its modifiers in one fixed order, shift
		// before super, and the lookup compares the spelling as written. The
		// chord was dead for as long as it was written the other way round, and
		// nothing said so until the reachability table pressed it.
		"terminal_paste_host": {"ctrl+shift+v", "super+v", "shift+super+v", "middle"},
		// alt+; is free in bash, zsh and fish, and no preset binds it. The
		// picker types a path at the prompt, so its key has to work while
		// typing into the shell.
		"pick_path": {"alt+;"},
	}
}

// getDefaultWorkspaceKeybinds returns platform-specific workspace keybindings
func getDefaultWorkspaceKeybinds() map[string][]string {
	// On macOS, use opt+N, which the normalizer reads as alt+N. The character
	// Option composes for it is read by the input path (see OptionGlyphKey and
	// BareOptionGlyphKey).
	// On Linux/other, use alt+N
	var base map[string][]string

	if isMacOS() {
		// macOS users think in terms of Option key
		// The KeyNormalizer expands opt+1 to [opt+1, alt+1]
		base = map[string][]string{
			"switch_workspace_1":  {"opt+1"},
			"switch_workspace_2":  {"opt+2"},
			"switch_workspace_3":  {"opt+3"},
			"switch_workspace_4":  {"opt+4"},
			"switch_workspace_5":  {"opt+5"},
			"switch_workspace_6":  {"opt+6"},
			"switch_workspace_7":  {"opt+7"},
			"switch_workspace_8":  {"opt+8"},
			"switch_workspace_9":  {"opt+9"},
			"move_and_follow_1":   {"opt+shift+1"},
			"move_and_follow_2":   {"opt+shift+2"},
			"move_and_follow_3":   {"opt+shift+3"},
			"move_and_follow_4":   {"opt+shift+4"},
			"move_and_follow_5":   {"opt+shift+5"},
			"move_and_follow_6":   {"opt+shift+6"},
			"move_and_follow_7":   {"opt+shift+7"},
			"move_and_follow_8":   {"opt+shift+8"},
			"move_and_follow_9":   {"opt+shift+9"},
			"send_to_workspace_1": {"ctrl+opt+1"},
			"send_to_workspace_2": {"ctrl+opt+2"},
			"send_to_workspace_3": {"ctrl+opt+3"},
			"send_to_workspace_4": {"ctrl+opt+4"},
			"send_to_workspace_5": {"ctrl+opt+5"},
			"send_to_workspace_6": {"ctrl+opt+6"},
			"send_to_workspace_7": {"ctrl+opt+7"},
			"send_to_workspace_8": {"ctrl+opt+8"},
			"send_to_workspace_9": {"ctrl+opt+9"},
		}
	} else {
		// Linux and other platforms use alt
		base = map[string][]string{
			"switch_workspace_1":  {"alt+1"},
			"switch_workspace_2":  {"alt+2"},
			"switch_workspace_3":  {"alt+3"},
			"switch_workspace_4":  {"alt+4"},
			"switch_workspace_5":  {"alt+5"},
			"switch_workspace_6":  {"alt+6"},
			"switch_workspace_7":  {"alt+7"},
			"switch_workspace_8":  {"alt+8"},
			"switch_workspace_9":  {"alt+9"},
			"move_and_follow_1":   {"alt+shift+1"},
			"move_and_follow_2":   {"alt+shift+2"},
			"move_and_follow_3":   {"alt+shift+3"},
			"move_and_follow_4":   {"alt+shift+4"},
			"move_and_follow_5":   {"alt+shift+5"},
			"move_and_follow_6":   {"alt+shift+6"},
			"move_and_follow_7":   {"alt+shift+7"},
			"move_and_follow_8":   {"alt+shift+8"},
			"move_and_follow_9":   {"alt+shift+9"},
			"send_to_workspace_1": {"ctrl+alt+1"},
			"send_to_workspace_2": {"ctrl+alt+2"},
			"send_to_workspace_3": {"ctrl+alt+3"},
			"send_to_workspace_4": {"ctrl+alt+4"},
			"send_to_workspace_5": {"ctrl+alt+5"},
			"send_to_workspace_6": {"ctrl+alt+6"},
			"send_to_workspace_7": {"ctrl+alt+7"},
			"send_to_workspace_8": {"ctrl+alt+8"},
			"send_to_workspace_9": {"ctrl+alt+9"},
		}
	}

	return base
}

// getDefaultLayoutKeybinds returns platform-specific layout keybindings
func getDefaultLayoutKeybinds() map[string][]string {
	layout := map[string][]string{
		"snap_left":  {"h"},
		"snap_right": {"l"},
		// j and k complete the vim row h and l start. Up and down have nothing
		// to snap to, so these only move focus, tiled or floating. H, J, K, L
		// swap the same ways and alt+h/j/k/l preselect there.
		"focus_down":      {"j"},
		"focus_up":        {"k"},
		"snap_fullscreen": {"f"},
		"unsnap":          {"u"},
		// snap_corner_1 through _4 are deliberately absent here. The layout
		// table is merged into the window-mode keymap after window_management,
		// so "1" through "4" here would win those keys outright and
		// select_window_1 through _4 would never fire in a default install.
		//
		// Window mode has room for four ordinal digit rows and it already has
		// four: plain digits select a window, shift+digits restore a minimized
		// one, alt+digits switch workspace, alt+shift+digits move a window
		// there. Corner snapping was the fifth claimant, and it is the one of
		// the five whose meaning is not ordinal (a 2x2 grid, not a list) and
		// the only one that does nothing at all in half the modes:
		// makeSnapCornerHandler returns early when tiling is on. So it is the
		// one that gives the digits up.
		//
		// It keeps its action, its handler and this table; it is bound under
		// the layout prefix (leader, L, then 1-4), which is where a layout
		// operation belongs and where the which-key panel can show it.
		"toggle_tiling":        {"t"},
		"swap_left":            {"H", "ctrl+left"},
		"swap_right":           {"L", "ctrl+right"},
		"swap_up":              {"K", "ctrl+up"},
		"swap_down":            {"J", "ctrl+down"},
		"resize_master_shrink": {"<", "shift+,"},
		"resize_master_grow":   {">", "shift+."},
		"resize_height_shrink": {"{", "shift+["},
		"resize_height_grow":   {"}", "shift+]"},
		// resize_master_shrink_left is deliberately absent rather than present and
		// empty: "," is open_settings, and has been since the settings shortcut
		// was a literal checked ahead of the registry, so this binding was
		// already dead. Leaving it in the defaults would put a conflict warning
		// on every fresh config for a key that never worked. Bind it to a free
		// key to get it back.
		"resize_master_grow_left":  {"."},
		"resize_height_shrink_top": {"["},
		"resize_height_grow_top":   {"]"},
		// BSP tiling
		"split_horizontal": {"-"},
		"split_vertical":   {"|", "\\"},
		"rotate_split":     {"R"},
		"equalize_splits":  {"="},
	}

	if isMacOS() {
		layout["preselect_left"] = []string{"opt+h"}
		layout["preselect_right"] = []string{"opt+l"}
		layout["preselect_up"] = []string{"opt+k"}
		layout["preselect_down"] = []string{"opt+j"}
	} else {
		layout["preselect_left"] = []string{"alt+h"}
		layout["preselect_right"] = []string{"alt+l"}
		layout["preselect_up"] = []string{"alt+k"}
		layout["preselect_down"] = []string{"alt+j"}
	}

	return layout
}

// isMacOS detects if the current platform is macOS. See macOSHost.
func isMacOS() bool { return macOSHost }

// clampPercent folds a configured percentage into its range, treating zero as
// "not written" and answering with the default. A percentage option's floor is
// well above zero, so clamping an unwritten value would silently pin it to the
// floor and there would be no way to spell "whatever the default is".
func clampPercent(v, lo, hi, fallback int) int {
	if v == 0 {
		return fallback
	}
	return min(max(v, lo), hi)
}

// LoadExistingUserConfig is LoadUserConfig for a reader that must not write:
// when no config file exists it returns nil and no error, and creates none.
// A launcher such as Rex runs tuios actions --json at its own start, where a
// new config.toml in the person's folder would be a surprise.
func LoadExistingUserConfig() (*UserConfig, error) {
	if _, err := xdg.SearchConfigFile("tuios/config.toml"); err != nil {
		return nil, nil
	}
	return LoadUserConfig()
}

// LoadUserConfig loads the user configuration from XDG config directory
func LoadUserConfig() (*UserConfig, error) {
	configPath, err := xdg.SearchConfigFile("tuios/config.toml")
	if err != nil {
		return createDefaultConfig()
	}

	// Read and parse the config file, with the files it includes and the
	// config.d files merged in.
	cfg, lc, err := loadConfigFile(configPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errfmt.Errorf("failed to read config file: %w", err)
		}
		return nil, err
	}

	// A key tuios cannot read on this platform costs that key, not the file.
	// The lines reach the TUI through ConfigWarnings.
	cfg.LoadWarnings = append(cfg.LoadWarnings, DroppedWarnings(DropUnreadableKeys(cfg, lc))...)
	if p := firstConfigPath.Load(); p != nil && *p == configPath {
		cfg.FirstRun = true
	}

	// Loading is pure: it never mutates package globals. Callers apply the
	// appearance globals exactly once, on the Bubble Tea goroutine, via
	// ApplyOverrides (which lets CLI flags win) and/or ApplyAppearanceConfig.
	// This keeps a second load (e.g. inside NewOS) from clobbering CLI flags and
	// stops the per-connection server paths from racing other sessions' globals.
	return cfg, nil
}

// ParseUserConfig turns the bytes of a config file into a config with every
// missing section filled from the defaults. It does not validate.
//
// It is one function rather than a list of calls at each call site because the
// list is the part that goes wrong. A caller that fills only some sections
// gets back, for example, an empty [spotlight], [tape], [screenshot] and
// [screensaver], and a beam whose radius reads as zero.
func ParseUserConfig(data []byte) (*UserConfig, error) {
	cfg, err := parseUserConfigOnce(data)
	if err != nil {
		return nil, err
	}
	// A key the file leaves out has its default value, the same as in
	// DefaultConfig. For most keys the fills below already do that. The keys
	// they cannot tell apart from a zero the person chose are put in the file
	// before a second parse, as if the person had written the default.
	if seeded, ok := seedDefaults(data, cfg); ok {
		if again, err := parseUserConfigOnce(seeded); err == nil {
			cfg = again
		}
	}
	applyProfile(cfg, data)
	cfg.baseline, _ = MarshalUserConfig(cfg)
	return cfg, nil
}

// parseUserConfigOnce is the parse and the fills, without the seeding.
func parseUserConfigOnce(data []byte) (*UserConfig, error) {
	var cfg UserConfig
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return nil, errfmt.Errorf("failed to parse config file: %w", err)
	}
	// go-toml sets a quoted max_fps straight into the string field, past
	// UnmarshalText, so the spelling is settled here for both forms.
	cfg.Appearance.MaxFPS = cfg.Appearance.MaxFPS.canonical()
	defaultCfg := DefaultConfig()
	fillMissingAppearance(&cfg, defaultCfg)
	fillMissingDaemon(&cfg, defaultCfg)
	fillMissingTape(&cfg, defaultCfg)
	fillMissingKeybinds(&cfg, defaultCfg)
	fillMissingScreenshot(&cfg, defaultCfg)
	fillMissingScreensaver(&cfg, defaultCfg)
	fillMissingSpotlight(&cfg, defaultCfg)
	fillMissingHints(&cfg, defaultCfg)
	fillMissingScratch(&cfg, defaultCfg)
	fillMissingPiP(&cfg, defaultCfg)
	fillMissingPanes(&cfg, defaultCfg)
	fillMissingReview(&cfg, defaultCfg)
	canonicalizeMenus(cfg.Menus)
	cfg.foldMenus()
	return &cfg, nil
}

// legacyEmptyKeys keep the value an empty file gives them, not the value of
// DefaultConfig. A config without [startup] is an install from before the
// table existed, and it keeps its floating, standalone session. A first start
// writes the two keys on (see FirstRunConfig).
var legacyEmptyKeys = map[string]bool{
	"startup.tiled":  true,
	"startup.daemon": true,
	// An empty text colour keeps the colour the text already has. A config
	// from before these keys had defaults reads that way, and keeps it.
	"appearance.selection.search_fg": true,
	"appearance.selection.match_fg":  true,
	"appearance.selection.cursor_fg": true,
}

// seedTables holds what seeding compares against: the defaults, and what an
// empty file parses to.
var seedTables = sync.OnceValues(func() (map[string]any, [][]string) {
	empty, err := parseUserConfigOnce(nil)
	if err != nil {
		return nil, nil
	}
	ed, _ := MarshalUserConfig(empty)
	dd, _ := MarshalUserConfig(DefaultConfig())
	e, err1 := parseLayer(ed)
	d, err2 := parseLayer(dd)
	if err1 != nil || err2 != nil {
		return nil, nil
	}
	var leaves [][]string
	collectLeaves(d, nil, &leaves)
	collectLeaves(e, nil, &leaves)
	seen := map[string]bool{}
	var paths [][]string
	for _, p := range leaves {
		k := strings.Join(p, ".")
		if seen[k] || legacyEmptyKeys[k] {
			continue
		}
		seen[k] = true
		ev, eok := lookupPath(e, p)
		dv, dok := lookupPath(d, p)
		if !dok || (eok && reflect.DeepEqual(ev, dv)) {
			continue
		}
		paths = append(paths, p)
	}
	// Each path holds the empty-file value too, to tell "nothing in the file
	// touched this" from "the file changed it", which a legacy key can do.
	out := map[string]any{"default": d, "empty": e}
	return out, paths
})

// seedDefaults puts the default of every key in seedTables that the file
// does not set, and that nothing in the file changed, into the file's table.
// ok is false when there is nothing to seed.
func seedDefaults(data []byte, parsed *UserConfig) ([]byte, bool) {
	tables, paths := seedTables()
	if tables == nil || len(paths) == 0 {
		return nil, false
	}
	raw, err := parseLayer(data)
	if err != nil {
		return nil, false
	}
	gotData, err := MarshalUserConfig(parsed)
	if err != nil {
		return nil, false
	}
	got, err := parseLayer(gotData)
	if err != nil {
		return nil, false
	}
	d, e := tables["default"].(map[string]any), tables["empty"].(map[string]any)
	seeded := false
	for _, p := range paths {
		if _, ok := lookupPath(raw, p); ok {
			continue
		}
		ev, eok := lookupPath(e, p)
		gv, gok := lookupPath(got, p)
		if eok != gok || !reflect.DeepEqual(ev, gv) {
			continue
		}
		dv, _ := lookupPath(d, p)
		setPath(raw, p, dv)
		seeded = true
	}
	if !seeded {
		return nil, false
	}
	out, err := toml.Marshal(raw)
	if err != nil {
		return nil, false
	}
	return out, true
}

// createDefaultConfig writes the first-start config.toml and loads the config
// it makes with the other files. The first-start file holds no settings, so
// a config.d directory or an include from a dotfiles repo applies in full. A
// config.toml that cannot be written is not an error: the config loads
// without it.
// firstConfigPath is the config.toml this process wrote as the first-start
// file. A later load of that file in the same process, such as the attach
// path after the client loaded, is still the first start. A load of another
// file is not: a process that holds more than one client and daemon, as the
// e2e suite's sim backend does, reads many config folders in turn.
var firstConfigPath atomic.Pointer[string]

func createDefaultConfig() (*UserConfig, error) {
	configPath, err := xdg.ConfigFile("tuios/config.toml")
	if err != nil {
		return nil, errfmt.Errorf("failed to get config path: %w", err)
	}
	first := FirstRunConfig(configPath, "")
	if err := writeConfigBytes(first, configPath); err != nil {
		log.Printf("Warning: tuios could not write %s: %v", configPath, err)
	}
	lc, err := loadLayered(configPath, true)
	if err != nil {
		return nil, err
	}
	if lc.MainMissing {
		main := lc.mainLayer()
		main.Data = first
		if main.Values, err = parseLayer(first); err != nil {
			return nil, err
		}
		lc.Layered = true
	}
	cfg, err := parseLayered(lc)
	if err != nil {
		return nil, err
	}
	// A config.d file or an include can hold a key tuios cannot read on the
	// first start too.
	cfg.LoadWarnings = append(cfg.LoadWarnings, DroppedWarnings(DropUnreadableKeys(cfg, lc))...)
	cfg.FirstRun = true
	firstConfigPath.Store(&configPath)
	return cfg, nil
}

// fillMissingAppearance fills in any missing appearance settings with defaults.
// It only mutates cfg and has no package-global side effects, so it is safe to
// call off the Bubble Tea goroutine (e.g. from the config file watcher).
// Applying the parsed values to package globals is done separately by
// ApplyAppearanceConfig, which must run on the Bubble Tea goroutine.
func fillMissingAppearance(cfg, defaultCfg *UserConfig) {
	migrateLegacySidebar(cfg)
	migrateAnimationsEnabled(&cfg.Appearance)

	// An unknown level falls back to the default; validation reports it.
	if !slices.Contains(MotionLevels, cfg.Appearance.Motion) {
		cfg.Appearance.Motion = defaultCfg.Appearance.Motion
	}
	if !slices.Contains(ConfirmCloseLevels, cfg.Appearance.ConfirmClose) {
		cfg.Appearance.ConfirmClose = defaultCfg.Appearance.ConfirmClose
	}
	if !slices.Contains(ThemeTransitions, cfg.Appearance.ThemeTransition) {
		cfg.Appearance.ThemeTransition = defaultCfg.Appearance.ThemeTransition
	}
	fillMissingMotion(cfg)
	if cfg.Appearance.ModalDim == nil {
		cfg.Appearance.ModalDim = new(*defaultCfg.Appearance.ModalDim)
	} else if d := *cfg.Appearance.ModalDim; d < 0 || d > ModalDimMax {
		cfg.Appearance.ModalDim = new(min(max(d, 0), ModalDimMax))
	}

	if cfg.Appearance.PopupDim == nil {
		cfg.Appearance.PopupDim = new(*defaultCfg.Appearance.PopupDim)
	} else if d := *cfg.Appearance.PopupDim; d < 0 || d > PopupDimMax {
		cfg.Appearance.PopupDim = new(min(max(d, 0), PopupDimMax))
	}

	if cfg.Appearance.BorderStyle == "" {
		cfg.Appearance.BorderStyle = defaultCfg.Appearance.BorderStyle
	}

	if cfg.Appearance.ZenMode == "" {
		cfg.Appearance.ZenMode = defaultCfg.Appearance.ZenMode
	}

	if cfg.Appearance.Links == "" {
		cfg.Appearance.Links = defaultCfg.Appearance.Links
	}
	if cfg.Appearance.LinkClick == "" {
		cfg.Appearance.LinkClick = defaultCfg.Appearance.LinkClick
	}
	if cfg.Appearance.LinkHover == "" {
		cfg.Appearance.LinkHover = defaultCfg.Appearance.LinkHover
	}
	if cfg.Appearance.LinkLabel == "" {
		cfg.Appearance.LinkLabel = defaultCfg.Appearance.LinkLabel
	}
	if cfg.Appearance.DropPreview == "" {
		cfg.Appearance.DropPreview = defaultCfg.Appearance.DropPreview
	}

	if cfg.Appearance.DockbarPosition == "" {
		cfg.Appearance.DockbarPosition = defaultCfg.Appearance.DockbarPosition
	}

	if cfg.Appearance.WindowButtonStyle == "" {
		cfg.Appearance.WindowButtonStyle = defaultCfg.Appearance.WindowButtonStyle
	}

	if cfg.Appearance.WindowButtonPosition == "" {
		cfg.Appearance.WindowButtonPosition = defaultCfg.Appearance.WindowButtonPosition
	}

	if cfg.Appearance.Sidebar.Position == "" {
		cfg.Appearance.Sidebar.Position = defaultCfg.Appearance.Sidebar.Position
	}
	if cfg.Appearance.Sidebar.Width <= 0 {
		cfg.Appearance.Sidebar.Width = defaultCfg.Appearance.Sidebar.Width
	}
	if cfg.Appearance.ClickToType == "" {
		cfg.Appearance.ClickToType = defaultCfg.Appearance.ClickToType
	}
	if cfg.Appearance.AutoEnterTerminalOnFocus == "" {
		cfg.Appearance.AutoEnterTerminalOnFocus = defaultCfg.Appearance.AutoEnterTerminalOnFocus
	}
	if cfg.Appearance.Glyphs == "" {
		cfg.Appearance.Glyphs = defaultCfg.Appearance.Glyphs
	}
	if cfg.Appearance.Gap < 0 {
		cfg.Appearance.Gap = 0
	} else if cfg.Appearance.Gap > PaneGapMax {
		cfg.Appearance.Gap = PaneGapMax
	}
	// Zero is "not written", which is the common case, so it falls back to the
	// default rather than being clamped up to the floor: a config that never
	// mentioned the master ratio must not read as one that asked for the
	// narrowest master there is.
	if cfg.Appearance.MasterRatio == 0 {
		cfg.Appearance.MasterRatio = MasterRatioDefault
	} else {
		cfg.Appearance.MasterRatio = min(max(cfg.Appearance.MasterRatio, MasterRatioMin), MasterRatioMax)
	}
	// The cap is settled before the width, because it is what the width is
	// clamped against.
	if cfg.Appearance.ScrollColumnMax == 0 {
		cfg.Appearance.ScrollColumnMax = ScrollColumnWidthMax
	} else {
		cfg.Appearance.ScrollColumnMax = min(max(cfg.Appearance.ScrollColumnMax, ScrollColumnWidthMin), ScrollColumnWidthCeiling)
	}
	if cfg.Appearance.ScrollColumnWidth == 0 {
		cfg.Appearance.ScrollColumnWidth = ScrollColumnWidthDefault
	} else {
		cfg.Appearance.ScrollColumnWidth = min(max(cfg.Appearance.ScrollColumnWidth, ScrollColumnWidthMin), cfg.Appearance.ScrollColumnMax)
	}
	if cfg.Appearance.NiriScrollCells == 0 {
		cfg.Appearance.NiriScrollCells = NiriScrollCellsDefault
	} else {
		cfg.Appearance.NiriScrollCells = min(max(cfg.Appearance.NiriScrollCells, NiriScrollCellsMin), NiriScrollCellsMax)
	}
	if cfg.Appearance.DimUnfocused < 0 {
		cfg.Appearance.DimUnfocused = 0
	} else if cfg.Appearance.DimUnfocused > DimUnfocusedMax {
		cfg.Appearance.DimUnfocused = DimUnfocusedMax
	}
	if cfg.Appearance.PanelPadding <= 0 {
		cfg.Appearance.PanelPadding = defaultCfg.Appearance.PanelPadding
	} else if cfg.Appearance.PanelPadding > overlay.MaxPanelPadding {
		cfg.Appearance.PanelPadding = overlay.MaxPanelPadding
	}
	if cfg.Appearance.ClockFormat == "" {
		cfg.Appearance.ClockFormat = defaultCfg.Appearance.ClockFormat
	}
	if cfg.Appearance.Scrollbar.Style == "" {
		cfg.Appearance.Scrollbar.Style = defaultCfg.Appearance.Scrollbar.Style
	}
	if cfg.Appearance.Scrollbar.Tint == "" {
		cfg.Appearance.Scrollbar.Tint = defaultCfg.Appearance.Scrollbar.Tint
	}
	// Only the default for every surface is filled in. A surface's own key is
	// left empty, because empty is what makes it follow that default.
	if cfg.Appearance.Background == "" {
		cfg.Appearance.Background = defaultCfg.Appearance.Background
	}

	// Validate and set scrollback lines (min: 100, max: 1000000)
	if cfg.Appearance.ScrollbackLines <= 0 {
		cfg.Appearance.ScrollbackLines = defaultCfg.Appearance.ScrollbackLines
	} else if cfg.Appearance.ScrollbackLines < 100 {
		cfg.Appearance.ScrollbackLines = 100
	} else if cfg.Appearance.ScrollbackLines > 1000000 {
		cfg.Appearance.ScrollbackLines = 1000000
	}

	// Validate and set wheel scroll speed (min: 1, max: 50)
	if cfg.Appearance.ScrollLines <= 0 {
		cfg.Appearance.ScrollLines = defaultCfg.Appearance.ScrollLines
	} else if cfg.Appearance.ScrollLines > 50 {
		cfg.Appearance.ScrollLines = 50
	}
}

// ApplyAppearanceConfig applies a parsed config file to the package globals the
// render loop and the input handler read. It must be called on the Bubble Tea
// goroutine (from Update or at startup before the program runs), never from the
// file-watcher goroutine, because the globals are read concurrently on the
// render path.
//
// This is the whole of the config-file-to-globals mapping, deliberately: an
// entrypoint that loads a config and calls this gets every setting the settings
// page can write, with nothing left needing a second call. That matters for
// callers that do not also call ApplyOverrides: `tuios tape`, the pkg/tuios
// embed, and every live config reload through ConfigReloadedMsg. A setting
// mapped only in ApplyOverrides would be dropped for them. ApplyOverrides still layers CLI flags on top, so flags
// keep winning where they are set.
func ApplyAppearanceConfig(cfg *UserConfig, s *Settings) {
	applyOptionFields(cfg, s)
	// base_index shifts the number shown and the digit keys by the same
	// amount. Keep the offset in Settings so every renderer reads one value.
	s.WorkspaceIndexOffset = cfg.Workspaces.IndexOffset()
	if cfg.Appearance.WhichKeyPosition != "" {
		s.WhichKeyPosition = cfg.Appearance.WhichKeyPosition
	}

	// Links takes the same shape: a typo falls back to the default rather than
	// leaving the pointer with no policy at all.
	// Rules that do not compile are skipped here and reported by the
	// validator, so a reload with a typo keeps the rest working.
	s.LinkRules, _ = hints.CompileLinkRules(cfg.Links.Specs())
	s.LinkOpener = strings.TrimSpace(cfg.Appearance.LinkOpener)
	// A typo lands on the default, which is what the validator says.
	if slices.Contains(DropPreviewModes, cfg.Appearance.DropPreview) {
		s.DropPreview = cfg.Appearance.DropPreview
	} else {
		s.DropPreview = DropPreviewOutline
	}
	s.DropPreviewDelay, _ = ParseDropPreviewDelay(cfg.Appearance.DropPreviewDelay)

	// Sidebar. Also runs for a config that never went through LoadUserConfig (the
	// settings page builds one in memory), so an old flat key reaches the globals
	// whichever way the config got here.
	migrateLegacySidebar(cfg)

	// Position, width and the band mode fall back to their defaults when unset;
	// the toggles are pointer bools so turning one off in the settings page
	// survives a reload just as turning it on does.
	sb := cfg.Appearance.Sidebar
	// The legacy rail keeps its runtime settings and controls. An explicit
	// table for that same edge overrides only fields it names; the opposite
	// edge has its own model and must not overwrite the legacy rail here.
	// When the legacy rail is hidden, the resolver can still enable either
	// explicit edge. Use the first enabled edge as the existing rail and the
	// other as the opt-in rail, rather than letting a hidden "left" placeholder
	// steal the right table. This is runtime presentation only: the file still
	// says position = "hidden" and neither explicit override is rewritten.
	var primary *SidebarEdgeConfig
	if sb.Position == "hidden" {
		left, right := ResolveSidebarEdges(sb)
		switch {
		case left.Enabled:
			sb.Position, sb.Width, sb.Sections, primary = "left", left.Width, left.Sections, sb.Left
		case right.Enabled:
			sb.Position, sb.Width, sb.Sections, primary = "right", right.Width, right.Sections, sb.Right
		}
	} else {
		switch sb.Position {
		case "left":
			primary = sb.Left
		case "right", "":
			primary = sb.Right
		}
	}
	if primary != nil {
		if primary.Enabled != nil {
			sb.Enabled = primary.Enabled
		}
		if primary.Width > 0 {
			sb.Width = primary.Width
		}
		if primary.Sections != "" {
			sb.Sections = primary.Sections
		}
	}
	if sb.Enabled != nil {
		s.SidebarEnabled = *sb.Enabled
	}
	s.SidebarPerSession = sb.PerSession != nil && *sb.PerSession
	// An unknown position reads as the default; an unset one keeps the
	// session's.
	if slices.Contains(SidebarPositions, sb.Position) {
		s.SidebarPosition = sb.Position
	} else if sb.Position != "" {
		s.SidebarPosition = DefaultSidebarPosition
	}
	if sb.Width > 0 {
		s.SidebarWidth = sb.Width
	}
	// Assigned whatever the file says, so a key removed from it turns the
	// peek back on at the next reload.
	s.SidebarPeekEnabled = sb.Peek == nil || *sb.Peek
	// The layout falls back to the shipped one when unset, so a config file
	// written before the files section existed lays the rail out the way it
	// always did plus the new section, rather than drawing nothing at all.
	//
	// Assigned rather than left alone, so an empty value puts the rail back on
	// the shipped layout instead of leaving it on whatever was set last. That
	// is what lets the editor's undo hand a layout it never wrote back to the
	// default, rather than writing today's four sections into a file that named
	// none and pinning that user to them for good.
	s.SidebarSections = SidebarDefaultSections
	if sb.Sections != "" {
		s.SidebarSections = sb.Sections
	}
	// A typo reads as the default, the same contract the other enum options
	// keep, and the validator says so.
	s.SidebarFilesStyle = SidebarFilesList
	if slices.Contains(SidebarFilesStyles, sb.FilesStyle) {
		s.SidebarFilesStyle = sb.FilesStyle
	}
	// A typo reads as the default, the same contract the other enum options
	// keep.
	s.RailRowStyle = RailRowBar
	if slices.Contains(RailRowStyles, sb.RowStyle) {
		s.RailRowStyle = sb.RowStyle
	}
	s.RailHeaderStyle = RailHeaderAuto
	if slices.Contains(RailHeaderStyles, sb.HeaderStyle) {
		s.RailHeaderStyle = sb.HeaderStyle
	}
	s.RailRoomy = sb.Density == RailDensityRoomy
	s.SidebarAgentRow = ParseSidebarAgentRow(sb.AgentRow)
	// Assigned whatever the file says, so a value removed from it goes back
	// to the default. A bad value reads as the default and validation says so.
	s.SidebarAgentRestFold, _ = ParseAgentRestFold(sb.AgentRestFold)
	// Anything but count draws rows, the default; validation names a typo.
	s.SidebarSubagents = ResolveSidebarSubagentView(cfg.Appearance.Sidebar, primary)
	// DockWorkspaceTabFormat is assigned unconditionally: an empty string is the
	// "{name}" default, and clearing it on reload has to be possible too.
	if cfg.Appearance.DockWorkspaceLabelMax != nil {
		s.DockWorkspaceLabelMax = max(*cfg.Appearance.DockWorkspaceLabelMax, 0)
	}
	// A typo or an empty value lands on the default, and a key removed from
	// the file goes back to it on reload.
	if slices.Contains(DockPrefixIndicators, cfg.Appearance.DockPrefixIndicator) {
		s.DockPrefixIndicator = cfg.Appearance.DockPrefixIndicator
	} else {
		s.DockPrefixIndicator = DefaultDockPrefixIndicator
	}
	if slices.Contains(DockModePills, cfg.Appearance.DockModePill) {
		s.DockModePill = cfg.Appearance.DockModePill
	} else {
		s.DockModePill = DefaultDockModePill
	}
	if slices.Contains(WindowModeIndicators, cfg.Appearance.WindowModeIndicator) {
		s.WindowModeIndicator = cfg.Appearance.WindowModeIndicator
	} else {
		s.WindowModeIndicator = DefaultWindowModeIndicator
	}
	// The mode icons are pointers so an empty string can hide the icon, which is
	// different from unset. They are assigned unconditionally so a key removed
	// from the file goes back to the built-in on reload.
	s.DockModeIconWindow = cfg.Appearance.DockModeIconWindow
	s.DockModeIconTerminal = cfg.Appearance.DockModeIconTerminal
	s.DockModeIconTiling = cfg.Appearance.DockModeIconTiling

	// The selection colours. A background that is empty falls back to the
	// default, because a pane with no colour behind a selection shows no
	// selection at all. A foreground that is empty is a decision: it means
	// keep the colour the program wrote the text in, so it is assigned as
	// written.
	if cfg.Appearance.Selection.FlashMs > 0 {
		s.CopyFlashMs = cfg.Appearance.Selection.FlashMs
	}
	if slices.Contains(MultiCopyFormats, cfg.Appearance.Selection.MultiFormat) {
		s.MultiCopyFormat = cfg.Appearance.Selection.MultiFormat
	}
	if slices.Contains(CopyEntries, cfg.Appearance.Selection.CopyEntry) {
		s.CopyEntry = cfg.Appearance.Selection.CopyEntry
	}
	if slices.Contains(OSC52WriteModes, cfg.Appearance.Selection.OSC52Write) {
		s.OSC52Write = cfg.Appearance.Selection.OSC52Write
	}
	// Assigned always, so clearing the setting survives a reload.
	s.CopyCommand = strings.TrimSpace(cfg.Appearance.Selection.CopyCommand)

	// The hide/show toggles are plain bools with no "unset" state, so they are
	// assigned unconditionally: turning one off in the settings page has to
	// survive a reload just as turning it on does.
	// A typo in the position falls back to left, and an unset count to one,
	// which is the layout as it was before either existed.
	s.MasterPosition = ValidMasterPosition(cfg.Appearance.MasterPosition)
	s.MasterCount = ClampMasterCount(cfg.Appearance.MasterCount)
	s.MasterNoGrid = cfg.Appearance.MasterGrid != nil && !*cfg.Appearance.MasterGrid
	s.ThemeTransition = ThemeTransitionNone
	if slices.Contains(ThemeTransitions, cfg.Appearance.ThemeTransition) {
		s.ThemeTransition = cfg.Appearance.ThemeTransition
	}
	applyMotionConfig(cfg, s)
	s.ScrollColumnWidth = clampPercent(cfg.Appearance.ScrollColumnWidth, ScrollColumnWidthMin, s.ScrollColumnMax, ScrollColumnWidthDefault)
	// Assigned unconditionally, so a reload that removes the list goes back to
	// the built-in presets.
	s.ScrollColumnPresets = ScrollColumnPresetFractions(cfg.Appearance.ScrollColumnPresets)
	// DimForeground defaults to true, so it is a pointer: an unset key has to
	// read as on, and only an explicit false turns it off.
	s.DimForeground = cfg.Appearance.DimForeground == nil || *cfg.Appearance.DimForeground
	overlay.SetPanelPadding(cfg.Appearance.PanelPadding)
	// The glyph set is selected here rather than beside the theme, because it
	// is read through the config globals the render path already goes to and
	// this is the one funnel those come through. Re-selecting an unchanged id
	// costs a resolve of a handful of strings.
	if s.GlyphSet == "" {
		s.GlyphSet = theme.GlyphSetNone
	}
	// The terminal's own limits, when the config chose no set. See
	// DetectGlyphEnv.
	theme.SetActiveGlyphs(s.applyGlyphEnv())

	if cfg.Appearance.ScrollbackLines > 0 {
		s.ScrollbackLines = cfg.Appearance.ScrollbackLines
	}
	// A process global, as the glyph set above: every pane emulator of this
	// process reads it when a program sends ED 3.
	scrollclear.SetKeep(cfg.Appearance.KeepsScrollbackOnClear())

	s.CellFrames = cfg.Appearance.CellFrames
	s.MaxFPSAuto = cfg.Appearance.MaxFPS.IsAuto()
	if s.MaxFPSAuto {
		s.NormalFPS = AutoFPS(s.DisplayFPS)
	} else if n, ok := cfg.Appearance.MaxFPS.Number(); ok && n > 0 {
		s.NormalFPS = clampMaxFPS(n)
	} else {
		// 0 and a value that is not a number both mean the default. Set rather
		// than left alone, so a reload from auto or from 144 back to 0 lands.
		s.NormalFPS = DefaultFPS
	}

	// LeaderKey lives in [keybindings] rather than [appearance], but it is a
	// package global fed by the same file and it had the same gap.
	if cfg.Keybindings.LeaderKey != "" {
		s.LeaderKey = cfg.Keybindings.LeaderKey
	}
	s.KeyboardLayout = cfg.Keybindings.KeyboardLayout
	s.OptionGlyphs = cfg.Keybindings.OptionGlyphs
	s.Lock = cfg.Keybindings.Lock != nil && *cfg.Keybindings.Lock
	s.NoWindowMode = !cfg.Keybindings.WindowModeOn()
	s.Simple = cfg.Simple()
	s.NestExitKey = cfg.Keybindings.NestExitKey

	// The motion level. A config that was not run through the load path (one
	// built in code) can still carry the old boolean, so it is folded here as
	// well as on load.
	a := cfg.Appearance
	migrateAnimationsEnabled(&a)
	if slices.Contains(MotionLevels, a.Motion) {
		s.Motion = a.Motion
	}
	if s.NoAnimationsFlag {
		s.Motion = MotionNone
	}
	s.Calm = a.Calm != nil && *a.Calm
	if a.ModalDim != nil {
		s.ModalDim = min(max(*a.ModalDim, 0), ModalDimMax)
	}

	if a.PopupDim != nil {
		s.PopupDim = min(max(*a.PopupDim, 0), PopupDimMax)
	}

	s.ConfirmClose = ConfirmCloseNever
	if slices.Contains(ConfirmCloseLevels, cfg.Appearance.ConfirmClose) {
		s.ConfirmClose = cfg.Appearance.ConfirmClose
	}

	s.WindowTitleStyle = DefaultWindowTitleStyle
	if slices.Contains(WindowTitleStyles, cfg.Appearance.WindowTitleStyle) {
		s.WindowTitleStyle = cfg.Appearance.WindowTitleStyle
	}
	s.WindowTitleAlign = DefaultWindowTitleAlign
	if slices.Contains(WindowTitleAligns, cfg.Appearance.WindowTitleAlign) {
		s.WindowTitleAlign = cfg.Appearance.WindowTitleAlign
	}

	if cfg.Appearance.ScrollLines > 0 {
		s.ScrollLines = cfg.Appearance.ScrollLines
	}

	// The pause key keeps only ctrl or alt. Off, empty and a typo all leave
	// hover focus unpaused, which is what the validator warns a typo becomes.
	switch cfg.Appearance.FocusFollowsMousePause {
	case FocusFollowsMousePauseCtrl, FocusFollowsMousePauseAlt:
		s.FocusFollowsMousePause = cfg.Appearance.FocusFollowsMousePause
	default:
		s.FocusFollowsMousePause = ""
	}

	// KittyPlaceholders takes one of three words; anything else is the
	// default, which is to decide from the host terminal.
	switch cfg.Appearance.KittyPlaceholders {
	case KittyPlaceholdersOn, KittyPlaceholdersOff, KittyPlaceholdersAuto:
		s.KittyPlaceholders = cfg.Appearance.KittyPlaceholders
	}

	// ImageSymbols takes one of its words; anything else is the default.
	if slices.Contains(ImageSymbolModes, cfg.Appearance.ImageSymbols) {
		s.ImageSymbols = cfg.Appearance.ImageSymbols
	}

	// AutoEnterTerminalOnFocus only takes one of its three values, so a typo
	// in the config lands on the default the validator warned it would fall
	// back to. Empty (an older file, or DefaultConfig before the key existed)
	// leaves this session's default.
	if slices.Contains(AutoEnterTerminalModes, string(cfg.Appearance.AutoEnterTerminalOnFocus)) {
		s.AutoEnterTerminalOnFocus = cfg.Appearance.AutoEnterTerminalOnFocus
	} else if cfg.Appearance.AutoEnterTerminalOnFocus != "" {
		s.AutoEnterTerminalOnFocus = AutoEnterTerminalOff
	}

	if cfg.Appearance.ZoomMaxWidth > 0 {
		s.ZoomMaxWidth = cfg.Appearance.ZoomMaxWidth
	}

	// Theme. An empty name follows Omarchy on a machine with Omarchy, so it
	// is applied there too: a reload that removed the theme puts that
	// default back. Elsewhere an empty name is the startup state, so the
	// initialize runs only to leave a theme that is still on: a reload that
	// removed the theme turns it off. A live reload does not run ApplyOverrides, so
	// the --theme flag's name stands in for an empty one here, or a save of
	// any setting would drop the flag's theme.
	name := cfg.Appearance.Theme
	if name == "" {
		name = flagTheme()
	}
	// A light and dark pair: theme_light while the local terminal is light.
	// A --theme flag is an explicit choice and wins over the pair.
	if cfg.Appearance.ThemeLight != "" && theme.SchemeLight() && flagTheme() == "" {
		name = cfg.Appearance.ThemeLight
	}
	if name != "" || theme.OmarchyInstalled() || theme.IsEnabled() {
		if err := theme.Initialize(name); err != nil {
			log.Printf("Warning: Failed to load theme '%s': %v", name, err)
		}
	}

	// Custom border colors override the theme-derived colors. Empty strings
	// clear any override and restore theme colors. This runs after the theme
	// switch above, which resets the derived colors.
	theme.SetBorderOverrides(cfg.Appearance.BorderOverrides())
	s.BorderGradientAngle = DefaultBorderGradientAngle
	if a := cfg.Appearance.BorderGradientAngle; a != nil {
		s.BorderGradientAngle = ((*a % 360) + 360) % 360
	}

	// [notifications] rides along here rather than in its own funnel because
	// this is the one function every path that loads a config file already
	// calls: the tape runner, the SSH server, the command palette's save, and
	// the live reload. A second entry point is a second thing to forget.
	ApplyNotificationConfig(cfg, s)
}

// clampMaxFPS folds a configured max_fps into the range the tick loop can
// actually drive. Both apply passes call it, so a config file cannot mean two
// different frame rates depending on which one ran: ApplyOverrides runs alone
// for the entrypoints that have no ApplyAppearanceConfig, and both run (in that
// order) for cmd/tuios.
func clampMaxFPS(fps int) int {
	return max(min(fps, MaxFPSCap), MinConfiguredFPS)
}

// AutoFPS is the frame rate max_fps = "auto" draws at for a display that
// refreshes at displayHz: that rate inside the configured range, or DefaultFPS
// when the rate is not known (0).
func AutoFPS(displayHz int) int {
	if displayHz <= 0 {
		return DefaultFPS
	}
	return clampMaxFPS(displayHz)
}

// FPSAuto is the max_fps value that follows the display's refresh rate.
const FPSAuto = "auto"

// FPSLimit is appearance.max_fps: a whole number of frames a second, or
// "auto". The file may spell a number either bare (max_fps = 144) or quoted;
// go-toml hands both to UnmarshalText.
type FPSLimit string

// UnmarshalText reads a bare number into one spelling for each value: the
// number in decimal with 0 as empty, and auto in lower case. go-toml calls it
// for a bare number only; ParseUserConfig settles a quoted value the same way. A save and a
// reload then give back the value that was loaded. Anything else is kept as
// written, so validation can name it; ApplyAppearanceConfig reads it as 0.
func (f *FPSLimit) UnmarshalText(text []byte) error {
	*f = FPSLimit(strings.TrimSpace(string(text))).canonical()
	return nil
}

// canonical is the one spelling of f. See UnmarshalText.
func (f FPSLimit) canonical() FPSLimit {
	if f.IsAuto() {
		return FPSAuto
	}
	n, ok := f.Number()
	switch {
	case !ok:
		return f
	case n == 0:
		return ""
	default:
		return FPSLimit(strconv.Itoa(n))
	}
}

// MarshalTOML writes a number bare and auto quoted, so a file tuios saves
// reads the way a person would have written it. A value that is neither stays
// as it was written, quoted, so saving does not quietly change it. It takes
// effect through MarshalUserConfig.
func (f FPSLimit) MarshalTOML() ([]byte, error) {
	if f.IsAuto() {
		return []byte(`"` + FPSAuto + `"`), nil
	}
	if n, ok := f.Number(); ok {
		return []byte(strconv.Itoa(n)), nil
	}
	// A JSON string is a TOML basic string: the same quotes and escapes, and
	// encoding/json never writes the one escape TOML lacks (\/).
	return jsonx.Marshal(string(f))
}

// IsAuto reports whether the value is "auto", in any case.
func (f FPSLimit) IsAuto() bool {
	return strings.EqualFold(strings.TrimSpace(string(f)), FPSAuto)
}

// Number is the value as a whole number. The empty value is 0, the default.
func (f FPSLimit) Number() (int, bool) {
	s := strings.TrimSpace(string(f))
	if s == "" {
		return 0, true
	}
	n, err := strconv.Atoi(s)
	return n, err == nil
}

// Valid reports whether the value is auto or a whole number.
func (f FPSLimit) Valid() bool {
	if f.IsAuto() {
		return true
	}
	_, ok := f.Number()
	return ok
}

// notificationDurationMax is the longest lifetime, in seconds, that
// notifications.KEY takes: the Max the option registry gives it, which is also
// what the settings page and set-config allow.
func notificationDurationMax(key string) int {
	if opt, ok := LookupOption("notifications." + key); ok && opt.Max > 0 {
		return opt.Max
	}
	return 3600
}

// ApplyNotificationConfig applies the [notifications] section to the package
// settings the renderer reads. Absent or non-positive values leave the built-in
// default in place rather than collapsing a message to zero seconds. A value
// past the registry's Max is cut to it.
func ApplyNotificationConfig(cfg *UserConfig, s *Settings) {
	apply := func(key string, seconds int, into *time.Duration) {
		if seconds <= 0 {
			return
		}
		*into = time.Duration(min(seconds, notificationDurationMax(key))) * time.Second
	}
	apply("duration", cfg.Notifications.Duration, &s.NotificationDuration)
	apply("warning_duration", cfg.Notifications.WarningDuration, &s.NotificationWarningDuration)
	apply("error_duration", cfg.Notifications.ErrorDuration, &s.NotificationErrorDuration)
	// ErrorSticky defaults to true, so nil means "keep the default" and only an
	// explicit false turns it off.
	if cfg.Notifications.ErrorSticky != nil {
		s.NotificationErrorSticky = *cfg.Notifications.ErrorSticky
	}
	// An unknown value keeps the default; validation already warned about it.
	s.Bell = BellToast
	if slices.Contains(BellModes, cfg.Notifications.Bell) {
		s.Bell = cfg.Notifications.Bell
	}
	s.NotificationStyle = NotificationStyleFull
	if slices.Contains(NotificationStyles, cfg.Notifications.Style) {
		s.NotificationStyle = cfg.Notifications.Style
	}
	s.NotificationLevel = NotificationLevelInfo
	if slices.Contains(NotificationLevels, cfg.Notifications.Level) {
		s.NotificationLevel = cfg.Notifications.Level
	}
	s.NotificationLogHidden = true
	if cfg.Notifications.LogHidden != nil {
		s.NotificationLogHidden = *cfg.Notifications.LogHidden
	}
	s.NotificationMachineOffer = cfg.Notifications.MachineOfferOn()
}

// fillMissingTape fills in any missing tape settings with defaults. An unset or
// unrecognized autorun mode falls back to the safe default ("ask"); validation
// reports the unrecognized value separately as a warning.
func fillMissingTape(cfg, defaultCfg *UserConfig) {
	if !slices.Contains(TapeAutorunModes, cfg.Tape.Autorun) {
		cfg.Tape.Autorun = defaultCfg.Tape.Autorun
	}
}

// fillMissingDaemon fills in any missing daemon settings with defaults
func fillMissingDaemon(cfg, defaultCfg *UserConfig) {
	if cfg.Daemon.LogLevel == "" {
		cfg.Daemon.LogLevel = defaultCfg.Daemon.LogLevel
	}
	// An unset or unknown mode falls back to ask, which types nothing without
	// the person; validation reports an unknown value as a warning.
	if !slices.Contains(ResumeAgentsModes, cfg.Daemon.ResumeAgents) {
		cfg.Daemon.ResumeAgents = defaultCfg.Daemon.ResumeAgents
	}
	if !slices.Contains(WindowSizeModes, cfg.Daemon.WindowSize) {
		cfg.Daemon.WindowSize = defaultCfg.Daemon.WindowSize
	}
}

// migrateLegacySidebar folds the flat appearance.sidebar_* keys into the
// [appearance.sidebar] table, so a config written before the table existed keeps
// behaving identically. The table wins where both are present, and each legacy
// field is cleared once read: that makes the migration idempotent and keeps the
// next save from writing the old spelling back out.
func migrateLegacySidebar(cfg *UserConfig) {
	a := &cfg.Appearance
	s := &a.Sidebar
	if s.Enabled == nil {
		s.Enabled = a.SidebarEnabled
	}
	if s.Position == "" {
		s.Position = a.SidebarPosition
	}
	if s.Width <= 0 {
		s.Width = a.SidebarWidth
	}
	if s.ShowWindows == nil {
		s.ShowWindows = a.SidebarShowWindows
	}
	if s.ShowGlyphs == nil {
		s.ShowGlyphs = a.SidebarShowGlyphs
	}
	if s.ShowCounts == nil {
		s.ShowCounts = a.SidebarShowCounts
	}
	a.SidebarEnabled, a.SidebarPosition, a.SidebarWidth = nil, "", 0
	a.SidebarShowWindows, a.SidebarShowGlyphs, a.SidebarShowCounts = nil, nil, nil

	migrateSidebarSectionToggles(s)
}

// migrateSidebarSectionToggles folds show_windows and show_agents into the
// layout string, and clears them.
//
// There used to be two ways to turn a section off: leave its name out of
// sections, or set the boolean named after it. Neither could express the other.
// The layout knows where a section goes and the boolean does not, and a layout
// may carry two spacers while a boolean per section has nowhere to put the
// second one, so the layout is the one that survives. A file still carrying a
// boolean keeps its meaning here, once, and the next save writes only sections.
//
// Only false is folded. A boolean that says true is saying nothing the layout
// does not already say, and adding a section back on the strength of it would
// put a section on the rail of somebody who had taken it off the layout.
func migrateSidebarSectionToggles(s *SidebarConfig) {
	for _, legacy := range []struct {
		flag    *bool
		section string
	}{
		{s.ShowWindows, "terminals"},
		{s.ShowAgents, "agents"},
	} {
		if legacy.flag == nil || *legacy.flag {
			continue
		}
		source := s.Sections
		if source == "" {
			source = SidebarDefaultSections
		}
		s.Sections = SidebarSectionsWithout(source, legacy.section)
	}
	s.ShowWindows, s.ShowAgents = nil, nil
}

// migrateLegacyKeybinds rewrites bindings whose meaning changed, so a config
// written by an older version keeps behaving the way its author expects.
//
// Older defaults bound prefix_detach to both "d" and "esc" while the prefix
// handler hard-coded esc to leave terminal mode and never detach. Now that the
// binding is what actually runs, leaving esc on prefix_detach would start
// detaching the session on a key that used to just switch modes, so it moves to
// the prefix_exit_mode action that carries the old behaviour.
// It must run before the defaults are filled in, so that the presence of
// prefix_exit_mode still distinguishes a config written by a version that knew
// about the split (leave it alone) from an older one (migrate it).
func migrateLegacyKeybinds(cfg *UserConfig) {
	if _, ok := cfg.Keybindings.PrefixMode["prefix_exit_mode"]; ok {
		return
	}
	detach := cfg.Keybindings.PrefixMode["prefix_detach"]
	if !slices.Contains(detach, "esc") {
		return
	}
	remaining := slices.DeleteFunc(slices.Clone(detach), func(key string) bool {
		return key == "esc"
	})
	cfg.Keybindings.PrefixMode["prefix_detach"] = remaining
	cfg.Keybindings.PrefixMode["prefix_exit_mode"] = []string{"esc"}
}

// migrateSettingsComma takes "," off resize_master_shrink_left in a config
// written while the settings shortcut was a literal in the input path.
//
// That literal was checked ahead of the registry, so the layout binding it
// shadowed had not run since the shortcut landed. Now that settings is
// open_settings in mode_control the two are a visible clash, and a user who
// never chose either would get a startup warning about a key that had already
// stopped working. Removing the dead claim leaves the config saying what the
// program was already doing.
//
// Only the exact stale default is touched. A user who put "," on the resize
// action themselves has it alongside their own keys, and taking someone's
// deliberate binding away to quiet a warning would be the worse bug.
func migrateSettingsComma(cfg *UserConfig) {
	if _, ok := cfg.Keybindings.ModeControl["open_settings"]; ok {
		return // written by a version that knew about open_settings
	}
	if keys := cfg.Keybindings.Layout["resize_master_shrink_left"]; len(keys) == 1 && keys[0] == "," {
		delete(cfg.Keybindings.Layout, "resize_master_shrink_left")
	}
}

// migrateCornerSnapDigits takes the bare digits off snap_corner_1 through _4 in
// a config written before corner snapping moved to the layout prefix.
//
// The old defaults put snap_corner_N on "1" through "4" in the layout table.
// That table is merged into the window-mode keymap after window_management, so
// it won those keys outright and select_window_1 through _4 never fired. Every
// config ever written carries those four lines, and fillMapDefaults only adds
// actions that are missing, so without this the fix would reach new installs
// only and everyone else would go on seeing four conflicts they never caused.
//
// It must run before the defaults are filled in, so that the presence of a
// corner binding under layout_prefix still distinguishes a config written by a
// version that knew about the move (leave it alone) from an older one.
//
// Only the exact stale default is removed. A user who put snap_corner_1
// somewhere of their own, or who kept the digit alongside another key, has made
// a choice, and taking it away to quiet a warning would be the worse bug.
func migrateCornerSnapDigits(cfg *UserConfig) {
	for i := 1; i <= 4; i++ {
		action := "snap_corner_" + strconv.Itoa(i)
		if _, ok := cfg.Keybindings.LayoutPrefix[action]; ok {
			return // written by a version that knew about the move
		}
	}
	for i := 1; i <= 4; i++ {
		action := "snap_corner_" + strconv.Itoa(i)
		if keys := cfg.Keybindings.Layout[action]; len(keys) == 1 && keys[0] == strconv.Itoa(i) {
			delete(cfg.Keybindings.Layout, action)
		}
	}
}

// migrateInboxKeys takes the Inbox keys the agents cockpit moved off a config
// an older tuios wrote. inbox_agents switched the Inbox to the agents view,
// which the Inbox now always is: it is dropped, and a key the user gave it
// other than the old tab is listed in RetiredKeybinds for keybinds doctor.
// inbox_deny_reason on the old n, exactly, is the stale default, so it is
// dropped too and takes R with the fill, and n starts a new agent. Like
// migrateCornerSnapDigits it runs before the fill.
func migrateInboxKeys(cfg *UserConfig) {
	t := cfg.Keybindings.Inbox
	if t == nil {
		return
	}
	if keys, ok := t["inbox_agents"]; ok {
		delete(t, "inbox_agents")
		if len(keys) > 0 && !slices.Equal(keys, []string{"tab"}) {
			cfg.RetiredKeybinds = append(cfg.RetiredKeybinds, RetiredKeybind{
				Section: "inbox", Action: "inbox_agents", Keys: keys, Use: ActionInboxWrite,
			})
		}
	}
	// v0.12 wrote ctrl+p and ctrl+n into these two as defaults. The palette
	// owns ctrl+p now, so the exact old lists are stale defaults: dropped, and
	// the fill gives the current keys. Any other list is the user's own.
	if slices.Equal(t[ActionInboxUp], []string{"k", "up", "ctrl+p"}) {
		delete(t, ActionInboxUp)
	}
	if slices.Equal(t[ActionInboxDown], []string{"j", "down", "ctrl+n"}) {
		delete(t, ActionInboxDown)
	}
	if slices.Equal(t[ActionInboxDenyReason], []string{"n"}) {
		delete(t, ActionInboxDenyReason)
		cfg.RetiredKeybinds = append(cfg.RetiredKeybinds, RetiredKeybind{
			Section: "inbox", Action: ActionInboxDenyReason, Keys: []string{"n"},
			Note: "n starts a new agent now, and inbox_deny_reason moved to R. To keep n, bind inbox_new_agent to another key first.",
		})
	}
}

// RetiredKeybind is a binding dropped on load: to an action tuios no longer
// has, or a key another action took as its default.
type RetiredKeybind struct {
	Section string   `json:"section"`
	Action  string   `json:"action"`
	Keys    []string `json:"keys"`
	// Use is the action that does its work now, empty when none does.
	Use string `json:"use,omitempty"`
	// Note says what happened instead, for a binding dropped from an
	// action tuios still has.
	Note string `json:"note,omitempty"`
}

// fillMissingKeybinds fills in any missing keybindings with defaults
func fillMissingKeybinds(cfg, defaultCfg *UserConfig) {
	// An older action name in the user's tables becomes the action's own
	// name first, so it replaces the default's keys as it always did rather
	// than adding to them.
	canonicalizeKeybindings(&cfg.Keybindings)
	// A preset is applied to the defaults first, so everything below fills
	// from it. The user's keys after the leader and in terminal mode win over
	// the preset's: there the fill yields.
	fillPrefix := func(section string, target, defaults map[string][]string) []YieldedDefault {
		fillMapDefaults(target, defaults)
		return nil
	}
	if p := cfg.Keybindings.Preset; p != "" && p != PresetTuios {
		kb := defaultCfg.Keybindings
		if applyPreset(&kb, p) == nil {
			canonicalizeKeybindings(&kb)
			shadows := dropPresetShadows(cfg.Keybindings.PrefixMode, defaultCfg.Keybindings.PrefixMode, kb.PrefixMode) +
				dropPresetShadows(cfg.Keybindings.TerminalMode, defaultCfg.Keybindings.TerminalMode, kb.TerminalMode) +
				dropPresetShadows(cfg.Keybindings.WindowPrefix, defaultCfg.Keybindings.WindowPrefix, kb.WindowPrefix) +
				dropPresetShadows(cfg.Keybindings.WorkspacePrefix, defaultCfg.Keybindings.WorkspacePrefix, kb.WorkspacePrefix)
			// A config.toml an older tuios wrote on its first start sets
			// leader_key to the tuios default, and every key beside it. The
			// value alone cannot tell that file from a person who chose
			// ctrl+b under screen, so the leader gives way to the preset's
			// only where the file also held a default key the preset
			// changes: the mark of the old full file. A leader the user
			// changed stays, and so does ctrl+b in a file without the mark.
			if l := cfg.Keybindings.LeaderKey; shadows > 0 && l != "" && sameKeyPress(l, defaultCfg.Keybindings.LeaderKey) &&
				!sameKeyPress(kb.LeaderKey, defaultCfg.Keybindings.LeaderKey) {
				cfg.Keybindings.LeaderKey = ""
			}
			defaultCfg = &UserConfig{Keybindings: kb}
			fillPrefix = func(section string, target, defaults map[string][]string) []YieldedDefault {
				out := fillMapDefaultsYielding(target, defaults)
				for i := range out {
					out[i].Section, out[i].Preset = section, p
				}
				return out
			}
			if cfg.Keybindings.Repeat == nil {
				cfg.Keybindings.Repeat = slices.Clone(kb.Repeat)
			}
			if cfg.Keybindings.LeaderTwice == "" {
				cfg.Keybindings.LeaderTwice = kb.LeaderTwice
			}
			if cfg.Keybindings.Lock == nil && kb.Lock != nil {
				lock := *kb.Lock
				cfg.Keybindings.Lock = &lock
			}
		}
	}

	if cfg.Workspaces.IndexOffset() == 1 {
		defaults := *defaultCfg
		defaults.Keybindings = zeroBasedWorkspaceDefaults(defaults.Keybindings)
		defaultCfg = &defaults
	}

	for _, t := range keybindTables {
		if f := t.field(&cfg.Keybindings); *f == nil {
			*f = make(map[string][]string)
		}
	}

	migrateLegacyKeybinds(cfg)
	migrateSettingsComma(cfg)
	migrateCornerSnapDigits(cfg)
	migrateInboxKeys(cfg)

	if cfg.Keybindings.LeaderKey == "" {
		cfg.Keybindings.LeaderKey = defaultCfg.Keybindings.LeaderKey
	}

	fillMapDefaults(cfg.Keybindings.WindowManagement, defaultCfg.Keybindings.WindowManagement)
	// The workspaces table is part of the window-mode keymap as well, so a new
	// workspace default yields the same way a new layout default does.
	workspaceYield := yieldTakenDefaults("workspaces", windowModeTables(cfg), defaultCfg.Keybindings.Workspaces)
	fillMapDefaults(cfg.Keybindings.Workspaces, defaultCfg.Keybindings.Workspaces)
	for _, y := range workspaceYield {
		delete(cfg.Keybindings.Workspaces, y.Action)
	}
	// The layout table is one of several that make up the window-mode keymap,
	// and it wins a key over window_management. So a new layout default yields
	// to the user's own binding for its key in any of those tables.
	layoutYield := yieldTakenDefaults("layout", windowModeTables(cfg), defaultCfg.Keybindings.Layout)
	fillMapDefaults(cfg.Keybindings.Layout, defaultCfg.Keybindings.Layout)
	for _, y := range layoutYield {
		delete(cfg.Keybindings.Layout, y.Action)
	}
	fillMapDefaults(cfg.Keybindings.ModeControl, defaultCfg.Keybindings.ModeControl)
	fillMapDefaults(cfg.Keybindings.System, defaultCfg.Keybindings.System)
	fillMapDefaults(cfg.Keybindings.Navigation, defaultCfg.Keybindings.Navigation)
	fillMapDefaults(cfg.Keybindings.RestoreMinimized, defaultCfg.Keybindings.RestoreMinimized)
	cfg.YieldedDefaults = append(cfg.YieldedDefaults[:0],
		yieldTakenDefaults("prefix_mode", cfg.Keybindings.PrefixMode, defaultCfg.Keybindings.PrefixMode)...)
	presetYield := fillPrefix("prefix_mode", cfg.Keybindings.PrefixMode, defaultCfg.Keybindings.PrefixMode)
	for _, y := range cfg.YieldedDefaults {
		delete(cfg.Keybindings.PrefixMode, y.Action)
	}
	cfg.YieldedDefaults = append(cfg.YieldedDefaults, workspaceYield...)
	cfg.YieldedDefaults = append(cfg.YieldedDefaults, layoutYield...)
	presetYield = append(presetYield, fillPrefix("window_prefix", cfg.Keybindings.WindowPrefix, defaultCfg.Keybindings.WindowPrefix)...)
	fillMapDefaults(cfg.Keybindings.MinimizePrefix, defaultCfg.Keybindings.MinimizePrefix)
	presetYield = append(presetYield, fillPrefix("workspace_prefix", cfg.Keybindings.WorkspacePrefix, defaultCfg.Keybindings.WorkspacePrefix)...)
	fillMapDefaults(cfg.Keybindings.DebugPrefix, defaultCfg.Keybindings.DebugPrefix)
	fillMapDefaults(cfg.Keybindings.TapePrefix, defaultCfg.Keybindings.TapePrefix)
	fillMapDefaultsYielding(cfg.Keybindings.LayoutPrefix, defaultCfg.Keybindings.LayoutPrefix)
	fillMapDefaultsYielding(cfg.Keybindings.TuiosPrefix, defaultCfg.Keybindings.TuiosPrefix)
	presetYield = append(presetYield, fillPrefix("terminal_mode", cfg.Keybindings.TerminalMode, defaultCfg.Keybindings.TerminalMode)...)
	sortx.SortFunc(presetYield, func(a, b YieldedDefault) int {
		return cmp.Compare(a.Section+"\x00"+a.Action+"\x00"+a.Key, b.Section+"\x00"+b.Action+"\x00"+b.Key)
	})
	for _, y := range presetYield {
		// A new default the user's key took is already listed once.
		if !slices.ContainsFunc(cfg.YieldedDefaults, func(o YieldedDefault) bool {
			return o.Section == y.Section && o.Action == y.Action && o.Key == y.Key
		}) {
			cfg.YieldedDefaults = append(cfg.YieldedDefaults, y)
		}
	}
	// A config written before the global and script sections existed has neither,
	// so existing users would get the palette and the launcher unbound instead of
	// keeping the keys they had.
	fillMapDefaults(cfg.Keybindings.Global, defaultCfg.Keybindings.Global)
	fillMapDefaults(cfg.Keybindings.Script, defaultCfg.Keybindings.Script)
	fillMapDefaults(cfg.Keybindings.Lists, defaultCfg.Keybindings.Lists)
	// A config written before the rail scope existed has no sidebar section. Left
	// unfilled it resolves every rail key to nothing, and since the scope swallows
	// unbound keys that traps the keyboard in the rail with no way out.
	fillMapDefaults(cfg.Keybindings.Sidebar, defaultCfg.Keybindings.Sidebar)
	// And the files section's own keys, for the same reason: a config written
	// before they existed has no sidebar_files section, and left unfilled the
	// listing would have no way to create, rename or delete anything.
	fillMapDefaults(cfg.Keybindings.SidebarFiles, defaultCfg.Keybindings.SidebarFiles)
	// The agent rows' keys are newer still, and every config before them has
	// no sidebar_agents section.
	fillMapDefaults(cfg.Keybindings.SidebarAgents, defaultCfg.Keybindings.SidebarAgents)
	fillMapDefaults(cfg.Keybindings.QuickLook, defaultCfg.Keybindings.QuickLook)
	fillMapDefaults(cfg.Keybindings.QuickLookInside, defaultCfg.Keybindings.QuickLookInside)
	// The Inbox, its peek and the mailbox had their keys written into the
	// input path before these sections existed, so every config written
	// before them has none and has to get the keys it always had.
	// The cockpit's new Inbox keys yield to a key the user already holds.
	inboxYield := yieldTakenDefaults("inbox", cfg.Keybindings.Inbox, defaultCfg.Keybindings.Inbox)
	fillMapDefaults(cfg.Keybindings.Inbox, defaultCfg.Keybindings.Inbox)
	// Only the taken key yields: an action keeps its other default keys.
	for _, y := range inboxYield {
		keys := slices.DeleteFunc(slices.Clone(cfg.Keybindings.Inbox[y.Action]), func(k string) bool { return sameKeyPress(k, y.Key) })
		if len(keys) == 0 {
			delete(cfg.Keybindings.Inbox, y.Action)
		} else {
			cfg.Keybindings.Inbox[y.Action] = keys
		}
	}
	cfg.YieldedDefaults = append(cfg.YieldedDefaults, inboxYield...)
	fillMapDefaults(cfg.Keybindings.InboxPeek, defaultCfg.Keybindings.InboxPeek)
	fillMapDefaults(cfg.Keybindings.Mail, defaultCfg.Keybindings.Mail)
	// The Copies panel's section is newer than every config written before it.
	fillMapDefaults(cfg.Keybindings.Transfers, defaultCfg.Keybindings.Transfers)
	// The Files view's section is newer than every config written before it.
	fillMapDefaults(cfg.Keybindings.Files, defaultCfg.Keybindings.Files)
	// Copy mode's section is newer than every config written before it.
	fillMapDefaults(cfg.Keybindings.CopyMode, defaultCfg.Keybindings.CopyMode)
	// The review overlay's section is newer than every config written before it.
	fillMapDefaults(cfg.Keybindings.Review, defaultCfg.Keybindings.Review)
	// The GUI section is newer than every config written before it.
	fillMapDefaults(cfg.Keybindings.GUI, defaultCfg.Keybindings.GUI)

	var dropped []RetiredKeybind
	for _, section := range keybindSectionPairs(cfg, defaultCfg) {
		for _, d := range dropStaleDuplicateKeys(section.target, section.defaults) {
			dropped = append(dropped, RetiredKeybind{
				Section: section.name, Action: d.action, Keys: []string{d.key},
				Note: fmt.Sprintf("%q is the default key of %s. To keep %q on %s, bind %s to another key.", d.key, d.owner, d.key, d.action, d.owner),
			})
		}
	}
	// The drops come out of a map walk; sorted, the report reads the same on
	// every run.
	// sort.Slice, not slices.SortFunc: see docs/perf.md, "Where the bytes go".
	sort.Slice(dropped, func(i, j int) bool {
		a, b := dropped[i], dropped[j]
		return cmp.Or(cmp.Compare(a.Section, b.Section), cmp.Compare(a.Action, b.Action), cmp.Compare(a.Keys[0], b.Keys[0])) < 0
	})
	cfg.RetiredKeybinds = append(cfg.RetiredKeybinds, dropped...)

}

// yieldingDefaults are the actions whose default key arrived after users could
// already have bound that key themselves. Filled in as usual, such a default
// would take the key from the user's own binding: dropStaleDuplicateKeys
// hands a contested key to the action that owns it by default. So when the
// key is already bound to another action in the same table, the new action is
// left unbound instead, and keybinds doctor says so.
var yieldingDefaults = map[string]bool{
	"hints":          true,
	"toggle_scratch": true,
	// alt+; and prefix ., new in the release after v0.10.1.
	"pick_path": true,
	// Z after the prefix, new with calm mode.
	"toggle_calm": true,
	// Q after the prefix, new in the release after v0.8.5.
	"display_panes": true,
	// U in window mode, new with the keybind presets.
	"open_keybind_presets": true,
	// / after the prefix, new in the release after v0.8.5.
	"choose_tree": true,
	// enter after the prefix, new with nest mode.
	"nest": true,
	// G after the prefix, new with the go-to picker.
	"goto_picker": true,
	// U after the prefix, new with the worktree key.
	"new_worktree": true,
	// I after the prefix, new with the return notes.
	"set_note": true,
	// p in window mode, new in the release after v0.8.2.
	"toggle_pip": true,
	// P in window mode, new with the rail's pane section.
	"focus_rail_pane": true,
	// V after the prefix, new in the release after v0.8.2.
	"paste_image": true,
	// ] and # after the prefix, new in the release after v0.8.5.
	"paste_buffer":  true,
	"choose_buffer": true,
	// u after the prefix and S on a rail file row, new with the copies
	// between machines.
	"prefix_transfers": true,
	"file_send":        true,
	// E after the prefix and ctrl+g in copy mode, new with the scrollback
	// editor keys.
	ActionEditScrollback: true,
	// j and k in window mode, new in the release after v0.8.0.
	"focus_down": true,
	"focus_up":   true,
	// J and K after the prefix, new with the agent walk.
	"next_agent": true,
	"prev_agent": true,
	// The Inbox keys new with the agents cockpit, after v0.10.1. R and n
	// changed hands: R was free and n was inbox_deny_reason's.
	"inbox_new_agent":    true,
	"inbox_deny_reason":  true,
	"inbox_write":        true,
	"inbox_allow":        true,
	"inbox_allow_always": true,
	// X, new when reject left r.
	"inbox_reject":     true,
	"inbox_open":       true,
	"inbox_back":       true,
	"inbox_help":       true,
	"inbox_mark":       true,
	"inbox_mark_all":   true,
	"inbox_tab_prev":   true,
	"inbox_tab_next":   true,
	"inbox_expand":     true,
	"inbox_fold":       true,
	"inbox_code_wrap":  true,
	"inbox_code_left":  true,
	"inbox_code_right": true,
	"inbox_code_copy":  true,
	"inbox_child":      true,
	// V, new with the rich blocks (it was P until the pins took P).
	"inbox_block_source": true,
	// P, new with the pins.
	"inbox_pin": true,
	// T, new with the Mermaid pictures.
	"inbox_block_picture": true,
	// ctrl+o, new with the message cards.
	"inbox_jump_back": true,
	// ctrl+alt+N (ctrl+opt+N on macOS), the first default for
	// send_to_workspace_N.
	"send_to_workspace_1": true,
	"send_to_workspace_2": true,
	"send_to_workspace_3": true,
	"send_to_workspace_4": true,
	"send_to_workspace_5": true,
	"send_to_workspace_6": true,
	"send_to_workspace_7": true,
	"send_to_workspace_8": true,
	"send_to_workspace_9": true,
	// c, new with the fan comparison.
	"inbox_compare": true,
	// { and }, new with the thread's prompt ruler.
	"inbox_prompt_prev": true,
	"inbox_prompt_next": true,
}

// windowModeTables is every binding the user's config holds in the tables
// that make up the window-mode keymap, in one map for yieldTakenDefaults.
func windowModeTables(cfg *UserConfig) map[string][]string {
	out := map[string][]string{}
	for _, table := range []map[string][]string{
		cfg.Keybindings.WindowManagement, cfg.Keybindings.Workspaces,
		cfg.Keybindings.Layout, cfg.Keybindings.ModeControl,
		cfg.Keybindings.System, cfg.Keybindings.Navigation,
		cfg.Keybindings.RestoreMinimized,
	} {
		for action, keys := range table {
			out[action] = append(out[action], keys...)
		}
	}
	return out
}

// YieldedDefault is one new default binding left off because its key was
// taken.
type YieldedDefault struct {
	Section string `json:"section"`
	Action  string `json:"action"`
	Key     string `json:"key"`
	TakenBy string `json:"taken_by"`
	// Preset names the keybinding preset whose key this is. It is empty
	// for a new tuios default.
	Preset string `json:"preset,omitempty"`
}

// yieldTakenDefaults finds each yielding action the user's table does not
// name whose default key another action in the table already holds. The
// caller removes those actions again after fillMapDefaults, so they are
// neither bound nor written into the file: the check runs on every load, and
// freeing the key brings the default back.
func yieldTakenDefaults(section string, target, defaults map[string][]string) []YieldedDefault {
	var out []YieldedDefault
	for action := range yieldingDefaults {
		if _, named := target[action]; named {
			continue
		}
		for _, key := range defaults[action] {
			for other, keys := range target {
				if other == action || !slices.ContainsFunc(keys, func(k string) bool { return sameKeyPress(k, key) }) {
					continue
				}
				out = append(out, YieldedDefault{Section: section, Action: action, Key: key, TakenBy: other})
			}
		}
	}
	sortx.SortFunc(out, func(a, b YieldedDefault) int {
		return cmp.Compare(a.Action+"\x00"+a.Key, b.Action+"\x00"+b.Key)
	})
	return out
}

// sameKeyPress reports whether two binding spellings name the same key press:
// the same once canonical (modifier aliases and order), or one the shifted
// spelling of the other, the way the registry matches them. F, shift+f and
// shift+F are one press.
func sameKeyPress(a, b string) bool {
	sa, sb := keySpellings(a), keySpellings(b)
	for _, x := range sa {
		if slices.Contains(sb, x) {
			return true
		}
	}
	return false
}

// keySpellings is a key's canonical spelling and its shift aliases.
func keySpellings(key string) []string {
	c := CanonicalKey(key)
	return append([]string{c}, shiftAliases(c, strings.ToLower(c))...)
}

func fillMapDefaults(target, defaults map[string][]string) {
	for k, v := range defaults {
		if _, exists := target[k]; !exists {
			target[k] = v
		}
	}
}

// fillMapDefaultsYielding is fillMapDefaults for a section where a binding
// the user wrote keeps its key. A default key the user's section already binds
// to another action is left out, so a new default never takes a key from the
// user: toggle_tiling = ["o"] under layout_prefix keeps o after o became the
// default key of cycle_master_position. An action whose every default key is
// taken is not added.
//
// It is not the rule for every section, because some sections reclaim a key
// on purpose: open_settings takes "," back from a config written when ","
// was a second key for prefix_rename_window (see the migration below), and
// that needs the default filled in first.
func fillMapDefaultsYielding(target, defaults map[string][]string) []YieldedDefault {
	taken := make(map[string]string)
	for action, keys := range target {
		for _, key := range keys {
			for _, sp := range keySpellings(key) {
				taken[sp] = action
			}
		}
	}
	var yielded []YieldedDefault
	for k, v := range defaults {
		if _, exists := target[k]; exists {
			continue
		}
		free := make([]string, 0, len(v))
		for _, key := range v {
			if by, ok := taken[CanonicalKey(key)]; ok {
				yielded = append(yielded, YieldedDefault{Action: k, Key: key, TakenBy: by})
			} else {
				free = append(free, key)
			}
		}
		if len(free) > 0 {
			target[k] = free
		}
	}
	return yielded
}

// dropPresetShadows removes the user's entries that hold the tuios default
// keys of an action the preset changes. A config.toml that an older tuios
// wrote on its first start sets every key to its default, so without this the
// preset would yield every key it changes to those entries and do almost
// nothing. An entry
// the user changed from the default stays, and wins over the preset. It
// returns how many entries it removed.
func dropPresetShadows(user, tuios, preset map[string][]string) int {
	n := 0
	for action, keys := range user {
		if def, ok := tuios[action]; ok && slices.Equal(keys, def) && !slices.Equal(preset[action], def) {
			delete(user, action)
			n++
		}
	}
	return n
}

// keybindSection pairs a config section with the defaults for that section.
type keybindSection struct {
	name             string
	target, defaults map[string][]string
}

func keybindSectionPairs(cfg, defaultCfg *UserConfig) []keybindSection {
	c, d := &cfg.Keybindings, &defaultCfg.Keybindings
	pairs := make([]keybindSection, 0, len(keybindTables))
	for _, t := range keybindTables {
		pairs = append(pairs, keybindSection{t.name, *t.field(c), *t.field(d)})
	}
	return pairs
}

// dropStaleDuplicateKeys resolves a key that two actions in the same section
// both claim, in favour of the action that owns it by default.
//
// A default binding that moves from one action to another leaves the old key
// behind in every config written before the move: the file already names the
// old action with the key, and fillMapDefaults only adds the new action, so
// both end up on it. That is how "," ended up on prefix_rename_window and
// open_settings at once, which made the leader chord a coin flip between
// renaming a pane and opening settings. Dropping the key from the action whose
// own default no longer lists it leaves the binding a fresh config would have.
//
// A key no default claims, or one two defaults claim, is left alone: the first
// is the user's own arrangement to resolve, the second is a defaults bug that
// silently picking a winner would hide. Nor is an action's last key ever taken,
// however the defaults read: a sole binding is a deliberate choice, and only a
// redundant extra one can be residue. ValidateConfig warns about what is left.
//
// It returns the keys it took, for keybinds doctor: a key the user wrote on
// purpose is taken the same way, and would otherwise vanish without a word.
func dropStaleDuplicateKeys(section, defaults map[string][]string) []droppedKey {
	var dropped []droppedKey
	claimants := make(map[string][]string)
	for action, keys := range section {
		for _, key := range keys {
			claimants[key] = append(claimants[key], action)
		}
	}

	for key, actions := range claimants {
		if len(actions) < 2 {
			continue
		}
		owner := ""
		for _, action := range actions {
			if !slices.Contains(defaults[action], key) {
				continue
			}
			if owner != "" {
				owner = ""
				break
			}
			owner = action
		}
		if owner == "" {
			continue
		}
		for _, action := range actions {
			if action == owner || len(section[action]) < 2 {
				continue
			}
			section[action] = slices.DeleteFunc(slices.Clone(section[action]), func(k string) bool {
				return k == key
			})
			dropped = append(dropped, droppedKey{action: action, key: key, owner: owner})
		}
	}
	return dropped
}

// droppedKey is a key dropStaleDuplicateKeys took from action and left to owner.
type droppedKey struct{ action, key, owner string }

// ConfigWarnings returns the non-fatal problems in cfg as human-readable lines,
// for surfacing inside the running TUI. Reported only to a log nobody reads,
// a typo in a keybinding looks like a broken feature rather than a broken
// config.
func ConfigWarnings(cfg *UserConfig) []string {
	if cfg == nil {
		return nil
	}
	validation := ValidateConfig(cfg)
	lines := make([]string, 0, len(cfg.LoadWarnings)+len(validation.Errors)+len(validation.Warnings))
	lines = append(lines, cfg.LoadWarnings...)
	for _, issue := range validation.Errors {
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", issue.Field, issue.Key, issue.Message))
	}
	for _, issue := range validation.Warnings {
		lines = append(lines, fmt.Sprintf("[%s] %s: %s", issue.Field, issue.Key, issue.Message))
	}
	return lines
}

// GetConfigPath returns the path to the config file
func GetConfigPath() (string, error) {
	path, err := xdg.SearchConfigFile("tuios/config.toml")
	if err != nil {
		return xdg.ConfigFile("tuios/config.toml")
	}
	return path, nil
}

// BorderOverrides are the border colour keys of a, as the theme package takes
// them.
func (a *AppearanceConfig) BorderOverrides() theme.BorderOverrides {
	return theme.BorderOverrides{
		Focused:         a.BorderFocusedColor,
		FocusedWindow:   a.BorderFocusedColorWindow,
		FocusedTerminal: a.BorderFocusedColorTerminal,
		Unfocused:       a.BorderUnfocusedColor,
	}
}
