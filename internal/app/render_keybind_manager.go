package app

import (
	"image/color"
	"strings"

	kcell "tuios.dev/cell"
	"tuios.dev/ui"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
)

const (
	keybindInnerWidth  = 74
	keybindVisibleRows = 11
	keybindKeyColumn   = 20
	keybindScopeColumn = 18
	keybindDetailRows  = 4
)

var keybindHints = []overlay.Hint{
	{Key: "/", Label: "filter"},
	{Key: "tab", Label: "section"},
	{Key: hintListMove, Label: "move"},
	{Key: "ctrl+r", Label: "record"},
	{Key: "ctrl+d", Label: "unbind"},
	{Key: "esc", Label: "close"},
}

type keybindMarks struct {
	dead    string
	unbound string
	clash   string
	ok      string
	live    string
	bullet  string
}

func keybindGlyphs() keybindMarks {
	if chromekit.UseASCII() {
		return keybindMarks{dead: "x", unbound: "-", clash: "!", ok: " ", live: "<<", bullet: "-"}
	}
	return keybindMarks{dead: "✕", unbound: "○", clash: "▲", ok: " ", live: "◂", bullet: "·"}
}

func (m *OS) keybindOverlay() *listOverlay {
	list := m.keybindList()
	cfg := &listOverlay{
		Kind:       "keybinds",
		Title:      "Keybinds",
		Width:      keybindInnerWidth,
		MaxVisible: keybindVisibleRows,
		Tabs:       KeybindTabNames,
		Tab:        m.KeybindTab,
		Count:      m.keybindRowCount(),
		Selected:   list.Cursor,
		Scroll:     &list.Scroll,
		EmptyMsg:   m.keybindEmptyMessage(),
		Hints:      keybindHints,
		RenderRow: func(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
			return m.keybindRow(i, selected, bg, pal, width)
		},
		DetailFor: func(width int) []string {
			return describeLines(m.keybindDetail(list.Cursor), "", width, keybindDetailRows, m.overlayUI())
		},
	}
	if m.KeybindArmed() {
		cfg.Hints = nil
	} else if m.KeybindTab == KeybindTabBindings {
		cfg.Hints = keybindHints[1:]
		cfg.Search = true
		cfg.QueryParts = m.keybinds.lists[KeybindTabBindings].Query.Parts
	} else {
		cfg.Subtitle = m.keybindTabSubtitle()
	}
	if key, _ := m.KeybindCaptured(); !m.KeybindArmed() && cfg.Count == 0 && (m.KeybindTab != KeybindTabRecord || key == "") {
		cfg.Hints = []overlay.Hint{
			{Key: "/", Label: "filter"},
			{Key: "tab", Label: "section"},
			{Key: "ctrl+r", Label: "record"},
			{Key: "esc", Label: "close"},
		}
		if cfg.Search {
			cfg.Hints = cfg.Hints[1:]
		}
	}
	return cfg
}

func (m *OS) renderKeybindManager() (string, overlay.Geometry, []overlayRowHit) {
	cfg := m.keybindOverlay()
	if m.KeybindTab != KeybindTabRecord {
		_, visible, _ := m.listOverlayLayout(cfg)
		m.keybindList().Fit(cfg.Count, visible)
		cfg.Selected = m.keybindList().Cursor
		return m.renderListOverlay(cfg)
	}
	pal := m.overlayUI()
	cfg.Search, cfg.Subtitle = false, ""
	width, visible, hints := m.listOverlayLayout(cfg)
	target := kitSubtitleRows + visible + keybindDetailRows + 1
	if rh := m.panelRoomHeight(); rh > 0 {
		target = max(min(target, rh-kitpanel.Chrome(true, false, true, len(hints) > 0, kitpanel.Boxed(pal))), 1)
	}
	lines := m.keybindRecordBody(pal, width, target)
	p := kitpanel.Panel{Title: cfg.Title, Width: width, Body: len(lines), Hints: hints, Boxed: kitpanel.Boxed(pal), Tabs: cfg.Tabs, Tab: cfg.Tab}
	content, geo := m.drawKitPanel(cfg.Kind, p, pal, func(f *ui.Frame, r kcell.Rect) {
		for i, l := range lines {
			kitpanel.Text(f, r.X, r.Y+i, r.W, l, f.Style(kpSurface, 0))
		}
	})
	return content, geo, nil
}

func (m *OS) keybindTabSubtitle() string {
	rep := m.KeybindReport()
	switch m.KeybindTab {
	case KeybindTabConflicts:
		if len(rep.Collisions) == 0 {
			return "No key is used twice in the same scope"
		}
		return "Keys used twice. ctrl+d removes the bindings that never run."
	case KeybindTabGuests:
		if len(rep.GuestClashes) == 0 {
			return "No program needs a key that tuios uses"
		}
		return "Keys tuios uses that a program also wants"
	}
	return ""
}

