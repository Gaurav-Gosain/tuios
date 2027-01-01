//go:build linux || darwin

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/keys"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	setwin "github.com/Gaurav-Gosain/tuios/cmd/guios2/settings"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type parityRow struct {
	id, start, via, want string
	effect               func() bool
}
type parityRig struct {
	*app
	t                         *testing.T
	tt                        *ui.Tester
	desk                      desktop.Fake
	vc                        *session.VerbClient
	cl                        *client.Client
	hub, far, home, dir, page string
	quit                      bool
	config                    func(*config.UserConfig)
	prefs                     *prefs.Prefs
}

func (p *parityRig) userConfig() *config.UserConfig {
	cfg := config.DefaultConfig()
	if p.config != nil {
		p.config(cfg)
	}
	return cfg
}

func parityPowerStub(t *testing.T) {
	t.Helper()
	bin := t.TempDir()
	stub := filepath.Join(bin, "systemd-inhibit")
	if err := os.WriteFile(stub, []byte("#!/bin/sh\ncase \"$*\" in *'/cat') exec /bin/cat ;; *) exit 0 ;; esac\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
}

func paritySetup(t *testing.T) *parityRig {
	return parityLink(t, nil)
}

func parityLink(t *testing.T, connect func(*stagePipe) bool) *parityRig {
	t.Helper()
	dir := os.Getenv("GUIOS_CHECK_DIR")
	if dir == "" {
		t.Skip("Set GUIOS_CHECK_DIR to save the parity report.")
	}
	td := os.TempDir()
	if runtime.GOOS == "linux" && ((td != "/var/tmp/g2" && td != "/tmp/g2") || os.Getenv("GOTMPDIR") != td) {
		t.Fatal("Run out/check.sh to use the short socket path.")
	}
	if os.Getenv("DISPLAY") != "" || os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("DBUS_SESSION_BUS_ADDRESS") != "" {
		t.Fatal("Run the audit without a display or desktop bus.")
	}
	registerStageFonts(t)
	rt, err := os.MkdirTemp(td, "g2.")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(rt) })
	hub, far, home := startStageWithLink(t, rt, connect)
	if !strings.HasPrefix(hub, os.TempDir()+"/") {
		t.Fatalf("unexpected daemon socket %s", hub)
	}
	p := &parityRig{t: t, hub: hub, far: far, home: home, dir: dir, vc: dialVC(t, hub)}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	return p
}

func (p *parityRig) mount(dark bool) {
	t := p.t
	cl, err := client.Connect(true)
	if err != nil {
		t.Fatal(err)
	}
	p.cl = cl
	if p.prefs == nil {
		p.prefs = testPrefs()
	}
	a := newApp(appOptions{KeepAwakeSupported: func() bool { return t.Name() == "TestParityPower" || t.Name() == "TestParityViews" }, Prefs: p.prefs, Config: p.userConfig(), LocalName: "Local", Quit: func() { p.quit = true }, SendNotif: func(mygo.NotificationOptions) error { return nil }})
	p.app = a
	a.InstallDesktop(&p.desk)
	if t.Name() == "TestParityViews" {
		p.desk.Menu.Walk(func(sec string, it desktop.MenuItem) {
			t.Logf("MENU\t%s\t%s\t%s", it.ID, sec, it.Title)
		})
	}
	a.ch.prefs = setwin.New(setwin.Deps{Settings: a.pr.Settings, Present: func(w *setwin.Window) { p.page = w.Page.Peek() }})
	tt := ui.NewTesterWith(func() { theme.Apply(); a.View() }, 1152, 744, ui.TesterOptions{Dark: dark})
	if runtime.GOOS == "darwin" {
		tt.SetTitleBar(ui.TitleBar{Left: 78, Height: theme.TopBar})
	}
	p.tt = tt
	t.Cleanup(func() {
		a.Detach()
		tt.Close()
		_ = cl.Close()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
		slot.Register(slot.TML, nil)
	})
	tt.Frame()
	ctx := a.uiCtx
	cl.OnEvent(func(m proto.Message) { ctx.Post(func() { a.st.Event(m) }) })
	a.Attach(ctx, cl, p.hub)
	cl.Go("subscribe", nil, nil)
	cl.WatchHosts(a.hm.Refresh)
	cl.WatchTransfers(a.tm.Refresh)
}

