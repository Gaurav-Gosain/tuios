// Package keys is the tuios key router of guios2: the leader key, the
// prefix tables and menus of the tuios config, and the which-key card.
//
// The router runs in the key event that reaches it, on the main thread.
// An action runs before the next key or text arrives, so a key typed after
// an action that opens a dialog or moves the focus reaches where the
// action left the focus. Nothing is held back or replayed.
package keys

import (
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

// RepeatWindow is how long a repeating prefix action (as a resize) takes
// its key again without the leader.
const RepeatWindow = config.PrefixRepeatTimeDefault * time.Millisecond

// CardDelay is how long the leader waits before the which-key card shows.
const CardDelay = config.WhichKeyDelayMSDefault * time.Millisecond

// Action is a tuios action a key asked for.
type Action struct {
	// Name is the action's name in the config, as "prefix_split_vertical".
	Name string
	// Pane is the pane that had the focus as the leader came, "" for none.
	Pane string
}

// Options connect the router to the app.
type Options struct {
	// Run runs an action no handler takes (Handle), in the key's event.
	// Nil leaves such keys with no effect.
	Run func(Action)
	// Send sends bytes to a pane, as the leader typed twice.
	Send func(pane string, b []byte)
	// Notify shows a short message to the user.
	Notify func(text string)
	// Supports tells whether Run does an action, for the card to show
	// only the keys that do something. Nil shows the keys of the actions
	// handlers take and those the router runs itself.
	Supports func(action string) bool
	// Now is the clock, for tests. Nil is time.Now.
	Now func() time.Time
}

// Router is the key state of one window.
type Router struct {
	// Armed tells whether the leader came and the router waits for the
	// next key.
	Armed *ui.Signal[bool]
	// Menu is the menu the router reads the next key in: "" for the
	// prefix table, "workspace", "window", "layout", "minimize", "labels",
	// or a declared menu, as "menu:git".
	Menu *ui.Signal[string]
	// Pressed, when not nil, is told each key that comes to a pane.
	Pressed func(key string)
	// Repeating tells whether a repeating action's key may come again.
	Repeating *ui.Signal[bool]
	// Nest tells whether the keys go to the program in the pane, the
	// leader too, until the nest exit key.
	Nest *ui.Signal[bool]

	at *ui.Signal[string]

	opts     Options
	handlers map[string]func(Action)
	cfg      *config.UserConfig
	reg      *config.KeybindRegistry
	leader   string
	literal  []byte
	nestExit string
	whichKey bool
	until    time.Time
	stop     func()
}

// New returns a router over the config. A nil config is the default one.
func New(cfg *config.UserConfig, o Options) *Router {
	if o.Now == nil {
		o.Now = time.Now
	}
	r := &Router{
		Armed:     ui.NewSignal(false),
		Menu:      ui.NewSignal(""),
		Repeating: ui.NewSignal(false),
		Nest:      ui.NewSignal(false),
		at:        ui.NewSignal(""),
		opts:      o,
		handlers:  map[string]func(Action){},
	}
	r.Load(cfg)
	return r
}

// Load reads the keys of a config, as the config file changes.
func (r *Router) Load(cfg *config.UserConfig) {
	if cfg == nil {
		cfg = config.DefaultConfig()
	}
	r.cfg = cfg
	r.reg = config.NewKeybindRegistry(cfg)
	r.leader = normKey(cfg.Keybindings.LeaderKey)
	if r.leader == "" {
		r.leader = "ctrl+b"
	}
	r.literal = keyBytes(r.leader)
	r.whichKey = cfg.Appearance.WhichKeyEnabled == nil || *cfg.Appearance.WhichKeyEnabled
	r.nestExit = normKey(cfg.Keybindings.NestExitKey)
	if r.nestExit == "" {
		r.nestExit = config.DefaultNestExitKey
	}
}

// Handle has fn run the actions names, in the key's event.
func (r *Router) Handle(fn func(Action), names ...string) {
	for _, n := range names {
		r.handlers[n] = fn
	}
}

// Handles reports whether the router runs the action named action: a
// handler, a menu or one of its own.
func (r *Router) Handles(action string) bool {
	if r.opts.Supports != nil {
		return r.opts.Supports(action)
	}
	if to, ok := aliases[action]; ok {
		action = to
	}
	if _, ok := subMenus[action]; ok || r.handlers[action] != nil {
		return true
	}
	if _, ok := config.MenuNameOf(action); ok || r.runsCommand(action) {
		return true
	}
	switch action {
	case "nest", "display_panes", "send_prefix":
		return true
	}
	return false
}

func (r *Router) runsCommand(action string) bool {
	return r.opts.Run != nil && strings.HasPrefix(action, config.CommandActionPrefix)
}

// Leader returns the leader key in the config's words.
func (r *Router) Leader() string { return r.leader }

// Registry returns the keybindings the router reads.
func (r *Router) Registry() *config.KeybindRegistry { return r.reg }

// WhichKey tells whether the config shows the which-key card.
func (r *Router) WhichKey() bool { return r.whichKey }

// Pane returns the pane that had the focus as the leader came.
func (r *Router) Pane() string { return r.at.Peek() }

// ShowLabels arms the numbered pane picker overlay ("labels" menu) for pane.
func (r *Router) ShowLabels(pane string) {
	r.setArmed("labels", pane)
}

// Key takes a key pressed in a pane's terminal (terminal.Options.OnKey)
// and reports whether the router took it. A key that types text while
// the router waits is left to come as text (Text), so that the key's
// letter follows the keyboard layout.
func (r *Router) Key(pane string, mods ui.Modifiers, key ui.Key) bool {
	k, ok := KeyString(mods, key)
	if ok && r.Pressed != nil {
		r.Pressed(k)
	}
	if r.Nest.Peek() {
		if ok && k == r.nestExit {
			r.Nest.Set(false)
			return true
		}
		return false
	}
	if !r.live() {
		if ok && k != r.leader && r.guiKey(pane, k) {
			return true
		}
		if !ok || k != r.leader {
			return false
		}
		r.arm(pane)
		return true
	}
	if TypesText(mods, key) {
		if ok && r.Menu.Peek() == "layout" && r.reg != nil {
			lk := k
			if shiftNum, mapped := shiftedDigits[k]; mapped {
				lk = shiftNum
			}
			if r.reg.Action(config.TableLayoutPrefix, lk) != "" {
				return r.step(lk)
			}
		}
		return false
	}
	if !ok {
		return !r.Repeating.Peek()
	}
	return r.step(k)
}

func (r *Router) guiKey(pane, k string) bool {
	if r.reg == nil {
		return false
	}
	if act := r.reg.Action(config.TableGlobal, k); r.runsCommand(act) {
		r.run(Action{Name: act, Pane: pane})
		return true
	}
	act := r.reg.Action(config.TableGUI, k)
	if act == "" && strings.HasPrefix(k, "ctrl+alt+shift+") {
		act = r.reg.Action(config.TableGUI, "ctrl+shift+alt+"+strings.TrimPrefix(k, "ctrl+alt+shift+"))
	}
	if to, ok := aliases[act]; ok {
		act = to
	}
	if act == "" || r.handlers[act] == nil {
		return false
	}
	r.run(Action{Name: act, Pane: pane})
	return true
}

// Text takes text typed in a pane's terminal (terminal.Options.OnText)
// and reports whether the router took it.
func (r *Router) Text(pane, text string) bool {
	if r.Nest.Peek() {
		return false
	}
	k, ok := typedKey(text)
	if !ok {
		return false
	}
	if !r.live() {
		if k != r.leader {
			return false
		}
		r.arm(pane)
		return true
	}
	return r.step(k)
}

// WindowKey takes a key pressed with no pane focused, as with no pane on
// the stage: the leader arms the router and the keys after it step it, the
// keys that type text too. Card calls it.
func (r *Router) WindowKey(mods ui.Modifiers, key ui.Key) bool {
	k, ok := KeyString(mods, key)
	if !ok || r.Nest.Peek() {
		return false
	}
	if !r.live() {
		if k != r.leader && r.guiKey("", k) {
			return true
		}
		if k != r.leader {
			return false
		}
		r.arm("")
		return true
	}
	return r.step(k)
}

// Do runs the action name on pane, as its key would, for a menu or a
// button. An empty pane is the focused one.
func (r *Router) Do(name, pane string) { r.run(Action{Name: name, Pane: pane}) }

// Cancel stops waiting for a key.
func (r *Router) Cancel() { r.disarm() }

// OpenMenu waits for the next key in a menu the config declares.
func (r *Router) OpenMenu(name string) bool {
	if _, ok := r.cfg.Keybindings.Menu(name); !ok {
		return false
	}
	r.setArmed(config.MenuSectionPrefix+name, r.at.Peek())
	return true
}

func (r *Router) live() bool {
	if !r.Armed.Peek() {
		return false
	}
	if r.Repeating.Peek() && r.opts.Now().After(r.until) {
		r.disarm()
		return false
	}
	return true
}

func (r *Router) arm(pane string) { r.setArmed("", pane) }

func (r *Router) setArmed(menu, pane string) {
	r.cancelTimer()
	r.at.Set(pane)
	r.Menu.Set(menu)
	r.Repeating.Set(false)
	r.Armed.Set(true)
}

func (r *Router) disarm() {
	r.cancelTimer()
	r.Armed.Set(false)
	r.Repeating.Set(false)
	r.Menu.Set("")
}

func (r *Router) cancelTimer() {
	if r.stop != nil {
		r.stop()
		r.stop = nil
	}
}

func (r *Router) startRepeat() {
	r.cancelTimer()
	r.until = r.opts.Now().Add(RepeatWindow)
	r.Repeating.Set(true)
	if c := ui.Current(); c != nil {
		r.stop = c.After(RepeatWindow, func() {
			r.stop = nil
			if r.Repeating.Peek() {
				r.disarm()
			}
		})
	}
}

var subMenus = map[string]string{
	"prefix_workspace": "workspace",
	"prefix_window":    "window",
	"prefix_layout":    "layout",
	"prefix_minimize":  "minimize",
}

var tables = map[string]config.Table{
	"":          config.TablePrefixMode,
	"workspace": config.TableWorkspacePrefix,
	"window":    config.TableWindowPrefix,
	"layout":    config.TableLayoutPrefix,
	"minimize":  config.TableMinimizePrefix,
}

func (r *Router) step(k string) bool {
	menu, pane := r.Menu.Peek(), r.at.Peek()
	var action string
	if t, ok := tables[menu]; ok {
		action = r.reg.Action(t, k)
		if action == "" && menu == "layout" {
			if shiftNum, ok := shiftedDigits[k]; ok {
				action = r.reg.Action(t, shiftNum)
			}
		}
	}
	if menu == "labels" {
		if n, err := strconv.Atoi(k); err == nil && n >= 0 && n <= 9 {
			action = "prefix_select_" + k
		}
	}
	sticky := false
	if declared, ok := strings.CutPrefix(menu, config.MenuSectionPrefix); ok {
		action = r.reg.GetMenuAction(declared, k)
		if mc, ok := r.cfg.Keybindings.Menu(declared); ok {
			sticky = mc.Sticky
		}
	}
	if next, ok := config.MenuNameOf(action); ok {
		if r.OpenMenu(next) {
			return true
		}
		action = ""
	}
	repeats := menu == "" && action != "" && r.reg.PrefixRepeats(action)
	if r.Repeating.Peek() && !repeats {
		r.disarm()
		return false
	}
	leaderAgain := menu == "" && action == "" && k == r.leader
	switch sub, ok := subMenus[action]; {
	case ok:
		r.Menu.Set(sub)
		return true
	case sticky && action != "":
	case repeats:
		r.startRepeat()
	default:
		r.disarm()
	}
	switch {
	case leaderAgain:
		if r.opts.Send != nil && len(r.literal) > 0 {
			r.opts.Send(pane, r.literal)
		}
	case action == "":
		return !sticky || k == "esc" || k == "ctrl+c"
	default:
		r.run(Action{Name: action, Pane: pane})
	}
	return true
}

func (r *Router) run(a Action) {
	if to, ok := aliases[a.Name]; ok {
		a.Name = to
	}
	if name, ok := config.MenuNameOf(a.Name); ok {
		if !r.OpenMenu(name) && r.opts.Notify != nil {
			r.opts.Notify(locales.KeysNoMenu(name))
		}
		return
	}
	switch {
	case notInGuios[a.Name]:
		if r.opts.Notify != nil {
			r.opts.Notify(locales.KeysNotInGuios())
		}
		return
	case a.Name == "nest":
		r.Nest.Set(true)
		if r.opts.Notify != nil {
			r.opts.Notify(locales.KeysNest(Label(r.leader), Label(r.nestExit)))
		}
		return
	case a.Name == "display_panes":
		r.setArmed("labels", a.Pane)
		return
	case a.Name == "send_prefix":
		if r.opts.Send != nil && len(r.literal) > 0 {
			r.opts.Send(a.Pane, r.literal)
		}
		return
	case strings.HasSuffix(a.Name, "_prefix_cancel") || a.Name == "prefix_exit_mode":
		return
	}
	if h := r.handlers[a.Name]; h != nil {
		h(a)
		return
	}
	if r.opts.Run != nil {
		r.opts.Run(a)
	}
}

var shiftedDigits = map[string]string{
	"%": "shift+5", "^": "shift+6", "&": "shift+7", "*": "shift+8", "(": "shift+9",
}

var aliases = map[string]string{
	"focus_up": "terminal_focus_up", "focus_down": "terminal_focus_down",
	"toggle_help":           "prefix_help",
	"open_settings":         "prefix_settings",
	"settings_sidebar":      "prefix_settings",
	"focus_sidebar":         "prefix_explore",
	"rename_window":         "prefix_rename_window",
	"window_prefix_rename":  "prefix_rename_window",
	"debug_prefix_logs":     "toggle_logs",
	"debug_prefix_cache":    "toggle_cache_stats",
	"rename_workspace":      "workspace_prefix_rename",
	"workspace_pill_switch": "prefix_workspace_switcher",
	"quit":                  "app_quit",
	"prefix_quit":           "app_quit",
	"prefix_detach":         "app_close_window",
}

var notInGuios = map[string]bool{
	"enter_terminal_mode":     true,
	"enter_window_mode":       true,
	"hold_window_mode":        true,
	"terminal_exit_mode":      true,
	"toggle_mouse":            true,
	"prefix_tuios":            true,
	"toggle_spotlight":        true,
	"prefix_toggle_spotlight": true,
}
