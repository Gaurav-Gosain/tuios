package app

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// CommandLineToken starts a palette query that runs a tuios command, as tmux's
// prefix : does: ":new-window mon -- htop" runs "tuios new-window mon -- htop" in this
// session.
const CommandLineToken = ":"

const (
	commandLineHistoryMax = 50
	commandLineTimeout    = 30 * time.Second
	commandLineOutputMax  = 64 << 10
	commandLineHint       = "Type a tuios command, such as list-windows"
)

// CommandLineRanMsg reports how a command from the command line ended.
type CommandLineRanMsg struct {
	Line     string
	Output   string
	Err      error
	TimedOut bool
}

func commandLineQuery(query string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(query, " "), CommandLineToken)
	rest = strings.TrimLeft(rest, " \t")
	end := len(strings.TrimRight(rest, " \t"))
	if end < len(rest) {
		slashes := end - len(strings.TrimRight(rest[:end], "\\"))
		if slashes%2 != 0 {
			end++
		}
	}
	return rest[:end], ok
}

// OpenCommandLine opens the palette with the command line token typed.
func (m *OS) OpenCommandLine() tea.Cmd {
	cmd := m.OpenCommandPalette()
	m.paletteList.Query.Set(CommandLineToken)
	m.paletteRescroll()
	return cmd
}

func (m *OS) commandLineRows(rest string) []CommandPaletteItem {
	var rows []CommandPaletteItem
	if rest != "" {
		rows = append(rows, commandLineRow(rest, PaletteCategoryRun))
	}
	low := strings.ToLower(rest)
	for i := len(m.commandLineHistory) - 1; i >= 0; i-- {
		line := m.commandLineHistory[i]
		if line == rest || !strings.Contains(strings.ToLower(line), low) {
			continue
		}
		rows = append(rows, commandLineRow(line, "History"))
	}
	if len(rows) == 0 {
		rows = append(rows, CommandPaletteItem{Name: commandLineHint, Category: PaletteCategoryRun})
	}
	return rows
}

func commandLineRow(line, category string) CommandPaletteItem {
	return CommandPaletteItem{
		Name:     "tuios " + line,
		Category: category,
		Action: func(m *OS) (*OS, tea.Cmd) {
			return m, m.RunTuiosCommand(line)
		},
	}
}

// RunTuiosCommand runs "tuios LINE" against this client's session, with no
// shell between, and reports the end on the dock. The words of LINE split as
// a shell splits them, with quotes and backslashes and nothing expanded.
func (m *OS) RunTuiosCommand(line string) tea.Cmd {
	args, why := splitCommandLine(line)
	if why != "" {
		m.ShowNotification(why, "error", m.Settings.NotificationDuration)
		return nil
	}
	if len(args) > 0 && args[0] == "tuios" {
		args = args[1:]
	}
	if len(args) == 0 {
		return nil
	}
	if args[0] == "privacy" {
		m.PrivacyCommand(args[1:]...)
		return nil
	}
	if !m.IsDaemonSession || m.AttachedHost != "" {
		m.ShowNotification("The command line runs only in a session on this machine.", "error", m.Settings.NotificationDuration)
		return nil
	}
	m.rememberCommandLine(line)
	self, err := os.Executable()
	if err != nil {
		m.ShowNotification("Cannot find the tuios program: "+err.Error(), "error", m.Settings.NotificationDuration)
		return nil
	}
	socket, _ := session.GetSocketPath()
	env := commandLineEnv(os.Environ(), m.SessionName, socket)
	return func() tea.Msg {
		out, timedOut, err := runCommandLine(self, args, env)
		return CommandLineRanMsg{Line: line, Output: out, Err: err, TimedOut: timedOut}
	}
}

func runCommandLine(self string, args, env []string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandLineTimeout)
	defer cancel()
	cmd := childproc.CommandContext(ctx, self, args...) // #nosec G204 - the person typed the command
	childproc.OwnGroup(cmd)
	cmd.Env = env
	out := &cappedBuffer{max: commandLineOutputMax}
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = time.Second
	err := cmd.Run()
	return out.buf.String(), errors.Is(ctx.Err(), context.DeadlineExceeded), err
}

var commandLinePaneVars = []string{
	envvars.PaneID, envvars.WindowID, envvars.WindowName, envvars.Session,
	envvars.SessionRemote, envvars.Socket, envvars.PaneToken, envvars.PaneGrants,
	envvars.PaneHosted, envvars.PaneTTY, envvars.PaneScope, envvars.Restored, envvars.Host, envvars.UISocket, envvars.Hold,
}

func commandLineEnv(base []string, sessionName, socket string) []string {
	env := sortx.DeleteFunc(slices.Clone(base), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(commandLinePaneVars, name)
	})
	env = append(env, envvars.Session+"="+sessionName)
	if socket != "" {
		env = append(env, envvars.Socket+"="+socket)
	}
	return env
}

func (m *OS) rememberCommandLine(line string) {
	m.commandLineHistory = sortx.DeleteFunc(m.commandLineHistory, func(s string) bool { return s == line })
	m.commandLineHistory = append(m.commandLineHistory, line)
	if n := len(m.commandLineHistory); n > commandLineHistoryMax {
		m.commandLineHistory = slices.Delete(m.commandLineHistory, 0, n-commandLineHistoryMax)
	}
}

// ApplyCommandLineRan shows the end of a command line run on the dock: the
// first line of its output, or of its error.
func (m *OS) ApplyCommandLineRan(msg CommandLineRanMsg) {
	first := firstOutputLine(msg.Output)
	switch {
	case msg.TimedOut:
		m.ShowNotification("tuios "+msg.Line+" did not end in 30 seconds. tuios stopped it.", "error", m.Settings.NotificationDuration*3)
	case msg.Err != nil:
		if first == "" {
			first = msg.Err.Error()
		}
		m.ShowNotification(first, "error", m.Settings.NotificationDuration*3)
	case first != "":
		m.ShowNotification(first, "info", m.Settings.NotificationDuration)
	default:
		m.ShowNotification("Done: tuios "+msg.Line, "info", m.Settings.NotificationDuration)
	}
}

func firstOutputLine(out string) string {
	for line := range strings.SplitSeq(out, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}

func splitCommandLine(line string) ([]string, string) {
	var words []string
	var cur strings.Builder
	inWord := false
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case c == ' ' || c == '\t':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		case c == '\'':
			end := strings.IndexByte(line[i+1:], '\'')
			if end < 0 {
				return nil, "A single quote is not closed. Close it and try again."
			}
			cur.WriteString(line[i+1 : i+1+end])
			i += end + 1
			inWord = true
		case c == '"':
			i++
			for ; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' && i+1 < len(line) && strings.IndexByte("\"\\$`", line[i+1]) >= 0 {
					i++
				}
				cur.WriteByte(line[i])
			}
			if i >= len(line) {
				return nil, "A double quote is not closed. Close it and try again."
			}
			inWord = true
		case c == '\\':
			if i+1 == len(line) {
				return nil, "A backslash needs a character after it. Add one or remove the backslash."
			}
			i++
			cur.WriteByte(line[i])
			inWord = true
		default:
			cur.WriteByte(c)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words, ""
}
