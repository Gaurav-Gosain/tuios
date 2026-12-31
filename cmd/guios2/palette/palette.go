// Package palette is the command palette of guios2: one search over the
// sessions, their panes and every entry of the actions table. It opens
// from the keys of command_palette in the tuios config and from the
// palette.open entry, and runs what the user picks through the registry.
package palette

import (
	"cmp"
	"embed"
	"slices"
	"strconv"
	"strings"
	"time"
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
	Width   = 640
	RowH    = 40
	HeadH   = 32
	MaxList = 460
)

// Kinds of row.
const (
	KindSession = iota
	KindPane
	KindAgent
	KindMachine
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
	// Trail is the text at the end of the row, TrailColor its colour
	// (Text4 when nil).
	Trail      string
	TrailColor func() s.Color
	// Off marks an entry nothing in guios2 runs yet; Current the
	// session, workspace or pane the window shows.
	Off, Danger, Current bool
	Status               proto.Status
	// NoDot drops the status column, for rows that have no status.
	NoDot         bool
	words         string
	run           func()
	score         int
	hits          []int
	rename, close func()
}

// OnRun attaches the handler run when the user chooses it.
func (it *Item) OnRun(fn func()) *Item {
	it.run = fn
	return it
}

type row struct {
	head  string
	count int
	it    *Item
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
	// Closing is the key of the session a first Ctrl+D marked, which a
	// second one closes.
	Closing *ui.Signal[string]
	// OS selects the platform format for shortcut labels ("darwin", "linux").
	// Empty uses runtime.GOOS.
	OS string
	// Extra supplies dynamic rows (such as live agents and remote machines)
	// searched alongside sessions, panes, and commands.
	Extra func() []*Item

	st     *store.Store
	reg    *actions.Registry
	config func() *config.UserConfig
	keys   *config.KeybindRegistry
	list   *ui.ListElement[row, string]
	spec   spec

	searchFiles     func(string) ([]*Item, string)
	customLabel     string
	customItems     []*Item
	customMakeLabel func(name string) string
	customMakeRun   func(name string)
}

type spec struct {
	id       string
	action   string
	defaults []string
	width    float32
	preview  bool
	label    func() string
	hint     func() string
	none     func() string
	groups   []func() string
	counts   bool
	items    func() []*Item
	filter   func(q string) (kind int, only bool, rest string)
	make     func(q string) (string, bool)
	makeRun  func(name string)
	foot     func(it *Item) [][2]string
	keys     func(ev ui.KeyEvent, it *Item) bool
}

// New returns a closed palette over the store that runs entries through
// reg. config returns the tuios config, for the key hints and the
// commands; it may return nil.
func New(st *store.Store, reg *actions.Registry, cfg func() *config.UserConfig) *Palette {
	p := newPicker(st, reg, cfg)
	p.spec = spec{
		id: "palette.open", action: "command_palette", defaults: []string{"mod+shift+p"}, width: PreviewWidth, preview: true,
		label: locales.PaletteLabel, hint: locales.PalettePlaceholder, none: locales.PaletteNoMatches,
		groups: []func() string{
			locales.PaletteSessions,
			locales.PalettePanes,
			func() string { return "Agents" },
			func() string { return "Machines" },
			locales.PaletteCommands,
		},
		counts: true,
		items:  p.Items,
		foot: func(*Item) [][2]string {
			return [][2]string{{"↑", ""}, {"↓", "Select"}}
		},
	}
	return p
}

func newPicker(st *store.Store, reg *actions.Registry, cfg func() *config.UserConfig) *Palette {
	return &Palette{
		Open: ui.NewSignal(false), Wide: ui.NewSignal(false), Query: ui.NewSignal(""), Chosen: ui.NewSignal(""), Closing: ui.NewSignal(""),
		st: st, reg: reg, config: cfg,
	}
}

// Show opens the palette, from a handler.
func (p *Palette) Show() { p.ShowWith("") }

// ShowWith opens the palette with a query typed, from a handler.
func (p *Palette) ShowWith(q string) {
	p.searchFiles = nil
	p.customLabel = ""
	p.customItems = nil
	p.customMakeLabel = nil
	p.customMakeRun = nil
	p.Query.Set(q)
	p.Closing.Set("")
	p.Open.Set(true)
}

