package app

import (
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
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

func fileKeyLabel(k config.FileKey, path string) string {
	tail := strings.TrimPrefix(path, fileKeyStrip(k.Section))
	if i := strings.Index(k.Path, ".NAME."); i >= 0 {
		tail = k.Path[i+len(".NAME."):]
	}
	words := strings.NewReplacer(".", " ", "_", " ", "-", " ").Replace(tail)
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

func (m *OS) placeGeneratedRows(cats []settingsCategory, folded []settingsRow) []settingsCategory {
	reached := map[string]bool{}
	for _, row := range folded {
		if row.item != nil {
			reached[row.item.Path] = true
		} else {
			reached[row.path] = true
		}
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

	for _, o := range config.Options() {
		if reached[o.Path] {
			continue
		}
		if _, excluded := settingsUIExcluded[o.Path]; excluded {
			continue
		}
		i := tab(fileKeyFallbackTab)
		cats[i].Items = append(cats[i].Items, m.registryItem(o.Path))
		reached[o.Path] = true
	}

	groups := map[string][]config.FileKey{}
	var groupOrder []string
	for _, k := range config.FileKeys() {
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
		item, ok := m.fileKeyItem(k, k.Path)
		if !ok {
			continue
		}
		i := tab(fileKeyTabs[k.Section])
		cats[i].Items = append(cats[i].Items, item)
	}
	for _, g := range groupOrder {
		keys := groups[g]
		if !slices.ContainsFunc(keys, fileKeyScalar) {
			continue
		}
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
		if fileKeyScalar(k) {
			covers = append(covers, k.Path)
		}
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
			m.pushSettingsPage(label, func(m *OS) []settingItem { return m.fileKeyNamesRows(group, keys) })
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

func (m *OS) fileKeyNamesRows(group string, keys []config.FileKey) []settingItem {
	var rows []settingItem
	for _, name := range config.FileKeyNames(m.UserConfig, group) {
		if name == config.LinkPolicyDefaultName && group == "hosts" {
			continue
		}
		rows = append(rows, m.fileKeyEntryItem(group, name, keys))
	}
	rows = append(rows, settingItem{
		Label:       "Add",
		Desc:        "Type a name and press enter. The new entry opens.",
		Control:     controlString,
		Placeholder: "name",
		Unset:       "(type a name)",
		value:       func(*OS) string { return "" },
		setStr: func(m *OS, v string) {
			v = strings.TrimSpace(v)
			if v == "" {
				return
			}
			if !m.writeFileKey(group, func(cfg *config.UserConfig) error { return config.AddFileKeyEntry(cfg, group, v) }) {
				return
			}
			m.pushSettingsPage(v, func(m *OS) []settingItem { return m.fileKeyEntryRows(group, v, keys) })
		},
	})
	return rows
}

func (m *OS) fileKeyEntryItem(group, name string, keys []config.FileKey) settingItem {
	first := fileKeyEntryPath(group, name, keys[0].Path)
	return settingItem{
		Label:   name,
		Desc:    "Press enter to change " + name + ".",
		Control: controlEnum,
		value:   func(m *OS) string { return config.FileKeyText(m.UserConfig, first) },
		activate: func(m *OS) tea.Cmd {
			m.pushSettingsPage(name, func(m *OS) []settingItem { return m.fileKeyEntryRows(group, name, keys) })
			return nil
		},
	}
}

func (m *OS) fileKeyEntryRows(group, name string, keys []config.FileKey) []settingItem {
	var rows []settingItem
	for _, k := range keys {
		path := fileKeyEntryPath(group, name, k.Path)
		if item, ok := m.fileKeyItem(k, path); ok {
			rows = append(rows, item)
		}
	}
	rows = append(rows, settingItem{
		Label:   "Remove " + name,
		Desc:    "Remove " + name + " from config.toml. Press enter.",
		Control: controlEnum,
		value:   func(*OS) string { return "remove" },
		activate: func(m *OS) tea.Cmd {
			entry := config.JoinFileKey(append(strings.Split(group, "."), name)...)
			if !m.writeFileKey(entry, func(cfg *config.UserConfig) error {
				return config.RemoveFileKeyEntry(cfg, entry)
			}) {
				return nil
			}
			m.popSettingsPage()
			return m.persistSettings()
		},
	})
	return rows
}

func fileKeyEntryPath(group, name, schema string) string {
	segs := append(strings.Split(group, "."), name)
	return config.JoinFileKey(append(segs, strings.Split(strings.TrimPrefix(schema, group+".NAME."), ".")...)...)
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
		return settingItem{}, false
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
		m.configApplyPending = true
		if !m.configApplyTold {
			m.configApplyTold = true
			m.ShowNotification("The daemon uses this change after you apply config.toml. Choose Apply config.toml at the top of the list.", "info", m.Settings.NotificationWarningDuration)
		}
	}
	return true
}

// ConfigAppliedMsg carries the answer of the daemon to an apply of
// config.toml that the person asked for on the settings page.
type ConfigAppliedMsg struct {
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
		m.configApplyPending = false
		return nil
	}
	call := m.inboxCaller()
	saves := m.settingsSaves
	return func() tea.Msg {
		if saves != nil {
			saves.flush()
		}
		raw, err := call("apply-config", nil, configApplyTimeout)
		if err != nil {
			return ConfigAppliedMsg{Err: err}
		}
		var out struct {
			Waiting bool `json:"still_waiting"`
		}
		_ = jsonx.Unmarshal(raw, &out)
		return ConfigAppliedMsg{Waiting: out.Waiting}
	}
}

func (m *OS) handleConfigApplied(msg ConfigAppliedMsg) {
	if msg.Err != nil {
		m.ShowNotification("The daemon did not apply config.toml: "+msg.Err.Error(), "error", m.Settings.NotificationErrorDuration)
		return
	}
	m.configApplyPending = false
	m.configApplyTold = false
	if msg.Waiting {
		m.ShowNotification("The daemon applied config.toml. Some changes still wait. Restart the daemon to use them.", "warning", m.Settings.NotificationWarningDuration)
		return
	}
	m.ShowNotification("The daemon applied config.toml.", "success", m.Settings.NotificationDuration)
}
