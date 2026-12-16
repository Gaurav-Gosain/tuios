package settings

import (
	"encoding/json"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/menu"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	tt "github.com/Gaurav-Gosain/tuios/internal/theme"
)

type rig struct {
	mu    sync.Mutex
	tt    *ui.Tester
	w     *Window
	set   *ui.Signal[settings.Settings]
	saved []settings.Settings
	conf  *config.UserConfig
	ran   [][]string
	posts chan func()
}

func setup(t *testing.T, page string) *rig {
	t.Helper()
	r := &rig{set: ui.NewSignalFunc(settings.Default(), func(a, b settings.Settings) bool { return reflect.DeepEqual(a, b) }), conf: config.DefaultConfig()}
	posts := make(chan func(), 64)
	r.w = New(Deps{
		Settings: r.set,
		Save: func(v settings.Settings) error {
			r.mu.Lock()
			defer r.mu.Unlock()
			r.saved = append(r.saved, v)
			return nil
		},
		Service:    func() string { return "Running" },
		Reveal:     func(string) {},
		Open:       func(string) error { return nil },
		AtLogin:    func() bool { return false },
		SetAtLogin: func(bool) error { return nil },
		LoadConfig: func() (*config.UserConfig, error) {
			b, err := json.Marshal(r.conf)
			if err != nil {
				return nil, err
			}
			var c config.UserConfig
			return &c, json.Unmarshal(b, &c)
		},
		SaveConfig: func(c *config.UserConfig) error { r.conf = c; return nil },
		Skills: func() []Skill {
			return []Skill{{Agent: "claude-code", Name: "Claude Code", Dir: "/x", State: "missing"}}
		},
		Machines: func() []Machine { return []Machine{{Name: "box", Addr: "me@box", Status: "up"}} },
		Run:      func(args ...string) error { r.ran = append(r.ran, args); return nil },
	})
	r.w.SaveDelay = 0
	r.w.Page.Set(page)
	r.posts = posts
	r.tt = ui.NewTester(func() {
		theme.Apply()
		menu.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		r.w.View()
		r.w.post = func(fn func()) { posts <- fn }
	}, 1000, 1500)
	t.Cleanup(r.tt.Close)
	t.Cleanup(func() {
		if w := r.tt.OwnedWrites(); len(w) > 0 {
			t.Errorf("writes in owned scopes: %v", w)
		}
	})
	r.tt.Frame()
	r.drain()
	return r
}

func (r *rig) drain() {
	for range 50 {
		select {
		case fn := <-r.posts:
			fn()
			continue
		case <-time.After(30 * time.Millisecond):
		}
		break
	}
	r.tt.Frame()
}

func (r *rig) click(t *testing.T, label string) {
	t.Helper()
	if err := r.tt.Click(label); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
}

func (r *rig) on(t *testing.T, name string) bool {
	t.Helper()
	for _, a := range r.tt.AccessAll() {
		if a.Name == name && (a.Role == ui.RoleSwitch || a.Role == ui.RoleRadio) {
			return a.Checked || a.Selected
		}
	}
	t.Fatalf("no switch or radio named %q", name)
	return false
}

func (r *rig) last(t *testing.T) settings.Settings {
	t.Helper()
	if len(r.saved) == 0 {
		t.Fatal("nothing saved")
	}
	return r.saved[len(r.saved)-1]
}

func TestASwitchSavesAndFollowsTheFile(t *testing.T) {
	r := setup(t, "general")
	label := locales.SetFocusFollowsMouse()
	r.click(t, label)
	if !r.set.Peek().FocusFollowsMouse || !r.last(t).FocusFollowsMouse {
		t.Fatalf("FocusFollowsMouse = %v, saved %v; want both on", r.set.Peek().FocusFollowsMouse, r.last(t).FocusFollowsMouse)
	}
	if !r.on(t, label) {
		t.Fatal("the switch is off after a click")
	}
	v := r.set.Peek().Clone()
	v.FocusFollowsMouse = false
	r.set.Set(v)
	r.tt.Frame()
	if r.on(t, label) {
		t.Fatal("the switch does not follow the file")
	}
}

