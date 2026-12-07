package main

import (
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type kbState struct {
	tab      string
	shownTab string
	scope    string
	report   *config.KeybindReport
	repFor   *config.UserConfig
	scopes   []config.Scope
	rec      kbTarget
	defs     *config.KeybindingsConfig
	defsFor  string
}

type kbTarget struct {
	scope, section, action, key string
	adding                      bool
}

func (t kbTarget) id() string {
	if t.action == "" {
		return ""
	}
	return t.scope + "\x00" + t.section + "\x00" + t.action + "\x00" + t.key
}

type kbRow struct {
	scope, section, action, desc string
	keys                         []config.Binding
	editable                     bool
}

func (a *App) kbReport() *config.KeybindReport {
	a.loadKeys()
	if a.tk.reg == nil {
		return nil
	}
	if cfg := a.tk.reg.GetConfig(); a.ss.kb.report == nil || a.ss.kb.repFor != cfg {
		a.ss.kb.repFor = cfg
		rep := a.tk.reg.Report(config.PaneFacts{})
		rep.Bindings = append([]config.Binding{config.LeaderRow(rep.Leader)}, rep.Bindings...)
		a.ss.kb.report = &rep
		a.ss.kb.scopes = config.ScopesFor(&a.tk.reg.GetConfig().Keybindings)
	}
	return a.ss.kb.report
}

func (a *App) kbDefaults() *config.KeybindingsConfig {
	preset := ""
	if a.tk.reg != nil {
		preset = a.tk.reg.GetConfig().Keybindings.Preset
	}
	if a.ss.kb.defs == nil || a.ss.kb.defsFor != preset {
		d := config.DefaultKeybindingsFor(preset)
		a.ss.kb.defs, a.ss.kb.defsFor = &d, preset
	}
	return a.ss.kb.defs
}

func kbRows(rep *config.KeybindReport, cfg *config.KeybindingsConfig) []kbRow {
	var rows []kbRow
	at := map[string]int{}
	for _, b := range rep.Bindings {
		id := b.Scope + "\x00" + b.Section + "\x00" + b.Action
		i, ok := at[id]
		if !ok {
			i = len(rows)
			at[id] = i
			editable := b.Action == config.LeaderAction || cfg != nil && cfg.SectionFor(b.Section) != nil
			rows = append(rows, kbRow{scope: b.Scope, section: b.Section, action: b.Action, desc: b.Desc, editable: editable})
		}
		if !b.Unbound && b.Key != "" {
			rows[i].keys = append(rows[i].keys, b)
		}
	}
	return rows
}

func withMenuRows(rows []kbRow) []kbRow {
	have := map[string]bool{}
	last := -1
	for i, r := range rows {
		if r.scope == config.ScopeGUI {
			have[r.action] = true
			last = i
		}
	}
	var extra []kbRow
	for _, m := range menuActions {
		action := guiAction(m.id)
		if have[action] {
			continue
		}
		have[action] = true
		extra = append(extra, kbRow{scope: config.ScopeGUI, section: config.SectionGUI, action: action,
			desc: strings.TrimSuffix(actionTitle(m.id), "…"), editable: true})
	}
	if last < 0 {
		return append(rows, extra...)
	}
	return slices.Concat(rows[:last+1], extra, rows[last+1:])
}

func globalAction(action string) bool {
	for _, m := range menuActions {
		if m.global && guiAction(m.id) == action {
			return true
		}
	}
	return false
}

func (a *App) scopeName(id string) string {
	for _, s := range a.ss.kb.scopes {
		if s.ID == id {
			return s.Name
		}
	}
	return id
}

func (a *App) keyboardPage(c *ui.Context, pal *palette) {
	rep := a.kbReport()
	if a.ss.kb.tab == "" {
		a.ss.kb.tab = "all"
	}
	if a.ss.kb.scope == "" {
		a.ss.kb.scope = config.ScopeGUI
	}
	conflicts := 0
	if rep != nil {
		conflicts = len(rep.Collisions)
	}
	if a.ss.kb.tab != a.ss.kb.shownTab {
		if a.ss.kb.shownTab != "" {
			a.ss.notice = ""
			a.setKbRecording(kbTarget{})
		}
		a.ss.kb.shownTab = a.ss.kb.tab
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		segmented(c, "kb-tab", &a.ss.kb.tab, []string{"all", "conflicts"},
			[]string{locales.KbTabAll(), locales.KbTabConflicts(itoa(conflicts))})
		ui.Spacer(c)
		if a.ss.kb.tab == "all" {
			textField(c, "kb-search", &a.ss.filter, locales.SetKeyboardSearch(), 240, pal)
		}
	})
	if a.ss.notice != "" {
		ui.Text(c, a.ss.notice).FontSize(fsSmall).TextColor(pal.attnText).Padding(0, 4).LineHeight(1.4)
	}
	if rep == nil {
		ui.Text(c, locales.KbNoConfig()).FontSize(fsBody).TextColor(pal.textMuted).Padding(0, 4)
		return
	}
	cfg := &a.tk.reg.GetConfig().Keybindings
	if a.ss.kb.tab == "conflicts" {
		a.conflictsTab(c, pal, rep, cfg)
		return
	}
	q := strings.ToLower(strings.TrimSpace(a.ss.filter))
	rows := withMenuRows(kbRows(rep, cfg))
	if q == "" {
		settingsGroup(c, pal, "tuios", "", func() {
			settingRow(c, pal, locales.SetTuiosKeys(), locales.SetTuiosKeysDetail(), func() {
				toggle(c.Key("tuios-keys"), &a.set.TuiosKeys, pal)
			})
			var ids []string
			for _, s := range a.ss.kb.scopes {
				ids = append(ids, s.ID)
			}
			if a.ss.menus == nil {
				a.ss.menus = map[string]*searchMenu{}
			}
			if a.ss.menus["kb-scope"] == nil {
				a.ss.menus["kb-scope"] = &searchMenu{}
			}
			a.ss.menus["kb-scope"].label = a.scopeName
			settingRow(c, pal, locales.KbScope(), locales.KbScopeDetail(), func() {
				a.searchPopup(c, "kb-scope", a.ss.kb.scope, ids, 240, nil, pal, func(v string) {
					a.ss.kb.scope = v
					a.setKbRecording(kbTarget{})
				})
			})
		})
		var shown []kbRow
		for _, r := range rows {
			if r.scope == a.ss.kb.scope {
				shown = append(shown, r)
			}
		}
		a.bindingGroup(c, pal, a.scopeName(a.ss.kb.scope), shown)
	} else {
		order := []string{}
		groups := map[string][]kbRow{}
		for _, r := range rows {
			var hay strings.Builder
			hay.WriteString(strings.ToLower(r.desc + " " + r.action + " " + r.section + " " + a.scopeName(r.scope)))
			for _, k := range r.keys {
				hay.WriteString(" " + strings.ToLower(k.Key+" "+keyFace(k.Key)))
			}
			if !strings.Contains(hay.String(), q) {
				continue
			}
			if groups[r.scope] == nil {
				order = append(order, r.scope)
			}
			groups[r.scope] = append(groups[r.scope], r)
		}
		if len(order) == 0 {
			ui.Text(c, locales.CommonNoResults()).FontSize(fsBody).TextColor(pal.textFaint).Padding(0, 4)
		}
		for _, s := range order {
			a.bindingGroup(c, pal, a.scopeName(s), groups[s])
		}
	}
	ui.Text(c, locales.SetKeyboardHelp()).FontSize(fsSmall).TextColor(pal.textFaint).Padding(0, 4)
}

