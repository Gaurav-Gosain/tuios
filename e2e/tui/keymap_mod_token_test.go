package tuie2e

import (
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

type keymapRow struct {
	Scope   string   `json:"scope"`
	Section string   `json:"section"`
	Action  string   `json:"action"`
	Keys    []string `json:"keys"`
}

func keymapRows(t *testing.T, base string, env []string) []keymapRow {
	t.Helper()
	out, err := tuiosCLIEnv(t, base, env, "keybinds", "list", "--json")
	if err != nil {
		t.Fatalf("keybinds list --json: %v\n%s", err, out)
	}
	var rows []keymapRow
	if err := json.Unmarshal([]byte(out[strings.Index(out, "["):]), &rows); err != nil {
		t.Fatalf("keybinds list --json is not JSON: %v\n%s", err, out)
	}
	return rows
}

func keymapKeys(rows []keymapRow, scope, action string) []string {
	for _, r := range rows {
		if r.Scope == scope && r.Action == action {
			return r.Keys
		}
	}
	return nil
}

// TestModTokenResolvesPerPlatform is step K1 of the one keymap. A key in
// config.toml may name mod: Cmd on macOS, Ctrl elsewhere. keybinds list shows
// the key the platform resolves, the GUI defaults use the token, and a mod+
// key in window mode runs its action with the platform modifier only.
//
// Negative controls (NEGATIVE_CONTROLS.md):
//   - In ParseModifier, drop the ModToken case. The list then shows the
//     defaults with no mod+ key, the doctor cannot read 35 keys, and this
//     fails at both checks.
//   - In Bindings, show the key as written instead of ResolveMod. The list
//     then shows mod+shift+i, and this fails at the first keys check.
func TestModTokenResolvesPerPlatform(t *testing.T) {
	const cfg = `[keybindings.gui]
gui_inbox = ["mod+shift+i"]

[keybindings.workspaces]
switch_workspace_4 = ["mod+y"]
`
	type want struct {
		platform string
		inbox    string
		palette  string
		split    string
	}
	cases := []want{
		{"darwin", "cmd+shift+i", "cmd+shift+p", "cmd+d"},
		{"linux", "ctrl+shift+i", "ctrl+shift+p", "ctrl+shift+d"},
	}
	for _, c := range cases {
		t.Run(c.platform, func(t *testing.T) {
			if c.platform == "linux" && runtime.GOOS == "darwin" {
				t.Skip("macOS always reads mod as Cmd")
			}
			base := t.TempDir()
			writeConfig(t, base, cfg)
			env := []string{knob("platform=" + c.platform)}
			rows := keymapRows(t, base, env)
			if got := keymapKeys(rows, "gui", "gui_inbox"); !slices.Equal(got, []string{c.inbox}) {
				t.Errorf("gui_inbox shows %v, want [%s]", got, c.inbox)
			}
			if got := keymapKeys(rows, "gui", "command_palette"); len(got) == 0 || got[0] != c.palette {
				t.Errorf("the default command_palette shows %v, want %s first", got, c.palette)
			}
			if got := keymapKeys(rows, "gui", "split_vertical"); !slices.Equal(got, []string{c.split}) {
				t.Errorf("the default split_vertical shows %v, want [%s]", got, c.split)
			}

			out, err := tuiosCLIEnv(t, base, env, "keybinds", "doctor", "--json")
			if err != nil {
				t.Fatalf("keybinds doctor --json: %v\n%s", err, out)
			}
			var rep struct {
				KeyProblems []json.RawMessage `json:"key_problems"`
			}
			if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &rep); err != nil {
				t.Fatalf("keybinds doctor --json is not JSON: %v\n%s", err, out)
			}
			if len(rep.KeyProblems) != 0 {
				t.Fatalf("the doctor cannot read %d keys, want 0:\n%s", len(rep.KeyProblems), out)
			}
		})
	}
}

