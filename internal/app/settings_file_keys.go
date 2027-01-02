package app

import (
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

var fileKeyTabs = map[string]string{
	"workspaces":        "Behavior",
	"keybindings":       "Behavior",
	"profile":           "Behavior",
	"actions and menus": "Behavior",
	"daemon":            "Daemon",
	"agents":            "Daemon",
	"tasks":             "Daemon",
	"ssh":               "Daemon",
	"scratch":           "Daemon",
	"awake":             "Daemon",
	"hosts":             "Hosts",
	"tailscale":         "Hosts",
	"notify":            "Alerts",
	"notifications":     "Alerts",
	"dock":              "Dock",
	"sidebar":           "Sidebar",
	"files":             "Sidebar",
	"quick_look":        "Sidebar",
	"appearance":        "Appearance",
	"hints":             "Selection",
	"links":             "Selection",
}

var fileKeyPrefixes = map[string]string{
	"workspaces":    "Workspaces",
	"keybindings":   "Keys",
	"daemon":        "Daemon",
	"agents":        "Agents",
	"tasks":         "Tasks",
	"ssh":           "SSH server",
	"tailscale":     "Tailscale",
	"notify":        "Phone alerts",
	"notifications": "Agent sounds",
	"dock":          "Dock",
	"sidebar":       "Sidebar",
	"appearance":    "Layout",
	"hints":         "Hints",
	"links":         "Links",
	"files":         "Files",
	"quick_look":    "Quick look",
	"plugins":       "Plugins",
}

var fileKeyGroupLabels = map[string]string{
	"dock.custom":    "Custom dock cells",
	"agents.presets": "Agent presets",
	"menus":          "Menus",
	"hosts":          "Hosts",
}

const fileKeyFallbackTab = "Advanced"

func fileKeyStrip(section string) string {
	switch section {
	case "sidebar":
		return "appearance.sidebar."
	case "notifications":
		return "notifications.agent.sounds."
	case "notify":
		return "notify."
	}
	return section + "."
}

var fileKeyWordReplacer = strings.NewReplacer(".", " ", "_", " ", "-", " ")

func fileKeyLabel(k config.FileKey, path string) string {
	tail := strings.TrimPrefix(path, fileKeyStrip(k.Section))
	if i := strings.Index(k.Path, ".NAME."); i >= 0 {
		tail = k.Path[i+len(".NAME."):]
	}
	words := fileKeyWordReplacer.Replace(tail)
	if words == "" {
		words = path
	}
	label := strings.ToUpper(words[:1]) + words[1:]
	if strings.Contains(k.Path, ".NAME.") {
		return label
	}
	if prefix := fileKeyPrefixes[k.Section]; prefix != "" && !strings.EqualFold(prefix, label) {
		return prefix + ": " + strings.ToLower(label[:1]) + label[1:]
	}
	return label
}

func fileKeyGroup(path string) (string, bool) {
	before, _, ok := strings.Cut(path, ".NAME")
	return before, ok
}

func fileKeyScalar(k config.FileKey) bool {
	return k.Type == config.OptionBool || k.Type == config.OptionInt || k.Type == config.OptionString
}

var (
	settingsFKMu    sync.Mutex
	settingsFKList  []config.FileKey
	settingsFKPres  string
	settingsFKItems []settingItem
)

func cachedSettingsFileKeys(preset string) ([]config.FileKey, []settingItem) {
	settingsFKMu.Lock()
	defer settingsFKMu.Unlock()
	if settingsFKList == nil {
		settingsFKList = config.FileKeys()
	}
	if settingsFKItems != nil && settingsFKPres == preset {
		return settingsFKList, settingsFKItems
	}
	var nilOS *OS
	items := make([]settingItem, len(settingsFKList))
	for i, k := range settingsFKList {
		if k.FileOnly != "" {
			continue
		}
		if _, grouped := fileKeyGroup(k.Path); grouped {
			continue
		}
		if preset != "" {
			k = k.WithPreset(preset)
		}
		if it, ok := nilOS.fileKeyItem(k, k.Path); ok {
			items[i] = it
		}
	}
	settingsFKPres = preset
	settingsFKItems = items
	return settingsFKList, items
}

func (m *OS) placeGeneratedRows(cats []settingsCategory, folded []settingsRow) []settingsCategory {
	reached := make(map[string]bool, 320)
	for _, row := range folded {
		reached[row.path] = true
	}
	for _, cat := range cats {
		for _, item := range cat.Items {
			reached[item.Path] = true
			for _, p := range item.Covers {
				reached[p] = true
			}
		}
	}
	tab := func(name string) int {
		for i, c := range cats {
			if c.Name == name {
				return i
			}
		}
		for i, c := range cats {
			if c.Name == fileKeyFallbackTab {
				return i
			}
		}
		return len(cats) - 1
	}

	excl := settingsUIExcludedMap()
	fallback := tab(fileKeyFallbackTab)
	initRegistryItems()
	for _, o := range regItemOpts {
		if reached[o.Path] {
			continue
		}
		if _, excluded := excl[o.Path]; excluded {
			continue
		}
		cats[fallback].Items = append(cats[fallback].Items, m.registryItem(o.Path))
		reached[o.Path] = true
	}

	preset := ""
	if m.UserConfig != nil {
		preset = m.UserConfig.Keybindings.Preset
	}
	fks, fkItems := cachedSettingsFileKeys(preset)
	groups := map[string][]config.FileKey{}
	var groupOrder []string
	for idx, k := range fks {
		if k.FileOnly != "" || reached[k.Path] || m.fileKeyFolded(k.Section) {
			continue
		}
		if g, ok := fileKeyGroup(k.Path); ok {
			if _, seen := groups[g]; !seen {
				groupOrder = append(groupOrder, g)
			}
			groups[g] = append(groups[g], k)
			continue
		}
		item := fkItems[idx]
		if item.Path == "" {
			continue
		}
		i := tab(fileKeyTabs[k.Section])
		cats[i].Items = append(cats[i].Items, item)
	}
	for _, g := range groupOrder {
		keys := groups[g]
		i := tab(fileKeyTabs[keys[0].Section])
		cats[i].Items = append(cats[i].Items, m.fileKeyGroupItem(g, keys))
	}
	return cats
}

func (m *OS) fileKeyFolded(section string) bool {
	switch section {
	case "notifications", "notify":
		return !m.agentsOn() || !m.agentAlertsOpen()
	case "agents":
		return !m.agentsOn()
	}
	return false
}

func (m *OS) fileKeyGroupItem(group string, keys []config.FileKey) settingItem {
	label := fileKeyGroupLabels[group]
	if label == "" {
		label = settingLabel(group)
	}
	covers := make([]string, 0, len(keys))
	for _, k := range keys {
		covers = append(covers, k.Path)
	}
	return settingItem{
		Path:    group + ".NAME",
		Label:   label,
		Desc:    keys[0].Description + " Press enter to list them.",
		Control: controlEnum,
		Covers:  covers,
		value: func(m *OS) string {
			return countWord(len(config.FileKeyNames(m.UserConfig, group)))
		},
		activate: func(m *OS) tea.Cmd {
			m.pushSettingsPage(label, func(m *OS) []settingItem {
				return m.namedRows(group, func(m *OS, name string) []settingItem { return m.fileKeyEntryRows(group, name, keys) })
			})
			return nil
		},
	}
}

func countWord(n int) string {
	switch n {
	case 0:
		return "none"
	case 1:
		return "1 set"
	}
	return strconv.Itoa(n) + " set"
}

func (m *OS) fileKeyEntryRows(group, name string, keys []config.FileKey) []settingItem {
	if len(keys) == 1 && keys[0].Path == group+".NAME" {
		entry := fileKeyEntry(group, name)
		return m.tableRows(keys[0], entry, entry)
	}
	var rows []settingItem
	for _, k := range keys {
		path := fileKeyEntryPath(group, name, k.Path)
		if item, ok := m.fileKeyItem(k, path); ok {
			rows = append(rows, item)
		}
	}
	return append(rows, m.removeEntryItem(fileKeyEntry(group, name)))
}

func fileKeyEntry(group, name string) string {
	return config.JoinFileKey(append(config.SplitFileKey(group), name)...)
}

func fileKeyEntryPath(group, name, schema string) string {
	return fileKeyEntry(group, name) + "." + strings.TrimPrefix(schema, group+".NAME.")
}

func (m *OS) fileKeyEffective(k config.FileKey, path string) string {
	if config.FileKeyIsSet(m.UserConfig, path) {
		return config.FileKeyText(m.UserConfig, path)
	}
	switch k.Default {
	case "", "required", "none", "built in", "empty":
		return ""
	}
	return k.Default
}

func (m *OS) fileKeySet(path string) bool {
	return config.FileKeyIsSet(m.UserConfig, path)
}

func (m *OS) fileKeyItem(k config.FileKey, path string) (settingItem, bool) {
	if !fileKeyScalar(k) {
		return m.editorItem(k, path, fileKeyLabel(k, path)), true
	}
	item := settingItem{
		Path:  path,
		Label: fileKeyLabel(k, path),
		Desc:  k.Description,
	}
	if k.NeedsApply() {
		item.Desc += " The daemon uses a change after you apply config.toml."
	}
	reset := func(m *OS) {
		m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.ResetFileKey(cfg, path) })
	}
	set := func(m *OS, v string) {
		if strings.TrimSpace(v) == "" {
			reset(m)
			return
		}
		m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.SetFileKeyText(cfg, path, v) })
	}
	item.differs = func(m *OS) bool { return m.fileKeySet(path) && m.fileKeyEffective(k, path) != k.Default }
	item.reset = reset
	item.undo = func(m *OS) func(m *OS) {
		if !m.fileKeySet(path) {
			return reset
		}
		before := config.FileKeyText(m.UserConfig, path)
		return func(m *OS) {
			m.writeFileKey(path, func(cfg *config.UserConfig) error { return config.SetFileKeyText(cfg, path, before) })
		}
	}
	item.resetShown = k.Default
	switch item.resetShown {
	case "", "required", "none", "empty":
		item.resetShown = "unset"
	}
	switch {
	case k.Type == config.OptionBool:
		item.Control = controlBool
		item.boolVal = func(m *OS) bool { return m.fileKeyEffective(k, path) == "true" }
		item.adjust = func(m *OS, _ int) {
			if m.fileKeyEffective(k, path) == "true" {
				set(m, "false")
			} else {
				set(m, "true")
			}
		}
	case len(k.Accepted) > 0:
		item.Control = controlEnum
		item.Options = k.Accepted
		item.value = func(m *OS) string {
			if v := m.fileKeyEffective(k, path); v != "" {
				return v
			}
			return "(" + k.Accepted[0] + ")"
		}
		item.adjust = func(m *OS, dir int) {
			set(m, cycleEnum(k.Accepted, m.fileKeyEffective(k, path), dir))
		}
	default:
		item.Control = controlString
		item.Unset = "(not set)"
		if k.Default != "" {
			item.Unset = "(" + k.Default + ")"
		}
		item.value = func(m *OS) string {
			if !m.fileKeySet(path) {
				return ""
			}
			return config.FileKeyText(m.UserConfig, path)
		}
		item.setStr = set
	}
	return item, true
}

