package app

import (
	"cmp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/commands"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/loginenv"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

// ConfigReloadedMsg carries a config parsed by the file watcher goroutine so it
// can be applied on the Bubble Tea goroutine. The watcher must not touch the
// appearance globals directly (the render loop reads them concurrently); it
// delivers this message via the program's Send instead, and Update applies it
// with ApplyReloadedConfig.
type ConfigReloadedMsg struct {
	Config *config.UserConfig
}

// ConfigReloadFailedMsg says the config file on disk cannot be used. The
// running config stands, and the client says so on screen.
//
// The watcher used to write this to the log and stop there, so a typo in the
// file meant every later save was ignored for a reason nobody could see.
type ConfigReloadFailedMsg struct {
	Err error
}

// ApplyReloadedConfig puts a config read from disk into force. It is the one
// path for both ways in: the file watcher and the palette's "Reload config".
//
// The file wins. Everything the file names replaces what is running, including
// a beam somebody switched on with a key, because that is what the sidebar and
// the pane gap on this same path already do and two rules would be worse than
// one. What the file does not name is untouched: the focused pane, the mode,
// where the beam is pointing, and whether this session may write the file at
// all.
//
// A config that arrives this way is not the person's word: a process in a
// pane can write the file. So a new or changed hook in it waits (see
// hook_reload.go). ReloadConfigAsked is the way in that can turn one on.
func (m *OS) ApplyReloadedConfig(cfg *config.UserConfig) tea.Cmd {
	return m.applyReloadedConfig(cfg, false)
}

func (m *OS) applyReloadedConfig(cfg *config.UserConfig, byPerson bool) tea.Cmd {
	if cfg == nil {
		return nil
	}
	if m.ReloadFilter != nil {
		cfg = m.ReloadFilter(cfg)
	}
	cfg.KeepHolds(m.UserConfig)
	loginenv.Drop(config.UnsetEnvNames(cfg.Daemon.UnsetEnv))
	m.reloadHooks(cfg, byPerson)
	config.ApplyAppearanceConfig(m.overrides.Config(cfg), &m.Settings)
	m.ListKeys = config.ListKeymap(cfg)
	m.detectDisplayRate(true)
	m.keepSessionSidebar(false)
	m.applyAppearanceLive(true)
	cmd := m.ReloadDockComponents(cfg)
	m.keepsSwitchFrames()
	m.pruneOrphanScratches()
	if m.KeybindRegistry != nil {
		m.KeybindRegistry.Reload(cfg)
		m.keybinds.report = m.buildKeybindReport()
		m.keybinds.filtered = nil
	}
	m.PruneKeyModes()
	m.spotlight.on = cfg.Spotlight.IsEnabled()
	cmd = batchCmds(cmd, m.applyAgentsSwitch())
	m.MarkAllDirty()
	return cmd
}

// CommandPaletteItem represents a single command in the command palette.
type CommandPaletteItem struct {
	Name string // Display name: "Split down"
	// Shortcut is the row's right-hand meta slot, in muted ink. For a command it
	// is the key that runs it ("prefix+v"); for a row whose consequence is
	// heavier than the palette's usual jump it is that consequence in words
	// ("switches session"), since a row with no key still owes the user a warning.
	Shortcut string
	// Bind names the action whose current key fills an empty Shortcut.
	Bind     string
	Category string // "Window", "Layout", "Session", "Navigation", "Clipboard"
	// Also is another name the row is found by, matched like Name but never
	// drawn. It holds the tmux word for the row, so a tmux user who types
	// "new pane" finds "New window": a tuios window is a tmux pane.
	Also string
	// Match holds the byte offsets in Name that the live query matched, filled
	// in by FilterCommandPalette so the renderer can underline them without
	// running the matcher a second time. Nil when nothing was typed, and for a
	// row admitted on its Category alone.
	Match []int
	// AgentState marks a session/window entry whose Name carries an agent-state
	// glyph (sessionPaletteLabel), so the renderer can color the glyph without
	// putting ANSI into Name, which the fuzzy filter matches raw.
	AgentState  string
	promptID    string
	promptOther bool
	promptMark  int8
	tour        int
	// AgentSeen is the unread bit behind a done AgentState: true once the
	// person has looked at the pane, which draws idle's mark (agentMark).
	AgentSeen bool
	// AgentSubagents is how many subagents the pane's agent is running, or
	// for a session the pane its state was rolled up from, which draws a
	// pane at rest as waiting.
	AgentSubagents int
	// Keybind marks a row that names one action, which enter runs and
	// PaletteRebindKey rebinds. Those rows are
	// reached only behind the "#" token and are hidden from every other query,
	// which is what keeps a few hundred of them out of a list of twenty
	// commands. See splitPaletteKeybinds.
	Keybind bool
	// Setting marks a row that opens the settings page on one row. There is
	// one per settings row, so they are left out of the empty palette and
	// ranked after every command, and a query that names a setting still
	// reaches it: "pane background" or "settings: pane background".
	Setting bool
	Action  func(m *OS) (*OS, tea.Cmd)
}

// GetCommandPaletteItems returns all available commands for the command palette.
func GetCommandPaletteItems() []CommandPaletteItem {
	return paletteCommands(nil)
}

func paletteCommands(reg *config.KeybindRegistry) []CommandPaletteItem {
	return paletteRows(reg, nil)
}

func paletteRows(reg *config.KeybindRegistry, facts *commands.Facts) []CommandPaletteItem {
	if reg == nil {
		reg = config.DefaultKeybindRegistry()
	}
	presses := config.PressesByAction(reg)
	leader := cmp.Or(reg.GetConfig().Keybindings.LeaderKey, config.DefaultLeaderKey)
	table := commands.All()
	items := make([]CommandPaletteItem, 0, len(table))
	for i := range table {
		c := &table[i]
		if facts != nil && !c.Applies(*facts) {
			continue
		}
		it := CommandPaletteItem{Name: c.Name, Also: c.Also, Shortcut: c.Hint, Bind: c.Action, Category: c.Group}
		if it.Bind == "" {
			it.Action = paletteOwn(c.ID)
		}
		if keys := presses[it.Bind]; it.Bind != "" && it.Shortcut == "" && len(keys) > 0 {
			it.Shortcut = paletteShortcut(keys[0], leader)
		}
		items = append(items, it)
	}
	return items
}

func paletteOwn(id string) func(m *OS) (*OS, tea.Cmd) {
	switch id {
	case "open_result_log":
		return func(m *OS) (*OS, tea.Cmd) { return m, m.openResultLog() }
	case "open_locate":
		return func(m *OS) (*OS, tea.Cmd) {
			m.OpenLocateAsk()
			return m, nil
		}
	case "search_help":
		return func(m *OS) (*OS, tea.Cmd) { return m, m.OpenHelpSearch() }
	}
	return nil
}

func (m *OS) commandFacts() *commands.Facts {
	return &commands.Facts{
		Agents: m.agentsSeen(), Local: m.agentsPageAvailable(), LocalDaemon: m.DaemonRestartAvailable(),
		Multifocus: len(m.MultifocusSet) > 0, WindowMode: !m.WindowModeOff(),
	}
}

func paletteStateMatches(item CommandPaletteItem, states []string) bool {
	if item.AgentState == "" {
		return false
	}
	if states == nil {
		return true
	}
	return slices.Contains(states, item.AgentState)
}

// FilterCommandPalette filters command palette items by a query string, best
// match first, after an optional leading "@state" token narrows the list to the
// panes in that state (see commands.SplitState).
//
// Matching is the shared scored matcher, so one box ranks static commands and
// panes against each other. Name is matched on its own and Category is a weaker
// fallback, so a row admitted only by its section name can never outrank one
// that matched what it actually says.
func FilterCommandPalette(items []CommandPaletteItem, query string) []CommandPaletteItem {
	if paletteGrouped(query) {
		return groupPaletteItems(items)
	}
	keybinds, keybindRest := splitPaletteKeybinds(query)
	states, filtered, rest := commands.SplitState(query)
	commands := make([]CommandPaletteItem, 0, len(items))
	var settings []CommandPaletteItem
	for i := range items {
		it := &items[i]
		if it.Keybind != keybinds || (!keybinds && filtered && !paletteStateMatches(*it, states)) {
			continue
		}
		if it.Setting && !filtered && !keybinds {
			settings = append(settings, *it)
		} else {
			commands = append(commands, *it)
		}
	}
	if keybinds {
		return matchPaletteItems(commands, keybindRest)
	}
	if filtered {
		return matchPaletteItems(commands, rest)
	}
	out := matchPaletteItems(commands, query)
	if strings.TrimSpace(query) == "" || len(settings) == 0 {
		return toursLast(out, query)
	}
	var m fuzzy.Matcher
	for _, h := range m.FilterIndex(query, len(settings), func(i int) string { return paletteSettingPrefix + settings[i].Name }) {
		item := settings[h.Index]
		item.Match = nil
		for _, p := range h.Positions {
			if p >= len(paletteSettingPrefix) {
				item.Match = append(item.Match, p-len(paletteSettingPrefix))
			}
		}
		out = append(out, item)
	}
	return toursLast(out, query)
}

func toursLast(out []CommandPaletteItem, query string) []CommandPaletteItem {
	word, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(query)), " ")
	if len(word) < 3 || !strings.Contains(strings.ToLower(tourPalettePrefix+tourPaletteWords+"advanced"), word) {
		slices.SortStableFunc(out, func(a, b CommandPaletteItem) int { return min(a.tour, 1) - min(b.tour, 1) })
	}
	return out
}

