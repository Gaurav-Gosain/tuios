package tuie2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

func settingsSearchRow(t *testing.T, term *tuitest.Terminal, query string, labels ...string) {
	t.Helper()
	if err := term.SendKeys("/"); err != nil {
		t.Fatalf("open the search: %v", err)
	}
	if err := term.Type(query); err != nil {
		t.Fatalf("type %q: %v", query, err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return selectedSettingsRow(s, labels...) != ""
	}, uiTimeout); err != nil {
		t.Fatalf("the search for %q did not select %v: %v\n%s", query, labels, err, term.Snapshot())
	}
}

func settingsSearchDone(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("close the search: %v", err)
	}
}

func waitConfigLacks(t *testing.T, term *tuitest.Terminal, base, gone string) {
	t.Helper()
	if err := term.WaitFor(func(tuitest.Screen) bool {
		data, _ := os.ReadFile(filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml"))
		return !strings.Contains(string(data), gone)
	}, uiTimeout); err != nil {
		t.Fatalf("config.toml kept %q:\n%s", gone, configText(t, base))
	}
}

// TestSettingsChangesKeysOfTheFile drives the settings page over keys that only
// config.toml held before: a switch, a choice, a text and a named table. Each
// change lands in config.toml at once. The reset key puts a switch that is on
// by default back on.
//
// Negative controls: make writeFileKey return false before it changes the
// config, and config.toml never gets offline = true. Drop the placement of the
// file key rows from settingsCategories, and the search finds no Tailscale row.
// Make the reset of a file key write "" through SetFileKeyText again, and
// config.toml keeps enabled = false under [tailscale].
func TestSettingsChangesKeysOfTheFile(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\n\n[tailscale]\nenabled = false\n")
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)

	if err := term.SendKeys(","); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if err := term.WaitForText("Focused border color", uiTimeout); err != nil {
		t.Fatalf("the settings page never opened: %v\n%s", err, term.Snapshot())
	}

	settingsSearchRow(t, term, "tailscale enabled", "Tailscale: enabled")
	waitConfig(t, term, base, "[tailscale]\nenabled = false")
	if err := term.SendKeys(tuitest.Delete); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(selectedSettingsRow(s, "Tailscale: enabled"), "[ on")
	}, uiTimeout); err != nil {
		t.Fatalf("the reset did not turn Tailscale back on: %v\n%s", err, term.Snapshot())
	}
	waitConfigLacks(t, term, base, "[tailscale]\nenabled = false")
	settingsSearchDone(t, term)

	settingsSearchRow(t, term, "tailscale offline", "Tailscale: offline")
	welcomeShot(t, term, "1-file-key-switch")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	waitConfig(t, term, base, "offline = true")
	settingsSearchDone(t, term)

	settingsSearchRow(t, term, "leader twice", "Keys: leader twice")
	if err := term.SendKeys(tuitest.Right); err != nil {
		t.Fatalf("change the choice: %v", err)
	}
	waitConfig(t, term, base, "leader_twice = \"last_workspace\"")
	settingsSearchDone(t, term)

	settingsSearchRow(t, term, "tailscale user", "Tailscale: user")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("edit the text: %v", err)
	}
	if err := term.Type("ubuntu"); err != nil {
		t.Fatalf("type the user: %v", err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("commit the text: %v", err)
	}
	waitConfig(t, term, base, "user = \"ubuntu\"")
	settingsSearchDone(t, term)

	settingsSearchRow(t, term, "custom dock cells", "Custom dock cells")
	if err := term.SendKeys(tuitest.Tab, tuitest.Enter); err != nil {
		t.Fatalf("open the custom dock cells: %v", err)
	}
	if err := term.WaitForText("Custom dock cells", uiTimeout); err != nil {
		t.Fatalf("the page of custom dock cells did not open: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return selectedSettingsRow(s, "Add") != "" }, uiTimeout); err != nil {
		t.Fatalf("the page has no Add row under the cursor: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("edit the name: %v", err)
	}
	if err := term.Type("uptime"); err != nil {
		t.Fatalf("type the name: %v", err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("add the cell: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "› uptime") && selectedSettingsRow(s, "Command") != ""
	}, uiTimeout); err != nil {
		t.Fatalf("the new cell did not open on its command row: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("edit the command: %v", err)
	}
	if err := term.Type("uptime -p"); err != nil {
		t.Fatalf("type the command: %v", err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("commit the command: %v", err)
	}
	waitConfig(t, term, base, "[dock.custom.uptime]")
	waitConfig(t, term, base, "command = \"uptime -p\"")
	welcomeShot(t, term, "2-named-table-page")

	if err := term.SendKeys(tuitest.Esc, tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return selectedSettingsRow(s, "Custom dock cells") != "" && !strings.Contains(s.Text(), "› uptime")
	}, uiTimeout); err != nil {
		t.Fatalf("esc did not go back to the Dock tab: %v\n%s", err, term.Snapshot())
	}
	text := configText(t, base)
	if strings.Contains(text, "[scratch]") {
		t.Errorf("the settings page wrote a key kept in the file:\n%s", text)
	}
}

// TestSettingsAppliesKeysTheDaemonReads changes a host and a key of the daemon
// on the settings page of an attached client. The host page writes the host
// table, also for a host whose name holds a dot. The daemon key waits for an apply, so an Apply config.toml row comes
// to the top of the list, and enter on it applies the file.
//
// Negative controls: make writeFileKey skip configApplyPending. No Apply
// config.toml row comes up and this fails. Make fileKeyEntryPath join the name
// with a bare dot again, and the edit of box.lan fails.
func TestSettingsAppliesKeysTheDaemonReads(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[hosts.\"box.lan\"]\naddr = \"box.invalid\"\n")
	term := attachClientIn(t, base, nil)

	if err := term.SendKeys(","); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if err := term.WaitForText("Focused border color", uiTimeout); err != nil {
		t.Fatalf("the settings page never opened: %v\n%s", err, term.Snapshot())
	}

	settingsSearchRow(t, term, "box.lan", "box.lan")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("open the host: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "› box.lan") && selectedSettingsRow(s, "Addr") != "" && strings.Contains(s.Text(), "box.invalid")
	}, uiTimeout); err != nil {
		t.Fatalf("the host page did not open on its address: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Down, tuitest.Enter); err != nil {
		t.Fatalf("edit the connect timeout: %v", err)
	}
	if err := term.Type("5"); err != nil {
		t.Fatalf("type the timeout: %v", err)
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("commit the timeout: %v", err)
	}
	waitConfig(t, term, base, "connect_timeout = 5")
	if text := configText(t, base); strings.Count(text, "[hosts.") != 1 {
		t.Errorf("the edit of box.lan wrote another host table:\n%s", text)
	}
	welcomeShot(t, term, "1-host-page")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	settingsSearchRow(t, term, "respond from shell", "Daemon: respond from shell")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("toggle: %v", err)
	}
	waitConfig(t, term, base, "respond_from_shell = true")
	settingsSearchDone(t, term)
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "Apply config.toml")
	}, uiTimeout); err != nil {
		t.Fatalf("no Apply config.toml row came up: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Home); err != nil {
		t.Fatalf("go to the top: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return selectedSettingsRow(s, "Apply config.toml") != ""
	}, uiTimeout); err != nil {
		t.Fatalf("the Apply config.toml row is not at the top: %v\n%s", err, term.Snapshot())
	}
	welcomeShot(t, term, "2-apply-row")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if err := term.WaitForText("The daemon applied config.toml", uiTimeout); err != nil {
		t.Fatalf("the apply did not report back: %v\n%s", err, term.Snapshot())
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return !strings.Contains(s.Text(), "› Apply config.toml")
	}, uiTimeout); err != nil {
		t.Fatalf("the Apply config.toml row stayed after the apply: %v\n%s", err, term.Snapshot())
	}
	welcomeShot(t, term, "3-applied")
}

