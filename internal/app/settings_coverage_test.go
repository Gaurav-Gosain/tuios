package app

import (
	"sort"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// TestSettingsPanelReachesEveryOption is the guard this branch was opened for.
//
// The panel was hand-written and had drifted to 54 rows against a registry of
// 91 options: everything added after a row was last written was reachable by an
// agent over the control protocol and by a person only by editing the file.
// Nothing failed when the two parted, because nothing tied them together.
//
// This is that tie. An option with no row and no entry in settingsUIExcluded
// fails here, so an option cannot be added in future without someone deciding,
// in this file, how a person reaches it.
func TestSettingsPanelReachesEveryOption(t *testing.T) {
	m := &OS{Settings: config.Global, Width: 120, Height: 40, SidebarAgentsSeen: true}
	open := true
	m.settingsAgentsOpen = &open

	reached := map[string]string{}
	for _, cat := range m.settingsCategories() {
		for _, item := range cat.Items {
			if item.Path == "" {
				continue
			}
			if where, dup := reached[item.Path]; dup {
				t.Errorf("option %q has a row under both %q and %q; one value, two controls",
					item.Path, where, cat.Name)
			}
			reached[item.Path] = cat.Name
		}
	}

	var missing []string
	for _, o := range config.Options() {
		if _, ok := reached[o.Path]; ok {
			if reason, excluded := settingsUIExcluded[o.Path]; excluded {
				t.Errorf("option %q has a row and is also excluded (%q); drop the exclusion",
					o.Path, reason)
			}
			continue
		}
		if _, excluded := settingsUIExcluded[o.Path]; excluded {
			continue
		}
		missing = append(missing, o.Path)
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d config option(s) cannot be reached from the settings page:\n  %s\n\n"+
			"Add a row in settingsCategories (usually one opt(%q) line), or name the path in\n"+
			"settingsUIExcluded with the reason a person does not need one.",
			len(missing), strings.Join(missing, "\n  "), missing[0])
	}

	for path := range settingsUIExcluded {
		if _, ok := config.LookupOption(path); !ok {
			t.Errorf("settingsUIExcluded names %q, which the registry no longer carries", path)
		}
	}
}

// TestSettingsPanelReachesEveryFileKey extends the guard to the keys of
// config.toml that the option registry does not carry. A file key has a row,
// a row that covers it, or a FileOnly reason in internal/config/file_keys.go.
// fileKeysAwaitingUI is the list the settings page does not reach yet. It may
// only shrink: a key that gets a row must leave it, and a new key may not
// join it. fileKeysAwaitingUILen pins its size, so a key that joins it has to
// raise the number in the same diff, where a review sees it.
//
// Negative control: drop "profile" from the Covers of the Simple controls row.
// The key then has no row and is not in fileKeysAwaitingUI, and this fails.
func TestSettingsPanelReachesEveryFileKey(t *testing.T) {
	m := &OS{Settings: config.Global, Width: 120, Height: 40, SidebarAgentsSeen: true, UserConfig: config.DefaultConfig()}
	open := true
	m.settingsAgentsOpen = &open

	reached := map[string]string{}
	for _, cat := range m.settingsCategories() {
		for _, item := range cat.Items {
			for _, p := range append([]string{item.Path}, item.Covers...) {
				if p != "" {
					reached[p] = cat.Name
				}
			}
		}
	}

	var missing []string
	for _, k := range config.FileKeys() {
		_, row := reached[k.Path]
		waits := fileKeysAwaitingUI[k.Path]
		switch {
		case k.FileOnly != "" && (row || waits):
			t.Errorf("file key %q is FileOnly (%s) and also has a row or waits for one", k.Path, k.FileOnly)
		case k.FileOnly != "":
		case row && waits:
			t.Errorf("file key %q has a row under %q; take it out of fileKeysAwaitingUI", k.Path, reached[k.Path])
		case !row && !waits:
			missing = append(missing, k.Path)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d file key(s) cannot be reached from the settings page:\n  %s\n\n"+
			"Give each a row that names it in Covers (with an empty Path, since\n"+
			"TestSettingsPageSetsNoFileKey refuses a row whose Path is a file key),\n"+
			"or a FileOnly reason in internal/config/file_keys.go.",
			len(missing), strings.Join(missing, "\n  "))
	}
	if n := len(fileKeysAwaitingUI); n != fileKeysAwaitingUILen {
		t.Errorf("fileKeysAwaitingUI holds %d keys and fileKeysAwaitingUILen says %d.\n"+
			"Lower fileKeysAwaitingUILen when a key leaves the list. A new key gets a row\n"+
			"or a FileOnly reason instead of a place on the list.", n, fileKeysAwaitingUILen)
	}
	for path := range fileKeysAwaitingUI {
		if _, ok := config.LookupFileKey(path); !ok {
			t.Errorf("fileKeysAwaitingUI names %q, which is not a file key", path)
		}
	}
}

const fileKeysAwaitingUILen = 31

var fileKeysAwaitingUI = map[string]bool{
	"keybindings.repeat":               true,
	"daemon.agent_binaries":            true,
	"hosts.NAME.ssh_options":           true,
	"hosts.NAME.allow":                 true,
	"hosts.NAME.files_roots":           true,
	"hosts.NAME.files_read_roots":      true,
	"tailscale.users":                  true,
	"tailscale.os":                     true,
	"tailscale.include":                true,
	"tailscale.exclude":                true,
	"agents.approvals.enabled":         true,
	"agents.approvals.risk.rule":       true,
	"agents.permissions.grants":        true,
	"agents.recap.test_patterns":       true,
	"agents.presets.NAME":              true,
	"dock.session":                     true,
	"dock.tabs.number_glyphs":          true,
	"appearance.sidebar.left":          true,
	"appearance.sidebar.right":         true,
	"appearance.scroll_column_presets": true,
	"hints.patterns":                   true,
	"links.rules":                      true,
	"files.open":                       true,
	"files.remote.allow_hosts":         true,
	"files.remote.deny_hosts":          true,
	"files.remote.open_types":          true,
	"quick_look.previewer":             true,
	"tasks.stages":                     true,
	"menus.NAME":                       true,
	"plugins.enabled":                  true,
	"plugins.dirs":                     true,
}