func (m *OS) keybindEmptyMessage() string {
	switch m.KeybindTab {
	case KeybindTabConflicts:
		return "No conflicts. Each key does one thing."
	case KeybindTabGuests:
		return "No program needs a key that tuios uses."
	}
	if m.KeybindQuery() != "" {
		return "No binding matches that filter"
	}
	return "No bindings configured"
}

func (m *OS) keybindRow(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	switch m.KeybindTab {
	case KeybindTabConflicts:
		return m.keybindConflictRow(i, selected, bg, pal, width)
	case KeybindTabGuests:
		return m.keybindGuestRow(i, selected, bg, pal, width)
	}
	return m.keybindBindingRow(i, selected, bg, pal, width)
}

func keybindRowChrome(selected bool, mark string, markFg, bg color.Color, pal *chromekit.Palette) string {
	marker := "  "
	if selected {
		marker = "› "
	}
	left := overlay.BoldText(bg, pal.Accent, true, marker)
	left += overlay.BoldText(bg, chromekit.ReadableAt(markFg, bg, chromekit.MarkFloor),
		true, chromekit.Fill(mark, 2, bg))
	return left
}

func (m *OS) keybindBindingRow(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	all := m.FilteredKeybindRows()
	if i < 0 || i >= len(all) {
		return overlay.PlainText(pal.Surface, " ")
	}
	b := all[i]
	glyphs := keybindGlyphs()

	mark, markFg := glyphs.ok, pal.FgMute
	switch {
	case b.Shadowed:
		mark, markFg = glyphs.dead, pal.Warn
	case b.Unbound:
		mark, markFg = glyphs.unbound, pal.FgMute
	}
	left := keybindRowChrome(selected, mark, markFg, bg, pal)

	keyFg := pal.AccentBright
	descFg := pal.FgDim
	if selected {
		descFg = pal.Fg
	}
	if b.Shadowed || b.Unbound {
		keyFg, descFg = pal.FgMute, pal.FgMute
	}

	press := b.Press
	if b.Unbound {
		press = "unbound"
	}
	keyCol := min(keybindKeyColumn, max(width/3, 8))
	key := overlay.BoldText(bg, chromekit.Readable(keyFg, bg), true,
		chromekit.Fill(overlay.Truncate(press, keyCol-1), keyCol, bg))

	scope := scopeShortName(b.Scope)
	scopeW := lipgloss.Width(scope) + kitColumnGap
	descW := max(width-lipgloss.Width(left)-keyCol-scopeW, 1)
	desc := overlay.Text(bg, descFg, overlay.Truncate(b.Desc, descW))

	row := left + key + desc
	gap := max(width-lipgloss.Width(row)-lipgloss.Width(scope), kitColumnGap)
	return row + overlay.PlainText(bg, strings.Repeat(" ", gap)) +
		overlay.Text(bg, chromekit.Structure(bg), scope)
}

func (m *OS) keybindConflictRow(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	all := m.KeybindReport().Collisions
	if i < 0 || i >= len(all) {
		return overlay.PlainText(pal.Surface, " ")
	}
	c := all[i]
	glyphs := keybindGlyphs()

	left := keybindRowChrome(selected, glyphs.dead, pal.Warn, bg, pal)

	keyCol := min(keybindKeyColumn, max(width/3, 8))
	key := overlay.BoldText(bg, chromekit.Readable(pal.AccentBright, bg), true,
		chromekit.Fill(overlay.Truncate(c.Press, keyCol-1), keyCol, bg))

	text := lipgloss.Sprintf("runs %s %s %d dead", c.Winner, glyphs.bullet, len(c.Losers))
	if c.CrossSection {
		text += lipgloss.Sprintf(" %s 2 tables", glyphs.bullet)
	}
	scope := scopeShortName(c.Scope)
	scopeW := lipgloss.Width(scope) + kitColumnGap
	descW := max(width-lipgloss.Width(left)-keyCol-scopeW, 1)
	descFg := pal.FgDim
	if selected {
		descFg = pal.Fg
	}
	desc := overlay.Text(bg, descFg, overlay.Truncate(text, descW))

	row := left + key + desc
	gap := max(width-lipgloss.Width(row)-lipgloss.Width(scope), kitColumnGap)
	return row + overlay.PlainText(bg, strings.Repeat(" ", gap)) +
		overlay.Text(bg, chromekit.Structure(bg), scope)
}

