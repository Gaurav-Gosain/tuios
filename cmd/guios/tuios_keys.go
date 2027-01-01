package main

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/adrg/xdg"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const repeatWindow = config.PrefixRepeatTimeDefault * time.Millisecond

const whichKeyDelay = config.WhichKeyDelayMSDefault * time.Millisecond

type tuiosKeys struct {
	mu       sync.Mutex
	reg      *config.KeybindRegistry
	leader   string
	literal  []byte
	whichKey bool
	path     string
	modTime  time.Time
	nestExit string
	palette  []keyChord

	copyPipes   []config.CopyPipeBinding
	copyCommand string

	armed  atomic.Bool
	repeat atomic.Int64
	menu   string
	since  time.Time
	pane   string
	card   ui.Handle
}

func (a *App) loadKeys() {
	tk := &a.tk
	path, _ := xdg.SearchConfigFile("tuios/config.toml")
	var mod time.Time
	if fi, err := os.Stat(path); err == nil {
		mod = fi.ModTime()
	}
	if tk.reg != nil && path == tk.path && mod.Equal(tk.modTime) {
		return
	}
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil {
		cfg = config.DefaultConfig()
	}
	leader := cfg.Keybindings.LeaderKey
	if leader == "" {
		leader = "ctrl+b"
	}
	tk.reg = config.NewKeybindRegistry(cfg)
	tk.copyPipes = cfg.Keybindings.CopyPipes()
	tk.copyCommand = strings.TrimSpace(cfg.Appearance.Selection.CopyCommand)
	a.notifyCfg = cfg.Notify
	tk.leader = normKey(leader)
	tk.literal = keyBytes(tk.leader)
	tk.whichKey = cfg.Appearance.WhichKeyEnabled == nil || *cfg.Appearance.WhichKeyEnabled
	tk.nestExit = normKey(cfg.Keybindings.NestExitKey)
	if tk.nestExit == "" {
		tk.nestExit = config.DefaultNestExitKey
	}
	if tk.reg == nil && cfg.Appearance.Calm != nil {
		a.calm = *cfg.Appearance.Calm
	}
	a.copyFlash, a.copyFlashColor = copySweep(cfg.Appearance.Selection)
	tk.palette = append(paletteChords(cfg.Keybindings.Global["command_palette"]),
		paletteChords(cfg.Keybindings.GUI["command_palette"])...)
	first := tk.path == "" && tk.modTime.IsZero()
	tk.path, tk.modTime = path, mod
	if !first && a.win != nil {
		mygo.App.SetMenu(a.menu())
		a.applyGlobalShortcuts()
	}
}

func (a *App) reloadKeys() {
	a.tk.modTime = time.Time{}
	a.tk.path = "-"
	a.loadKeys()
}

func copySweep(s config.SelectionConfig) (time.Duration, ui.Color) {
	if s.Flash != nil && !*s.Flash {
		return 0, ui.Color{}
	}
	ms := s.FlashMs
	if ms <= 0 {
		ms = config.CopyFlashMsDefault
	}
	ms = min(max(ms, config.CopyFlashMsMin), config.CopyFlashMsMax)
	var light ui.Color
	if s.FlashColor != "" {
		light = ui.Hex(s.FlashColor).Alpha(0.5)
	}
	return time.Duration(ms) * time.Millisecond, light
}

func normKey(k string) string {
	k = strings.TrimSpace(k)
	if utf8.RuneCountInString(k) == 1 {
		return k
	}
	return strings.ToLower(k)
}

func keyBytes(k string) []byte {
	switch {
	case strings.HasPrefix(k, "ctrl+"):
		rest := strings.TrimPrefix(k, "ctrl+")
		switch rest {
		case "space", "@", "2":
			return []byte{0}
		case "[":
			return []byte{0x1b}
		case "\\":
			return []byte{0x1c}
		case "]":
			return []byte{0x1d}
		}
		if len(rest) == 1 && rest[0] >= 'a' && rest[0] <= 'z' {
			return []byte{rest[0] & 0x1f}
		}
	case strings.HasPrefix(k, "alt+"):
		if b := keyBytes(strings.TrimPrefix(k, "alt+")); b != nil {
			return append([]byte{0x1b}, b...)
		}
	case utf8.RuneCountInString(k) == 1:
		return []byte(k)
	}
	return nil
}

