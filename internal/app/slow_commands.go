package app

import (
	"fmt"
	"image/color"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const overlayKindSlowCmds = "slowcommands"

const slowCmdsWidth = 84

const slowCommandQuiet = 30 * time.Second

type slowCmdsState struct {
	open    bool
	list    listnav.State
	rows    []session.SlowCommand
	loading bool
	gen     uint64
}

type slowCmdsListedMsg struct {
	gen  uint64
	rows []session.SlowCommand
	err  error
}

func (m *OS) slowCommandToast(it session.AttentionItem) {
	if it.Host != "" || it.Stale {
		return
	}
	if w := m.GetFocusedWindow(); w != nil && w.ID == it.Window && m.inboxAttached(it) &&
		!m.Inbox.paneKeyAt.IsZero() && time.Since(m.Inbox.paneKeyAt) < slowCommandQuiet {
		return
	}
	sev := "success"
	if strings.LastIndex(it.Summary, session.SlowCommandFailed) > strings.LastIndex(it.Summary, session.SlowCommandFinished) {
		sev = "warning"
	}
	m.ShowNotificationFrom(printableTitle(it.Summary), sev, m.Settings.NotificationDuration,
		NotifTarget{SessionID: it.Session, WindowID: it.Window})
}

// SlowCommandsOpen reports whether the Slow commands list is open.
func (m *OS) SlowCommandsOpen() bool { return m.slowCmds.open }

// OpenSlowCommands shows the Slow commands list: the last shell commands
// that ran longer than [shell] slow_command_seconds.
func (m *OS) OpenSlowCommands() tea.Cmd {
	if !m.inboxCanAct("The slow commands list") {
		return nil
	}
	m.slowCmds.open = true
	m.slowCmds.rows = nil
	m.slowCmds.list.Reset()
	m.raiseOverlay(overlayKindSlowCmds)
	m.slowCmds.gen++
	m.slowCmds.loading = true
	m.slowCmds.rows = nil
	gen := m.slowCmds.gen
	call := m.inboxActCaller()
	return func() tea.Msg {
		raw, err := call("list-slow-commands", map[string]any{}, 5*time.Second)
		if err != nil {
			return slowCmdsListedMsg{gen: gen, err: err}
		}
		var res struct {
			Commands []session.SlowCommand `json:"commands"`
		}
		err = jsonx.Unmarshal(raw, &res)
		return slowCmdsListedMsg{gen: gen, rows: res.Commands, err: err}
	}
}

// CloseSlowCommands puts the Slow commands list away.
func (m *OS) CloseSlowCommands() {
	m.slowCmds.open = false
	m.slowCmds.list.Reset()
}

func (m *OS) slowCmdsListed(msg slowCmdsListedMsg) {
	if msg.gen != m.slowCmds.gen {
		return
	}
	m.slowCmds.loading = false
	if msg.err != nil {
		m.ShowNotification("tuios did not read the slow commands: "+inboxActErr(msg.err, m.AttachedHost), "warning", m.Settings.NotificationWarningDuration)
		return
	}
	m.slowCmds.rows = msg.rows
	if m.slowCmds.open {
		slowCmdsPicker().refilter(m)
	}
}

func (m *OS) slowCmdsRows() []session.SlowCommand {
	q := strings.ToLower(m.slowCmds.list.Query.String())
	if q == "" {
		return m.slowCmds.rows
	}
	var out []session.SlowCommand
	for _, r := range m.slowCmds.rows {
		if strings.Contains(strings.ToLower(r.Cmdline+" "+r.Name), q) {
			out = append(out, r)
		}
	}
	return out
}

func (m *OS) slowCmdsAccept() tea.Cmd {
	rows := m.slowCmdsRows()
	i := m.slowCmds.list.Cursor
	if i < 0 || i >= len(rows) {
		return nil
	}
	r := rows[i]
	m.CloseSlowCommands()
	m.jumpToNotifTarget(NotifTarget{SessionID: r.Session, WindowID: r.Window})
	return nil
}

func slowCmdsVisible(n int) int { return min(max(n, 5), 10) }

var slowCmdsPickerDef listPicker

func init() {
	slowCmdsPickerDef = listPicker{
		kind:    overlayKindSlowCmds,
		state:   func(m *OS) *listnav.State { return &m.slowCmds.list },
		count:   func(m *OS) int { return len(m.slowCmdsRows()) },
		visible: func(m *OS) int { return slowCmdsVisible(len(m.slowCmdsRows())) },
		keys: func(m *OS, key string) (tea.Cmd, bool) {
			if key == "ctrl+c" {
				m.CloseSlowCommands()
				return nil, true
			}
			return nil, false
		},
		accept: func(m *OS) tea.Cmd { return m.slowCmdsAccept() },
		close: func(m *OS) tea.Cmd {
			m.CloseSlowCommands()
			return nil
		},
		clearKey: true,
	}
}

func slowCmdsPicker() *listPicker { return &slowCmdsPickerDef }

func slowCmdStatus(r session.SlowCommand) string {
	switch {
	case r.ExitCode == nil:
		return "no status"
	case *r.ExitCode == 0:
		return "ok"
	}
	return "exit " + strconv.Itoa(*r.ExitCode)
}

func (m *OS) slowCmdPane(r session.SlowCommand) string {
	name := m.portPaneName(r.Window, r.Session)
	if r.Name != "" && strings.HasPrefix(name, "pane ") {
		name = printableTitle(r.Name)
	}
	return name
}

func (m *OS) renderSlowCommands() (string, overlay.Geometry, []overlayRowHit) {
	rows := m.slowCmdsRows()
	visible := slowCmdsVisible(len(rows))
	m.slowCmds.list.Fit(len(rows), visible)
	empty := "No slow commands yet"
	if m.slowCmds.list.Query.String() != "" {
		empty = "No slow command matches"
	}
	now := time.Now()
	hints := listRowHints(len(rows), m.slowCmds.list.Query.String(),
		overlay.Hint{Key: overlay.EnterGlyph, Label: "go to pane"},
	)
	return m.renderListOverlay(&listOverlay{
		Kind:       overlayKindSlowCmds,
		Title:      "Slow commands",
		Width:      slowCmdsWidth,
		MaxVisible: visible,
		Search:     true,
		QueryParts: slowCmdsPicker().parts(m),
		Count:      len(rows),
		Selected:   m.slowCmds.list.Cursor,
		Scroll:     &m.slowCmds.list.Scroll,
		EmptyMsg:   empty,
		Pending:    m.slowCmds.loading && len(rows) == 0,
		Hints:      hints,
		RenderRow: func(i int, selected bool, rowBg color.Color, pal *chromekit.Palette, width int) string {
			r := rows[i]
			nameFg := pal.FgDim
			if selected {
				nameFg = pal.Fg
			}
			mute := overlay.ColorStyle(rowBg, pal.FgMute)
			statusFg := pal.FgMute
			if r.ExitCode != nil && *r.ExitCode != 0 {
				statusFg = pal.Warn
			}
			trail := mute.Render(fmt.Sprintf("%-12s %7s  ", overlay.Truncate(m.slowCmdPane(r), 12), units.Duration(time.Duration(r.DurationMS)*time.Millisecond))) +
				overlay.Text(rowBg, statusFg, fmt.Sprintf("%-9s", slowCmdStatus(r))) +
				mute.Render(fmt.Sprintf(" %7s", units.Waited(r.At, now)+" ago"))
			label := overlay.Truncate(printableTitle(r.Cmdline), max(width-lipgloss.Width(trail)-6, 1))
			left := overlay.BoldText(rowBg, pal.Accent, true, listRowMarker(selected)) +
				overlay.BoldText(rowBg, nameFg, selected, label)
			gap := max(width-lipgloss.Width(left)-lipgloss.Width(trail), kitColumnGap)
			return left + overlay.PlainText(rowBg, strings.Repeat(" ", gap)) + trail
		},
	})
}