func (m *OS) writeFileKey(path string, change func(cfg *config.UserConfig) error) bool {
	if m.ConfigReadOnly || m.UserConfig == nil {
		m.ShowNotification("This session cannot change config.toml. Change it on the machine that owns the file.", "warning", m.Settings.NotificationWarningDuration)
		return false
	}
	if err := change(m.UserConfig); err != nil {
		m.ShowNotification(err.Error(), "error", m.Settings.NotificationErrorDuration)
		return false
	}
	if segs := config.SplitFileKey(path); len(segs) > 1 && segs[0] == "hosts" {
		if name := segs[1]; name != config.LinkPolicyDefaultName {
			m.federationPolling = true
			delete(m.hostTests, name)
			m.noteHostToApply(name)
			return true
		}
	}
	if k, ok := config.LookupFileKey(path); ok && k.NeedsApply() {
		m.setConfigApplyPending(true)
		if !m.configApplyTold {
			m.configApplyTold = true
			m.ShowNotification("The daemon uses this change after you apply config.toml. Choose Apply config.toml at the top of the tab.", "info", m.Settings.NotificationWarningDuration)
		}
		m.configApplyGen++
	}
	return true
}

// ConfigAppliedMsg carries the answer of the daemon to an apply of
// config.toml that the person asked for on the settings page.
type ConfigAppliedMsg struct {
	Gen     uint64
	Waiting bool
	Err     error
}

