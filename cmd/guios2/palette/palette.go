// Package palette is the command palette of guios2: one search over the
// sessions, their panes and every entry of the actions table. It opens
// from the keys of command_palette in the tuios config and from the
// palette.open entry, and runs what the user picks through the registry.
package palette

import (
	"cmp"
	"embed"
	"slices"
	"strings"
	"unicode"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/pkg/fuzzy"
)

//go:embed icons/*.svg
var iconFiles embed.FS

var searchIcon = func() *ui.SVG {
	b, err := iconFiles.ReadFile("icons/f7-search.svg")
	if err != nil {
		panic(err)
	}
	return ui.MustParseSVG(b)
}()

// Sizes of the palette, in DIPs.
const (
	Width   = 600
	RowH    = 34
	HeadH   = 28
	MaxList = 420
)

// Kinds of row.
const (
	KindSession = iota
	KindPane
	KindCommand
)

// Item is a row the palette can run.
type Item struct {
	// Key names the row: "s:" and a session id, "p:" and a pane id, or
	// an entry's id.
	Key  string
	Kind int
	// Title and Detail are what the row says; Window and Leader its key
	// hints.
	Title, Detail, Window, Leader string
	// Off marks an entry nothing in guios2 runs yet.
	Off, Danger bool
	Status      proto.Status
	words       string
	run         func()
	score       int
	hits        []int
}

type row struct {
	head string
	it   *Item
}

func (r row) key() string {
	if r.it == nil {
		return "h:" + r.head
	}
	return r.it.Key
}

// Palette is the palette of one window.
type Palette struct {
	// Open tells whether the palette shows, Query what is typed in it.
	Open, Wide *ui.Signal[bool]
	Query      *ui.Signal[string]
	// Chosen is the key of the row Enter runs.
	Chosen *ui.Signal[string]

	st     *store.Store
	reg    *actions.Registry
	config func() *config.UserConfig
	keys   *config.KeybindRegistry
	list   *ui.ListElement[row, string]
}

// New returns a closed palette over the store that runs entries through
// reg. config returns the tuios config, for the key hints and the
// commands; it may return nil.
func New(st *store.Store, reg *actions.Registry, cfg func() *config.UserConfig) *Palette {
	return &Palette{
		Open: ui.NewSignal(false), Wide: ui.NewSignal(false), Query: ui.NewSignal(""), Chosen: ui.NewSignal(""),
		st: st, reg: reg, config: cfg,
	}
}

// Show opens the palette, from a handler.
func (p *Palette) Show() {
	p.Query.Set("")
	p.Open.Set(true)
}

// Items returns every row of the palette, unranked: the sessions, the
// panes of the sessions with more than one, and the entries.
func (p *Palette) Items() []*Item {
	var items []*Item
	st := p.st
	for i, id := range st.Sessions.Peek() {
		ss := st.Session(id)
		if ss == nil {
			continue
		}
		d := ss.Data.Peek()
		var parts []string
		if pr := ss.Project.Peek(); pr != "" {
			parts = append(parts, pr)
		}
		if d.Process != "" {
			parts = append(parts, d.Process)
		}
		it := &Item{Key: "s:" + id, Kind: KindSession, Title: ss.Name.Peek(), Detail: strings.Join(parts, " · "), Status: ss.Status.Peek(),
			run: func() { st.Select(id) }}
		if i < 9 {
			it.Window = actions.Chord("mod+" + string(rune('1'+i)))
		}
		items = append(items, it)
	}
	for _, id := range st.Sessions.Peek() {
		ss := st.Session(id)
		if ss == nil || len(ss.Panes.Peek()) < 2 {
			continue
		}
		name := ss.Name.Peek()
		for _, pid := range ss.Panes.Peek() {
			pn := st.Pane(pid)
			if pn == nil {
				continue
			}
			detail := name
			if dir := pn.Dir.Peek(); dir != "" && dir != name {
				detail += " · " + dir
			}
			items = append(items, &Item{Key: "p:" + pid, Kind: KindPane, Title: pn.Title.Peek(), Detail: detail, Status: pn.Status.Peek(),
				words: name + " " + pn.Process.Peek() + " " + pn.Agent.Peek() + " pane window",
				run: func() {
					st.Select(id)
					st.FocusPane(id, pid)
				}})
		}
	}
	cfg := p.config()
	if cfg != nil && p.keys == nil {
		p.keys = config.NewKeybindRegistry(cfg)
	}
	var on, off []*Item
	for _, e := range slices.Concat(actions.Catalog(), actions.Commands(cfg)) {
		if e.ID == "palette.open" {
			continue
		}
		it := &Item{Key: e.ID, Kind: KindCommand, Title: e.Title, Danger: e.Danger, words: e.Words + " " + string(e.Area)}
		it.Window, it.Leader = actions.Keys(p.keys, cfg, e)
		if p.reg.Runs(e) {
			it.run = func() { p.reg.Run(e) }
			on = append(on, it)
		} else {
			it.Off, it.Detail = true, "Not available yet"
			off = append(off, it)
		}
	}
	slices.SortStableFunc(on, func(a, b *Item) int {
		switch {
		case a.Danger == b.Danger:
			return 0
		case a.Danger:
			return 1
		}
		return -1
	})
	return slices.Concat(items, on, off)
}

