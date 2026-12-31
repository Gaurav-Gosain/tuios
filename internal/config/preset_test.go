package config

import (
	"slices"
	"strings"
	"testing"
)

func presetConfig(t *testing.T, preset, body string) *UserConfig {
	t.Helper()
	cfg, err := ParseUserConfig([]byte("[keybindings]\npreset = \"" + preset + "\"\n" + body))
	if err != nil {
		t.Fatalf("preset %s: %v", preset, err)
	}
	return cfg
}

// TestEveryPresetLoadsCleanly loads each preset on a Linux and a macOS host
// and requires no clash in any scope and no key that is ambiguous on the
// wire. The tuios row is the positive half: the defaults pass the same check.
//
// Negative control: binding new_window to "c" in the tmux preset (the
// key new_workspace has) fails it with a collision.
func TestEveryPresetLoadsCleanly(t *testing.T) {
	for _, mac := range []bool{false, true} {
		restore := ForceMacOSHost(mac)
		for _, name := range Presets() {
			cfg := presetConfig(t, name, "")
			r := NewKeybindRegistry(cfg)
			for _, c := range r.Collisions() {
				t.Errorf("preset %s (mac %v): %s runs %s and hides %v", name, mac, c.Press, c.Winner, c.Losers)
			}
			for _, b := range r.Bindings() {
				if b.Key == "alt+[" || b.Key == "alt+]" {
					t.Errorf("preset %s (mac %v): %s [%s] is on %s, which a terminal sends as the start of an escape sequence",
						name, mac, b.Action, b.Section, b.Key)
				}
			}
		}
		restore()
	}
}

// TestTheUserWinsOverThePreset: under the tmux preset, an action the user
// binds keeps the user's keys, and a key the user gives to another action
// keeps that action. The preset's own action for the key goes without it.
//
// Negative control: filling prefix_mode with fillMapDefaults (no yield) under
// a preset gives p to both actions, and the registry runs prefix_prev_window
// for p only by name order.
func TestTheUserWinsOverThePreset(t *testing.T) {
	cfg := presetConfig(t, "tmux", "[keybindings.prefix_mode]\nprefix_prev_window = [\"p\"]\nnew_workspace = [\"N\"]\n")
	r := NewKeybindRegistry(cfg)
	if got := r.Action(TablePrefixMode, "p"); got != "prefix_prev_window" {
		t.Errorf("p runs %q, want the user's prefix_prev_window", got)
	}
	if keys := cfg.Keybindings.PrefixMode["prev_workspace"]; slices.Contains(keys, "p") {
		t.Errorf("prev_workspace still holds p: %v", keys)
	}
	if got := r.Action(TablePrefixMode, "N"); got != "new_workspace" {
		t.Errorf("N runs %q, want the user's new_workspace", got)
	}
	if got := r.Action(TablePrefixMode, "c"); got == "new_workspace" {
		t.Error("new_workspace kept the preset's c beside the user's N")
	}
	if got := r.Action(TablePrefixMode, "n"); got != "next_workspace" {
		t.Errorf("n runs %q, want the preset's next_workspace", got)
	}
	if cfg.Keybindings.LeaderKey != "ctrl+b" {
		t.Errorf("leader is %q, want the preset's ctrl+b", cfg.Keybindings.LeaderKey)
	}
	want := YieldedDefault{Section: "prefix_mode", Action: "prev_workspace", Key: "p", TakenBy: "prefix_prev_window", Preset: "tmux"}
	if rep := r.Report(PaneFacts{}); !slices.Contains(rep.Yielded, want) {
		t.Errorf("the doctor report does not name the preset key the user took: %+v", rep.Yielded)
	}

	old := presetConfig(t, "tmux", "[keybindings.prefix_mode]\nprefix_new_window = [\"c\"]\nprefix_next_window = [\"n\", \"tab\"]\n")
	r = NewKeybindRegistry(old)
	for key, want := range map[string]string{"c": "new_workspace", "n": "next_workspace", "o": "prefix_next_window"} {
		if got := r.Action(TablePrefixMode, key); got != want {
			t.Errorf("full old config: %s runs %q, want %q", key, got, want)
		}
	}

	oldFile := "[keybindings.prefix_mode]\nprefix_new_window = [\"c\"]\n"
	for _, tc := range []struct{ leader, body, want string }{
		{"ctrl+b", oldFile, "ctrl+a"},
		{"ctrl+x", oldFile, "ctrl+x"},
		{"ctrl+b", "", "ctrl+b"},
		{"ctrl+x", "", "ctrl+x"},
	} {
		body := "leader_key = \"" + tc.leader + "\"\n" + tc.body
		if got := presetConfig(t, "screen", body).Keybindings.LeaderKey; got != tc.want {
			t.Errorf("screen with leader_key = %q (old file %v): leader is %q, want %q", tc.leader, tc.body != "", got, tc.want)
		}
	}
}