// TestSettingsEditsListsAndTables drives the list and table editors: a list
// of free text, a list of numbers, a list from a closed set of values, a map
// of names, and a list of tables. Each change lands in config.toml at once.
// A grants list and the allow list of a host that the person empties reach
// config.toml as [], because for both an empty list gives nothing and a
// missing key gives the default.
//
// Negative controls: make listRows build no Add an item row. The search finds
// the Links: rules row, but the plugin folder never reaches config.toml and
// this fails. Put omitempty back on the grants or allow tag, and config.toml
// never gets grants = [] or allow = [].
func TestSettingsEditsListsAndTables(t *testing.T) {
	base := t.TempDir()
	writeConfig(t, base, "[appearance]\n\n[hosts.box]\naddr = \"box.invalid\"\nallow = [\"list\"]\n")
	term := startIn(t, base, startOpts{})
	waitBoot(t, term)

	if err := term.SendKeys(","); err != nil {
		t.Fatalf("open settings: %v", err)
	}
	if err := term.WaitForText("Focused border color", uiTimeout); err != nil {
		t.Fatalf("the settings page never opened: %v\n%s", err, term.Snapshot())
	}

	openRow := func(query, label string) {
		t.Helper()
		settingsSearchRow(t, term, query, label)
		if err := term.SendKeys(tuitest.Enter); err != nil {
			t.Fatalf("open %s: %v", label, err)
		}
		if err := term.WaitForText("Settings › "+label, uiTimeout); err != nil {
			t.Fatalf("the page of %s did not open: %v\n%s", label, err, term.Snapshot())
		}
	}
	typeRow := func(label, text string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool { return selectedSettingsRow(s, label) != "" }, uiTimeout); err != nil {
			t.Fatalf("the row %s is not under the cursor: %v\n%s", label, err, term.Snapshot())
		}
		if err := term.SendKeys(tuitest.Enter); err != nil {
			t.Fatalf("edit %s: %v", label, err)
		}
		if err := term.Type(text); err != nil {
			t.Fatalf("type into %s: %v", label, err)
		}
		if err := term.SendKeys(tuitest.Enter); err != nil {
			t.Fatalf("commit %s: %v", label, err)
		}
	}

	openRow("plugins dirs", "Plugins: dirs")
	typeRow("Add an item", "~/plugins")
	waitConfig(t, term, base, "dirs = [\"~/plugins\"]")
	welcomeShot(t, term, "1-list-editor")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	moveTo := func(label string, key tuitest.Key) {
		t.Helper()
		for range 12 {
			before := term.Screen().Text()
			if selectedSettingsRow(term.Screen(), label) != "" {
				return
			}
			if err := term.SendKeys(key); err != nil {
				t.Fatalf("move to %s: %v", label, err)
			}
			_ = term.WaitFor(func(s tuitest.Screen) bool { return s.Text() != before }, uiTimeout)
		}
		if selectedSettingsRow(term.Screen(), label) == "" {
			t.Fatalf("the row %s never came under the cursor:\n%s", label, term.Snapshot())
		}
	}

	openRow("scroll column presets", "Layout: scroll column presets")
	moveTo("Add an item", tuitest.Down)
	typeRow("Add an item", "75")
	waitConfig(t, term, base, "scroll_column_presets = [33, 50, 55, 67, 90, 100, 75]")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	openRow("agents permissions grants", "Agents: permissions grants")
	downs := []any{tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down}
	if strings.Contains(term.Screen().Text(), "Apply config.toml") {
		downs = append(downs, tuitest.Down)
	}
	if err := term.SendKeys(downs...); err != nil {
		t.Fatalf("move to files: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool { return selectedSettingsRow(s, "files") != "" }, uiTimeout); err != nil {
		t.Fatalf("the grants page has no files toggle where the closed set puts it: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("toggle files: %v", err)
	}
	waitConfig(t, term, base, "grants = [\"read\", \"write\", \"fan\", \"files\"]")
	welcomeShot(t, term, "2-closed-set-list")
	for _, grant := range []string{"files", "fan", "write", "read"} {
		moveTo(grant, tuitest.Up)
		if err := term.SendKeys(tuitest.Enter); err != nil {
			t.Fatalf("toggle %s: %v", grant, err)
		}
		waitConfigLacks(t, term, base, "\""+grant+"\"")
	}
	waitConfig(t, term, base, "grants = []")
	welcomeShot(t, term, "2b-no-grants")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	settingsSearchRow(t, term, "box", "box")
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("open the host: %v", err)
	}
	if err := term.WaitForText("Settings › box", uiTimeout); err != nil {
		t.Fatalf("the host page did not open: %v\n%s", err, term.Snapshot())
	}
	moveTo("Allow", tuitest.Down)
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("open allow: %v", err)
	}
	if err := term.WaitForText("Settings › box › Allow", uiTimeout); err != nil {
		t.Fatalf("the allow page did not open: %v\n%s", err, term.Snapshot())
	}
	moveTo("list", tuitest.Down)
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("toggle list: %v", err)
	}
	waitConfig(t, term, base, "allow = []")
	welcomeShot(t, term, "2c-host-allows-nothing")
	if err := term.SendKeys(tuitest.Esc, tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	openRow("tailscale users", "Tailscale: users")
	typeRow("Add an item", "build = ubuntu")
	waitConfig(t, term, base, "build = \"ubuntu\"")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}

	openRow("links rules", "Links: rules")
	if err := term.WaitFor(func(s tuitest.Screen) bool { return selectedSettingsRow(s, "Add an entry") != "" }, uiTimeout); err != nil {
		t.Fatalf("the rules page has no Add an entry row: %v\n%s", err, term.Snapshot())
	}
	if err := term.SendKeys(tuitest.Enter); err != nil {
		t.Fatalf("add a rule: %v", err)
	}
	typeRow("Regex", "JIRA-[0-9]+")
	if err := term.SendKeys(tuitest.Down); err != nil {
		t.Fatalf("move to url: %v", err)
	}
	typeRow("Url", "https://jira.example/browse/$0")
	waitConfig(t, term, base, "[[links.rules]]")
	waitConfig(t, term, base, "url = \"https://jira.example/browse/$0\"")
	welcomeShot(t, term, "3-table-editor")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("go back: %v", err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "1. JIRA-[0-9]+")
	}, uiTimeout); err != nil {
		t.Fatalf("the rules page does not list the new rule by its regex: %v\n%s", err, term.Snapshot())
	}
}