func (a *App) bindingGroup(c *ui.Context, pal *palette, title string, rows []kbRow) {
	if len(rows) == 0 {
		return
	}
	ui.Column(c.Key("kb-" + title)).Gap(0).Children(func() {
		settingsGroup(c, pal, title, "", func() {
			for _, r := range rows {
				a.bindingRow(c, pal, r)
			}
		})
	})
}

func kbLabel(r kbRow) string {
	if r.action == config.LeaderAction {
		return locales.KbLeader()
	}
	if r.desc != "" {
		return r.desc
	}
	return r.action
}

func (a *App) bindingRow(c *ui.Context, pal *palette, r kbRow) {
	if groupRows++; groupRows > 1 {
		ui.Box(c).Height(1).Shrink(0).Background(pal.text.Alpha(0.07))
	}
	label := kbLabel(r)
	ui.Row(c.Key("kb-"+r.scope+"-"+r.section+"-"+r.action)).Padding(8, 0).Gap(10).AlignItems(ui.Center).Label(label).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, label).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…")
			meta := r.action
			switch {
			case !r.editable:
				meta = locales.KbFromConfig()
			case r.scope == config.ScopeGUI && globalAction(r.action):
				meta = locales.SetShortcutGlobal()
			}
			ui.Text(c, meta).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…")
		})
		ui.Row(c).Shrink(0).Gap(6).AlignItems(ui.Center).Children(func() {
			if r.editable && a.kbChanged(r) {
				def := a.kbDefault(r)
				face := locales.CommonNone()
				if len(def) > 0 {
					face = keyFace(def[0])
				}
				b := ui.ButtonBase(c.Key("undo")).Size(22, 22).Radius(rRow).Center().TextColor(pal.textFaint).
					Label(locales.SetUseDefault(face)).Tooltip(locales.SetDefaultKeys(face))
				if b.Hovered() {
					b.Background(pal.rowHover).TextColor(pal.text)
				}
				b.Children(func() { ui.Icon(c, returnIcon).Size(12, 12) })
				if b.Clicked() {
					a.kbRestore(r)
				}
			}
			if len(r.keys) == 0 {
				a.keyChip(c, pal, r, kbTarget{scope: r.scope, section: r.section, action: r.action, adding: true}, "")
				return
			}
			for _, k := range r.keys {
				a.keyChip(c, pal, r, kbTarget{scope: r.scope, section: r.section, action: r.action, key: k.Key}, k.ShadowedBy)
			}
			if r.editable && r.action != config.LeaderAction {
				t := kbTarget{scope: r.scope, section: r.section, action: r.action, adding: true}
				if a.ss.kb.rec.id() == t.id() && a.ss.kb.rec.adding {
					a.keyChip(c, pal, r, t, "")
					return
				}
				add := ui.ButtonBase(c.Key("add")).Size(22, 22).Radius(rRow).Center().TextColor(pal.textFaint).
					Label(locales.KbAddKey(kbLabel(r))).Tooltip(locales.KbAddKey(kbLabel(r)))
				if add.Hovered() {
					add.Background(pal.rowHover).TextColor(pal.text)
				}
				add.Children(func() { ui.Icon(c, plusIcon).Size(12, 12) })
				if add.Clicked() {
					a.setKbRecording(t)
					a.ss.recordRef.Focus()
				}
			}
		})
	})
}

