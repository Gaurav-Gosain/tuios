package app

import (
	"errors"
	"image"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	kcell "tuios.dev/cell"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
	"github.com/Gaurav-Gosain/tuios/internal/cellconv"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/inspect"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// InspectCommand is the remote command tuios inspect sends. Its first
// argument is the operation: tree, watch, act, pick, unpick or outline.
const InspectCommand = "Inspect"

const (
	inspectWatchMax   = 25 * time.Second
	inspectPickMax    = 90 * time.Second
	inspectOutlineFor = 10 * time.Second
	inspectTint       = 0.25
)

type inspectWaiter struct {
	id    string
	hash  string
	until time.Time
}

type inspectOutline struct {
	rect  a11y.Rect
	label string
	until time.Time
	pick  bool
}

type inspectState struct {
	watchers    []inspectWaiter
	pickers     []inspectWaiter
	swallowUp   bool
	outline     *inspectOutline
	outlineSeen time.Time
	styles      map[uint32]uint16
	stylesTab   *kcell.Table
	stylesGen   uint32
}

type inspectExpireMsg struct{}

func (m *OS) inspectTree() inspect.Tree {
	return inspect.FromA11y(m.a11yChrome())
}

func inspectData(t *inspect.Tree) map[string]any {
	b, _ := jsonx.Marshal(t)
	return map[string]any{"tree": string(b), "hash": t.Hash()}
}

func (m *OS) inspectReply(id string, data map[string]any, err error) {
	if m.DaemonClient == nil || id == "" {
		return
	}
	if err != nil {
		_ = m.DaemonClient.SendCommandResult(id, false, err.Error())
		return
	}
	_ = m.DaemonClient.SendCommandResultWithData(id, true, "command executed", data)
}

func inspectExpireAfter(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return inspectExpireMsg{} })
}

func (m *OS) inspectRemote(args []string, id string) tea.Cmd {
	if len(args) == 0 {
		m.inspectReply(id, nil, errors.New("give an inspect operation: tree, watch, act, pick or outline"))
		return nil
	}
	m.inspect.outlineSeen = time.Now()
	switch args[0] {
	case "tree":
		t := m.inspectTree()
		m.inspectReply(id, inspectData(&t), nil)
	case "watch":
		t := m.inspectTree()
		hash := ""
		if len(args) > 1 {
			hash = args[1]
		}
		if h := t.Hash(); h != hash {
			m.inspectReply(id, inspectData(&t), nil)
			return nil
		}
		wait := inspectWatchMax
		if len(args) > 2 {
			if ms, err := strconv.Atoi(args[2]); err == nil && ms > 0 {
				wait = min(time.Duration(ms)*time.Millisecond, inspectWatchMax)
			}
		}
		m.inspect.watchers = append(m.inspect.watchers, inspectWaiter{id: id, hash: hash, until: time.Now().Add(wait)})
		return inspectExpireAfter(wait)
	case "act":
		cmd, err := m.inspectAct(args[1:])
		m.inspectReply(id, map[string]any{"done": true}, err)
		return cmd
	case "pick":
		m.inspect.pickers = append(m.inspect.pickers, inspectWaiter{id: id, until: time.Now().Add(inspectPickMax)})
		m.showRemoteNotice("Click a part of the screen to inspect it. Press esc to stop.")
		return inspectExpireAfter(inspectPickMax)
	case "unpick":
		m.inspectEndPick(errors.New("the pick was stopped"))
		m.inspectReply(id, map[string]any{"done": true}, nil)
	case "outline":
		err := m.inspectSetOutline(args[1:])
		m.inspectReply(id, map[string]any{"done": true}, err)
		if err == nil && m.inspect.outline != nil {
			return inspectExpireAfter(inspectOutlineFor)
		}
	default:
		m.inspectReply(id, nil, errors.New("unknown inspect operation "+strconv.Quote(args[0])+": use tree, watch, act, pick or outline"))
	}
	return nil
}

func (m *OS) inspectAct(args []string) (tea.Cmd, error) {
	if len(args) < 2 {
		return nil, errors.New("act needs a node id and an action")
	}
	t := m.inspectTree()
	n, _, ok := t.Find(args[0])
	if !ok {
		return nil, errors.New("no node " + strconv.Quote(args[0]) + " is on the screen")
	}
	action := args[1]
	if id, pane := strings.CutPrefix(n.ID, "pane:"); pane && action == inspect.ActPress {
		if m.ContextMenuActive() || m.PathPickerOpen() || m.PanelOwnsKeyboard() || m.ReviewOpen() || m.CaptureActive() {
			return nil, errors.New("A panel takes the click. Close it before pressing the pane.")
		}
		x, y, _ := m.PointerToLayout(n.Rect.X+n.Rect.W/2, n.Rect.Y+n.Rect.H/2)
		if i := m.WindowAt(x, y); i < 0 || m.Windows[i].ID != id {
			return nil, errors.New("The center of the pane is hidden. Bring it into view first.")
		}
	}
	if !n.Can(action) {
		if len(n.Actions) == 0 {
			return nil, errors.New(n.Label() + " takes no action")
		}
		return nil, errors.New(n.Label() + " does not take " + action + ". It takes: " + strings.Join(n.Actions, ", "))
	}
	if win, isPane := strings.CutPrefix(n.ID, "pane:"); isPane && action == inspect.ActFocus {
		return nil, m.FocusWindowByID(win)
	}
	if n.Rect.W <= 0 || n.Rect.H <= 0 {
		return nil, errors.New("The part is outside the view. Bring it into view first.")
	}
	x, y := n.Rect.X+n.Rect.W/2, n.Rect.Y+n.Rect.H/2
	click := tea.Mouse{X: x, Y: y, Button: tea.MouseLeft}
	return tea.Sequence(
		func() tea.Msg { return tea.MouseClickMsg(click) },
		func() tea.Msg { return tea.MouseReleaseMsg(click) },
	), nil
}