func (m *OS) keybindGuestRow(i int, selected bool, bg color.Color, pal *chromekit.Palette, width int) string {
	all := m.KeybindReport().GuestClashes
	if i < 0 || i >= len(all) {
		return overlay.PlainText(pal.Surface, " ")
	}
	c := all[i]
	glyphs := keybindGlyphs()

	left := keybindRowChrome(selected, glyphs.clash, pal.Warning, bg, pal)

	keyCol := min(keybindKeyColumn, max(width/3, 8))
	key := overlay.BoldText(bg, chromekit.Readable(pal.AccentBright, bg), true,
		chromekit.Fill(overlay.Truncate(c.Key, keyCol-1), keyCol, bg))

	tail := c.Program
	if c.Running {
		tail = c.Program + " " + glyphs.live + " now"
	}
	tailW := lipgloss.Width(tail) + kitColumnGap
	descW := max(width-lipgloss.Width(left)-keyCol-tailW, 1)
	descFg := pal.FgDim
	if selected {
		descFg = pal.Fg
	}
	desc := overlay.Text(bg, descFg, overlay.Truncate(c.ProgramUse, descW))

	tailFg := chromekit.Structure(bg)
	if c.Running {
		tailFg = chromekit.ReadableAt(pal.Warning, bg, chromekit.MarkFloor)
	}
	row := left + key + desc
	gap := max(width-lipgloss.Width(row)-lipgloss.Width(tail), kitColumnGap)
	return row + overlay.PlainText(bg, strings.Repeat(" ", gap)) +
		overlay.Text(bg, tailFg, tail)
}

func (m *OS) keybindDetail(selected int) string {
	rep := m.KeybindReport()
	switch m.KeybindTab {
	case KeybindTabConflicts:
		if selected < 0 || selected >= len(rep.Collisions) {
			return ""
		}
		c := rep.Collisions[selected]
		var dead []string
		for _, l := range c.Losers {
			dead = append(dead, l.Action+" ["+l.Section+"]")
		}
		detail := "In " + c.ScopeName + ", " + c.Press + " runs " + c.Winner +
			". Never runs: " + strings.Join(dead, ", ") + "."
		if c.CrossSection {
			detail += " The bindings sit in different tables in config.toml. The later table wins."
		}
		return detail + " ctrl+d removes the dead ones, which changes no key. ctrl+x frees " + c.Key + "."
	case KeybindTabGuests:
		if selected < 0 || selected >= len(rep.GuestClashes) {
			return ""
		}
		c := rep.GuestClashes[selected]
		lead := "From the program list, not from this pane. "
		if c.Running {
			lead = "From the program list, and " + rep.Pane.Command + " runs in this pane now. "
		}
		return lead + "tuios takes " + c.Key + " (" + c.TuiosDesc + "), so " +
			c.Program + " never sees it. " + c.Program + " wants it for " + c.ProgramUse + ". " + c.Note
	}

	all := m.FilteredKeybindRows()
	if selected < 0 || selected >= len(all) {
		return ""
	}
	b := all[selected]
	if b.Unbound {
		return b.Desc + " has no key. config.toml says " + b.Action +
			" = [] in [" + b.Section + "], so the default stays off. Press ctrl+r to record one."
	}
	if b.Shadowed {
		return "This key never works: " + b.ShadowedBy +
			" already has " + b.Key + " in this scope. Pressing it runs that instead. " +
			"ctrl+d takes the dead binding off " + b.Action + "."
	}
	var detail strings.Builder
	detail.WriteString(b.Desc)
	detail.WriteString(". Bound in [")
	detail.WriteString(b.Section)
	detail.WriteString("]. ctrl+d unbinds it; ctrl+x takes ")
	detail.WriteString(b.Key)
	detail.WriteString(" off every action.")
	for _, s := range rep.Swallowed {
		if config.SameKey(s.Key, b.Key) {
			detail.WriteString(" Terminal mode takes this key, so the program in the pane never sees it.")
			break
		}
	}
	if v := config.AmbiguityVerdict(b.Key, rep.Pane.HostDisambiguates); v != "" {
		detail.WriteString(" ")
		detail.WriteString(v)
	}
	return detail.String()
}

func scopeShortName(id string) string {
	for _, s := range config.Scopes("") {
		if s.ID == id {
			return strings.ToLower(s.Name)
		}
	}
	return id
}