func (a *App) keyChip(c *ui.Context, pal *palette, r kbRow, t kbTarget, shadowedBy string) {
	recording := a.ss.kb.rec.id() == t.id() && a.ss.kb.rec.adding == t.adding
	name := keyFace(t.key)
	if t.key == "" {
		name = locales.CommonNone()
	}
	chip := ui.ButtonBase(c.Key("key-"+t.key+"-"+boolKey(t.adding))).Height(26).MinWidth(64).Padding(0, 10).Radius(rRow).Center().
		Label(locales.KbKeyFor(name, kbLabel(r)))
	bg := pal.control
	switch {
	case recording:
		bg = pal.accent.Alpha(0.18)
	case chip.Hovered() && r.editable:
		bg = pal.controlHover
	}
	face(chip, pal, bg)
	if shadowedBy != "" {
		chip.Tooltip(locales.KbShadowed(a.actionDesc(shadowedBy)))
	}
	if chip.Clicked() && !recording && r.editable {
		a.setKbRecording(t)
		a.ss.recordRef.Focus()
	}
	if recording {
		chip.Bind(&a.ss.recordRef).HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind != ui.InputKeyDown {
				return ev.Kind == ui.InputText
			}
			return a.recordBinding(ev.Mods, ev.Key)
		})
		if !a.ss.recordRef.Focused(c) && !chip.Pressed() {
			c.After(200 * time.Millisecond)
		}
	}
	chip.Children(func() {
		switch {
		case recording:
			ui.Text(c, locales.SetTypeShortcut()).FontSize(fsBody).TextColor(pal.accent).SingleLine()
		case t.key == "":
			ui.Text(c, locales.CommonNone()).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine()
		case shadowedBy != "":
			ui.Text(c, name).FontSize(fsBody).TextColor(pal.attnText).SingleLine().FontFeatures("tnum")
		default:
			ui.Text(c, name).FontSize(fsBody).TextColor(pal.text).SingleLine().FontFeatures("tnum")
		}
	})
}