// ShowCustom opens the palette showing a focused custom list of items.
func (p *Palette) ShowCustom(label string, items []*Item) {
	p.ShowCustomWithCreate(label, items, nil, nil)
}

// ShowCustomWithCreate opens the palette showing a custom list where typing an
// unmatched name and pressing Enter invokes onCreate.
func (p *Palette) ShowCustomWithCreate(label string, items []*Item, makeLabel func(name string) string, onCreate func(name string)) {
	p.searchFiles = nil
	p.customLabel = label
	p.customItems = items
	p.customMakeLabel = makeLabel
	p.customMakeRun = onCreate
	p.Query.Set("")
	p.Closing.Set("")
	first := ""
	for _, it := range items {
		if it != nil && !it.Off {
			first = it.Key
			break
		}
	}
	p.Chosen.Set(first)
	if p.Open.Peek() {
		p.Open.Set(false)
	}
	p.Open.Set(true)
}

// ShowFileSearch runs find off the UI thread for each settled query.
func (p *Palette) ShowFileSearch(find func(string) ([]*Item, string)) {
	p.ShowCustom("Find a file", []*Item{})
	p.searchFiles = find
}

// Items returns every row of the palette, unranked: the sessions, the
// panes of the sessions with more than one, and the entries.
func (p *Palette) Items() []*Item {
	var items []*Item
	st := p.st
	for i, id := range st.Sessions.Peek() {
		ss := st.Session(id)
		if ss == nil || ss.Offline.Peek() {
			continue
		}
		d := ss.Data.Peek()
		var parts []string
		if pr := strings.TrimPrefix(ss.Project.Peek(), ss.Host+"/"); pr != "" && !strings.EqualFold(pr, "sessions") {
			parts = append(parts, pr)
		}
		if d.Process != "" {
			parts = append(parts, d.Process)
		}
		it := &Item{Key: "s:" + id, Kind: KindSession, Title: ui.Untrack(ss.Caption), Detail: strings.Join(parts, " · "), Status: ss.Status.Peek(),
			run: func() { st.Select(id) }}
		if i < 9 {
			it.Window = actions.ChordFor("mod+"+string(rune('1'+i)), p.OS)
		}
		items = append(items, it)
	}
	for _, id := range st.Sessions.Peek() {
		ss := st.Session(id)
		if ss == nil || ss.Offline.Peek() || len(ss.Panes.Peek()) < 2 {
			continue
		}
		name := ui.Untrack(ss.Caption)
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
	if p.Extra != nil {
		items = append(items, p.Extra()...)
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
		if (e.ID == "machine.keepAwake" || e.ID == "quickTerminal.toggle") && !p.reg.Runs(e) {
			continue
		}
		it := &Item{Key: e.ID, Kind: KindCommand, Title: e.Title, Danger: e.Danger, words: e.Words + " " + string(e.Area)}
		it.Window, it.Leader = actions.KeysFor(p.keys, cfg, e, p.OS)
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

func (sp *spec) rank(items []*Item, query string) []row {
	var m fuzzy.Matcher
	kind, only, q := 0, false, strings.TrimSpace(query)
	if sp.filter != nil {
		kind, only, q = sp.filter(query)
	}
	var hits []*Item
	for _, it := range items {
		if only && it.Kind != kind {
			continue
		}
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
		slices.SortStableFunc(hits, func(a, b *Item) int {
			if sp.counts && a.Kind != b.Kind {
				return cmp.Compare(a.Kind, b.Kind)
			}
			return cmp.Compare(b.score, a.score)
		})
		if !sp.counts {
			rows := make([]row, 0, len(hits))
			for _, it := range hits {
				rows = append(rows, row{it: it})
			}
			return rows
		}
	}
	var rows []row
	last := -1
	for i, it := range hits {
		if it.Kind != last {
			n := 0
			for _, o := range hits[i:] {
				if o.Kind == it.Kind {
					n++
				}
			}
			rows = append(rows, row{head: sp.groups[it.Kind](), count: n})
			last = it.Kind
		}
		rows = append(rows, row{it: it})
	}
	return rows
}

func firstOn(rows []row) string {
	first := ""
	for _, r := range rows {
		if r.it == nil || r.it.Off {
			continue
		}
		if !r.it.Current {
			return r.it.Key
		}
		if first == "" {
			first = r.it.Key
		}
	}
	return first
}

var (
	scrim = s.Of(s.Background(theme.Scrim), s.Justify(s.Start))
	panel = s.Of(s.MaxWidth(s.Percent(92)), s.Radius(14), s.Background(theme.Raised), s.BorderWidth(1), s.BorderColor(theme.Line2),
		s.Overflow(s.Clip), s.TextColor(theme.Text))
	search = s.Of(s.Direction(s.Horizontal), s.Height(56), s.Padding(0, 20), s.Gap(12), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line))
	input   = s.Of(s.Grow(1), s.MinWidth(0), s.FontSize(17), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3))
	escCap  = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Padding(4, 9), s.Radius(6), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.TextColor(theme.Text2), s.Cursor(s.CursorPointer), s.NoShrink(true))
	rowBox  = s.Of(s.Direction(s.Horizontal), s.Height(RowH), s.Padding(0, 14), s.Gap(12), s.Align(s.Center), s.Radius(8), s.BorderWidth(1))
	headBox = s.Of(s.Height(HeadH), s.Padding(10, 14, 2, 14), s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text3))
	title   = s.Of(s.FontSize(14), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(1), s.MinWidth(40))
	detail  = s.Of(s.FontSize(12.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"), s.Shrink(4), s.MaxWidth(s.Percent(45)))
	keyCap  = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.Padding(3, 8), s.Radius(5), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.TextColor(theme.Text2),
		s.SingleLine(true), s.NoShrink(true))
	dot   = s.Of(s.Width(8), s.Height(8), s.Radius(4))
	trail = s.Of(s.FontSize(12.5), s.SingleLine(true), s.NoShrink(true))
	foot  = s.Of(s.Direction(s.Horizontal), s.Height(42), s.Padding(0, 18), s.Gap(10), s.Align(s.Center), s.NoShrink(true),
		s.BorderWidth(1, 0, 0, 0), s.BorderColor(theme.Line), s.FontSize(12.5), s.TextColor(theme.Text3))
	empty = s.Of(s.Padding(20), s.FontSize(14), s.TextColor(theme.Text3))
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
	sp := &p.spec
	keys := sp.defaults
	if cfg := p.config(); cfg != nil && sp.action != "" {
		if k := cfg.Keybindings.GUI[sp.action]; len(k) > 0 {
			keys = k
		}
	}
	for _, k := range keys {
		if sc, err := ui.ParseKeyShortcut(actions.Accelerator(k)); err == nil && sc.Key != 0 {
			ui.Shortcut(sc.Mods, sc.Key, func() {
				p.Show()
				p.reg.Saw(sp.id)
			})
		}
	}
	c := ui.Current()
	win := c.Size()
	ui.DialogBase(p.Open, func(backdrop, pn ui.Element) {
		backdrop.Style(scrim, theme.MotionScrimStyle(), s.PaddingTop(func() float32 { return max(win.Get().Height*0.14, 48) }))
		pn.Style(panel, s.Width(sp.width), theme.MotionSheetStyle()).Label(sp.label())
		p.body()
	})
}