func paletteGrouped(query string) bool { return query == "" }

func groupPaletteItems(items []CommandPaletteItem) []CommandPaletteItem {
	var seen [32]string
	nSeen := 0
	prefixLen := 0
	sawSkipped := false
	contiguous := true
	for i := range items {
		it := &items[i]
		if it.Setting || it.Keybind {
			sawSkipped = true
			continue
		}
		if sawSkipped {
			contiguous = false
			break
		}
		if nSeen == 0 || seen[nSeen-1] != it.Category {
			dup := false
			for j := range nSeen {
				if seen[j] == it.Category {
					dup = true
					break
				}
			}
			if dup || nSeen == len(seen) {
				contiguous = false
				break
			}
			seen[nSeen] = it.Category
			nSeen++
		}
		prefixLen++
	}
	if contiguous {
		out := make([]CommandPaletteItem, prefixLen)
		copy(out, items[:prefixLen])
		return out
	}
	kept := make([]CommandPaletteItem, 0, len(items))
	for i := range items {
		if !items[i].Setting && !items[i].Keybind {
			kept = append(kept, items[i])
		}
	}
	out := make([]CommandPaletteItem, 0, len(kept))
	for _, i := range commands.Order(len(kept), func(i int) string { return kept[i].Category }) {
		out = append(out, kept[i])
	}
	return out
}

const paletteSettingPrefix = "Settings: "

func matchPaletteItems(items []CommandPaletteItem, query string) []CommandPaletteItem {
	if query == "" {
		return items
	}
	hits := commands.Rank(query, commands.Rows{
		Len:   len(items),
		Name:  func(i int) string { return printableTitle(items[i].Name) },
		Also:  func(i int) string { return items[i].Also },
		Group: func(i int) string { return items[i].Category },
	})
	out := make([]CommandPaletteItem, 0, len(hits))
	for _, h := range hits {
		item := items[h.Index]
		item.Match = h.Positions
		out = append(out, item)
	}
	if fuzzy.Match(query, tourPalettePrefix+tourPaletteWords) {
		tourPaletteOrder(out)
	}
	return out
}

func paletteShortcut(press, leader string) string {
	if rest, ok := strings.CutPrefix(press, leader+" "); ok {
		return "prefix+" + rest
	}
	return press
}
