package app

import (
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/pkg/applist"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

// LauncherItem is one row: a program, and where the live query matched its
// name.
type LauncherItem struct {
	Entry applist.Entry
	// Match holds the byte offsets in the entry's Name that the query matched,
	// filled in by the filter so the renderer can underline them without
	// running the matcher a second time.
	Match []int
}

// OpenLauncher shows the launcher and returns the command that rescans the
// programs it lists.
//
// The scan runs off the Update goroutine and its rows arrive later, so the
// launcher is open and typeable before it finishes; whatever the last scan
// found is already on screen in the meantime.
func (m *OS) OpenLauncher() tea.Cmd {
	m.ShowLauncher = true
	m.launcherList.Reset()
	m.rebuildLauncherItems()
	m.LauncherOpenedAt = time.Now()
	return batchCmds(m.ScanPathApps(), m.LauncherIconWork())
}

// LauncherIconWork asks for the icons the rows now on screen need. It is nil
// when there is nothing new to decode, which is the usual answer once a list
// has been looked at, so moving the selection costs nothing.
//
// It is called by whatever changed which rows are visible, rather than by the
// renderer, because the renderer cannot start work and this must not run on a
// timer.
func (m *OS) LauncherIconWork() tea.Cmd {
	if !m.ShowLauncher {
		return nil
	}
	return m.LauncherIconCmd(m.LauncherVisibleIcons())
}

// CloseLauncher hides the launcher and drops its rows.
//
// A few thousand entries is the largest thing this overlay holds and nothing
// reads them while it is shut. They are rebuilt from the scan cache on the next
// open, so dropping them costs only that rebuild.
func (m *OS) CloseLauncher() {
	m.ShowLauncher = false
	m.launcherList.Reset()
	m.LauncherItems = nil
	m.clearLauncherIcons()
}

func (m *OS) rebuildLauncherItems() {
	entries := m.knownPathApps()
	items := make([]LauncherItem, 0, len(entries))
	for _, e := range entries {
		items = append(items, LauncherItem{Entry: e})
	}
	m.LauncherItems = orderByHistory(items, m.ensureLaunchHistory())
}

func (m *OS) launcherItems() []LauncherItem {
	if m.LauncherItems == nil {
		m.rebuildLauncherItems()
	}
	return m.LauncherItems
}

// FilterLauncherItems returns the entries matching query, best match first.
//
// Ranking is the shared scored matcher plus each program's launch history, so
// the second time someone runs a thing it is already at the top. The history
// boost is capped at applist.MaxBoost, which is below what one matched
// character is worth, so it lifts a near-tie and cannot drag a program the
// query barely matches above one it matches well.
//
// The label is matched on its own and the entry's other names are a weaker
// fallback, appended behind every label hit rather than scored beside them.
// That is what lets "browser" find Firefox through its keywords and "vscode"
// find Code without either of them outranking a program actually called that.
func FilterLauncherItems(items []LauncherItem, query string, hist *applist.Frecency) []LauncherItem {
	if query == "" {
		return items
	}
	var m fuzzy.Matcher
	hits := m.FilterIndex(query, len(items), func(i int) string {
		return items[i].Entry.Label()
	})

	if hist != nil {
		boosted := false
		for i := range hits {
			if b := hist.Boost(items[hits[i].Index].Entry.Name); b != 0 {
				hits[i].Score += b
				boosted = true
			}
		}
		if boosted {
			fuzzy.Sort(hits)
		}
	}

	named := make([]bool, len(items))
	out := make([]LauncherItem, 0, len(hits))
	for _, h := range hits {
		named[h.Index] = true
		item := items[h.Index]
		item.Match = h.Positions
		out = append(out, item)
	}

	for i, item := range items {
		if len(out)-len(hits) >= maxAliasHits {
			break
		}
		if named[i] || !matchesAlias(item.Entry, query) {
			continue
		}
		item.Match = nil
		out = append(out, item)
	}
	return out
}

const maxAliasHits = 12

func matchesAlias(e applist.Entry, query string) bool {
	for _, a := range e.Aliases() {
		if fuzzy.Match(query, a) {
			return true
		}
	}
	return false
}

func orderByHistory(items []LauncherItem, hist *applist.Frecency) []LauncherItem {
	if hist == nil {
		return items
	}
	var known, rest []LauncherItem
	for _, it := range items {
		if hist.Boost(it.Entry.Name) > 0 {
			known = append(known, it)
			continue
		}
		rest = append(rest, it)
	}
	if len(known) == 0 {
		return items
	}
	stableSortByBoost(known, hist)
	return append(known, rest...)
}

func (m *OS) filteredLauncherItems() []LauncherItem {
	filter, _ := m.launcherQuery()
	return FilterLauncherItems(m.launcherItems(), filter, m.ensureLaunchHistory())
}

func (m *OS) launcherQuery() (filter, args string) {
	return splitLauncherQuery(m.launcherItems(), m.launcherList.Query.String())
}

func splitLauncherQuery(items []LauncherItem, query string) (filter, args string) {
	name, rest, found := strings.Cut(strings.TrimLeft(query, " \t"), " ")
	if !found || len(FilterLauncherItems(items, query, nil)) > 0 {
		return query, ""
	}
	return name, strings.TrimSpace(rest)
}

// LauncherPageRows is how many rows a page key moves the launcher by.
func (m *OS) LauncherPageRows() int {
	_, visible, _ := m.launcherLayout()
	return max(visible, 1)
}

var launcherPickerDef listPicker

func init() {
	launcherPickerDef = listPicker{
		kind:  "launcher",
		state: func(m *OS) *listnav.State { return &m.launcherList },
		count: func(m *OS) int { return len(m.filteredLauncherItems()) },
		visible: func(m *OS) int {
			_, visible, _ := m.launcherLayout()
			return visible
		},
		page: func(m *OS) int { return m.LauncherPageRows() },
		keys: func(m *OS, key string) (tea.Cmd, bool) {
			if key == "tab" {
				return m.LauncherType(m.launcherList.Cursor), true
			}
			return nil, false
		},
		accept:     func(m *OS) tea.Cmd { return m.LauncherRun(m.launcherList.Cursor) },
		moved:      func(m *OS) tea.Cmd { return m.LauncherIconWork() },
		refiltered: func(m *OS) tea.Cmd { return m.LauncherIconWork() },
		close: func(m *OS) tea.Cmd {
			m.CloseLauncher()
			return nil
		},
		clearKey: true,
	}
}

func launcherPicker() *listPicker { return &launcherPickerDef }

func (m *OS) launcherSelection(idx int) (applist.Entry, bool) {
	filtered := m.filteredLauncherItems()
	if idx < 0 || idx >= len(filtered) {
		return applist.Entry{}, false
	}
	return filtered[idx].Entry, true
}

func (m *OS) launcherTarget(idx int) (applist.Entry, bool) {
	e, ok := m.launcherSelection(idx)
	if ok {
		m.CloseLauncher()
		return e, true
	}
	m.ShowNotification(m.launcherEmptyReason(), "info", m.Settings.NotificationDuration)
	return applist.Entry{}, false
}

func (m *OS) launcherEmptyReason() string {
	if len(m.LauncherItems) == 0 {
		return "Still finding the programs on this machine"
	}
	return "Nothing to launch: no program matches " + m.launcherList.Query.String()
}

// LauncherRun starts the selected program in a new pane and closes the
// launcher. This is Enter, and the mouse click.
func (m *OS) LauncherRun(idx int) tea.Cmd {
	_, args := m.launcherQuery()
	e, ok := m.launcherTarget(idx)
	if !ok {
		return nil
	}
	if args != "" {
		return m.RunCommandLine(e, args)
	}
	return m.RunProgram(e)
}

// LauncherType opens a new pane with the selected program's command line typed
// at the shell's prompt, entered by the user rather than by tuios. This is Tab.
//
// Run and type are the same choice made per invocation, not a setting: the same
// person wants htop to just start and ffmpeg to be waiting on the prompt so
// they can add arguments to it. Neither is the correct default for the other,
// so both live on the row and the user picks with the key they press.
//
// Tab is the type-it-out key because Tab is already the completion key. Asking
// for a command line to finish is what completion means, and unlike a modifier
// on Enter it is expressible under every terminal keyboard encoding.
func (m *OS) LauncherType(idx int) tea.Cmd {
	_, args := m.launcherQuery()
	e, ok := m.launcherTarget(idx)
	if !ok {
		return nil
	}
	if args != "" {
		return m.typeProgramLine(e, " "+args)
	}
	return m.TypeProgram(e)
}