func boolKey(b bool) string {
	if b {
		return "add"
	}
	return "set"
}

func (a *App) actionDesc(action string) string {
	if a.ss.kb.report != nil {
		for _, b := range a.ss.kb.report.Bindings {
			if b.Action == action && b.Desc != "" {
				return b.Desc
			}
		}
	}
	return action
}

func keyFace(key string) string {
	if key == "" {
		return ""
	}
	var out []string
	for chord := range strings.FieldsSeq(key) {
		r := []rune(chord)
		if len(r) == 1 && r[0] >= 'a' && r[0] <= 'z' {
			out = append(out, chord)
			continue
		}
		if len(r) == 1 && r[0] >= 'A' && r[0] <= 'Z' {
			chord = "shift+" + strings.ToLower(chord)
		}
		if acc := acceleratorOf(chord); acc != "" {
			out = append(out, glyphs(acc))
			continue
		}
		out = append(out, chord)
	}
	return strings.Join(out, " ")
}

func (a *App) setKbRecording(t kbTarget) {
	a.ss.kb.rec = t
	a.setRecording(t.id())
}

func (a *App) recordBinding(mods ui.Modifiers, key ui.Key) bool {
	t := a.ss.kb.rec
	switch {
	case key == ui.KeyEscape && mods == 0:
		a.setKbRecording(kbTarget{})
		return true
	case (key == ui.KeyBackspace || key == ui.KeyDelete) && mods == 0:
		if t.key != "" {
			a.writeBinding(t, "")
		}
		a.setKbRecording(kbTarget{})
		return true
	}
	var spelled string
	if t.section == config.SectionGUI {
		name, ok := keyNames[key]
		if !ok {
			return false
		}
		if mods&(ui.Super|ui.Ctrl|ui.Alt) == 0 && !strings.HasPrefix(name, "F") {
			a.ss.notice = shortcutNeeds()
			return true
		}
		var parts []string
		if mods&ui.Super != 0 && runtime.GOOS == "darwin" {
			parts = append(parts, "CmdOrCtrl")
		} else if mods&ui.Super != 0 {
			parts = append(parts, "Super")
		}
		if mods&ui.Ctrl != 0 {
			parts = append(parts, "Ctrl")
		}
		if mods&ui.Alt != 0 {
			parts = append(parts, "Alt")
		}
		if mods&ui.Shift != 0 {
			parts = append(parts, "Shift")
		}
		spelled = configKeyOf(strings.Join(append(parts, name), "+"))
	} else {
		s, ok := keyString(mods, key)
		if !ok {
			return false
		}
		spelled = s
	}
	a.writeBinding(t, spelled)
	a.setKbRecording(kbTarget{})
	return true
}