const configApplyTimeout = 10 * time.Second

func (m *OS) applyConfigItem() settingItem {
	return settingItem{
		Label:   "Apply config.toml",
		Desc:    "The daemon uses some of your changes only after you apply config.toml. Press enter to apply them now.",
		Control: controlEnum,
		value:   func(*OS) string { return "apply" },
		activate: func(m *OS) tea.Cmd {
			return m.applyConfigCmd()
		},
	}
}

func (m *OS) applyConfigCmd() tea.Cmd {
	if m.ProcessingRemoteKeys || m.ConfigReadOnly {
		m.ShowNotification("This session cannot apply config.toml. Run tuios config apply in a terminal outside tuios.", "warning", m.Settings.NotificationWarningDuration)
		return nil
	}
	if m.AttachedHost != "" || (m.DaemonClient == nil && m.Inbox.call == nil) {
		m.ShowNotification("No daemon runs for this session. A new daemon reads config.toml when it starts.", "info", m.Settings.NotificationDuration)
		m.setConfigApplyPending(false)
		return nil
	}
	call := m.inboxCaller()
	gen := m.configApplyGen
	saves := m.settingsSaves
	return func() tea.Msg {
		if saves != nil {
			if err := saves.flush(); err != nil {
				return ConfigAppliedMsg{Err: errfmt.Errorf("TUIOS could not save the settings. Fix the error and save again. %w", err)}
			}
		}
		raw, err := call("apply-config", nil, configApplyTimeout)
		if err != nil {
			return ConfigAppliedMsg{Gen: gen, Err: err}
		}
		var out struct {
			Waiting bool `json:"still_waiting"`
		}
		_ = jsonx.Unmarshal(raw, &out)
		return ConfigAppliedMsg{Gen: gen, Waiting: out.Waiting}
	}
}

func (m *OS) handleConfigApplied(msg ConfigAppliedMsg) {
	if msg.Gen != m.configApplyGen {
		return
	}
	if msg.Err != nil {
		m.ShowNotification("The daemon did not apply config.toml: "+msg.Err.Error(), "error", m.Settings.NotificationErrorDuration)
		return
	}
	m.setConfigApplyPending(false)
	m.configApplyTold = false
	if msg.Waiting {
		m.ShowNotification("The daemon applied config.toml. Some changes still wait. Restart the daemon to use them.", "warning", m.Settings.NotificationWarningDuration)
		return
	}
	m.ShowNotification("The daemon applied config.toml.", "success", m.Settings.NotificationDuration)
}
