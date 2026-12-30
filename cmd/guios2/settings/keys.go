package settings

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

var (
	iconPlus  = icon("plus")
	iconReset = icon("rotate-ccw")
)

type target struct {
	scope, section, action, key string
	adding                      bool
}

func (t target) row() string { return t.scope + "\x00" + t.section + "\x00" + t.action }

type kbRow struct {
	scope, section, action, desc string
	keys                         []string
	editable                     bool
}

func (r kbRow) id() string { return r.scope + "\x00" + r.section + "\x00" + r.action }

type kbCache struct {
	of     *config.UserConfig
	rows   []kbRow
	scopes []config.Scope
	defs   config.KeybindingsConfig
}

func (w *Window) kbData() *kbCache {
	cfg := w.conf.Get()
	k := w.kb
	if cfg == nil || k.of == cfg {
		return k
	}
	reg := config.NewKeybindRegistry(cfg)
	rep := reg.Report(config.PaneFacts{})
	bindings := append([]config.Binding{config.LeaderRow(rep.Leader)}, rep.Bindings...)
	kb := &reg.GetConfig().Keybindings
	at := map[string]int{}
	var rows []kbRow
	for _, b := range bindings {
		id := b.Scope + "\x00" + b.Section + "\x00" + b.Action
		i, ok := at[id]
		if !ok {
			i = len(rows)
			at[id] = i
			rows = append(rows, kbRow{scope: b.Scope, section: b.Section, action: b.Action, desc: b.Desc,
				editable: b.Action == config.LeaderAction || kb.SectionFor(b.Section) != nil})
		}
		if !b.Unbound && b.Key != "" {
			rows[i].keys = append(rows[i].keys, b.Key)
		}
	}
	*k = kbCache{of: cfg, rows: rows, scopes: config.ScopesFor(kb), defs: config.DefaultKeybindingsFor(kb.Preset)}
	return k
}

const keysOf = "Show the keys of"

func (k *kbCache) picks() []opt[string] {
	var out []opt[string]
	for _, sc := range k.scopes {
		if slices.ContainsFunc(k.rows, func(r kbRow) bool { return r.scope == sc.ID }) {
			out = append(out, opt[string]{sc.ID, sc.Name})
		}
	}
	return out
}

func (w *Window) release() {
	w.kb = &kbCache{}
	w.skills.Set(nil)
	w.machines.Set(nil)
	w.rec.Set(target{})
	w.edit.draft = nil
	w.edit.open.Set(false)
}

func keys(w *Window) []group {
	out := []group{{rows: []row{{label: locales.SetTuiosKeys(), detail: locales.SetTuiosKeysDetail(), words: "prefix leader",
		control: toggle(w, locales.SetTuiosKeys(), func(s *settings.Settings) *bool { return &s.TuiosKeys })}}}}
	k := w.kbData()
	all := w.Query.Peek() != ""
	picks := k.picks()
	if len(picks) == 0 {
		return out
	}
	cur := w.kbScope.Peek()
	if !slices.ContainsFunc(picks, func(o opt[string]) bool { return o.v == cur }) {
		cur = picks[0].v
	}
	if !all {
		out = append(out, group{rows: []row{{label: keysOf, words: "scope mode", control: func() {
			sel := ui.NewSignal(cur)
			ui.Watch(sel.Get, func(v, _ string) {
				if v != w.kbScope.Peek() {
					w.kbScope.Set(v)
				}
			})
			chooseSig(sel, keysOf, func() []opt[string] { return picks })
		}}}})
	}
	for _, sc := range k.scopes {
		if !all && sc.ID != cur {
			continue
		}
		var rows []row
		for _, r := range k.rows {
			if r.scope != sc.ID {
				continue
			}
			label := r.desc
			if label == "" {
				label = r.action
			}
			rows = append(rows, row{label: label, words: r.action + " " + strings.Join(r.keys, " "), control: func() { w.keyChips(r) }})
		}
		if len(rows) > 0 {
			out = append(out, group{title: sc.Name, rows: rows})
		}
	}
	return out
}