func (p *Palette) fileResults(sp *spec, find func(string) ([]*Item, string)) *ui.Memo[[]row] {
	c := ui.Current()
	result := ui.NewSignalFunc([]row(nil), func(a, b []row) bool { return false })
	status := ui.NewSignal("Searching…")
	sp.none = status.Get
	ui.Effect(func() {
		query := p.Query.Get()
		result.Set(nil)
		status.Set("Searching…")
		active := true
		stop := c.After(80*time.Millisecond, func() {
			go func() {
				items, note := find(query)
				c.Post(func() {
					if !active || query != p.Query.Peek() {
						return
					}
					rows := sp.rank(items, "")
					status.Set(note)
					result.Set(rows)
					p.Chosen.Set(firstOn(rows))
				})
			}()
		})
		ui.OnCleanup(func() { active = false; stop() })
	})
	return ui.NewMemoFunc(result.Get, nil)
}

func (p *Palette) body() {
	win := ui.Current().Size()
	maxList := func() float32 {
		h := win.Get().Height
		return min(MaxList, max(0, h-max(h*0.14, 48)-56-42-16))
	}

	sp := p.spec
	var items []*Item
	if p.customItems != nil {
		lbl := p.customLabel
		items = p.customItems
		sp.preview = false
		sp.width = Width
		sp.counts = false
		sp.groups = []func() string{
			func() string { return lbl },
			func() string { return lbl },
			func() string { return lbl },
			func() string { return lbl },
			func() string { return lbl },
		}
		sp.hint = func() string { return lbl }
		sp.label = func() string { return lbl }
		if p.customMakeRun != nil {
			makeLbl := p.customMakeLabel
			sp.make = func(q string) (string, bool) {
				q = strings.TrimSpace(q)
				if q == "" {
					return "", false
				}
				return q, true
			}
			sp.makeRun = p.customMakeRun
			if makeLbl != nil {
				sp.none = func() string { return makeLbl(strings.TrimSpace(p.Query.Get())) }
			}
		} else {
			sp.make = nil
			sp.makeRun = nil
		}
	} else {
		items = sp.items()
	}
	var rows *ui.Memo[[]row]
	if p.searchFiles != nil {
		rows = p.fileResults(&sp, p.searchFiles)
	} else {
		rows = ui.NewMemoFunc(func() []row { return sp.rank(items, p.Query.Get()) }, nil)
	}
	ui.Watch(func() string { return p.Query.Get() }, func(string, string) {
		choice := firstOn(rows.Peek())
		if sp.preview {
			q := strings.TrimSpace(p.Query.Peek())
			for _, r := range rows.Peek() {
				if it := r.it; it != nil && !it.Off && (it.Kind == KindSession || it.Kind == KindPane) && strings.EqualFold(it.Title, q) {
					choice = it.Key
					break
				}
			}
		}
		p.Chosen.Set(choice)
		p.Closing.Set("")
	})
	chosen := ui.NewSelector[string](p.Chosen)
	ui.Row().Style(search).Children(func() {
		ui.Icon(searchIcon).Style(s.Width(18), s.Height(18), s.TextColor(theme.Text3), s.NoShrink(true))
		in := ui.TextInputBase(p.Query).Placeholder(sp.hint())
		in.Style(input).Label(sp.hint()).FocusRing(false).AutoFocus()
		in.OnKey(func(ev ui.KeyEvent) bool { return p.keyWith(&sp, ev, rows.Peek()) })
		ui.Text("Esc").Style(escCap).Focusable().Role(ui.RoleButton).Label("Close").OnClick(func() { p.Open.Set(false) })
	})
	listBody := func() {
		ui.Show(func() bool { return len(rows.Get()) == 0 }, func() {
			ui.Text(func() string {
				if name, ok := p.makesWith(&sp); ok {
					if p.customItems != nil && p.customMakeLabel != nil {
						return p.customMakeLabel(name)
					}
					return locales.GotoMakeSession(name)
				}
				return sp.none()
			}).Style(empty)
		})
		height := func() float32 {
			h := float32(12)
			for _, r := range rows.Get() {
				if r.it == nil {
					h += HeadH
				} else {
					h += RowH
				}
				if h > maxList() {
					return maxList()
				}
			}
			if h <= 12 {
				return 0
			}
			if sp.preview && h < 280 {
				return min(280, maxList())
			}
			return h
		}
		p.list = ui.List(rows, row.key, func(r row, _ ui.ListRow) {
			if r.it == nil {
				ui.Row().Style(headBox, s.Direction(s.Horizontal), s.Gap(6)).Children(func() {
					ui.Text(r.head)
					ui.Box().Style(s.Grow(1))
					if sp.counts {
						ui.Text(strconv.Itoa(r.count)).Style(s.TextColor(theme.Text4), s.FontWeight(s.Regular))
					}
				})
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
			el := ui.Row().Style(rowBox,
				s.Background(func() s.Color {
					if chosen.Is(it.Key) {
						return theme.NavActive()
					}
					return s.Transparent
				}),
				s.BorderColor(func() s.Color {
					if chosen.Is(it.Key) {
						return theme.AccentLine()
					}
					return s.Transparent
				}),
			).Role(ui.RoleOption).Label(it.Title).AccessSelected(func() bool { return chosen.Is(it.Key) })
			if !it.Off {
				el.OnClick(func() { p.choose(it) }).OnHover(func(in bool) {
					if in {
						p.Chosen.Set(it.Key)
					}
				})
			}
			el.Children(func() {
				ui.Box().Style(s.Width(18), s.Height(18), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
					if ic := commandIcon(it); ic != nil {
						ui.Icon(ic).Style(s.Width(16), s.Height(16), s.TextColor(func() s.Color {
							if chosen.Is(it.Key) {
								return theme.AccentText()
							}
							return theme.Text3()
						}))
					} else if c := statusColor(it.Status); c != nil && !it.NoDot {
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
				if it.close != nil || it.Current || it.Trail != "" {
					p.trail(it)
				}
				for _, k := range []string{it.Window, it.Leader} {
					if k != "" {
						ui.Text(k).Style(keyCap)
					}
				}
			})
		}).Style(s.Height(height), s.Padding(6, 16, 6, 8), s.NoShrink(true), s.Width(s.Fill)).Label(sp.label())
	}
	if sp.preview {
		ui.Row().Style(s.Width(s.Fill)).Children(func() {
			ui.Column().Style(s.Grow(1), s.MinWidth(0)).Children(listBody)
			ui.Show(func() bool { return win.Get().Width >= 720 && maxList() >= 280 }, func() { p.previewPanel(rows) })
		})
	} else {
		listBody()
	}
	if sp.foot != nil {
		p.foot(rows)
	}
}

func (p *Palette) trail(it *Item) {
	ui.Text(func() string {
		switch {
		case it.close != nil && p.Closing.Get() == it.Key:
			return locales.GotoCloseAgain(actions.ChordFor("ctrl+d", p.OS))
		case it.Current:
			return locales.GotoCurrent()
		}
		return it.Trail
	}).Style(trail, s.TextColor(func() s.Color {
		switch {
		case it.close != nil && p.Closing.Get() == it.Key:
			return theme.Err()
		case !it.Current && it.TrailColor != nil:
			return it.TrailColor()
		}
		return theme.Text4()
	}))
}

func (p *Palette) foot(rows *ui.Memo[[]row]) {
	ui.Row().Style(foot).Children(func() {
		ui.DynamicOn(func() string { return p.Chosen.Get() }, func(key string) {
			for _, h := range p.spec.foot(p.item(rows.Peek(), key)) {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
					ui.Text(h[0]).Style(keyCap)
					if h[1] != "" {
						ui.Text(h[1])
					}
				})
			}
		})
		if p.spec.preview {
			ui.Box().Style(s.Grow(1))
			ui.Text(p.breadcrumb).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.MinWidth(0), s.Ellipsis("…"))
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.NoShrink(true)).Children(func() {
				ui.Text("↵").Style(keyCap)
				ui.Text(func() string {
					if p.searchFiles != nil {
						return "Open file"
					}
					it := p.item(rows.Get(), p.Chosen.Get())
					if it == nil {
						return "Run command"
					}
					switch it.Kind {
					case KindSession:
						return "Switch session"
					case KindPane:
						return "Focus pane"
					case KindAgent:
						return "Open agent"
					case KindMachine:
						return "Show machine"
					default:
						return "Run command"
					}
				})
			})
		}
	})
}

