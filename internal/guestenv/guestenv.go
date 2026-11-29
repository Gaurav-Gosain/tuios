// Package guestenv derives environment values tuios exports to the processes
// it spawns in its windows. Both the local terminal path and the daemon's PTY
// path build a guest environment, and they must agree on what they advertise.
package guestenv

import (
	"os"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
)

// buildVersion is the version TERM_PROGRAM_VERSION names. The main package
// sets it once, before the first pane starts.
var buildVersion atomic.Pointer[string]

// SetBuildVersion records the build version, the one tuios --version prints.
func SetBuildVersion(v string) {
	v = strings.TrimSpace(v)
	buildVersion.Store(&v)
}

// TermProgramVersion is the TERM_PROGRAM_VERSION value: the build version, or
// "dev" when none was set.
func TermProgramVersion() string {
	if v := buildVersion.Load(); v != nil && *v != "" {
		return *v
	}
	return "dev"
}

// TermProgram returns the TERM_PROGRAM value for a guest process, given the
// graphics capabilities tuios can actually forward to the host terminal.
//
// Tools that draw images (chafa, yazi, kitten icat) pick their output format
// from the environment rather than by querying the terminal, and none of them
// know the name "TUIOS", so advertising it made every guest fall back to
// unicode block art even when tuios was forwarding kitty graphics to a capable
// host. Naming a terminal the tools do know makes them emit the protocol tuios
// passes through: ghostty for kitty graphics. TERM is left alone so no guest
// needs a terminfo entry that may not be installed, and tuios remains
// identifiable through TUIOS_SESSION and TUIOS_WINDOW_ID.
//
// Sixel gets no borrowed name. Every name a tool reads as sixel also means
// something tuios does not pass through: WezTerm makes yazi draw iTerm2 inline
// images, which reach no host. The sixel tools ask the terminal instead (DA1,
// XTSMGRAPHICS), and the pane answers those truthfully, so "TUIOS" gets them
// sixel: yazi, chafa, timg, lsix and notcurses all probe.
func TermProgram(kittyGraphics, sixelGraphics bool) string {
	if kittyGraphics {
		return "ghostty"
	}
	return "TUIOS"
}

// TermProgramFor is TermProgram for a pane that starts argv, nil for the
// user's shell. It differs from TermProgram in one case: Codex started
// directly on a host with neither graphics protocol.
//
// Codex sends its desktop notifications as OSC 9 only to a terminal it names
// from TERM_PROGRAM (Ghostty, iTerm2, kitty, Warp and WezTerm), and rings the
// bell for every other name, TUIOS included
// (codex-rs/tui/src/notifications/mod.rs and codex-rs/terminal-detection in
// github.com/openai/codex). tuios shows an OSC 9 notification with its text
// and a bell only as "bell", so a Codex pane on a plain host lost what the
// notification said. With kitty graphics the pane is already told ghostty, and
// Codex sends OSC 9.
//
// Such a pane is told WarpTerminal. Of the names Codex sends OSC 9 to, it is
// the only one Codex treats like an unknown terminal in every other respect:
// it picks no image protocol for it, no keyboard workaround, the same resize
// limits and the same link style. The other names would have Codex, and the
// image tools it runs, emit graphics this host cannot show. Only Codex's own
// pane is told this, never a shell: chafa, for one, reads WarpTerminal as a
// kitty graphics terminal, and a shell prompt may set itself up differently
// for Warp.
func TermProgramFor(argv []string, kittyGraphics, sixelGraphics bool) string {
	name := TermProgram(kittyGraphics, sixelGraphics)
	if name == "TUIOS" && IsCodex(argv) {
		return "WarpTerminal"
	}
	return name
}

// SpeaksHerdrProtocol reports whether argv starts, directly, a harness that
// reports its state over herdr's pane protocol when herdr's environment is
// set: Crush (internal/herdr/client.go in github.com/charmbracelet/crush) and
// Kiro CLI, both listed by herdr as supporting it themselves. It decides the
// panes told about the socket under [agents] herdr_protocol = "agents".
func SpeaksHerdrProtocol(argv []string) bool {
	switch programName(argv) {
	case "crush", "kiro-cli":
		return true
	}
	return false
}

