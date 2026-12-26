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

	excludedMap := settingsUIExcludedMap()
	var missing []string
	for _, o := range config.Options() {
		if _, ok := reached[o.Path]; ok {
			if reason, excluded := excludedMap[o.Path]; excluded {
				t.Errorf("option %q has a row and is also excluded (%q); drop the exclusion",
					o.Path, reason)
			}
			continue
		}
		if _, excluded := excludedMap[o.Path]; excluded {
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

	for path := range excludedMap {
		if _, ok := config.LookupOption(path); !ok {
			t.Errorf("settingsUIExcluded names %q, which the registry no longer carries", path)
		}
	}
}

// TestSettingsPanelReachesEveryFileKey extends the guard to the keys of
// config.toml that the option registry does not carry. A file key has a row,
// a row that covers it, or a FileOnly reason in internal/config/file_keys.go.
// A row of a file key, on the list or on the page it opens, edits something:
// a row that can only say "in config.toml" fails here too.
//
// Negative control: drop "profile" from the Covers of the Simple controls row.
// The key then has no row, and this fails.
func TestSettingsPanelReachesEveryFileKey(t *testing.T) {
	m := &OS{Settings: config.Global, Width: 120, Height: 40, SidebarAgentsSeen: true, UserConfig: config.DefaultConfig()}
	open := true
	m.settingsAgentsOpen = &open

	reached := map[string]string{}
	var opens []settingItem
	for _, cat := range m.settingsCategories() {
		for _, item := range cat.Items {
			for _, p := range append([]string{item.Path}, item.Covers...) {
				if p != "" {
					reached[p] = cat.Name
				}
			}
			if item.Path != "" && item.Control == controlStatus && config.IsFileKey(item.Path) {
				t.Errorf("the row %q of the file key %q cannot be changed on screen; give its type an editor", item.Label, item.Path)
			}
			if item.Path != "" && item.activate != nil && config.IsFileKey(item.Path) {
				opens = append(opens, item)
			}
		}
	}

	var missing []string
	for _, k := range config.FileKeys() {
		_, row := reached[k.Path]
		switch {
		case k.FileOnly != "" && row:
			t.Errorf("file key %q is FileOnly (%s) and also has a row", k.Path, k.FileOnly)
		case k.FileOnly == "" && !row:
			missing = append(missing, k.Path)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("%d file key(s) cannot be reached from the settings page:\n  %s\n\n"+
			"Give each a row whose Path or Covers names it, or a FileOnly reason in\n"+
			"internal/config/file_keys.go.",
			len(missing), strings.Join(missing, "\n  "))
	}

	for _, item := range opens {
		m.clearSettingsPages()
		item.activate(m)
		if len(m.settingsPages) == 0 {
			t.Errorf("enter on %q opened no page", item.Label)
			continue
		}
		for _, row := range m.settingsPages[len(m.settingsPages)-1].rows(m) {
			if row.Control == controlStatus {
				t.Errorf("the page of %q has the row %q, which cannot be changed on screen", item.Label, row.Label)
			}
		}
	}
}
