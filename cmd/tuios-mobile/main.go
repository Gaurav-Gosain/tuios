// Command tuios-mobile is the first tuios app for phones, a spike on MyGo:
// it reaches the tuios daemon on a computer over the tuios host link (SSH),
// lists the sessions and the agents, shows a pane live with a key bar, and
// puts an agent that waits for the person in a notification with Approve,
// Deny and a reply typed in place.
//
//	mygo dev -platform android ./cmd/tuios-mobile
//
// See README.md beside this file.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/agentnotify"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const appVersion = "tuios-mobile-spike"

// started is when the process started, for the cold start figure in the log.
var started = time.Now()

type screen int

const (
	screenConnect screen = iota
	screenHome
	screenPane
)

// settings is what the connect screen keeps between runs.
type settings struct {
	Addr    string `json:"addr"`
	User    string `json:"user"`
	Command string `json:"command"`
	Device  string `json:"device"`
	// Auto connects as the app starts, once a connect worked.
	Auto bool `json:"auto"`
}

type app struct {
	win   *mygo.Window
	theme *ui.Theme
	dir   string
	pal   palette
	conf  settings

	pub    string
	screen screen
	status string

	remote   *Remote
	sessions []SessionRow
	windows  map[string][]session.WindowRow
	open     map[string]bool
	agents   []Agent
	watch    context.CancelFunc

	// panes are the panes open: one on a phone, two side by side on a wide
	// screen. focus is the one the key bar and the input type into.
	panes []*paneView
	focus int
	input string
	// hwKeys is set once a hardware keyboard typed into a pane: the key bar
	// then hides, as that keyboard has the keys it offers.
	hwKeys bool
	// keyText is what the last key typed, to drop the text that may follow it.
	keyText string

	nmu      sync.Mutex
	notified map[string]string // window to the prompt_id shown
	titles   map[string]string // notification to its title
}