func (p *Palette) breadcrumb() string {
	sess := p.st.Session(p.st.Selected.Get())
	if sess == nil {
		return ""
	}
	parts := []string{sess.Caption()}
	wsNum := sess.Workspace.Get()
	for _, w := range sess.Workspaces.Get() {
		if w.N == wsNum && w.Name != "" {
			parts = append(parts, w.Name)
			break
		}
	}
	if pn := p.st.Pane(sess.Focus.Get()); pn != nil {
		parts = append(parts, pn.Title.Get())
	}
	return strings.Join(parts, " · ")
}

func (p *Palette) item(rows []row, key string) *Item {
	for _, r := range rows {
		if r.it != nil && r.it.Key == key {
			return r.it
		}
	}
	return nil
}

func (p *Palette) makesWith(sp *spec) (string, bool) {
	if sp.make == nil {
		return "", false
	}
	return sp.make(p.Query.Get())
}

func (p *Palette) choose(it *Item) {
	if it == nil || it.Off || it.run == nil {
		return
	}
	p.Open.Set(false)
	it.run()
}

const page = 8

func (p *Palette) keyWith(sp *spec, ev ui.KeyEvent, rows []row) bool {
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
		if name, ok := p.makesWith(sp); ok && len(rows) == 0 {
			p.Open.Set(false)
			sp.makeRun(name)
			return true
		}
		p.choose(p.item(rows, p.Chosen.Peek()))
		return true
	case sp.keys != nil && sp.keys(ev, p.item(rows, p.Chosen.Peek())):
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
	p.Closing.Set("")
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