func (a *App) writeBinding(t kbTarget, key string) {
	a.ss.notice = ""
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil {
		a.ss.notice = locales.ToastSaveSettingsFailed(errText(err))
		return
	}
	kb := &cfg.Keybindings
	if t.action == config.LeaderAction {
		if key == "" {
			return
		}
		if p := config.LeaderProblem(cfg, key); p != "" {
			a.ss.notice = p
			return
		}
		kb.LeaderKey = key
		a.saveKeys(cfg)
		return
	}
	table := kb.SectionFor(t.section)
	if table == nil {
		return
	}
	keys := slices.Clone(table[t.action])
	if t.key != "" {
		keys = slices.DeleteFunc(keys, func(k string) bool { return config.SameKey(k, t.key) })
	}
	if key != "" {
		for _, k := range keys {
			if config.SameKey(k, key) {
				a.ss.notice = locales.KbAlreadyBound(keyFace(key))
				return
			}
		}
		for _, p := range config.ReservedPlatforms() {
			if r, ok := config.ReservedFor(p, key, t.action); ok {
				a.ss.notice = locales.KbReserved(r.Reason)
			}
		}
		for _, s := range config.ScopesFor(kb) {
			if s.ID != t.scope {
				continue
			}
			for _, name := range s.Sections {
				other := kb.SectionFor(name)
				for action, held := range other {
					if name == t.section && action == t.action {
						continue
					}
					kept := slices.DeleteFunc(slices.Clone(held), func(k string) bool { return config.SameKey(config.ResolveMod(k), config.ResolveMod(key)) })
					if len(kept) != len(held) {
						if len(kept) == 0 {
							kept = []string{}
						}
						other[action] = kept
						a.ss.notice = locales.KbTaken(a.actionDesc(action), keyFace(key))
					}
				}
			}
		}
		keys = append(keys, key)
	}
	if keys == nil {
		keys = []string{}
	}
	table[t.action] = keys
	a.saveKeys(cfg)
}

func (a *App) saveKeys(cfg *config.UserConfig) {
	if _, err := config.SaveUserConfig(cfg); err != nil {
		a.ss.notice = locales.ToastSaveSettingsFailed(err.Error())
		return
	}
	a.reloadKeys()
	a.ss.kb.report = nil
}

func (a *App) kbDefault(r kbRow) []string {
	d := a.kbDefaults()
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

func (a *App) kbChanged(r kbRow) bool {
	def := a.kbDefault(r)
	var have []string
	for _, k := range r.keys {
		have = append(have, k.Key)
	}
	if len(def) != len(have) {
		return true
	}
	for i := range def {
		if !config.SameKey(def[i], have[i]) {
			return true
		}
	}
	return false
}

func (a *App) kbRestore(r kbRow) {
	cfg, err := config.LoadUserConfig()
	if err != nil || cfg == nil {
		a.ss.notice = locales.ToastSaveSettingsFailed(errText(err))
		return
	}
	def := slices.Clone(a.kbDefault(r))
	if r.action == config.LeaderAction {
		cfg.Keybindings.LeaderKey = def[0]
		a.saveKeys(cfg)
		return
	}
	table := cfg.Keybindings.SectionFor(r.section)
	if table == nil {
		return
	}
	if def == nil {
		def = []string{}
	}
	table[r.action] = def
	a.saveKeys(cfg)
}

func (a *App) conflictsTab(c *ui.Context, pal *palette, rep *config.KeybindReport, cfg *config.KeybindingsConfig) {
	if len(rep.Collisions) == 0 {
		ui.Text(c, locales.KbNoConflicts()).FontSize(fsBody).TextColor(pal.textMuted).Padding(0, 4)
		return
	}
	for i, col := range rep.Collisions {
		title := locales.KbConflictTitle(keyFace(col.Key), col.ScopeName)
		ui.Column(c.Key("cf-" + itoa(i))).Children(func() {
			settingsGroup(c, pal, title, "", func() {
				settingRow(c, pal, col.WinnerDesc, locales.KbRuns(), nil)
				for _, l := range col.Losers {
					desc := l.Desc
					if desc == "" {
						desc = l.Action
					}
					settingRow(c, pal, desc, locales.KbNeverRuns(col.WinnerDesc), func() {
						if cfg.SectionFor(l.Section) == nil {
							return
						}
						if smallButton(c, "rm-"+l.Section+"-"+l.Action, locales.KbRemoveKey(), false, pal) {
							a.writeBinding(kbTarget{scope: col.Scope, section: l.Section, action: l.Action, key: col.Key}, "")
						}
					})
				}
			})
		})
	}
}