// TestEveryDisplacedFeatureMoves: a tuios action a preset takes the key of is
// still reachable, in the tuios menu or on another key after the leader.
//
// Negative control: dropping prefix_minimize from the tmux preset's
// [tuios_prefix] fails it for prefix_minimize.
func TestEveryDisplacedFeatureMoves(t *testing.T) {
	tuios := NewKeybindRegistry(DefaultConfig())
	for _, name := range Presets()[1:] {
		cfg := presetConfig(t, name, "")
		for action, keys := range DefaultConfig().Keybindings.PrefixMode {
			if len(keys) == 0 || tuios.Action(TablePrefixMode, keys[0]) != action {
				continue
			}
			reachable := len(cfg.Keybindings.PrefixMode[action]) > 0 || len(cfg.Keybindings.TuiosPrefix[action]) > 0
			if !reachable {
				t.Errorf("preset %s: %s (tuios key %s) has no key after the leader and none in the tuios menu", name, action, strings.Join(keys, ", "))
			}
		}
	}
}

// TestAnUnknownPresetKeepsTheTuiosKeys: a misspelt preset is reported, and the
// keys stay the tuios ones rather than half of a preset.
func TestAnUnknownPresetKeepsTheTuiosKeys(t *testing.T) {
	cfg := presetConfig(t, "tmx", "")
	if got := NewKeybindRegistry(cfg).Action(TablePrefixMode, "c"); got != "new_window" {
		t.Errorf("c runs %q under an unknown preset, want the tuios new_window", got)
	}
	warned := false
	for _, w := range ValidateConfig(cfg).Warnings {
		warned = warned || w.Key == "preset"
	}
	if !warned {
		t.Error("an unknown preset raised no warning")
	}
}

// TestEveryPresetLeaderReachesTheGuestReport: the leader a preset sets is the
// one the report of swallowed keys names, and the export the GUI reads. Under
// screen ctrl+a is withheld from the pane and ctrl+b reaches it.
//
// Negative control: leaving leader_key empty after the fill (no preset
// leader written) makes the screen row report ctrl+b.
func TestEveryPresetLeaderReachesTheGuestReport(t *testing.T) {
	for _, name := range Presets() {
		cfg := presetConfig(t, name, "")
		want := DefaultKeybindingsFor(name).LeaderKey
		var leader string
		for _, s := range NewKeybindRegistry(cfg).TerminalModeSwallowed() {
			if s.Action == "leader" {
				leader = s.Key
			}
		}
		if leader != want {
			t.Errorf("preset %s: the swallowed-keys report names leader %q, want %q", name, leader, want)
		}
	}
	if DefaultKeybindingsFor("screen").LeaderKey != "ctrl+a" {
		t.Error("ASSERTION: the screen preset's leader is not ctrl+a, so this proves nothing about a preset leader")
	}
}

// TestScreenLeaderTwiceGoesBack: screen's C-a C-a is last_workspace, and a
// leader_twice the user writes wins over it.
func TestScreenLeaderTwiceGoesBack(t *testing.T) {
	if !NewKeybindRegistry(presetConfig(t, "screen", "")).LeaderTwiceGoesBack() {
		t.Error("under screen, the leader twice does not go back to the last workspace")
	}
	if NewKeybindRegistry(presetConfig(t, "screen", "leader_twice = \"send\"\n")).LeaderTwiceGoesBack() {
		t.Error("leader_twice = send in config.toml lost to the screen preset")
	}
	if NewKeybindRegistry(presetConfig(t, "tmux", "")).LeaderTwiceGoesBack() {
		t.Error("under tmux, the leader twice goes back instead of sending ctrl+b")
	}
}