func (p *parityRig) session(name string, panes int) {
	p.t.Helper()
	if _, err := p.vc.Call("new-session", map[string]any{"name": name, "cwd": p.home}); err != nil {
		p.t.Fatal(err)
	}
	for i := 1; i < panes; i++ {
		newDaemonWindow(p.t, p.vc, name, fmt.Sprintf("Task %d", i), p.home, "printf 'Sample line\\nSample line\\nhttps://example.invalid/\\n'; exec cat", 1)
	}
}
func (p *parityRig) selectName(name string, count int) {
	p.t.Helper()
	stageWaitUntil(p.t, p.tt, 8*time.Second, name, func() bool {
		for _, id := range p.st.Sessions.Peek() {
			s := p.st.Session(id)
			if s.Name.Peek() == name && len(s.Panes.Peek()) >= count {
				p.st.Select(id)
				return true
			}
		}
		return false
	})
	p.tt.Frame()
}
func (p *parityRig) current() *store.Session { return p.st.Session(p.st.Selected.Peek()) }
func (p *parityRig) data() proto.Session {
	if s := p.current(); s != nil {
		return s.Data.Peek()
	}
	return proto.Session{}
}
func (p *parityRig) wait(desc string, ok func() bool) {
	p.t.Helper()
	stageWaitUntil(p.t, p.tt, 6*time.Second, desc, ok)
}
func (p *parityRig) focus(id string) {
	s := p.current()
	var next time.Time
	p.wait("focus "+id, func() bool {
		if s.Data.Peek().Focus == id && s.Focus.Peek() == id {
			return true
		}
		if time.Now().After(next) {
			p.st.FocusPane(s.ID, id)
			next = time.Now().Add(600 * time.Millisecond)
		}
		return false
	})
}
func (p *parityRig) shot(name string) {
	p.tt.SetScale(2)
	p.tt.Advance(350 * time.Millisecond)
	saveStagePNG(p.t, p.dir, name+".png", p.tt)
	p.tt.SetScale(1)
}
func (p *parityRig) press(chord string) {
	r := p.router
	pane := p.data().Focus
	if chord == "space" && r.Armed.Peek() {
		r.Text(pane, " ")
		return
	}
	if len(chord) == 1 && r.Armed.Peek() {
		r.Text(pane, chord)
		return
	}
	mods, key, ok := keys.Chord(config.ResolveMod(chord))
	if !ok {
		p.t.Fatalf("unreadable chord %q", chord)
	}
	r.Key(pane, mods, key)
}
func (p *parityRig) trigger(id, via string) string {
	if route, val, ok := strings.Cut(via, " > "); ok {
		how := p.trigger(id, route)
		p.tt.Frame()
		if id == "file_delete_forever" {
			if err := p.tt.Click(val); err != nil {
				p.t.Log(err)
			}
			return how + " then click " + val
		}
		q := p.ch.asker.Shown.Peek()
		if id == "file_create" || id == "file_rename" || (q != nil && q.RunText != nil && p.tt.HasText(q.Title)) {
			p.tt.Key(ui.Cmd, ui.KeyA)
			p.tt.Type(val)
			p.tt.Key(0, ui.KeyEnter)
			if q != nil {
				p.cl.Refresh()
			}
			return how + " then enter " + val
		}
		return how + " (no input field)"
	}
	if via == "" {
		if p.desk.ClickMenuItem(id) {
			it, _ := p.desk.Menu.FindItem(id)
			return "Menu / " + it.Title
		}
		action := config.GUIMenuIDs()[id]
		if action == "" {
			action = id
		}
		aliases := map[string]string{"prefix_help": "toggle_help", "prefix_settings": "open_settings", "prefix_command_palette": "command_palette"}
		if a := aliases[action]; a != "" {
			action = a
		}
		r := p.router.Registry()
		for _, tab := range []struct {
			table config.Table
			path  string
		}{{config.TableGUI, ""}, {config.TablePrefixMode, "ctrl+b "}, {config.TableWorkspacePrefix, "ctrl+b w "}, {config.TableMinimizePrefix, "ctrl+b m "}, {config.TableLayoutPrefix, "ctrl+b L "}, {config.TableWindowPrefix, "ctrl+b t "}} {
			if chords := r.Keys(tab.table, action); len(chords) > 0 {
				via = tab.path + config.ResolveMod(chords[0])
				break
			}
		}
		if via == "" {
			for _, e := range actions.Catalog() {
				if e.ID == id {
					via = "palette"
					break
				}
			}
		}
		if via == "" {
			via = "bind " + action
		}
	}
	if via == "palette" || via == "retry palette" {
		retry := via == "palette"
		pal := p.ch.palette
		title := actions.TitleOf(id)
		for _, e := range actions.Catalog() {
			if e.ID == id {
				title = e.Title
				break
			}
		}
		p.desk.ClickMenuItem("palette.open")
		p.tt.Frame()
		_ = p.tt.Focus("Find a command, a session or a window")
		p.tt.Key(ui.Cmd, ui.KeyA)
		p.tt.Type(title)
		p.tt.Frame()
		for range 10 {
			if pal.Chosen.Peek() == id {
				_ = p.tt.Focus("Find a command, a session or a window")
				p.tt.Key(0, ui.KeyEnter)
				return "Palette / " + title
			}
			prev := pal.Chosen.Peek()
			p.tt.Key(0, ui.KeyDown)
			if pal.Chosen.Peek() == prev {
				break
			}
		}
		p.tt.Key(0, ui.KeyEscape)
		p.tt.Frame()
		if retry {
			return p.trigger(id, "retry palette")
		}
		return "Palette / " + title + " (unselectable)"
	}
	if action, ok := strings.CutPrefix(via, "bind "); ok {
		c := *p.cfg
		c.Keybindings.PrefixMode = map[string][]string{action: {"f12"}}
		p.router.Load(&c)
		p.uiCtx.Post(func() { p.press("ctrl+b"); p.router.Key(p.data().Focus, 0, ui.KeyF12) })
		p.tt.Frame()
		p.router.Load(p.cfg)
		return "ctrl+b F12 bound to " + action
	}
	if label, ok := strings.CutPrefix(via, "click "); ok {
		if err := p.tt.Click(label); err != nil {
			return via + " (absent)"
		}
		return via
	}
	if chord, ok := strings.CutPrefix(via, "view "); ok {
		m, k, ok := keys.Chord(chord)
		if !ok {
			p.t.Fatal(chord)
		}
		p.tt.Key(m, k)
		return via
	}
	p.uiCtx.Post(func() {
		for _, k := range strings.Fields(via) {
			p.press(k)
		}
	})
	p.tt.Frame()
	return via
}
func (p *parityRig) check(row parityRow) bool {
	p.t.Helper()
	return p.perform(row, nil)
}
func (p *parityRig) perform(row parityRow, follow func() string) bool {
	p.t.Helper()
	p.tt.Frame()
	if p.router.Repeating.Peek() {
		p.router.Cancel()
	}
	before := row.effect()
	via := p.trigger(row.id, row.via)
	p.tt.Frame()
	if follow != nil {
		via += follow()
		p.tt.Frame()
	}
	deadline := time.Now().Add(850 * time.Millisecond)
	if follow != nil || row.id == "workspace_prefix_rename" || strings.Contains(row.id, "screenshot") || row.id == "file_send" {
		deadline = time.Now().Add(2 * time.Second)
	}
	if (p.t.Name() == "TestParityOther" && row.id != "pane.restart" && row.id != "toggle_scratch") || p.t.Name() == "TestParityViews" || strings.Contains(via, "(no input field)") || before {
		deadline = time.Now().Add(100 * time.Millisecond)
	}
	if strings.Contains(via, "(unselectable)") || strings.Contains(via, "(absent)") {
		deadline = time.Now()
	}
	tick := time.NewTicker(25 * time.Millisecond)
	defer tick.Stop()
	for !row.effect() && time.Now().Before(deadline) {
		<-tick.C
		p.tt.Frame()
	}
	pass := !before && row.effect()
	result := "miss"
	if before {
		result = "precondition"
	}
	if pass {
		result = "hit"
	}
	if result != "hit" {
		d := p.data()
		p.t.Logf("OBS %s mode=%s workspace=%d displayed=%d other=%d focus=%s layout=%s page=%s", row.id, p.mode.Peek(), d.Workspace, len(d.Panes), len(d.Others), d.Focus, d.LayoutMode, p.page)
	}
	p.t.Logf("CHECK\t%s\t%s\t%s\t%s\t%s", row.id, row.start, via, row.want, result)
	if !pass && os.Getenv("GUIOS_RECORD") != "1" {
		p.t.Errorf("%s from %s via %s: want %s (%s)", row.id, row.start, via, row.want, result)
	}
	return pass
}
func (p *parityRig) reset() {
	p.router.Cancel()
	p.router.Nest.Set(false)
	p.ch.asker.Shown.Set(nil)
	p.ch.start.Help.Set(false)
	p.ch.start.Step.Set(-1)
	p.ch.palette.Open.Set(false)
	p.ch.gotoP.Open.Set(false)
	p.ch.spawn.Open.Set(false)
	p.ch.party.Live.Set(false)
	p.page = ""
	p.openMode("")
	p.tt.Key(0, ui.KeyEscape)
	p.tt.Frame()
}
func (p *parityRig) arrange(op, mode string, ok func() bool) {
	d := p.data()
	p.st.Arrange(proto.ArrangeParams{Session: d.ID, Pane: d.Focus, Op: op, Mode: mode})
	p.wait(op+" "+mode, ok)
}