func main() {
	log.SetPrefix("tuios-mobile: ")
	a := &app{windows: map[string][]session.WindowRow{}, open: map[string]bool{}, notified: map[string]string{}, titles: map[string]string{}}
	mygo.App.WhenReady(func() {
		log.Printf("ready after %d ms", time.Since(started).Milliseconds())
		a.start()
		a.win = mygo.NewWindow(mygo.WindowOptions{
			Title:   "tuios",
			Width:   420,
			Height:  860,
			Content: ui.View(a.view),
		})
		agentnotify.OnAction(a.onAction)
		go func() {
			ok, err := agentnotify.Allow(context.Background())
			log.Printf("notifications allowed: %v %v", ok, err)
		}()
		if a.conf.Addr != "" && (a.conf.Auto || os.Getenv("TUIOS_MOBILE_CONNECT") == "1") {
			a.connect()
		}
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *app) start() {
	a.pal = loadPalette(envOr("TUIOS_MOBILE_THEME", "tokyonight"))
	// The app is dark whatever the system is: the panes are terminals.
	mygo.Theme.SetSource(mygo.ThemeDark)
	t := ui.DarkTheme()
	t.Background = uiColor(a.pal.bg)
	t.Surface, t.SurfaceHover, t.SurfacePressed = card, ui.Hex("#2f3549"), ui.Hex("#3b4261")
	t.Border = ui.Hex("#3b4261")
	t.Text, t.TextMuted = ink, muted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = accent, ui.Hex("#89b0fa"), ui.Hex("#6a8fe0"), ui.Hex("#16161e")
	t.Warning, t.Success = warn, good
	a.theme = t
	dir, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		dir = os.TempDir()
	}
	a.dir = dir
	_, pub, err := loadKey(dir)
	if err != nil {
		a.status = "Cannot make this phone's key: " + err.Error()
	}
	a.pub = pub
	log.Printf("public key: %s", pub)
	if data, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
		_ = json.Unmarshal(data, &a.conf)
	}
	a.conf.Addr = envOr("TUIOS_MOBILE_ADDR", a.conf.Addr)
	a.conf.User = envOr("TUIOS_MOBILE_USER", a.conf.User)
	a.conf.Command = envOr("TUIOS_MOBILE_COMMAND", a.conf.Command)
	a.conf.Device = envOr("TUIOS_MOBILE_DEVICE", a.conf.Device)
	if a.conf.Device == "" {
		a.conf.Device = "phone"
	}
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// update runs fn on the main thread and draws again.
func (a *app) update(fn func()) {
	if a.win == nil {
		return
	}
	a.win.Update(fn)
}

func (a *app) connect() {
	signer, _, err := loadKey(a.dir)
	if err != nil {
		a.status = err.Error()
		return
	}
	if data, err := json.Marshal(a.conf); err == nil {
		_ = os.WriteFile(filepath.Join(a.dir, "settings.json"), data, 0o600)
	}
	a.status = "Connecting to " + a.conf.Addr
	conf := a.conf
	go func() {
		t, err := newLinkTransport(SSHConfig{
			Addr: conf.Addr, User: conf.User, Command: conf.Command, Device: conf.Device,
			Key: signer, KnownHost: filepath.Join(a.dir, "known_host"),
		})
		if err != nil {
			a.update(func() { a.status = err.Error() })
			return
		}
		r := newRemote(t)
		begin := time.Now()
		sessions, err := r.Sessions()
		if err != nil {
			r.Close()
			a.update(func() { a.status = connectError(conf.Addr, err, t.Detail()) })
			return
		}
		log.Printf("connected in %d ms, %d sessions", time.Since(begin).Milliseconds(), len(sessions))
		if !conf.Auto {
			conf.Auto = true
			if data, err := json.Marshal(conf); err == nil {
				_ = os.WriteFile(filepath.Join(a.dir, "settings.json"), data, 0o600)
			}
		}
		agents, _ := r.Agents()
		ctx, cancel := context.WithCancel(context.Background())
		a.update(func() {
			a.remote, a.sessions, a.agents, a.watch = r, sessions, agents, cancel
			a.status = t.Status()
			a.screen = screenHome
		})
		for _, ag := range agents {
			if ag.State == "needs_input" {
				go a.notice(r, ag.Session, ag.Window, ag.Name)
			}
		}
		r.Watch(ctx, a.onEvent)
	}()
}

// connectError says in one line why a connect failed: the link's own
// words, with the address the person typed in place of the link's name for
// the computer.
func connectError(addr string, err error, detail string) string {
	if ue, ok := errors.AsType[*federation.UnreachableError](err); ok {
		msg := "Could not reach " + addr + ". " + ue.Reason
		if detail != "" {
			msg += " " + detail
		}
		return msg
	}
	return "Could not connect to " + addr + ": " + err.Error()
}

func (a *app) refresh() {
	r := a.remote
	if r == nil {
		return
	}
	go func() {
		sessions, err := r.Sessions()
		agents, _ := r.Agents()
		a.update(func() {
			if err != nil {
				a.status = err.Error()
				return
			}
			a.sessions, a.agents = sessions, agents
			for name := range a.open {
				go a.loadWindows(name)
			}
		})
	}()
}

func (a *app) loadWindows(name string) {
	ws, err := a.remote.Windows(name)
	a.update(func() {
		if err != nil {
			a.status = err.Error()
			return
		}
		a.windows[name] = ws
	})
}

// onEvent hears the daemon's agent events, on the watch goroutine.
func (a *app) onEvent(ev Event) {
	switch ev.Type {
	case "watching":
		log.Printf("watching agent events")
		return
	case "watch-error":
		log.Printf("events: %s", ev.State)
		return
	case session.EventAgentState:
	default:
		return
	}
	log.Printf("agent %s/%s is %s", ev.Session, ev.Window, ev.State)
	if ev.State == "needs_input" {
		go a.notice(a.remote, ev.Session, ev.Window, "")
	} else {
		a.nmu.Lock()
		_, shown := a.notified[ev.Window]
		delete(a.notified, ev.Window)
		a.nmu.Unlock()
		if shown {
			go func() { _ = agentnotify.Cancel(context.Background(), noticeID(ev.Window)) }()
		}
	}
	a.refresh()
}

func noticeID(window string) string { return "agent-" + window }

// notice reads what a blocked agent asks and shows it in a notification.
func (a *app) notice(r *Remote, sess, window, name string) {
	if r == nil {
		return
	}
	var p Prompt
	var err error
	// The prompt may still be drawing when the state changes.
	for range 5 {
		p, err = r.Peek(sess, window)
		if err == nil && p.Found {
			break
		}
		time.Sleep(400 * time.Millisecond)
	}
	if err != nil {
		log.Printf("peek %s: %v", window, err)
		return
	}
	a.nmu.Lock()
	if a.notified[window] == p.PromptID && p.PromptID != "" {
		a.nmu.Unlock()
		return
	}
	a.notified[window] = p.PromptID
	a.nmu.Unlock()
	if name == "" {
		name = p.Name
	}
	if name == "" {
		name = window
	}
	body := p.Message
	if len(p.Lines) > 0 {
		body = strings.Join(trimLines(p.Lines, 6), "\n")
	}
	if body == "" {
		body = "The agent waits for you."
	}
	n := agentnotify.Notice{
		ID:       noticeID(window),
		Title:    name + " in " + sess + " needs you",
		Body:     body,
		Session:  sess,
		Window:   window,
		PromptID: p.PromptID,
		Approve:  slices.Contains(p.Actions, "approve"),
		Deny:     slices.Contains(p.Actions, "deny"),
		Reply:    true,
	}
	a.nmu.Lock()
	a.titles[n.ID] = n.Title
	a.nmu.Unlock()
	err = agentnotify.Post(context.Background(), n)
	log.Printf("notice %s (%s, actions %v): %v", n.ID, p.Kind, p.Actions, err)
}

func trimLines(lines []string, n int) []string {
	var out []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	if len(out) > n {
		out = out[len(out)-n:]
	}
	return out
}

// onAction hears a button or a reply of a notification, on the main thread.
func (a *app) onAction(act agentnotify.Action) {
	log.Printf("action %s on %s/%s", act.Action, act.Session, act.Window)
	r := a.remote
	if r == nil {
		return
	}
	go func() {
		a.nmu.Lock()
		title := a.titles[act.ID]
		a.nmu.Unlock()
		if title == "" {
			title = "Agent in " + act.Session
		}
		title = strings.TrimSuffix(title, " needs you")
		var done string
		var err error
		switch act.Action {
		case "approve", "deny":
			_, err = r.Respond(act.Session, act.Window, act.Action, "", act.PromptID)
			done = map[string]string{"approve": "Approved", "deny": "Denied"}[act.Action]
		case "reply":
			err = a.reply(r, act)
			done = "Sent: " + act.Text
		}
		if err != nil {
			log.Printf("answer %s: %v", act.Action, err)
			done = "Not sent: " + err.Error()
		} else {
			log.Printf("answered %s on %s", act.Action, act.Window)
		}
		_ = agentnotify.Settle(context.Background(), act.ID, title, done)
		a.refresh()
		if act.Action == "reply" && err == nil {
			// Mail does not answer a menu: while the agent still waits, its
			// buttons come back after the person saw the reply go.
			time.Sleep(3 * time.Second)
			a.nmu.Lock()
			delete(a.notified, act.Window)
			a.nmu.Unlock()
			if p, perr := r.Peek(act.Session, act.Window); perr == nil && p.State == "needs_input" {
				a.notice(r, act.Session, act.Window, "")
			}
		}
	}()
}

// reply sends text to an agent: as the answer when its prompt takes text,
// and as mail to the agent otherwise.
func (a *app) reply(r *Remote, act agentnotify.Action) error {
	p, err := r.Peek(act.Session, act.Window)
	if err == nil && p.Found && slices.Contains(p.Actions, "text") {
		_, err = r.Respond(act.Session, act.Window, "text", act.Text, act.PromptID)
		return err
	}
	return r.call("send-agent-message", map[string]any{"session": act.Session, "to": act.Window, "text": act.Text}, nil)
}

// sizeClass is the window's width class, as Android's window size classes
// put it: compact below 600 DIPs (a phone, a folded foldable, a narrow split),
// medium below 840 (a small tablet, an unfolded foldable in portrait, a half
// of a split screen), expanded from 840 (a tablet in landscape, an unfolded
// foldable in landscape, desktop mode).
type sizeClass int

const (
	compact sizeClass = iota
	medium
	expanded
)

func classOf(w float32) sizeClass {
	switch {
	case w < 600:
		return compact
	case w < 840:
		return medium
	}
	return expanded
}

// maxPanes is how many panes a width shows side by side.
func maxPanes(w float32) int {
	if w >= 1200 {
		return 2
	}
	return 1
}

func (a *app) openPane(sess, window, title string) {
	for i, p := range a.panes {
		if p.window == window && p.session == sess {
			a.focus = i
			a.screen = screenPane
			return
		}
	}
	v := newPaneView(sess, window, title, a.pal, func() {
		if a.win != nil {
			a.win.Invalidate()
		}
	})
	limit := 1
	if a.win != nil {
		w, _ := a.win.ContentSize()
		limit = maxPanes(float32(w))
	}
	if len(a.panes) >= limit {
		// The new pane takes the place of the one in focus.
		old := a.panes[a.focus]
		old.close()
		a.panes[a.focus] = v
	} else {
		a.panes = append(a.panes, v)
		a.focus = len(a.panes) - 1
	}
	a.screen = screenPane
	go v.run(a.remote)
}

func (a *app) closePane(v *paneView) {
	v.close()
	a.panes = slices.DeleteFunc(a.panes, func(p *paneView) bool { return p == v })
	a.focus = max(0, min(a.focus, len(a.panes)-1))
	if len(a.panes) == 0 {
		a.screen = screenHome
	}
	a.refresh()
}

func (a *app) focused() *paneView {
	if a.focus < len(a.panes) {
		return a.panes[a.focus]
	}
	return nil
}

func (a *app) view(c *ui.Context) {
	c.SetTheme(a.theme)
	w, _ := c.Size()
	class := classOf(w)
	ui.Column(c).Fill().Background(uiColor(a.pal.bg)).Children(func() {
		switch {
		case a.screen == screenConnect:
			a.connectView(c)
		case class == compact && a.screen == screenPane && a.focused() != nil:
			a.paneScreen(c, a.focused(), true)
			a.inputBar(c)
		case class == compact:
			a.homeView(c)
		default:
			// A list beside the panes: the list keeps to a column, the
			// panes take the rest, side by side when there is room.
			ui.Row(c).Grow(1).Basis(0).AlignItems(ui.Stretch).Children(func() {
				listW := float32(320)
				if class == expanded {
					listW = 360
				}
				ui.Column(c.Key("list")).Width(listW).Shrink(0).Background(card).Children(func() { a.homeView(c) })
				ui.Column(c.Key("panes")).Grow(1).Basis(0).Children(func() {
					if len(a.panes) == 0 {
						ui.Column(c).Fill().Center().Children(func() {
							ui.Text(c, "Choose an agent or a pane.").TextColor(muted)
						})
						return
					}
					ui.Row(c).Grow(1).Basis(0).Gap(6).AlignItems(ui.Stretch).Children(func() {
						for i, v := range a.panes {
							ui.Column(c.Key(v)).Grow(1).Basis(0).Children(func() {
								a.paneScreen(c, v, false)
							})
							_ = i
						}
					})
					a.inputBar(c)
				})
			})
		}
	})
}

var (
	ink    = ui.Hex("#c0caf5")
	muted  = ui.Hex("#7a82a8")
	accent = ui.Hex("#7aa2f7")
	warn   = ui.Hex("#e0af68")
	good   = ui.Hex("#9ece6a")
	card   = ui.Hex("#24283b")
	rowBg  = ui.Hex("#2b3048")
)

func label(c *ui.Context, s string) ui.Element {
	return ui.Text(c, s).FontSize(13).TextColor(muted)
}

func (a *app) connectView(c *ui.Context) {
	ui.Scroll(c).Fill().Children(func() {
		ui.Column(c).Padding(56, 20, 24, 20).Gap(12).Children(func() {
			ui.Text(c, "tuios").FontSize(34).Bold().TextColor(ink)
			ui.Text(c, "Connect to the tuios daemon on a computer.").TextColor(muted)
			label(c, "Address")
			ui.TextInput(c.Key("addr"), &a.conf.Addr).Placeholder("computer.example:22").Keyboard(ui.KeyboardURL).Autocorrect(false).Capitalize(ui.CapitalizeNone)
			label(c, "User")
			ui.TextInput(c.Key("user"), &a.conf.User).Placeholder("me").Autocorrect(false).Capitalize(ui.CapitalizeNone)
			label(c, "tuios on the computer (optional)")
			ui.TextInput(c.Key("cmd"), &a.conf.Command).Placeholder("found on its own").Autocorrect(false).Capitalize(ui.CapitalizeNone)
			if ui.PrimaryButton(c.Key("connect"), "Connect").Disabled(a.conf.Addr == "" || a.conf.User == "").Clicked() {
				a.connect()
			}
			if a.status != "" {
				ui.Text(c, a.status).TextColor(warn).Wrap()
			}
			label(c, "This phone's key. Add it to authorized_keys on the computer, or pair with tuios pair.")
			ui.Text(c, a.pub).Font("monospace").FontSize(11).TextColor(ink).Wrap()
			if ui.Button(c.Key("copy"), "Copy the key").Clicked() {
				mygo.Clipboard.WriteText(a.pub)
			}
		})
	})
}

func stateColor(s string) ui.Color {
	switch s {
	case "needs_input":
		return warn
	case "working":
		return accent
	case "done", "idle":
		return good
	}
	return muted
}

func stateWords(s string) string {
	switch s {
	case "needs_input":
		return "Needs you"
	case "working":
		return "Working"
	case "done":
		return "Done"
	case "idle":
		return "Idle"
	case "", "none":
		return ""
	}
	return strings.ReplaceAll(s, "_", " ")
}

func (a *app) homeView(c *ui.Context) {
	ui.Column(c).Padding(48, 16, 8, 16).Gap(4).Children(func() {
		ui.Row(c).Gap(8).Children(func() {
			ui.Text(c, a.conf.Addr).FontSize(22).Bold().TextColor(ink).Grow(1)
			if ui.Button(c.Key("refresh"), "Refresh").Clicked() {
				a.refresh()
			}
		})
		ui.Text(c, a.status).FontSize(12).TextColor(muted)
	})
	ui.Scroll(c).Grow(1).Basis(0).Children(func() {
		ui.Column(c).Padding(8, 16, 24, 16).Gap(8).Children(func() {
			agents := slices.DeleteFunc(slices.Clone(a.agents), func(ag Agent) bool {
				return ag.Harness == "" && (ag.State == "" || ag.State == "none")
			})
			label(c, fmt.Sprintf("Agents (%d)", len(agents)))
			if len(agents) == 0 {
				ui.Text(c, "No agents run on this computer.").TextColor(muted)
			}
			for _, ag := range agents {
				name := ag.Name
				if name == "" {
					name = ag.Window
				}
				row := ui.Column(c.Key("agent-"+ag.Session+ag.Window)).Padding(10, 12).Gap(2).Radius(10).Background(rowBg).Children(func() {
					ui.Row(c).Gap(8).Children(func() {
						ui.Text(c, name).Bold().TextColor(ink).Grow(1)
						ui.Text(c, stateWords(ag.State)).FontSize(13).TextColor(stateColor(ag.State))
					})
					sub := ag.Session
					if ag.Harness != "" {
						sub += " / " + ag.Harness
					}
					if ag.Message != "" {
						sub += " / " + ag.Message
					}
					ui.Text(c, sub).FontSize(12).TextColor(muted).SingleLine().Ellipsis("...")
				})
				if row.Clicked() {
					a.openPane(ag.Session, ag.Window, name)
				}
			}
			label(c, fmt.Sprintf("Sessions (%d)", len(a.sessions))).Padding(12, 0, 0, 0)
			for _, s := range a.sessions {
				row := ui.Row(c.Key("sess-"+s.ID)).Padding(10, 12).Radius(10).Background(rowBg).Children(func() {
					ui.Text(c, s.Name).Bold().TextColor(ink).Grow(1)
					mark := "Show"
					if a.open[s.Name] {
						mark = "Hide"
					}
					ui.Text(c, mark).FontSize(13).TextColor(accent)
				})
				if row.Clicked() {
					a.open[s.Name] = !a.open[s.Name]
					if a.open[s.Name] {
						go a.loadWindows(s.Name)
					}
				}
				if a.open[s.Name] {
					for _, w := range a.windows[s.Name] {
						title := w.DisplayName
						if title == "" {
							title = w.Title
						}
						if title == "" {
							title = w.ID
						}
						wr := ui.Row(c.Key("win-"+w.ID)).Padding(8, 12, 8, 28).Gap(8).Children(func() {
							ui.Text(c, title).TextColor(ink).Grow(1).SingleLine().Ellipsis("...")
							if stateWords(w.Agent) != "" {
								ui.Text(c, stateWords(w.Agent)).FontSize(12).TextColor(stateColor(w.Agent))
							}
						})
						if wr.Clicked() {
							a.openPane(s.Name, w.ID, title)
						}
					}
				}
			}
		})
	})
}

// keys is the key bar: what a phone's keyboard lacks.
var keys = []struct{ label, seq string }{
	{"Esc", "\x1b"}, {"Tab", "\t"}, {"Ctrl C", "\x03"}, {"Up", "\x1b[A"}, {"Down", "\x1b[B"},
	{"Left", "\x1b[D"}, {"Right", "\x1b[C"}, {"Enter", "\r"}, {"1", "1"}, {"2", "2"}, {"3", "3"},
}

// paneScreen is one pane with its title bar. alone is the phone's layout,
// where Back returns to the list.
func (a *app) paneScreen(c *ui.Context, v *paneView, alone bool) {
	top := float32(8)
	if alone {
		top = 44
	}
	isFocus := a.focused() == v
	ui.Row(c).Padding(top, 12, 8, 12).Gap(8).Children(func() {
		back := "Close"
		if alone {
			back = "Back"
		}
		if ui.Button(c.Key("back"), back).Clicked() {
			a.closePane(v)
		}
		col := muted
		if isFocus || alone {
			col = ink
		}
		ui.Text(c, v.title).Bold().TextColor(col).Grow(1).SingleLine().Ellipsis("...")
	})
	v.mu.Lock()
	msg := v.err
	v.mu.Unlock()
	if msg != "" {
		ui.Text(c, msg).TextColor(warn).PaddingX(12)
	}
	// TextCaret makes the pane take text, from a hardware keyboard and from
	// the system's keyboard as a tap on the pane brings it up.
	term := ui.Box(c.Key("term")).Grow(1).Basis(0).Margin(0, 4).Focusable().TextCaret(ui.Rect{W: 1, H: 16}).Draw(v.draw)
	term.ObserveInput(func(ev ui.InputEvent) { a.terminalInput(v, ev) })
	if term.Clicked() {
		a.focus = slices.Index(a.panes, v)
	}
}

// terminalInput types what a hardware keyboard, or a desktop's, sends to a
// pane in focus: text as it is, and the keys that are not text as the
// sequences a terminal sends.
func (a *app) terminalInput(v *paneView, ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputText:
		if ev.Text == a.keyText && a.keyText != "" {
			// The key typed it already: MyGo on Android sends a hardware
			// key's text to an element only now and then.
			a.keyText = ""
			return
		}
		a.keyText = ""
		if ev.Text != "" && ev.Mods&(ui.Ctrl|ui.Super) == 0 {
			v.send([]byte(ev.Text))
		}
	case ui.InputKeyDown:
		// A soft keyboard commits letters as text; a key of a letter is a
		// hardware keyboard's, which has the keys the key bar offers.
		if ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ && !a.hwKeys {
			a.hwKeys = true
		}
		if seq := keySequence(ev); seq != "" {
			v.send([]byte(seq))
			return
		}
		if s := keyText(ev); s != "" {
			a.keyText = s
			v.send([]byte(s))
		}
	}
}