func TestMacAltWarningsExcludePresetBindings(t *testing.T) {
	defer ForceMacOSHost(true)()
	cfg := presetConfig(t, "tmux", "")
	cfg.Keybindings.PrefixMode["resize_pane_left_5"] = append(cfg.Keybindings.PrefixMode["resize_pane_left_5"], "alt+f9")
	var keys []string
	for _, warning := range ValidateConfig(cfg).Warnings {
		if warning.Field == "prefix_mode" && strings.HasPrefix(warning.Key, "alt+") {
			keys = append(keys, warning.Key)
		}
	}
	if !slices.Equal(keys, []string{"alt+f9"}) {
		t.Errorf("got warnings for %v, want only the added key alt+f9", keys)
	}
}

func TestCopyModeYieldsOnlyToUserBindings(t *testing.T) {
	defaults := DefaultKeybindingsFor(PresetTuios).CopyMode
	keys := map[string][]string{}
	if yielded := fillCopyModeDefaults(keys, defaults); len(yielded) != 0 {
		t.Fatalf("empty table displaced keys %v", yielded)
	}
	for action, want := range defaults {
		if got, ok := keys[action]; !ok || !slices.Equal(got, want) {
			t.Fatalf("%s keys %v, want %v", action, got, want)
		}
	}
	keys = map[string][]string{ActionCopyModeLeft: {"v"}}
	yielded := fillCopyModeDefaults(keys, defaults)
	if len(yielded) != 1 || yielded[0].Action != ActionCopyModeSelect || len(keys[ActionCopyModeSelect]) != 0 {
		t.Fatalf("custom v did not displace the select key: %v", yielded)
	}
}

func TestI3TerminalPreset(t *testing.T) {
	r := NewKeybindRegistry(presetConfig(t, "i3", ""))
	base := NewKeybindRegistry(DefaultConfig())
	for key, action := range map[string]string{"super+enter": "new_window", "super+left": "terminal_focus_left", "super+9": "switch_workspace_9", "shift+super+4": "send_to_workspace_4", "super+v": "split_horizontal", "shift+super+v": "terminal_paste_host", "super+f": "toggle_zoom", "shift+super+down": "swap_down"} {
		if got := r.Action(TableTerminalMode, key); got != action {
			t.Errorf("%s got %q want %q", key, got, action)
		}
	}
	if base.Action(TableTerminalMode, "super+enter") != "" || base.Action(TableTerminalMode, "super+v") != "terminal_paste_host" {
		t.Fatal("changed default keys")
	}
	cfg := presetConfig(t, "i3", "[keybindings.terminal_mode]\ntoggle_zoom = [\"super+z\"]\n")
	if NewKeybindRegistry(cfg).Action(TableTerminalMode, "super+z") != "toggle_zoom" {
		t.Fatal("lost user override")
	}
	sheet, err := PresetCheatSheet("i3")
	if err != nil || !slices.ContainsFunc(sheet.Same, func(l CheatSheetLine) bool { return l.Keys == "super+f" }) {
		t.Fatalf("missing direct key: %v", err)
	}
}

func TestTmuxRestoreKeysFollowTheMenu(t *testing.T) {
	cfg := presetConfig(t, "tmux", "leader_key = \"ctrl+a\"\nwindow_mode = false\n")
	check := func(want string) {
		t.Helper()
		got := PressesByAction(NewKeybindRegistry(cfg))["restore_all"]
		if !slices.Contains(got, want) || slices.Contains(got, "ctrl+a m M") {
			t.Errorf("restore_all keys = %v, want %q without the mark key", got, want)
		}
	}
	check("ctrl+a ctrl+t m M")
	cfg.Keybindings.PrefixMode["prefix_tuios"] = []string{"f8"}
	cfg.Keybindings.TuiosPrefix["prefix_minimize"] = []string{"f9"}
	check("ctrl+a f8 f9 M")
	cfg.Keybindings.PrefixMode["prefix_minimize"] = []string{"f7"}
	check("ctrl+a f7 M")
}