// TestModKeyRunsInWindowMode binds switch_workspace_4 to mod+y. On Linux
// Ctrl+Y switches. Under platform=darwin Cmd+Y switches and Ctrl+Y does not.
//
// Negative control: in ParseModifier, resolve ModToken to ctrl on every
// platform. The darwin half then switches on Ctrl+Y, and this fails at its
// wantWorkspace check.
func TestModKeyRunsInWindowMode(t *testing.T) {
	const cfg = "[keybindings.workspaces]\nswitch_workspace_4 = [\"mod+y\"]\n"
	const cmdY = "\x1b[121;9u"

	t.Run("linux", func(t *testing.T) {
		if runtime.GOOS == "darwin" {
			t.Skip("macOS always reads mod as Cmd")
		}
		base := t.TempDir()
		const session = "e2e-mod-linux"
		writeConfig(t, base, cfg)
		term := startIn(t, base, startOpts{cols: 120, rows: 40, args: []string{"new", session}})
		waitBoot(t, term)
		openPaneOnTheSplash(t, term, base)
		if out, err := tuiosCLI(t, base, "new-window", "-s", session, "--workspace", "4", "--no-focus"); err != nil {
			t.Fatalf("a pane on workspace 4: %v\n%s", err, out)
		}
		if err := term.SendKeys(tuitest.Ctrl('y')); err != nil {
			t.Fatalf("send Ctrl+Y: %v", err)
		}
		waitWorkspace(t, base, session, 4)
		saveFrame(t, term, "mod-token-linux-ctrl-y")
	})

	t.Run("darwin", func(t *testing.T) {
		base := t.TempDir()
		const session = "e2e-mod-darwin"
		term := macSession(t, base, session, cfg)
		if err := term.SendKeys(tuitest.Ctrl('y')); err != nil {
			t.Fatalf("send Ctrl+Y: %v", err)
		}
		if err := term.WaitStable(uiTimeout); err != nil {
			t.Fatalf("the frame never settled: %v\n%s", err, term.Snapshot())
		}
		if ws := currentWorkspace(t, base, session); ws != 1 {
			t.Fatalf("Ctrl+Y switched to workspace %d under platform=darwin, where mod is Cmd\n%s", ws, term.Snapshot())
		}
		press(t, term, "Cmd+Y (kitty)", cmdY)
		waitWorkspace(t, base, session, 4)
		saveFrame(t, term, "mod-token-darwin-cmd-y")
	})
}

type reservedRow struct {
	Action   string `json:"action"`
	Press    string `json:"press"`
	Platform string `json:"platform"`
	Reason   string `json:"reason"`
}

type stealRow struct {
	Action string `json:"action"`
	Press  string `json:"press"`
}

func doctorReport(t *testing.T, base string, env []string) (reserved []reservedRow, steals []stealRow, text string) {
	t.Helper()
	out, err := tuiosCLIEnv(t, base, env, "keybinds", "doctor", "--json")
	if err != nil {
		t.Fatalf("keybinds doctor --json: %v\n%s", err, out)
	}
	var rep struct {
		Reserved []reservedRow `json:"os_reserved"`
		Steals   []stealRow    `json:"gui_steals"`
	}
	if err := json.Unmarshal([]byte(out[strings.Index(out, "{"):]), &rep); err != nil {
		t.Fatalf("keybinds doctor --json is not JSON: %v\n%s", err, out)
	}
	text, err = tuiosCLIEnv(t, base, env, "keybinds", "doctor")
	if err != nil {
		t.Fatalf("keybinds doctor: %v\n%s", err, text)
	}
	return rep.Reserved, rep.Steals, text
}

func reservedFor(rows []reservedRow, action string) (reservedRow, bool) {
	for _, r := range rows {
		if r.Action == action {
			return r, true
		}
	}
	return reservedRow{}, false
}