var (
	chip = s.Of(s.Direction(s.Horizontal), s.Height(24), s.MinWidth(28), s.Padding(0, 7), s.Radius(6), s.Align(s.Center), s.Justify(s.Center),
		s.FontSize(12), s.FontWeight(s.Medium), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.TextColor(theme.Text2),
		s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.Surface)), s.Focused(s.BorderColor(s.Palette.Accent)), s.SingleLine(true))
	recChip = s.Of(s.Direction(s.Horizontal), s.Height(24), s.Padding(0, 9), s.Radius(6), s.Align(s.Center), s.FontSize(12),
		s.Background(theme.AccentSoft), s.BorderWidth(1), s.BorderColor(theme.Accent), s.TextColor(theme.AccentText), s.SingleLine(true))
	chipIcon = s.Of(s.Width(13), s.Height(13), s.NoShrink(true))
)

func (w *Window) keyChips(r kbRow) {
	ui.DynamicOn(func() target {
		if t := w.rec.Get(); t.row() == r.id() {
			return t
		}
		return target{}
	}, func(t target) {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(5), s.Align(s.Center), s.Wrap(true), s.Justify(s.End), s.MaxWidth(300)).Children(func() {
			for _, k := range r.keys {
				if t.action != "" && !t.adding && t.key == k {
					w.recorder(t)
					continue
				}
				face := actions.ChordFor(k, w.targetOS())
				if face == "" {
					face = k
				}
				el := ui.Row().Style(chip).Focusable().Role(ui.RoleButton).Label(face).Tooltip("Click to change. Backspace removes it.")
				if r.editable {
					el.OnClick(func() { w.rec.Set(target{r.scope, r.section, r.action, k, false}) })
				}
				el.Children(func() { ui.Text(face) })
			}
			if !r.editable {
				return
			}
			if t.adding {
				w.recorder(t)
			} else if r.action != config.LeaderAction {
				ui.Row().Style(chip).Focusable().Role(ui.RoleButton).Label("Add a shortcut").
					OnClick(func() { w.rec.Set(target{r.scope, r.section, r.action, "", true}) }).
					Children(func() { ui.Icon(iconPlus).Style(chipIcon) })
			}
			if w.kbChanged(r) {
				ui.Row().Style(chip).Focusable().Role(ui.RoleButton).Label("Use the default").Tooltip(strings.Join(w.kbDefault(r), ", ")).
					OnClick(func() { w.kbRestore(r) }).
					Children(func() { ui.Icon(iconReset).Style(chipIcon) })
			}
		})
	})
}

func (w *Window) recorder(t target) {
	el := ui.Row().Style(recChip).Focusable().Role(ui.RoleButton).Label(locales.SetTypeShortcut()).AutoFocus()
	el.OnKey(func(k ui.KeyEvent) bool {
		switch {
		case k.Key == ui.KeyEscape && k.Mods == 0:
			w.rec.Set(target{})
		case (k.Key == ui.KeyBackspace || k.Key == ui.KeyDelete) && k.Mods == 0:
			if t.key != "" {
				w.writeBinding(t, "")
			}
			w.rec.Set(target{})
		default:
			spelled, ok := spell(t.section, k.Mods, k.Key)
			if !ok {
				return false
			}
			if spelled == "" {
				w.d.Notify(shortcutNeeds())
				return true
			}
			w.writeBinding(t, spelled)
			w.rec.Set(target{})
		}
		return true
	})
	el.OnFocus(func(in bool) {
		if !in && w.rec.Peek() == t {
			w.rec.Set(target{})
		}
	})
	el.Children(func() { ui.Text(locales.SetTypeShortcut()) })
}

func shortcutNeeds() string {
	if runtime.GOOS == "darwin" {
		return locales.SetShortcutNeedsMac()
	}
	return locales.SetShortcutNeedsPc()
}