// IsCodex reports whether argv starts Codex directly: its program's base
// name is codex, with or without an .exe suffix.
func IsCodex(argv []string) bool {
	return programName(argv) == "codex"
}

// programName is the base name of argv[0], lower-cased, without an .exe
// suffix, or "" for no argv.
func programName(argv []string) string {
	if len(argv) == 0 {
		return ""
	}
	name := argv[0]
	if i := strings.LastIndexAny(name, `/\`); i >= 0 {
		name = name[i+1:]
	}
	name = strings.ToLower(name)
	return strings.TrimSuffix(name, ".exe")
}

// KittyAnimationVar returns the TUIOS_KITTY_ANIMATION assignment tuios exports
// to a guest, given whether kitty animation frames survive the trip to the
// host terminal.
//
// A guest cannot find this out for itself. An a=f frame edit is answered by
// the terminal that applies it, and tuios does not relay that answer back into
// the pane, so a guest that sends one and waits hears nothing whether it
// worked or not. Guessing from the environment is worse: TERM and
// KITTY_WINDOW_ID are inherited straight through a pane, so they name the host
// terminal and say nothing about what the pane in front of it will carry.
//
// So tuios says. It has already probed the host, and this is that answer,
// which is also why the variable is the same one that overrides the probe: a
// tuios running inside a tuios pane should believe the pane it is in.
//
// Only the local terminal path sets it so far. The daemon builds its own guest
// environment in internal/session and does not, so a pane under the daemon is
// silent on the question and a guest reading this falls back to whatever is
// safe everywhere. Silence is the safe answer, so that is a gap and not a bug.
func KittyAnimationVar(supported bool) string {
	if supported {
		return "TUIOS_KITTY_ANIMATION=1"
	}
	return "TUIOS_KITTY_ANIMATION=0"
}

// hostMultiplexerVars are the variables an enclosing tmux sets for its own
// panes. A tuios started from inside tmux inherits them, and a pane that
// inherits them in turn believes it is a tmux pane: Codex wraps its OSC 9
// notifications in tmux DCS passthrough, which tuios drops, and an agent that
// splits panes through tmux reaches the outer tmux instead of the pane it is
// in. The pane is a tuios pane, so these are removed.
//
// The same holds for an enclosing herdr. HERDR_ENV and the pane ids name the
// herdr pane tuios runs in: Crush, and herdr's own hooks, report to it when
// they see them, so an agent in a tuios pane would set the state of the outer
// herdr pane. HERDR_BIN_PATH goes too: under an outer tuios it names that
// tuios, whose report commands would report to the outer pane. It is set
// again for a pane this tuios tells about its own socket.
// HERDR_SOCKET_PATH stays, since it names herdr's server and says nothing
// about which pane a process is in; a pane tuios tells about its own herdr
// protocol socket gets it replaced (see session.Manager.HerdrEnv).
//
// An enclosing tuios is the same case. A daemon or a standalone tuios started
// from a tuios pane inherits that pane's TUIOS_ variables, and its own panes
// would name the outer pane, session and socket where they set none of their
// own. The ones a pane sets for itself are set again after this filter.
//
// Tern is a multiplexing terminal and the same case again. Its TERN_ pane and
// window variables name the Tern pane the daemon started in, so `tern open`,
// Tern's agent verbs and its lens and completion hooks in a tuios pane would
// act on that pane. Tern also answers as kitty and sets KITTY_WINDOW_ID and
// KITTY_PID, which send `kitty @` to the same outer pane; a real kitty sets
// them too, with the same effect. TERN_DAEMON_SOCKET, TERN_CONFIG_DIR and
// TERN_BLOB_DIR stay: they name Tern's daemon and folders, not a pane.
//
// An agent's tool call is the same case again. A command such as `tuios new
// --detach` starts the daemon when none runs, and when an agent ran it, every
// pane got the call's variables. Codex's CODEX_THREAD_ID made a Codex started
// in a pane look nested, so tuios's Codex hook dropped its events; the other
// CODEX_ and CLAUDE_ ones name the outer session, process or tool call, and
// CLAUDE_CODE_MESSAGING_TOKEN is that session's credential. CODEX_SANDBOX and
// CODEX_SANDBOX_NETWORK_DISABLED describe the call's sandbox, and AI_AGENT
// tells a program an agent is driving it, which a person's pane is not. Tool
// calls also set NO_COLOR and its kin for their own captured output, which
// turned colour off in every pane, though tuios describes the pane through
// TERM and COLORTERM. CODEX_HOME, CODEX_API_KEY and CLAUDE_CONFIG_DIR stay: they name
// the user's folders and keys, not a session.
//
// A daemon that a service manager started (tuios daemon install-service) is
// the last case. systemd gives it INVOCATION_ID, JOURNAL_STREAM and the
// rest, which name the daemon's own unit and log stream. A program in a pane
// that reads them would log to the daemon's journal or report to its unit.
var hostMultiplexerVars = []string{
	"TMUX", "TMUX_PANE", "HERDR_ENV", "HERDR_PANE_ID", "HERDR_TAB_ID", "HERDR_WORKSPACE_ID", "HERDR_BIN_PATH",
	envvars.Session, envvars.SessionRemote, envvars.Socket, envvars.PaneID, envvars.WindowID,
	envvars.WindowName, envvars.PaneToken, envvars.PaneGrants, envvars.PaneHosted,
	envvars.PaneTTY, envvars.Restored,
	"TERN_PANE", "TERN_PANE_SOCKET", "TERN_WINDOW_KEY", "TERN_WINDOW_SOCKET", "TERN_WINDOW_PANE",
	"TERN_IDENTITY", "TERN_LENSES", "TERN_COMPLETE", "TERN_ACP",
	"KITTY_WINDOW_ID", "KITTY_PID",
	"CODEX_THREAD_ID", "CODEX_SESSION_ID", "CODEX_TOOL_CALL_ID", "CODEX_SHELL", "CODEX_CI",
	"CODEX_APP_TOOLS_PIPE_PATH", "CODEX_SANDBOX", "CODEX_SANDBOX_NETWORK_DISABLED",
	"CLAUDECODE", "CLAUDE_PID", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID",
	"CLAUDE_CODE_CHILD_SESSION", "CLAUDE_CODE_SESSION_ATTENDED", "CLAUDE_CODE_MESSAGING_SOCKET",
	"CLAUDE_CODE_MESSAGING_TOKEN", "AI_AGENT",
	"NO_COLOR", "CLICOLOR", "CLICOLOR_FORCE", "FORCE_COLOR",
	"INVOCATION_ID", "JOURNAL_STREAM", "NOTIFY_SOCKET", "MANAGERPID", "SYSTEMD_EXEC_PID",
}

// WithoutHostMultiplexer returns env with every assignment of the variables
// in hostMultiplexerVars removed. The slice is filtered in place, so callers pass a copy
// they own, such as the fresh one os.Environ returns.
func WithoutHostMultiplexer(env []string) []string {
	kept := env[:0]
	for _, kv := range env {
		if isHostMultiplexerVar(kv) {
			continue
		}
		kept = append(kept, kv)
	}
	return kept
}

// DaemonChild is the environment for a process the daemon starts outside
// every pane: a hook, a plugin command, an exec line or a verify command. It
// is the daemon's environment less hostMultiplexerVars, the same filter a
// pane's environment gets. A daemon started from a tuios pane or by an
// agent's tool call keeps that caller's TUIOS_PANE_ID and session variables,
// and a child that carried them would be placed in that pane and act as it.
// The caller adds its own variables after.
func DaemonChild() []string {
	return WithoutHostMultiplexer(os.Environ())
}

func isHostMultiplexerVar(kv string) bool {
	for _, name := range hostMultiplexerVars {
		if len(kv) > len(name) && kv[len(name)] == '=' && kv[:len(name)] == name {
			return true
		}
	}
	return false
}