var keyNamesTK = map[ui.Key]string{
	ui.KeyEnter: "enter", ui.KeyEscape: "esc", ui.KeyBackspace: "backspace", ui.KeyTab: "tab",
	ui.KeySpace: "space", ui.KeyDelete: "delete", ui.KeyInsert: "insert", ui.KeyHome: "home",
	ui.KeyEnd: "end", ui.KeyPageUp: "pgup", ui.KeyPageDown: "pgdown", ui.KeyLeft: "left",
	ui.KeyRight: "right", ui.KeyUp: "up", ui.KeyDown: "down",
}

var usChars = map[ui.Key][2]string{
	ui.KeyMinus: {"-", "_"}, ui.KeyEqual: {"=", "+"}, ui.KeyComma: {",", "<"}, ui.KeyPeriod: {".", ">"},
	ui.KeySlash: {"/", "?"}, ui.KeySemicolon: {";", ":"}, ui.KeyQuote: {"'", "\""},
	ui.KeyBracketLeft: {"[", "{"}, ui.KeyBracketRight: {"]", "}"}, ui.KeyBackslash: {"\\", "|"},
	ui.KeyBackquote: {"`", "~"}, ui.Key0: {"0", ")"}, ui.Key1: {"1", "!"}, ui.Key2: {"2", "@"},
	ui.Key3: {"3", "#"}, ui.Key4: {"4", "$"}, ui.Key5: {"5", "%"}, ui.Key6: {"6", "^"},
	ui.Key7: {"7", "&"}, ui.Key8: {"8", "*"}, ui.Key9: {"9", "("},
}

func keyString(mods ui.Modifiers, key ui.Key) (string, bool) {
	var base string
	shift := mods&ui.Shift != 0
	chord := mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		base = string(rune('a' + int(key-ui.KeyA)))
		if shift && !chord {
			return strings.ToUpper(base), true
		}
	case usChars[key] != [2]string{}:
		c := usChars[key]
		if shift && !chord {
			return c[1], true
		}
		base = c[0]
	case keyNamesTK[key] != "":
		base = keyNamesTK[key]
	case key >= ui.KeyF1 && key <= ui.KeyF12:
		base = "f" + strconv.Itoa(int(key-ui.KeyF1)+1)
	default:
		return "", false
	}
	var b strings.Builder
	if mods&ui.Ctrl != 0 {
		b.WriteString("ctrl+")
	}
	if mods&ui.Alt != 0 {
		b.WriteString("alt+")
	}
	if shift {
		b.WriteString("shift+")
	}
	if mods&ui.Super != 0 {
		b.WriteString("super+")
	}
	b.WriteString(base)
	return b.String(), true
}

func typesText(mods ui.Modifiers, key ui.Key) bool {
	if mods&^ui.Shift != 0 {
		return false
	}
	return key >= ui.KeyA && key <= ui.KeyZ || usChars[key] != [2]string{}
}

func typedKey(p []byte) (string, bool) {
	r, n := utf8.DecodeRune(p)
	if n != len(p) || r == utf8.RuneError {
		return "", false
	}
	switch {
	case r == ' ':
		return "space", true
	case r < 0x20 || r == 0x7f:
		return "", false
	}
	return string(r), true
}

func (tk *tuiosKeys) live() bool {
	if !tk.armed.Load() {
		return false
	}
	if r := tk.repeat.Load(); r != 0 && time.Now().UnixNano() > r {
		tk.armed.Store(false)
		tk.repeat.Store(0)
		return false
	}
	return true
}

func (a *App) keysOn() bool { return a.set.TuiosKeys }

func (a *App) keyDown(pane string, mods ui.Modifiers, key ui.Key) bool {
	if !a.keysOn() {
		return false
	}
	tk := &a.tk
	k, ok := keyString(mods, key)
	if a.nest {
		if ok && k == tk.nestExit {
			a.nest = false
			if a.win != nil {
				a.win.Invalidate()
			}
			return true
		}
		return false
	}
	if !tk.live() {
		if !ok {
			return false
		}
		a.loadKeys()
		if k != tk.leader {
			return false
		}
		a.arm(pane)
		return true
	}
	if typesText(mods, key) {
		return false
	}
	if !ok {
		return tk.repeat.Load() == 0
	}
	return a.stepKey(k)
}