var namedKeys = map[ui.Key]string{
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

func spell(section string, mods ui.Modifiers, key ui.Key) (string, bool) {
	var base string
	shift := mods&ui.Shift != 0
	chord := mods&(ui.Ctrl|ui.Alt|ui.Super) != 0
	fkey := key >= ui.KeyF1 && key <= ui.KeyF12
	switch {
	case key >= ui.KeyA && key <= ui.KeyZ:
		base = string(rune('a' + int(key-ui.KeyA)))
	case usChars[key] != [2]string{}:
		base = usChars[key][0]
		if shift && !chord && section != config.SectionGUI {
			return usChars[key][1], true
		}
	case namedKeys[key] != "":
		base = namedKeys[key]
	case fkey:
		base = "f" + strconv.Itoa(int(key-ui.KeyF1)+1)
	default:
		return "", false
	}
	if section == config.SectionGUI && !chord && !fkey {
		return "", true
	}
	if shift && !chord && section != config.SectionGUI && len(base) == 1 {
		return strings.ToUpper(base), true
	}
	var parts []string
	if mods&ui.Super != 0 {
		if section == config.SectionGUI && runtime.GOOS == "darwin" {
			parts = append(parts, config.ModToken)
		} else {
			parts = append(parts, "super")
		}
	}
	if mods&ui.Ctrl != 0 {
		if section == config.SectionGUI && runtime.GOOS != "darwin" {
			parts = append(parts, config.ModToken)
		} else {
			parts = append(parts, "ctrl")
		}
	}
	if mods&ui.Alt != 0 {
		parts = append(parts, "alt")
	}
	if shift {
		parts = append(parts, "shift")
	}
	return strings.Join(append(parts, base), "+"), true
}

func (w *Window) actionDesc(action string) string {
	for _, r := range w.kb.rows {
		if r.action == action && r.desc != "" {
			return r.desc
		}
	}
	return action
}

func (w *Window) writeBinding(t target, key string) {
	w.editConf(func(cfg *config.UserConfig) {
		kb := &cfg.Keybindings
		if t.action == config.LeaderAction {
			if key == "" {
				return
			}
			if p := config.LeaderProblem(cfg, key); p != "" {
				w.d.Notify(p)
				return
			}
			kb.LeaderKey = key
			return
		}
		table := kb.SectionFor(t.section)
		if table == nil {
			return
		}
		held := slices.Clone(table[t.action])
		if t.key != "" {
			held = slices.DeleteFunc(held, func(k string) bool { return config.SameKey(k, t.key) })
		}
		if key != "" {
			if slices.ContainsFunc(held, func(k string) bool { return config.SameKey(k, key) }) {
				w.d.Notify(locales.KbAlreadyBound(actions.Chord(key)))
				return
			}
			for _, p := range config.ReservedPlatforms() {
				if r, ok := config.ReservedFor(p, key, t.action); ok {
					w.d.Notify(locales.KbReserved(r.Reason))
				}
			}
			for _, sc := range config.ScopesFor(kb) {
				if sc.ID != t.scope {
					continue
				}
				for _, name := range sc.Sections {
					other := kb.SectionFor(name)
					for action, keys := range other {
						if name == t.section && action == t.action {
							continue
						}
						kept := slices.DeleteFunc(slices.Clone(keys), func(k string) bool {
							return config.SameKey(config.ResolveMod(k), config.ResolveMod(key))
						})
						if len(kept) != len(keys) {
							other[action] = append([]string{}, kept...)
							w.d.Notify(locales.KbTaken(w.actionDesc(action), actions.Chord(key)))
						}
					}
				}
			}
			held = append(held, key)
		}
		table[t.action] = append([]string{}, held...)
	})
}

func (w *Window) kbDefault(r kbRow) []string {
	d := w.kb.defs
	if r.action == config.LeaderAction {
		if d.LeaderKey == "" {
			return []string{config.DefaultLeaderKey}
		}
		return []string{d.LeaderKey}
	}
	if t := d.SectionFor(r.section); t != nil {
		return t[r.action]
	}
	return nil
}

func (w *Window) kbChanged(r kbRow) bool {
	def := w.kbDefault(r)
	if len(def) != len(r.keys) {
		return true
	}
	for i := range def {
		if !config.SameKey(def[i], r.keys[i]) {
			return true
		}
	}
	return false
}

func (w *Window) kbRestore(r kbRow) {
	def := slices.Clone(w.kbDefault(r))
	w.editConf(func(cfg *config.UserConfig) {
		if r.action == config.LeaderAction {
			cfg.Keybindings.LeaderKey = def[0]
			return
		}
		if t := cfg.Keybindings.SectionFor(r.section); t != nil {
			t[r.action] = append([]string{}, def...)
		}
	})
}