func (m *OS) inspectSetOutline(args []string) error {
	m.renderSkipped = false
	m.MarkAllDirty()
	if len(args) == 0 || args[0] == "off" {
		m.inspect.outline = nil
		return nil
	}
	if len(args) < 5 {
		return errors.New("outline needs a pane or -, then x, y, width and height")
	}
	var v [4]int
	for i := range v {
		n, err := strconv.Atoi(args[1+i])
		if err != nil {
			return errors.New("outline needs whole numbers for x, y, width and height")
		}
		v[i] = n
	}
	r := a11y.Rect{X: v[0], Y: v[1], W: v[2], H: v[3]}
	if pane := args[0]; pane != "-" && pane != "" {
		i := -1
		for idx, w := range m.Windows {
			if w != nil && w.ID == pane {
				i = idx
				break
			}
		}
		if i < 0 {
			return errors.New("no pane " + strconv.Quote(pane) + " is in this session")
		}
		w := m.Windows[i]
		off := w.BorderOffset()
		r.X += w.X + off
		r.Y += w.Y + off
		if v := m.sessionView; v.on && r.W > 0 && r.H > 0 {
			x, y := v.toScreen(r.X, r.Y)
			box := image.Rect(x, y, x+r.W, y+r.H).Intersect(v.clip)
			r = a11y.Rect{X: box.Min.X, Y: box.Min.Y, W: box.Dx(), H: box.Dy()}
		}
	}
	label := ""
	if len(args) > 5 {
		label = args[5]
	}
	if r.W <= 0 || r.H <= 0 {
		m.inspect.outline = nil
		return nil
	}
	m.inspect.outline = &inspectOutline{rect: r, label: label, until: time.Now().Add(inspectOutlineFor)}
	return nil
}

func (m *OS) inspectFrame() {
	if len(m.inspect.watchers) == 0 {
		return
	}
	t := m.inspectTree()
	h := t.Hash()
	var data map[string]any
	keep := m.inspect.watchers[:0]
	for _, w := range m.inspect.watchers {
		if w.hash == h {
			keep = append(keep, w)
			continue
		}
		if data == nil {
			data = inspectData(&t)
		}
		m.inspectReply(w.id, data, nil)
	}
	m.inspect.watchers = keep
}

func (m *OS) handleInspectExpire() tea.Cmd {
	now := time.Now()
	var t *inspect.Tree
	keep := m.inspect.watchers[:0]
	for _, w := range m.inspect.watchers {
		if now.Before(w.until) {
			keep = append(keep, w)
			continue
		}
		if t == nil {
			tt := m.inspectTree()
			t = &tt
		}
		m.inspectReply(w.id, inspectData(t), nil)
	}
	m.inspect.watchers = keep
	pk := m.inspect.pickers[:0]
	for _, p := range m.inspect.pickers {
		if now.Before(p.until) {
			pk = append(pk, p)
			continue
		}
		m.inspectReply(p.id, nil, errors.New("no part was clicked in time"))
	}
	m.inspect.pickers = pk
	if o := m.inspect.outline; o != nil {
		until := m.inspect.outlineSeen.Add(inspectOutlineFor)
		if len(m.inspect.watchers) > 0 {
			until = now.Add(inspectOutlineFor)
		}
		if until.After(o.until) {
			o.until = until
		}
		if !now.Before(o.until) {
			m.inspect.outline = nil
			m.renderSkipped = false
			m.MarkAllDirty()
		} else {
			return inspectExpireAfter(time.Until(o.until))
		}
	}
	return nil
}

func (m *OS) inspectEndPick(err error) {
	for _, p := range m.inspect.pickers {
		m.inspectReply(p.id, nil, err)
	}
	m.inspect.pickers = nil
	if m.inspect.outline != nil && m.inspect.outline.pick {
		m.inspect.outline = nil
	}
	m.renderSkipped = false
	m.MarkAllDirty()
}

func (m *OS) inspectAt(t *inspect.Tree, x, y int) (*inspect.Node, bool) {
	n, ok := t.At(x, y)
	if !ok || !strings.HasPrefix(n.ID, "pane:") {
		return n, ok
	}
	lx, ly, _ := m.PointerToLayout(x, y)
	if i := m.WindowAt(lx, ly); i >= 0 {
		n, _, ok = t.Find("pane:" + m.Windows[i].ID)
	}
	return n, ok
}