func TestParityDigits(t *testing.T) {
	p := paritySetup(t)
	for i := 1; i <= 9; i++ {
		p.session("Desk"+strconv.Itoa(i), 1)
	}
	p.mount(true)
	p.wait("nine sessions", func() bool { return len(p.st.Sessions.Peek()) == 9 })
	ids := slices.Clone(p.st.Sessions.Peek())
	for i, id := range ids {
		p.st.Select(ids[(i+1)%len(ids)])
		p.check(parityRow{"switch_session_" + strconv.Itoa(i+1), "Nine sessions, next selected", "palette", fmt.Sprintf("Select session %d", i+1), func() bool { return p.st.Selected.Peek() == id }})
	}
	p.selectName("Desk1", 1)
	s := p.current()
	for _, family := range []string{"workspace.", "switch_workspace_", "workspace_prefix_switch_"} {
		for n := 1; n <= 9; n++ {
			if p.data().Workspace == n {
				p.st.ShowWorkspace(s.ID, n%9+1)
				p.wait("other workspace", func() bool { return p.data().Workspace != n })
			}
			via := ""
			if family == "workspace." {
				via = "palette"
			}
			p.check(parityRow{family + strconv.Itoa(n), "Workspace " + strconv.Itoa(p.data().Workspace), via, fmt.Sprintf("Show workspace %d", n), func() bool { return p.data().Workspace == n }})
		}
	}
	for _, family := range []string{"pane.workspace.", "workspace_prefix_move_", "send_to_workspace_"} {
		for n := 1; n <= 9; n++ {
			from := n%9 + 1
			id := newDaemonWindow(t, p.vc, "Desk1", "Mover", p.home, "exec cat", from)
			p.st.Select(s.ID)
			p.st.ShowWorkspace(s.ID, from)
			p.wait("new mover "+id, func() bool { return p.data().Workspace == from && slices.Contains(s.Panes.Peek(), id) })
			p.focus(id)
			follow := family == "pane.workspace."
			via := ""
			if follow {
				via = "palette"
			}
			shown := from
			if follow {
				shown = n
			}
			p.check(parityRow{family + strconv.Itoa(n), fmt.Sprintf("Focus Mover on %d", from), via, fmt.Sprintf("Move Mover to %d and show %d", n, shown), func() bool {
				d := p.data()
				if follow {
					return d.Workspace == n && d.Focus == id
				}
				return d.Workspace == from && slices.ContainsFunc(d.Others, func(x proto.Pane) bool { return x.ID == id && x.Workspace == n })
			}})
		}
	}
}