// TestDoctorNamesKeysTheSystemKeeps is step K1's conflict rules 2 and 3. A
// binding on a key the operating system takes first loads, and the doctor
// says why it never runs. A [keybindings.gui] key on Ctrl and a letter takes
// the key from the program in the pane, off macOS.
//
// Negative controls (NEGATIVE_CONTROLS.md):
//   - The darwin half: cmd+q is the key of gui_quit itself, so it is not
//     reported. Drop the Owner check in reservedOrOwned and this fails there.
//   - The gnome half runs again with XDG_CURRENT_DESKTOP=Hyprland and must
//     report nothing for super+f.
//   - Make GUISteals return nil and the gui steals half fails.
func TestDoctorNamesKeysTheSystemKeeps(t *testing.T) {
	t.Run("darwin", func(t *testing.T) {
		base := t.TempDir()
		writeConfig(t, base, "[keybindings.gui]\ngui_find = [\"cmd+h\"]\ngui_copy_mode = [\"ctrl+x\"]\n")
		reserved, steals, text := doctorReport(t, base, []string{knob("platform=darwin")})
		r, ok := reservedFor(reserved, "gui_find")
		if !ok || r.Press != "cmd+h" || r.Platform != "darwin" || !strings.Contains(r.Reason, "hides the app") {
			t.Fatalf("the doctor does not say macOS keeps cmd+h for gui_find: %+v\n%s", reserved, text)
		}
		if _, ok := reservedFor(reserved, "gui_quit"); ok {
			t.Errorf("the doctor reports cmd+q on gui_quit, the action macOS gives it to:\n%s", text)
		}
		if len(steals) != 0 {
			t.Errorf("the doctor reports GUI keys the pane loses on macOS: %+v", steals)
		}
		if !strings.Contains(text, "KEYS THE SYSTEM KEEPS") || !strings.Contains(text, "keys the system keeps") {
			t.Errorf("the text report has no section for keys the system keeps:\n%s", text)
		}
		saveText(t, "doctor-reserved-darwin", text)
	})

	t.Run("gnome", func(t *testing.T) {
		if runtime.GOOS == "darwin" {
			t.Skip("GNOME keys apply on Linux")
		}
		base := t.TempDir()
		writeConfig(t, base, "[keybindings.gui]\ngui_find = [\"super+f\"]\ngui_copy_mode = [\"ctrl+x\"]\n")
		env := []string{knob("platform=linux"), "XDG_CURRENT_DESKTOP=ubuntu:GNOME"}
		reserved, steals, text := doctorReport(t, base, env)
		if r, ok := reservedFor(reserved, "gui_find"); !ok || r.Platform != "gnome" {
			t.Fatalf("the doctor does not say GNOME keeps super+f: %+v\n%s", reserved, text)
		}
		if len(steals) != 1 || steals[0].Action != "gui_copy_mode" || steals[0].Press != "ctrl+x" {
			t.Fatalf("the doctor does not say gui_copy_mode on ctrl+x takes the key from the pane: %+v\n%s", steals, text)
		}
		if !strings.Contains(text, "GUI KEYS THE PANE LOSES") {
			t.Errorf("the text report has no section for GUI keys the pane loses:\n%s", text)
		}
		saveText(t, "doctor-reserved-gnome", text)

		reserved, _, text = doctorReport(t, base, []string{knob("platform=linux"), "XDG_CURRENT_DESKTOP=Hyprland"})
		if _, ok := reservedFor(reserved, "gui_find"); ok {
			t.Errorf("the doctor reports super+f off GNOME:\n%s", text)
		}
	})

	t.Run("defaults", func(t *testing.T) {
		if runtime.GOOS == "darwin" {
			t.Skip("the Linux defaults apply on Linux")
		}
		base := t.TempDir()
		writeConfig(t, base, "")
		reserved, steals, text := doctorReport(t, base, []string{knob("platform=linux"), "XDG_CURRENT_DESKTOP=GNOME"})
		if len(steals) != 0 {
			t.Errorf("the default GUI keys take keys from the pane: %+v\n%s", steals, text)
		}
		for _, r := range reserved {
			if r.Action != "terminal_paste_host" {
				t.Errorf("a default key is one GNOME keeps: %+v", r)
			}
		}
	})
}