func (m *OS) keybindRecordBody(pal *chromekit.Palette, width, target int) []string {
	bg := pal.Surface
	glyphs := keybindGlyphs()
	rep := m.KeybindReport()
	key, fate := m.KeybindCaptured()

	headFg := pal.FgDim
	labelFg := chromekit.Structure(bg)
	bodyFg := pal.Fg

	var lines []string
	add := func(s string) { lines = append(lines, s) }
	section := func(title string) {
		add(overlay.PlainText(bg, " "))
		add(overlay.Text(bg, labelFg, strings.ToUpper(title)))
	}

	_, bindAction := m.KeybindBindTarget()

	switch {
	case m.KeybindArmed():
		add(overlay.PlainText(bg, " "))
		add(overlay.BoldText(bg, chromekit.Readable(pal.Accent, bg), true,
			"tuios records the next key, including Esc."))
		armed := "tuios records 1 key. The next key works as normal."
		if bindAction != "" {
			armed = "tuios then asks to bind it to " + bindAction + "."
		}
		add(overlay.Text(bg, headFg, armed))
	case key == "":
		add(overlay.PlainText(bg, " "))
		add(overlay.Text(bg, headFg, "Press ctrl+r to see what a key does."))
		add(overlay.Text(bg, headFg, "To bind a key, select an action on the Bindings tab."))
		add(overlay.Text(bg, headFg, "Then press ctrl+r."))
	default:
		add(overlay.PlainText(bg, " "))
		add(overlay.KeyBadge(key, pal) + overlay.PlainText(bg, "") +
			overlay.Text(bg, headFg, keybindFateHeadline(fate)))
		switch {
		case m.KeybindBound() == key:
			add(overlay.Text(bg, chromekit.Readable(pal.Success, bg),
				""+glyphs.ok+" written to config as "+bindAction))
		case bindAction != "":
			add(overlay.Text(bg, chromekit.Readable(pal.Accent, bg),
				overlay.EnterKey()+" bind it to "+bindAction+"   esc  leave it alone"))
		case !fate.Free:
			add(overlay.Text(bg, chromekit.Readable(pal.Accent, bg),
				"ctrl+d  take "+key+" off every action, so the pane gets it"))
		}
	}

	if key != "" && !m.KeybindArmed() {
		section("in tuios")
		if len(fate.Acts) == 0 {
			add(overlay.Text(bg, bodyFg, glyphs.ok+" tuios does not use this key in any scope"))
		}
		for _, a := range fate.Acts {
			mark := glyphs.ok
			text := a.Desc
			if a.Shadowed {
				mark = glyphs.dead
				text = a.Desc + " (dead: " + a.ShadowedBy + " has the key)"
			}
			add(overlay.Text(bg, bodyFg, mark+" ") +
				overlay.Text(bg, labelFg, chromekit.Fill(scopeShortName(a.Scope), keybindScopeColumn, bg)) +
				overlay.Text(bg, bodyFg, overlay.Truncate(text, max(width-keybindScopeColumn-4, 8))))
		}
		if fate.SwallowedInTerminal {
			add(overlay.Text(bg, chromekit.ReadableAt(pal.Warning, bg, chromekit.MarkFloor),
				glyphs.clash+" ") +
				overlay.Text(bg, labelFg, chromekit.Fill("pane", keybindScopeColumn, bg)) +
				overlay.Text(bg, bodyFg, overlay.Truncate("taken by tuios: "+fate.SwallowReason, max(width-keybindScopeColumn-4, 8))))
		} else {
			add(overlay.Text(bg, bodyFg, glyphs.ok+" ") +
				overlay.Text(bg, labelFg, chromekit.Fill("pane", keybindScopeColumn, bg)) +
				overlay.Text(bg, headFg, "goes to the program in this pane"))
		}

		if fate.Ambiguity != "" {
			section("what a terminal can tell apart")
			for _, l := range wrapPlain(fate.Ambiguity, max(width-4, 10)) {
				add(overlay.Text(bg, headFg, l))
			}
		}

		if len(fate.GuestWants) > 0 {
			section("wanted by (program list, not this pane)")
			for _, g := range fate.GuestWants {
				tail := ""
				if g.Running {
					tail = " " + glyphs.live + " runs here now"
				}
				add(overlay.Text(bg, chromekit.ReadableAt(pal.Warning, bg, chromekit.MarkFloor),
					glyphs.clash+" ") +
					overlay.Text(bg, labelFg, chromekit.Fill(overlay.Truncate(g.Program, 22), 24, bg)) +
					overlay.Text(bg, bodyFg, overlay.Truncate(g.ProgramUse+tail, max(width-28, 8))))
			}
		}
	}

	if rep.Pane.Command != "" || rep.Pane.AltScreen {
		section("seen in this pane")
		for _, o := range rep.Observations {
			if o.What == "Host keyboard" {
				continue
			}
			for i, l := range wrapPlain(o.Detail, max(width-6, 10)) {
				lead := glyphs.bullet + " "
				if i > 0 {
					lead = "  "
				}
				add(overlay.Text(bg, headFg, lead+l))
			}
		}
	}

	for len(lines) < target {
		add(overlay.PlainText(bg, " "))
	}
	return lines[:target]
}

func keybindFateHeadline(fate config.KeyFate) string {
	switch {
	case fate.Free:
		return "free: tuios does not use it, so the pane gets it"
	case len(fate.Acts) == 0 && fate.SwallowedInTerminal:
		return "tuios takes it before the pane sees it"
	case len(fate.Acts) == 1:
		return "bound in 1 scope"
	default:
		return lipgloss.Sprintf("bound in %d scopes", len(fate.Acts))
	}
}