func (a *App) arm(pane string) {
	tk := &a.tk
	tk.mu.Lock()
	tk.menu, tk.since, tk.pane = "", time.Now(), pane
	tk.repeat.Store(0)
	tk.armed.Store(true)
	tk.mu.Unlock()
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (tk *tuiosKeys) disarm() {
	tk.mu.Lock()
	tk.armed.Store(false)
	tk.repeat.Store(0)
	tk.menu, tk.pane = "", ""
	tk.mu.Unlock()
}

func (a *App) takeTyped(p []byte) bool {
	if !a.tk.live() {
		return false
	}
	k, ok := typedKey(p)
	if !ok {
		return false
	}
	return a.stepKey(k)
}

const declaredMenuPrefix = config.MenuSectionPrefix

func (tk *tuiosKeys) declaredMenu(name string) (config.MenuConfig, bool) {
	if tk.reg == nil || tk.reg.GetConfig() == nil {
		return config.MenuConfig{}, false
	}
	return tk.reg.GetConfig().Keybindings.Menu(name)
}

func (a *App) openDeclaredMenu(name string) {
	tk := &a.tk
	tk.mu.Lock()
	_, ok := tk.declaredMenu(name)
	if ok {
		tk.menu, tk.since = declaredMenuPrefix+name, time.Now()
		tk.repeat.Store(0)
		tk.armed.Store(true)
	}
	tk.mu.Unlock()
	if !ok {
		a.toast(locales.KeysNoMenu(name))
		return
	}
	if a.win != nil {
		a.win.Invalidate()
	}
}

var subMenus = map[string]string{
	"prefix_workspace": "workspace",
	"prefix_window":    "window",
	"prefix_layout":    "layout",
	"prefix_minimize":  "minimize",
}

func (a *App) stepKey(k string) bool {
	tk := &a.tk
	tk.mu.Lock()
	if !tk.live() {
		tk.mu.Unlock()
		return false
	}
	menu, pane := tk.menu, tk.pane
	var action string
	switch menu {
	case "":
		action = tk.reg.Action(config.TablePrefixMode, k)
	case "workspace":
		action = tk.reg.Action(config.TableWorkspacePrefix, k)
	case "window":
		action = tk.reg.Action(config.TableWindowPrefix, k)
	case "layout":
		action = tk.reg.Action(config.TableLayoutPrefix, k)
	case "minimize":
		action = tk.reg.Action(config.TableMinimizePrefix, k)
	case "labels":
		if n, err := strconv.Atoi(k); err == nil && n >= 0 && n <= 9 {
			action = "prefix_select_" + k
		}
	}
	sticky := false
	if declared, ok := strings.CutPrefix(menu, declaredMenuPrefix); ok {
		action = tk.reg.GetMenuAction(declared, k)
		if mc, ok := tk.declaredMenu(declared); ok {
			sticky = mc.Sticky
		}
	}
	if next, ok := config.MenuNameOf(action); ok {
		if _, ok := tk.declaredMenu(next); ok {
			tk.menu, tk.since = declaredMenuPrefix+next, time.Now()
			tk.mu.Unlock()
			if a.win != nil {
				a.win.Invalidate()
			}
			return true
		}
		action = ""
	}
	repeats := menu == "" && action != "" && tk.reg.PrefixRepeats(action)
	if tk.repeat.Load() != 0 && !repeats {
		tk.armed.Store(false)
		tk.repeat.Store(0)
		tk.mu.Unlock()
		return false
	}
	leaderAgain := menu == "" && action == "" && k == tk.leader
	switch sub, ok := subMenus[action]; {
	case ok:
		tk.menu, tk.since = sub, time.Now()
	case sticky && action != "":
	case repeats:
		tk.repeat.Store(time.Now().Add(repeatWindow).UnixNano())
	default:
		tk.armed.Store(false)
		tk.menu = ""
	}
	tk.mu.Unlock()
	if sticky && action == "" && k != "esc" && k != "ctrl+c" {
		return false
	}
	if !leaderAgain && (action == "" || subMenus[action] != "") {
		if a.win != nil {
			a.win.Invalidate()
		}
		return true
	}
	run := func() {
		if leaderAgain {
			if t := a.termFor(pane); t != nil && len(tk.literal) > 0 {
				t.Send(tk.literal)
			}
			return
		}
		a.runKeyAction(action)
	}
	if a.win == nil {
		run()
		return true
	}
	a.actStart(action)
	postAction(a, func() {
		run()
		a.actDone(action)
		a.win.Invalidate()
	})
	return true
}

var postAction = func(a *App, fn func()) { a.update(fn) }

var nativeActions = map[string]bool{
	"prefix_new_window": true, "window_prefix_new": true,
	"prefix_close_window": true, "window_prefix_close": true,
	"prefix_next_window": true, "window_prefix_next": true,
	"prefix_prev_window": true, "window_prefix_prev": true,
	"prefix_select_0": true, "prefix_fullscreen": true,
	"terminal_focus_left": true, "terminal_focus_right": true, "terminal_focus_up": true, "terminal_focus_down": true,
	"prefix_split_horizontal": true, "prefix_split_vertical": true, "split_horizontal": true, "split_vertical": true,
	"prev_session": true, "next_session": true, "prefix_session_switcher": true, "goto_picker": true, "choose_tree": true,
	"prefix_close_session": true, "prefix_command_palette": true, "prefix_settings": true, "prefix_keybinds": true,
	"prefix_file_search": true, "prefix_selection": true, "multi_copy_mode": true, "prefix_help": true, "nest": true, "prefix_explore": true, "prefix_transfers": true, "toggle_calm": true, "prefix_debug": true, "prefix_tape": true, "prefix_scrollback": true, "hints": true, "display_panes": true, "prefix_toggle_spotlight": true, "prefix_toggle_other_rail": true, "toggle_scratch": true, "prefix_agents_settings": true,
	"prefix_next_finished": true, "next_agent": true, "prev_agent": true, "prefix_jump_notif": true, "prefix_last_message": true,
	"prefix_workspace_switcher": true, "paste_image": true, "paste_buffer": true, "choose_buffer": true,
	"prefix_screenshot": true, "pick_path": true, "edit_scrollback": true, "prefix_rename_window": true, "window_prefix_rename": true, "workspace_prefix_rename": true, "set_note": true, "prefix_review": true, "prefix_inbox": true,
	"prefix_next_attention": true, "prefix_mail": true,
	"toggle_multifocus_active": true, "toggle_multifocus_all": true, "clear_multifocus": true, "toggle_pip": true, "all_windows": true, "agent_subagents": true,
	"inbox_filter": true, "inbox_sort": true, "inbox_mark": true, "inbox_mark_all": true, "inbox_artifact": true,
	"review_next_hunk": true, "review_prev_hunk": true, "review_next_file": true, "review_prev_file": true,
	"review_stage_hunk": true, "review_unstage_hunk": true, "review_stage_file": true, "review_unstage_file": true, "review_undo_stage": true,
	"workspace_prefix_switch_1": true, "workspace_prefix_move_1": true, "new_workspace": true,
	"prev_workspace": true, "next_workspace": true,
	"prefix_workspace": true, "prefix_window": true, "prefix_layout": true, "prefix_minimize": true,
	"workspace_prefix_cancel": true, "window_prefix_cancel": true, "layout_prefix_cancel": true, "minimize_prefix_cancel": true,
	"prefix_toggle_tiling": true, "toggle_tiling": true, "window_prefix_tiling": true, "cycle_layout": true,
	"prefix_rotate_split": true, "rotate_split": true, "prefix_equalize_splits": true, "equalize_splits": true,
	"window_prefix_float":     true,
	"minimize_prefix_focused": true, "minimize_prefix_restore_1": true, "minimize_prefix_restore_all": true,
	"snap_corner_1": true, "snap_corner_2": true, "snap_corner_3": true, "snap_corner_4": true,
	"snap_left": true, "snap_right": true, "snap_fullscreen": true, "unsnap": true,
	"cycle_master_position": true, "swap_with_master": true, "focus_master": true, "add_master": true, "remove_master": true,
	"scroll_focus_left": true, "scroll_focus_right": true, "scroll_move_left": true, "scroll_move_right": true,
	"scroll_cycle_width": true, "scroll_maximize": true, "scroll_consume": true, "scroll_expel": true,
}

var daemonActions = map[string]bool{
	"resize_width_50": true, "resize_height_50": true,
	"close_workspace": true, "last_workspace": true,
}

var layoutKeys = map[string]string{
	"prefix_toggle_tiling": "layout.tiling", "toggle_tiling": "layout.tiling", "window_prefix_tiling": "layout.tiling",
	"cycle_layout":        "layout.next",
	"prefix_rotate_split": "layout.rotate", "rotate_split": "layout.rotate",
	"prefix_equalize_splits": "layout.equalize", "equalize_splits": "layout.equalize",
	"window_prefix_float": "layout.float",
	"layout_prefix_save":  "layout.save", "layout_prefix_load": "layout.load",
	"cycle_master_position": "layout.master.position", "add_master": "layout.master.add", "remove_master": "layout.master.remove",
	"swap_with_master": "layout.master.swap", "focus_master": "layout.master.focus",
	"scroll_cycle_width": "layout.scroll.width", "scroll_maximize": "layout.scroll.max",
	"scroll_consume": "layout.scroll.consume", "scroll_expel": "layout.scroll.expel",
	"scroll_move_left": "layout.scroll.moveLeft", "scroll_move_right": "layout.scroll.moveRight",
	"snap_fullscreen": "layout.snap.full", "unsnap": "layout.snap.unsnap",
}

var snapCorners = map[string]string{
	"snap_corner_1": "top-left", "snap_corner_2": "top-right", "snap_corner_3": "bottom-left", "snap_corner_4": "bottom-right",
}

func digitOf(action, prefix string) (int, bool) {
	n, err := strconv.Atoi(strings.TrimPrefix(action, prefix))
	return n, err == nil && strings.HasPrefix(action, prefix)
}

func (a *App) runKeyAction(action string) {
	if to, ok := keyAliases[action]; ok {
		action = to
	}
	if name, ok := config.MenuNameOf(action); ok {
		a.openDeclaredMenu(name)
		return
	}
	if strings.HasPrefix(action, config.CommandActionPrefix) && a.runCommandAction(action) {
		return
	}
	if action == "launcher" {
		a.openLauncher()
		return
	}
	if notInGuios[action] {
		a.toast(locales.KeysNotInGuios())
		return
	}
	if reviewKeyActions[action] {
		a.reviewKeyAction(action)
		return
	}
	if a.runIDAction(action) {
		return
	}
	s := a.session(a.selected)
	if n, ok := digitOf(action, "prefix_select_"); ok {
		a.selectPaneN(s, n)
		return
	}
	if n, ok := digitOf(action, "workspace_prefix_switch_"); ok {
		a.showWorkspace(s, n)
		return
	}
	if n, ok := digitOf(action, "switch_workspace_"); ok {
		a.showWorkspace(s, n)
		return
	}
	if n, ok := digitOf(action, "minimize_prefix_restore_"); ok {
		a.arrange(s, "restore", func(p *proto.ArrangeParams) { p.Delta = n })
		return
	}
	if n, ok := digitOf(action, "workspace_prefix_move_"); ok {
		a.movePaneTo(s, "", n)
		return
	}
	switch action {
	case "prefix_new_window", "window_prefix_new", "new_window":
		a.splitPane(s, "", "")
	case "prefix_close_window", "window_prefix_close", "close_window":
		a.closeFocused()
	case "prefix_next_window", "window_prefix_next", "next_window", "terminal_next_window":
		a.cyclePane(1)
	case "prefix_prev_window", "window_prefix_prev", "prev_window", "terminal_prev_window":
		a.cyclePane(-1)
	case "terminal_focus_left", "terminal_focus_right", "terminal_focus_up", "terminal_focus_down":
		a.focusDirection(strings.TrimPrefix(action, "terminal_focus_"))
	case "prefix_fullscreen", "toggle_zoom":
		a.zoomPane(s, "")
	case "prefix_split_horizontal", "split_horizontal":
		a.splitPane(s, "", "down")
	case "prefix_split_vertical", "split_vertical":
		a.splitPane(s, "", "right")
	case "prev_session":
		a.selectOffset(-1)
	case "next_session":
		a.selectOffset(1)
	case "prefix_command_palette":
		a.openPalette()
	case "goto_picker":
		a.openGoto("")
		return
	case "prefix_session_switcher":
		a.openGoto("# ")
		return
	case "choose_tree":
		a.openNavigator("")
		return
	case "all_windows":
		if s != nil {
			a.openNavigator(s.ID)
		}
		return
	case "new_worktree":
		a.newWorktreeSession()
	case "prefix_close_session":
		a.closeSession(a.selected, true)
	case "prefix_selection":
		a.openCopyMode()
		return
	case "multi_copy_mode":
		a.openMultiCopyMode()
		return
	case "prefix_rename_window", "window_prefix_rename":
		a.renamePane()
		return
	case "workspace_prefix_rename":
		a.renameWorkspace()
		return
	case "set_note":
		a.setNote()
		return
	case "prefix_toggle_other_rail":
		a.toggleRight()
	case "toggle_scratch":
		a.toggleScratch()
		return
	case "prefix_agents_settings":
		a.openSettings("agents")
		return
	case "prefix_next_finished":
		a.jumpNewestFinished()
		return
	case "next_agent", "prev_agent":
		d := 1
		if action == "prev_agent" {
			d = -1
		}
		a.stepAgent(d)
		return
	case "prefix_jump_notif", "prefix_last_message":
		a.jumpNewestMessage(action == "prefix_last_message")
		return
	case "prefix_workspace_switcher":
		a.openGoto("! ")
		return
	case "paste_image":
		a.pasteClipboardImage()
	case "paste_buffer":
		a.pasteBuffer("")
	case "choose_buffer":
		a.chooseBuffer()
		return
	case "prefix_screenshot":
		a.screenshot()
	case "pick_path":
		a.pickPath()
		return
	case "edit_scrollback":
		a.editScrollback()
		return
	case "hints":
		a.openHints()
		return
	case "prefix_explore":
		a.exploreSidebar()
		return
	case "prefix_transfers":
		a.xp = transfersPanel{open: true}
		return
	case "toggle_calm":
		a.toggleCalm()
	case "prefix_debug":
		a.dbg = debugCard{on: !a.dbg.on}
	case "prefix_tape":
		a.openTapes()
		return
	case "prefix_scrollback":
		a.openScrollback()
		return
	case "nest":
		a.nest = true
		a.loadKeys()
		a.toast(locales.KeysNest(chordLabel(a.tk.leader), chordLabel(a.tk.nestExit)))
	case "display_panes":
		tk := &a.tk
		tk.mu.Lock()
		tk.menu, tk.since = "labels", time.Now()
		tk.armed.Store(true)
		tk.mu.Unlock()
		return
	case "app_quit":
		mygo.App.Quit()
		return
	case "app_close_window":
		if a.win != nil {
			a.win.Close()
		}
		return
	case "send_prefix":
		if s != nil {
			if t := a.termFor(a.focusOf(s)); t != nil && len(a.tk.literal) > 0 {
				t.Send(a.tk.literal)
			}
		}
	case "rename_session":
		if s != nil {
			a.startRename(s.ID)
		}
		return
	case "restart_daemon":
		a.restartDaemon()
		return
	case "reload_config":
	case "prefix_toggle_spotlight":
		a.spotlight = !a.spotlight
	case "toggle_multifocus_active":
		a.toggleMultifocus()
	case "toggle_multifocus_all":
		a.toggleMultifocusAll()
	case "clear_multifocus":
		a.clearMultifocus()
	case "toggle_pip":
		a.togglePiP()
	case "agent_subagents":
		a.toggleFocusedSubagents()
	case "inbox_filter":
		a.ckCycleFilter()
	case "inbox_sort":
		a.ckStepGrouping()
	case "inbox_mark":
		a.ckToggleMark()
	case "inbox_mark_all":
		a.ckMarkAll()
	case "inbox_artifact":
		a.openArtifacts()
	case "prefix_help":
		if a.help.open {
			a.help.open = false
			break
		}
		a.openHelp()
		return
	case "prefix_settings":
		a.openSettings("")
	case "prefix_keybinds":
		a.openSettings("keyboard")
	case "prefix_toggle_sidebar":
		a.toggleSidebar()
	case "prefix_file_search":
		a.toggleSide(sideFiles)
	case "prefix_review":
		a.toggleSide(sideChanges)
	case "prefix_inbox":
		a.toggleCockpit()
		if a.ck.open {
			return
		}
	case "prefix_mail":
		a.openMailView()
		return
	case "prefix_next_attention":
		a.jumpToAttention()
		if a.ck.open {
			return
		}
	case "new_workspace":
		a.newWorkspace(s)
	case "next_workspace":
		a.stepWorkspace(s, 1)
	case "prev_workspace":
		a.stepWorkspace(s, -1)
	case "prefix_exit_mode", "workspace_prefix_cancel", "window_prefix_cancel", "layout_prefix_cancel", "minimize_prefix_cancel":
	case "minimize_prefix_focused", "minimize_window":
		a.arrange(s, "minimize", nil)
	case "minimize_prefix_restore_all", "restore_all":
		a.arrange(s, "restore", nil)
	case "scroll_focus_left", "scroll_focus_right":
		a.arrange(s, "scroll."+strings.TrimPrefix(action, "scroll_focus_"), nil)
	case "snap_left", "snap_right":
		if s != nil && s.LayoutMode == "floating" {
			a.run("layout.snap."+strings.TrimPrefix(action, "snap_"), nil)
		} else {
			a.focusDirection(strings.TrimPrefix(action, "snap_"))
		}
	case "snap_corner_1", "snap_corner_2", "snap_corner_3", "snap_corner_4":
		if s != nil && s.LayoutMode != "floating" {
			a.toast(locales.LayoutSnapNeedsFloating())
			break
		}
		a.arrange(s, "snap", func(p *proto.ArrangeParams) { p.Mode = snapCorners[action] })
	default:
		if id, ok := layoutKeys[action]; ok {
			a.run(id, nil)
			break
		}
		if s == nil {
			return
		}
		a.call(s.ID, "command", proto.CommandParams{Session: s.ID, Command: action}, func(err error) {
			switch {
			case errors.Is(err, client.ErrNeedsTUI):
				a.toast(locales.KeysNeedTui())
			case err != nil:
				a.toast(err.Error())
			}
		})
	}
	a.focusTerminal()
}

func (a *App) selectPaneN(s *proto.Session, n int) {
	if s == nil {
		return
	}
	if n == 0 {
		n = 10
	}
	if n > len(s.Panes) {
		return
	}
	id := s.Panes[n-1].ID
	a.setFocus(s, id)
	a.paneRef(id).Focus()
}

func (a *App) keysShortcut(c *ui.Context) {
	if !a.keysOn() || a.tk.live() {
		return
	}
	if s := a.session(a.selected); s != nil && len(s.Panes) > 0 {
		return
	}
	a.loadKeys()
	mods, key, ok := leaderChord(a.tk.leader)
	if ok && c.Shortcut(mods, key) {
		a.arm("")
	}
}

func leaderChord(k string) (ui.Modifiers, ui.Key, bool) {
	parts := strings.Split(k, "+")
	var mods ui.Modifiers
	for _, p := range parts[:len(parts)-1] {
		switch p {
		case "ctrl":
			mods |= ui.Ctrl
		case "alt", "opt":
			mods |= ui.Alt
		case "shift":
			mods |= ui.Shift
		case "super", "cmd":
			mods |= ui.Super
		}
	}
	last := parts[len(parts)-1]
	for key := ui.KeyA; key <= ui.KeyZ; key++ {
		if s, _ := keyString(0, key); s == last {
			return mods, key, true
		}
	}
	for key, name := range keyNamesTK {
		if name == last {
			return mods, key, true
		}
	}
	for key, c := range usChars {
		if c[0] == last {
			return mods, key, true
		}
	}
	return 0, 0, false
}

func (a *App) keysTitle(menu string) string {
	if name, ok := strings.CutPrefix(menu, declaredMenuPrefix); ok {
		if a.tk.reg != nil && a.tk.reg.GetConfig() != nil {
			return a.tk.reg.GetConfig().Keybindings.MenuTitle(name)
		}
		return name
	}
	switch menu {
	case "workspace":
		return locales.KeysMenuWorkspace()
	case "window":
		return locales.KeysMenuWindow()
	case "layout":
		return locales.KeysMenuLayout()
	case "minimize":
		return locales.KeysMenuMinimize()
	}
	return locales.KeysMenuPrefix()
}

func (a *App) keysCard(c *ui.Context, pal *palette) {
	tk := &a.tk
	if !tk.live() || tk.reg == nil || tk.repeat.Load() != 0 || a.labelsShown() {
		return
	}
	tk.mu.Lock()
	menu, since, pane := tk.menu, tk.since, tk.pane
	tk.mu.Unlock()
	viaCard := pane == "" || !a.paneRef(pane).FocusWithin(c)
	if !viaCard && !tk.whichKey {
		return
	}
	shown := menu != "" || c.Now().Sub(since) >= whichKeyDelay
	if !shown {
		c.After(whichKeyDelay - c.Now().Sub(since))
	}
	var groups []config.KeybindingGroup
	if name, ok := strings.CutPrefix(menu, declaredMenuPrefix); ok && tk.reg.GetConfig() != nil {
		groups = config.MenuKeybindingGroups(&tk.reg.GetConfig().Keybindings, name, nil)
	}
	for _, g := range config.PrefixMenuGroups(tk.reg, menu, config.MenuState{Daemon: true, Minimized: -1}) {
		if len(groups) > 0 && strings.HasPrefix(menu, declaredMenuPrefix) {
			break
		}
		g.Bindings = slices.DeleteFunc(g.Bindings, func(b config.Keybinding) bool {
			return !nativeActions[b.Action] && !daemonActions[b.Action]
		})
		if len(g.Bindings) > 0 {
			groups = append(groups, g)
		}
	}
	card := ui.Column(c.Key("tuios-keys")).Absolute().Right(cardGap+12).Bottom(cardGap+12).
		Padding(14, 16).Gap(10).Radius(rCard).Background(pal.popover).Label(a.keysTitle(menu))
	floating(card, pal)
	card.Transition(ui.ElementTransition{Animation: &motionOut, Exit: &ui.Motion{Opacity: 0, Y: 4}})
	if k := card.AnimateTo("in", b2f(shown), motionQuick); k < 1 {
		card.Cache().Opacity(k).Translate(0, 4*(1-k))
	}
	if viaCard {
		card.Focusable().FocusRing(false).Bind(&tk.card)
		if !tk.card.Focused(c) {
			tk.card.Focus()
		}
		card.HandleInput(func(ev ui.InputEvent) bool {
			if !a.tk.live() && (ev.Kind == ui.InputKeyDown || ev.Kind == ui.InputText) {
				switch {
				case ev.Kind == ui.InputText:
					a.keepKey(heldKey{text: ev.Text})
				case !typesText(ev.Mods, ev.Key):
					a.keepKey(heldKey{mods: ev.Mods, key: ev.Key})
				}
				a.moveKeys("prefix")
				return true
			}
			switch ev.Kind {
			case ui.InputKeyDown:
				if k, ok := keyString(ev.Mods, ev.Key); ok && !typesText(ev.Mods, ev.Key) {
					a.stepKey(k)
				}
				if !a.tk.armed.Load() {
					a.moveKeys("prefix")
				}
				return true
			case ui.InputText:
				if k, ok := typedKey([]byte(ev.Text)); ok {
					a.stepKey(k)
				}
				if !a.tk.armed.Load() {
					a.moveKeys("prefix")
				}
				return true
			}
			return false
		})
		card.TextCaret(ui.Rect{})
	}
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			kbd(c, pal, chordLabel(tk.leader))
			ui.Text(c, a.keysTitle(menu)).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text)
		})
		cols := 1
		if len(groups) > 2 {
			cols = 3
		}
		ui.Row(c).Gap(22).AlignItems(ui.Start).Children(func() {
			for col := range cols {
				ui.Column(c.Key("col" + strconv.Itoa(col))).Gap(10).Children(func() {
					for i, g := range groups {
						if i%cols != col {
							continue
						}
						ui.Column(c.Key("g" + strconv.Itoa(i))).Gap(3).Children(func() {
							if g.Title != "" {
								ui.Text(c, groupWords(g.Title)).FontSize(fsCaption).FontWeight(wSemibold).TextColor(pal.textFaint).Margin(0, 0, 2, 0)
							}
							for j, b := range g.Bindings {
								ui.Row(c.Key("b" + strconv.Itoa(j))).Gap(8).AlignItems(ui.Center).Children(func() {
									ui.Row(c).Width(58).Shrink(0).Children(func() { kbd(c, pal, b.Key) })
									desc := paneWords(b)
									if b.Submenu {
										desc += " …"
									}
									ui.Text(c, desc).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine()
								})
							}
						})
					}
				})
			}
		})
		ui.Text(c, locales.KeysEscape()).FontSize(fsCaption).TextColor(pal.textFaint)
	})
}

func chordLabel(k string) string {
	l := config.KeyLabel(k)
	if i := strings.LastIndexByte(l, '+'); i > 0 && i == len(l)-2 {
		l = l[:i+1] + strings.ToUpper(l[i+1:])
	}
	return l
}

func (a *App) labelsShown() bool {
	if !a.tk.live() {
		return false
	}
	a.tk.mu.Lock()
	defer a.tk.mu.Unlock()
	return a.tk.menu == "labels"
}

var keyAliases = map[string]string{
	"toggle_spotlight":      "prefix_toggle_spotlight",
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
	"enter_terminal_mode": true,
	"enter_window_mode":   true,
	"hold_window_mode":    true,
	"terminal_exit_mode":  true,
	"toggle_mouse":        true,
	"prefix_tuios":        true,
}