var groups = [...]func() string{locales.PaletteSessions, locales.PalettePanes, locales.PaletteCommands}

func match(m *fuzzy.Matcher, query string, it *Item) (int, []int, bool) {
	query = strings.TrimSpace(query)
	if query == "" {
		return 0, nil, true
	}
	if r, ok := m.Find(query, it.Title); ok {
		return r.Score * 4, slices.Clone(r.Positions), true
	}
	more := it.Detail + " " + it.words
	score := 0
	var hits []int
	for t := range strings.FieldsSeq(query) {
		if r, ok := m.Find(t, it.Title); ok {
			score += r.Score * 2
			hits = append(hits, r.Positions...)
			continue
		}
		if !startsWord(more, t) {
			return 0, nil, false
		}
		score += 4 * len(t)
	}
	slices.Sort(hits)
	return score, slices.Compact(hits), true
}

func startsWord(text, t string) bool {
	t = strings.ToLower(t)
	for _, w := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if strings.HasPrefix(w, t) {
			return true
		}
	}
	return false
}

// Rank returns the rows for a query: with no query, the items in groups
// under their headings; with one, the items that match, best first.
func Rank(items []*Item, query string) []row {
	var m fuzzy.Matcher
	var rows []row
	q := strings.TrimSpace(query)
	last := -1
	var hits []*Item
	for _, it := range items {
		sc, h, ok := match(&m, q, it)
		if !ok {
			continue
		}
		it.score, it.hits = sc, h
		if it.Off {
			it.score -= 1 << 20
		}
		hits = append(hits, it)
	}
	if q != "" {
		slices.SortStableFunc(hits, func(a, b *Item) int { return cmp.Compare(b.score, a.score) })
		for _, it := range hits {
			rows = append(rows, row{it: it})
		}
		return rows
	}
	for _, it := range hits {
		if it.Kind != last {
			rows = append(rows, row{head: groups[it.Kind]()})
			last = it.Kind
		}
		rows = append(rows, row{it: it})
	}
	return rows
}

func firstOn(rows []row) string {
	for _, r := range rows {
		if r.it != nil && !r.it.Off {
			return r.it.Key
		}
	}
	return ""
}

var (
	scrim = s.Of(s.Background(theme.Scrim), s.Justify(s.Start))
	panel = s.Of(s.Width(Width), s.MaxWidth(s.Percent(92)), s.Radius(14), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2),
		s.Shadow(s.BoxShadow{Y: 12, Blur: 32, Spread: -12, Color: s.RGBA(0, 0, 0, 0.7)}), s.Overflow(s.Clip), s.TextColor(theme.Text))
	search = s.Of(s.Direction(s.Horizontal), s.Height(52), s.Padding(0, 18), s.Gap(12), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line))
	input   = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(15), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	rowBox  = s.Of(s.Direction(s.Horizontal), s.Height(RowH), s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.Radius(8))
	headBox = s.Of(s.Height(HeadH), s.Padding(10, 10, 0, 10), s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(theme.Text3))
	title   = s.Of(s.FontSize(13), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(40))
	detail  = s.Of(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(4), s.MaxWidth(s.Percent(45)))
	keyCap  = s.Of(s.FontSize(11), s.FontWeight(s.Medium), s.Padding(2, 6), s.Radius(5), s.Background(theme.Fill), s.TextColor(theme.Text2),
		s.SingleLine(true), s.NoShrink(true))
	dot   = s.Of(s.Width(8), s.Height(8), s.Radius(4))
	empty = s.Of(s.Padding(18), s.FontSize(13), s.TextColor(theme.Text3))
)

func statusColor(st proto.Status) func() s.Color {
	switch st {
	case proto.Working:
		return theme.Work
	case proto.Waiting:
		return theme.Need
	case proto.Failed:
		return theme.Err
	}
	return nil
}

func spans(text string, hits []int) []ui.Span {
	if len(hits) == 0 {
		return []ui.Span{{Text: text}}
	}
	hit := map[int]bool{}
	for _, h := range hits {
		hit[h] = true
	}
	var out []ui.Span
	start, on := 0, hit[0]
	flush := func(end int) {
		if end <= start {
			return
		}
		sp := ui.Span{Text: text[start:end]}
		if on {
			sp.Style = s.Of(s.TextColor(s.Palette.Accent), s.FontWeight(s.Semibold))
		}
		out = append(out, sp)
	}
	for i := range text {
		if hit[i] != on {
			flush(i)
			start, on = i, hit[i]
		}
	}
	flush(len(text))
	return out
}