func TestParityNumbers(t *testing.T) {
	p := paritySetup(t)
	p.session("Numbers", 10)
	p.mount(true)
	p.selectName("Numbers", 10)
	ids := slices.Clone(p.current().Panes.Peek())
	for i, id := range ids {
		if p.data().Focus == id {
			p.focus(ids[(i+1)%10])
		}
		p.check(parityRow{"prefix_select_" + strconv.Itoa((i+1)%10), "Ten visible panes", "ctrl+b " + strconv.Itoa((i+1)%10), fmt.Sprintf("Focus pane %d", i+1), func() bool { return p.data().Focus == id }})
	}
	for _, menu := range []struct{ name, key string }{{"workspace", "w"}, {"window", "t"}, {"layout", "L"}, {"minimize", "m"}} {
		via := "ctrl+b " + menu.key
		p.check(parityRow{"prefix_" + menu.name, "Ten panes", via, "Show " + menu.name + " keys", func() bool { return p.router.Armed.Peek() && p.router.Menu.Peek() == menu.name }})
		p.check(parityRow{menu.name + "_prefix_cancel", menu.name + " keys open", "esc", "Dismiss the key list", func() bool { return !p.router.Armed.Peek() }})
	}
	for _, id := range []string{"display_panes", "nest", "toggle_multifocus_active", "toggle_multifocus_all", "clear_multifocus"} {
		f := p.data().Focus
		want := map[string]string{"nest": "Pass the leader through", "display_panes": "Arm the pane numbers", "toggle_multifocus_active": "Add the focused pane", "toggle_multifocus_all": "Include all panes", "clear_multifocus": "Clear all panes"}[id]
		p.check(parityRow{id, "Ten panes", "", want, func() bool {
			switch id {
			case "display_panes":
				return p.router.Menu.Peek() == "labels"
			case "nest":
				return p.router.Nest.Peek()
			case "toggle_multifocus_active":
				return p.panes.Multifocused(f)
			case "toggle_multifocus_all":
				return !slices.ContainsFunc(ids, func(id string) bool { return !p.panes.Multifocused(id) })
			default:
				return !slices.ContainsFunc(ids, p.panes.Multifocused)
			}
		}})
		p.router.Cancel()
		p.router.Nest.Set(false)
	}
	for _, id := range []string{"minimize_window", "minimize_prefix_focused", "restore_all", "minimize_prefix_restore_all"} {
		restore := strings.Contains(id, "restore")
		f := p.data().Focus
		if restore && len(p.data().Minimized) == 0 {
			p.arrange("minimize", "", func() bool { return len(p.data().Minimized) > 0 })
		}
		want := "Hide the focused pane"
		if restore {
			p.current().Focus.Set(p.data().Minimized[0].ID)
			want = "Restore all hidden panes"
		}
		p.check(parityRow{id, fmt.Sprintf("%d minimized", len(p.data().Minimized)), "", want, func() bool {
			if restore {
				return len(p.data().Minimized) == 0
			}
			return slices.ContainsFunc(p.data().Minimized, func(x proto.Pane) bool { return x.ID == f })
		}})
	}
	for n := 9; n > 0; n-- {
		for len(p.data().Minimized) < n {
			count := len(p.data().Minimized)
			p.arrange("minimize", "", func() bool {
				d := p.data()
				return len(d.Minimized) > count && !slices.ContainsFunc(d.Minimized, func(x proto.Pane) bool { return slices.Contains(p.current().Panes.Peek(), x.ID) })
			})
		}
		id := p.data().Minimized[n-1].ID
		p.current().Focus.Set(p.data().Minimized[0].ID)
		p.check(parityRow{"minimize_prefix_restore_" + strconv.Itoa(n), fmt.Sprintf("%d minimized", n), "", fmt.Sprintf("Restore minimized pane %d", n), func() bool { return slices.Contains(p.current().Panes.Peek(), id) }})
	}
}