// keyText is the text of a plain key of a US layout: letters, digits and
// the space bar. Other keys wait for the text the system sends.
func keyText(ev ui.InputEvent) string {
	if ev.Mods&(ui.Ctrl|ui.Alt|ui.Super) != 0 {
		return ""
	}
	switch {
	case ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ:
		r := rune('a' + int(ev.Key-ui.KeyA))
		if ev.Mods&ui.Shift != 0 {
			r -= 'a' - 'A'
		}
		return string(r)
	case ev.Key >= ui.Key0 && ev.Key <= ui.Key9 && ev.Mods&ui.Shift == 0:
		return string(rune('0' + int(ev.Key-ui.Key0)))
	case ev.Key == ui.KeySpace:
		return " "
	}
	return ""
}

func keySequence(ev ui.InputEvent) string {
	if ev.Mods&ui.Ctrl != 0 && ev.Key >= ui.KeyA && ev.Key <= ui.KeyZ {
		return string(rune(1 + int(ev.Key-ui.KeyA)))
	}
	switch ev.Key {
	case ui.KeyEnter:
		return "\r"
	case ui.KeyBackspace:
		return "\x7f"
	case ui.KeyTab:
		if ev.Mods&ui.Shift != 0 {
			return "\x1b[Z"
		}
		return "\t"
	case ui.KeyEscape:
		return "\x1b"
	case ui.KeyUp:
		return "\x1b[A"
	case ui.KeyDown:
		return "\x1b[B"
	case ui.KeyRight:
		return "\x1b[C"
	case ui.KeyLeft:
		return "\x1b[D"
	case ui.KeyHome:
		return "\x1b[H"
	case ui.KeyEnd:
		return "\x1b[F"
	case ui.KeyPageUp:
		return "\x1b[5~"
	case ui.KeyPageDown:
		return "\x1b[6~"
	case ui.KeyDelete:
		return "\x1b[3~"
	}
	return ""
}

// inputBar is the key bar and the line of text for the pane in focus. The
// key bar hides once a hardware keyboard typed: it has those keys.
func (a *app) inputBar(c *ui.Context) {
	v := a.focused()
	if v == nil {
		return
	}
	if !a.hwKeys {
		ui.Scroll(c.Key("keys")).Height(52).Shrink(0).Children(func() {
			ui.Row(c).Gap(6).Padding(6, 8).Children(func() {
				for i, k := range keys {
					if ui.Button(c.Key(i), k.label).Clicked() {
						v.send([]byte(k.seq))
					}
				}
			})
		})
	}
	ui.Row(c).Gap(8).Padding(4, 8, 24, 8).Shrink(0).Children(func() {
		in := ui.TextInput(c.Key("input"), &a.input).Placeholder("Type to " + v.title).Autocorrect(false).Capitalize(ui.CapitalizeNone).ReturnKey(ui.ReturnSend).Grow(1)
		send := ui.PrimaryButton(c.Key("send"), "Send").Clicked()
		if in.Submitted() || send {
			v.send([]byte(a.input + "\r"))
			a.input = ""
		}
	})
}