func TestAMenuChoiceSaves(t *testing.T) {
	r := setup(t, "terminal")
	r.click(t, "Right click")
	r.click(t, "Copies, or pastes")
	if got := r.last(t).RightClick; got != "copyOrPaste" {
		t.Fatalf("RightClick = %q, want copyOrPaste", got)
	}
	if !r.tt.HasText("Copies, or pastes") {
		t.Fatal("the button does not show the choice")
	}
}

func TestASegmentSaves(t *testing.T) {
	r := setup(t, "terminal")
	r.click(t, "Bar")
	if got := r.last(t).Cursor; got != "bar" {
		t.Fatalf("Cursor = %q, want bar", got)
	}
}

func TestSearchFindsRowsOnEveryPage(t *testing.T) {
	r := setup(t, "general")
	if err := r.tt.Focus(locales.SettingsSearchLabel()); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("blink")
	r.tt.Frame()
	if !r.tt.HasText("Blink") {
		t.Fatal("the search does not show the Blink row")
	}
	if r.tt.HasText("Ligatures") {
		t.Fatal("the search shows a row that does not match")
	}
	if got := r.w.navPages(); !reflect.DeepEqual(got, []string{"terminal"}) {
		t.Fatalf("nav pages = %v, want [terminal]", got)
	}
	r.w.Query.Set("zzzz")
	r.tt.Frame()
	if !r.tt.HasText("No results") {
		t.Fatal("no message for a search with no rows")
	}
	r.tt.Key(0, ui.KeyEscape)
	r.tt.Frame()
	if r.w.Query.Peek() != "" {
		t.Fatal("Escape does not clear the search")
	}
}