// View makes the palette and its keys. Call it once in the window's view.
func (p *Palette) View() {
	cfg := p.config()
	keys := []string{"mod+shift+p"}
	if cfg != nil {
		if k := cfg.Keybindings.GUI["command_palette"]; len(k) > 0 {
			keys = k
		}
	}
	for _, k := range keys {
		if sc, err := ui.ParseKeyShortcut(actions.Accelerator(k)); err == nil && sc.Key != 0 {
			ui.Shortcut(sc.Mods, sc.Key, p.Show)
		}
	}
	win := ui.Current().Size()
	ui.DialogBase(p.Open, func(backdrop, pn ui.Element) {
		backdrop.Style(scrim, s.PaddingTop(func() float32 { return max(win.Get().Height*0.12, 40) }))
		pn.Style(panel).Label(locales.PaletteLabel())
		p.body()
	})
}

func (p *Palette) body() {
	items := p.Items()
	rows := ui.NewMemoFunc(func() []row { return Rank(items, p.Query.Get()) }, nil)
	ui.Watch(func() string { return p.Query.Get() }, func(string, string) { p.Chosen.Set(firstOn(rows.Peek())) })
	chosen := ui.NewSelector[string](p.Chosen)
	ui.Row().Style(search).Children(func() {
		ui.Icon(searchIcon).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
		in := ui.TextInputBase(p.Query).Placeholder(locales.PalettePlaceholder())
		in.Style(input).Label(locales.PaletteLabel()).FocusRing(false).AutoFocus()
		in.OnKey(func(ev ui.KeyEvent) bool { return p.key(ev, rows.Peek()) })
	})
	ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
		ui.Text(locales.PaletteNoMatches()).Style(empty)
	})
	height := func() float32 {
		h := float32(12)
		for _, r := range rows.Get() {
			if r.it == nil {
				h += HeadH
			} else {
				h += RowH
			}
			if h > MaxList {
				return MaxList
			}
		}
		if h <= 12 {
			return 0
		}
		return h
	}
	p.list = ui.List(rows, row.key, func(r row, _ ui.ListRow) {
		if r.it == nil {
			ui.Text(r.head).Style(headBox)
			return
		}
		it := r.it
		color := theme.Text
		switch {
		case it.Off:
			color = theme.Text4
		case it.Danger:
			color = theme.Err
		}
		el := ui.Row().Style(rowBox, s.Background(func() s.Color {
			if chosen.Is(it.Key) {
				return theme.Sel()
			}
			return s.Transparent
		})).Role(ui.RoleOption).Label(it.Title).AccessSelected(func() bool { return chosen.Is(it.Key) })
		if !it.Off {
			el.OnClick(func() { p.choose(it) }).OnHover(func(in bool) {
				if in {
					p.Chosen.Set(it.Key)
				}
			})
		}
		el.Children(func() {
			ui.Box().Style(s.Width(14), s.Height(14), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				if c := statusColor(it.Status); c != nil {
					ui.Box().Style(dot, s.Background(c))
				}
			})
			ui.Spans(func() []ui.Span {
				var m fuzzy.Matcher
				_, hits, _ := match(&m, p.Query.Get(), it)
				return spans(it.Title, hits)
			}).Style(title, s.TextColor(color))
			if it.Detail != "" {
				ui.Text(it.Detail).Style(detail)
			}
			ui.Box().Style(s.Grow(1))
			for _, k := range []string{it.Window, it.Leader} {
				if k != "" {
					ui.Text(k).Style(keyCap)
				}
			}
		})
	}).Style(s.Height(height), s.Padding(6, 6, 6, 6), s.NoShrink(true)).Label(locales.PaletteLabel())
}

func (p *Palette) choose(it *Item) {
	if it == nil || it.Off || it.run == nil {
		return
	}
	p.Open.Set(false)
	it.run()
}

const page = 8

func (p *Palette) key(ev ui.KeyEvent, rows []row) bool {
	step := 0
	switch {
	case ev.Key == ui.KeyDown || ev.Mods == ui.Ctrl && ev.Key == ui.KeyN:
		step = 1
	case ev.Key == ui.KeyUp || ev.Mods == ui.Ctrl && ev.Key == ui.KeyP:
		step = -1
	case ev.Key == ui.KeyPageDown:
		step = page
	case ev.Key == ui.KeyPageUp:
		step = -page
	case ev.Key == ui.KeyEnter:
		for _, r := range rows {
			if r.it != nil && r.it.Key == p.Chosen.Peek() {
				p.choose(r.it)
				break
			}
		}
		return true
	default:
		return false
	}
	var on []int
	at := -1
	for i, r := range rows {
		if r.it != nil && !r.it.Off {
			if r.it.Key == p.Chosen.Peek() {
				at = len(on)
			}
			on = append(on, i)
		}
	}
	if len(on) == 0 {
		return true
	}
	n := at + step
	if step == 1 || step == -1 {
		n = (n + len(on)) % len(on)
	} else {
		n = min(max(n, 0), len(on)-1)
	}
	i := on[n]
	p.Chosen.Set(rows[i].it.Key)
	if p.list != nil {
		if first, last := p.list.Visible(); i <= first || i >= last {
			align := s.End
			if i <= first {
				align = s.Start
			}
			if n == 0 {
				i = 0
			}
			p.list.ScrollTo(i, align)
		}
	}
	return true
}