func (m *OS) inspectPickInput(msg tea.Msg) bool {
	if len(m.inspect.pickers) == 0 {
		if _, up := msg.(tea.MouseReleaseMsg); up && m.inspect.swallowUp {
			m.inspect.swallowUp = false
			return true
		}
		return false
	}
	switch mm := msg.(type) {
	case tea.MouseMotionMsg:
		t := m.inspectTree()
		if n, ok := m.inspectAt(&t, mm.X, mm.Y); ok {
			r := a11y.Rect{X: n.Rect.X, Y: n.Rect.Y, W: n.Rect.W, H: n.Rect.H}
			if o := m.inspect.outline; o == nil || o.rect != r {
				m.inspect.outline = &inspectOutline{rect: r, label: n.Label(), until: time.Now().Add(inspectPickMax), pick: true}
				m.renderSkipped = false
				m.MarkAllDirty()
			}
		}
		return false
	case tea.MouseClickMsg:
		if mm.Button != tea.MouseLeft {
			return true
		}
		t := m.inspectTree()
		n, ok := m.inspectAt(&t, mm.X, mm.Y)
		data := inspectData(&t)
		data["x"], data["y"] = mm.X, mm.Y
		if ok {
			data["node"] = n.ID
			_, path, _ := t.Find(n.ID)
			for _, id := range path {
				if win, isPane := strings.CutPrefix(id, "pane:"); isPane {
					i := -1
					for idx, w := range m.Windows {
						if w != nil && w.ID == win {
							i = idx
							break
						}
					}
					if i >= 0 {
						w := m.Windows[i]
						data["pane"] = win
						x, y, _ := m.PointerToLayout(mm.X, mm.Y)
						data["px"], data["py"] = x-w.X-w.BorderOffset(), y-w.Y-w.BorderOffset()
					}
				}
			}
		}
		pickers := m.inspect.pickers
		m.inspect.pickers = nil
		for _, p := range pickers {
			m.inspectReply(p.id, data, nil)
		}
		if m.inspect.outline != nil && m.inspect.outline.pick {
			m.inspect.outline = nil
		}
		m.inspect.swallowUp = true
		m.renderSkipped = false
		m.MarkAllDirty()
		return true
	case tea.MouseReleaseMsg:
		return true
	case tea.KeyPressMsg:
		if mm.String() == "esc" {
			m.inspectEndPick(errors.New("the pick was stopped with esc"))
			return true
		}
	}
	return false
}

func inspectShapeRune(r uint32) bool {
	return r >= 0x2580 && r <= 0x259f || r >= 0xe0a0 && r <= 0xe0d4
}

func (m *OS) inspectOutlineLive() bool { return m.inspect.outline != nil }

func (m *OS) drawInspectOutline(c *frameCanvas, _ time.Time) {
	o := m.inspect.outline
	if o == nil {
		return
	}
	s := &m.inspect
	if s.styles == nil || s.stylesTab != c.Tab || s.stylesGen != c.Tab.Gen() {
		s.styles, s.stylesTab, s.stylesGen = map[uint32]uint16{}, c.Tab, c.Tab.Gen()
	}
	pal := theme.GetANSIPalette()
	hi := pal[13]
	ground := theme.UIPtr().Canvas
	r := o.rect
	for y := max(r.Y, 0); y < min(r.Y+r.H, c.H); y++ {
		row := c.Row(y)
		for x := max(r.X, 0); x < min(r.X+r.W, c.W); x++ {
			key := uint32(row[x].Style)
			shape := inspectShapeRune(row[x].Rune)
			if shape {
				key |= 1 << 16
			}
			to, ok := s.styles[key]
			if !ok {
				st := c.Tab.StyleOf(row[x].Style)
				bg := cellconv.ToColor(st.Bg)
				if isNilColor(bg) {
					bg = ground
				}
				st.Bg = cellconv.Color(chromekit.MixColors(bg, hi, inspectTint))
				if fg := cellconv.ToColor(st.Fg); shape && !isNilColor(fg) {
					st.Fg = cellconv.Color(chromekit.MixColors(fg, hi, inspectTint))
				}
				to = c.Tab.Style(st)
				s.styles[key] = to
			}
			row[x].Style = to
		}
	}
	tag := " " + strconv.Itoa(r.W) + "x" + strconv.Itoa(r.H) + " "
	if o.label != "" {
		tag = " " + o.label + tag
	}
	ty := r.Y - 1
	if ty < 0 {
		ty = r.Y + r.H
	}
	if ty < 0 || ty >= c.H {
		return
	}
	style := c.Tab.Style(kcell.Style{Fg: cellconv.Color(chromekit.ContrastText(hi)), Bg: cellconv.Color(hi)})
	row := c.Row(ty)
	x := max(r.X, 0)
	for _, ch := range inspect.CleanText(tag) {
		if x >= c.W {
			break
		}
		row[x] = kcell.Cell{Rune: uint32(ch), Width: 1, Style: style}
		x++
	}
}