func TestThemeCardsAndAccent(t *testing.T) {
	r := setup(t, "appearance")
	r.click(t, "Gruvbox Dark")
	if got := r.last(t); got.DarkTheme != "gruvbox_dark" || got.LightTheme != Tuios {
		t.Fatalf("themes = %q/%q, want gruvbox_dark/tuios", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Catppuccin Latte")
	if got := r.last(t); got.LightTheme != "catppuccin_latte" || got.DarkTheme != "gruvbox_dark" {
		t.Fatalf("themes = %q/%q, want gruvbox_dark/catppuccin_latte", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Same as tuios")
	if got := r.last(t); got.LightTheme != Tuios || got.DarkTheme != Tuios {
		t.Fatalf("themes = %q/%q, want tuios for both", got.DarkTheme, got.LightTheme)
	}
	r.click(t, "Teal")
	if got := r.last(t).Accent; got != "teal" {
		t.Fatalf("Accent = %q, want teal", got)
	}
	if !r.on(t, "Teal") {
		t.Fatal("the teal dot is not selected")
	}
}

func TestResetAsksFirstAndKeepsHosts(t *testing.T) {
	r := setup(t, "advanced")
	v := r.set.Peek().Clone()
	v.FontSize, v.Hosts = 20, []settings.Host{{Name: "box", Addr: "ssh://box"}}
	r.set.Set(v)
	r.tt.Frame()
	r.click(t, "Reset…")
	if r.set.Peek().FontSize != 20 {
		t.Fatal("reset ran before the question")
	}
	r.click(t, "Reset")
	got := r.set.Peek()
	if got.FontSize != settings.Default().FontSize || len(got.Hosts) != 1 {
		t.Fatalf("after reset: size %v, hosts %v", got.FontSize, got.Hosts)
	}
}

func TestSavesWaitForTheLastChange(t *testing.T) {
	r := setup(t, "general")
	r.w.SaveDelay = 20 * time.Millisecond
	for _, size := range []float32{14, 15, 16} {
		r.w.update(func(s *settings.Settings) { s.FontSize = size })
	}
	r.mu.Lock()
	early := len(r.saved)
	r.mu.Unlock()
	if early != 0 {
		t.Fatalf("saved %d times before the delay", early)
	}
	time.Sleep(60 * time.Millisecond)
	r.mu.Lock()
	saved := slices.Clone(r.saved)
	r.mu.Unlock()
	if n := len(saved); n != 1 || saved[0].FontSize != 16 {
		t.Fatalf("saved %d times, want once with 16", n)
	}
}

// TestSettingsFrame writes 2x frames of the settings window to
// $GUIOS2_FRAMES.
func TestSettingsFrame(t *testing.T) {
	dir := os.Getenv("GUIOS2_FRAMES")
	if dir == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, page := range []string{"appearance", "terminal", "keys", "machines", "editor"} {
		for _, dark := range []bool{true, false} {
			r := setup(t, page)
			if page == "editor" {
				r.w.Page.Set("appearance")
				v := r.set.Peek().Clone()
				v.DarkTheme, v.LightTheme = "tokyo_night", "catppuccin_latte"
				r.set.Set(v)
				r.w.EditTheme(dark)
			}
			r.tt.Resize(1000, 680)
			r.tt.SetScale(2)
			r.tt.SetDark(dark)
			r.tt.Frame()
			name := "settings-" + page + "-light.png"
			if dark {
				name = "settings-" + page + "-dark.png"
			}
			f, err := os.Create(filepath.Join(dir, name))
			if err != nil {
				t.Fatal(err)
			}
			if err := png.Encode(f, r.tt.Image()); err != nil {
				t.Fatal(err)
			}
			f.Close()
		}
	}
}

func TestKeysShowOneScope(t *testing.T) {
	r := setup(t, "keys")
	r.tt.Frame()
	if !r.tt.HasText("Open the command palette") || r.tt.HasText("Close window") {
		t.Fatal("the page does not show only the global keys")
	}
	if err := r.tt.Click("Global"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if err := r.tt.Click("Window mode"); err != nil {
		t.Fatal(err)
	}
	r.tt.Frame()
	if r.tt.HasText("Open the command palette") || !r.tt.HasText("Close window") {
		t.Fatal("the picker does not show the window mode keys")
	}
}

func TestAKeyIsRecordedAndPutBack(t *testing.T) {
	r := setup(t, "keys")
	var row kbRow
	for _, k := range r.w.kbData().rows {
		if k.section == config.SectionGUI && k.editable && len(k.keys) > 0 {
			row = k
			break
		}
	}
	if row.action == "" {
		t.Fatal("no window shortcut to change")
	}
	r.w.kbScope.Set(row.scope)
	r.w.rec.Set(target{row.scope, row.section, row.action, row.keys[0], false})
	r.tt.Frame()
	if !r.tt.HasText(locales.SetTypeShortcut()) {
		t.Fatal("no recorder shows")
	}
	r.tt.Key(ui.Ctrl|ui.Alt, ui.KeyK)
	r.tt.Frame()
	got := r.conf.Keybindings.GUI[row.action]
	if !slices.Contains(got, config.ModToken+"+alt+k") && !slices.Contains(got, "super+ctrl+alt+k") && !slices.Contains(got, "ctrl+alt+k") {
		t.Fatalf("keys of %s = %v, want the new key", row.action, got)
	}
	if slices.Contains(got, row.keys[0]) {
		t.Fatalf("the old key %q stays: %v", row.keys[0], got)
	}
	r.click(t, "Use the default")
	if got := r.conf.Keybindings.GUI[row.action]; !slices.Equal(got, row.keys) {
		t.Fatalf("after the default: %v, want %v", got, row.keys)
	}
}

func TestAWindowShortcutNeedsAModifier(t *testing.T) {
	if k, ok := spell(config.SectionGUI, 0, ui.KeyK); !ok || k != "" {
		t.Fatalf("a bare K for the window = %q, %v; want none", k, ok)
	}
	if k, _ := spell("normal", ui.Shift, ui.KeyK); k != "K" {
		t.Fatalf("Shift+K in tuios = %q, want K", k)
	}
	if k, _ := spell("normal", ui.Ctrl, ui.KeyB); k != "ctrl+b" {
		t.Fatalf("Ctrl+B in tuios = %q", k)
	}
}

func TestTuiosSettingsGoToTheConfig(t *testing.T) {
	r := setup(t, "general")
	r.click(t, locales.SetKeepHistory())
	if p := r.conf.Daemon.PersistScrollback; p == nil || *p {
		t.Fatalf("persist_scrollback = %v, want false", p)
	}
	r.w.Page.Set("agents")
	r.tt.Frame()
	r.click(t, locales.SetApprovalsRow())
	if !slices.Contains(r.conf.Agents.Approvals.Enabled, "claude-code") {
		t.Fatalf("approvals = %v", r.conf.Agents.Approvals.Enabled)
	}
	if !r.tt.HasText("Claude Code") {
		t.Fatal("the integrations are missing")
	}
}

func TestEnvironmentAddAndRemove(t *testing.T) {
	r := setup(t, "shell")
	if err := r.tt.Focus("NAME=value"); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("FOO=bar")
	r.tt.Key(0, ui.KeyEnter)
	r.tt.Frame()
	if got := r.last(t).Env; !slices.Equal(got, []string{"FOO=bar"}) {
		t.Fatalf("env = %v", got)
	}
	r.click(t, locales.CommonRemove())
	if got := r.last(t).Env; len(got) != 0 {
		t.Fatalf("env after remove = %v", got)
	}
}

func TestAdLists(t *testing.T) {
	r := setup(t, "browser")
	if !r.tt.HasText("EasyList") {
		t.Fatal("no lists while ad blocking is on")
	}
	r.click(t, "EasyList")
	if slices.Contains(r.last(t).AdLists, "easylist") {
		t.Fatal("easylist stays on")
	}
	r.click(t, locales.SetBlockAds())
	if r.tt.HasText("EasyList") {
		t.Fatal("lists show while ad blocking is off")
	}
}

func TestMachines(t *testing.T) {
	r := setup(t, "machines")
	if !r.tt.HasText("box") {
		t.Fatal("the machine is missing")
	}
	if err := r.tt.Focus(locales.SetHostAddressPlaceholder()); err != nil {
		t.Fatal(err)
	}
	r.tt.Type("me@devbox.lan")
	r.tt.Key(0, ui.KeyEnter)
	r.drain()
	if len(r.ran) != 1 || !slices.Equal(r.ran[0], []string{"hosts", "add", "devbox", "me@devbox.lan"}) {
		t.Fatalf("ran %v", r.ran)
	}
}

func TestThemeEditorSaves(t *testing.T) {
	dir, err := tt.GetThemesDir()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(filepath.Join(dir, "my_night.json")) })
	r := setup(t, "appearance")
	v := r.set.Peek().Clone()
	v.DarkTheme = "tokyo_night"
	r.set.Set(v)
	r.w.EditTheme(true)
	r.tt.Frame()
	if !r.tt.HasText(locales.ThemeEditBase("Tokyo Night")) {
		t.Fatal("the editor does not show")
	}
	e := r.w.edit
	e.id.Set("my_night")
	e.cols[1].Set(s.RGB(0x10, 0x10, 0x20))
	r.tt.Frame()
	r.w.saveTheme()
	r.tt.Frame()
	if n := e.notice.Peek(); n != "" {
		t.Fatalf("save failed: %s", n)
	}
	if got := r.set.Peek().DarkTheme; got != "my_night" {
		t.Fatalf("dark theme = %q, want my_night", got)
	}
	d, err := tt.DraftOf("my_night")
	if err != nil {
		t.Fatal(err)
	}
	if got := d.Colours[1]; got != "#101020" {
		t.Fatalf("saved background = %q, want #101020", got)
	}
}
