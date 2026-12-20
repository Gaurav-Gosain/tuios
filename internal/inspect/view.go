package inspect

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image/color"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"tuios.dev/cell"
	"tuios.dev/ui"
	"tuios.dev/ui/agent"
	"tuios.dev/ui/cli/term"
	"tuios.dev/ui/hit"
	"tuios.dev/ui/kit"
	"tuios.dev/ui/token"
)

const (
	viewChanges   = 6
	viewRetry     = 2 * time.Second
	viewStatusFor = 4 * time.Second
)

var (
	idTree   = hit.Key("inspect.tree")
	idSearch = hit.Key("inspect.search")
	idSplit  = hit.Key("inspect.split")
	idPick   = hit.Key("inspect.pick")
	idPath   = hit.Key("inspect.copy.path")
	idJSON   = hit.Key("inspect.copy.json")
	idPress  = hit.Key("inspect.press")
)

type view struct {
	src    Source
	host   *term.Host
	ctx    context.Context
	cancel context.CancelFunc

	mu       sync.Mutex
	incoming *Tree
	failed   string
	picked   *pickResult
	acted    string

	tree    Tree
	have    bool
	fail    string
	known   map[string]bool
	nodes   map[string]*Node
	filter  map[string]bool
	changes []string
	status  string
	statusT time.Time
	picking bool
	marked  string

	rows   kit.Tree[string]
	search kit.Input
	split  kit.Split
	focus  hit.ID

	buttons map[hit.ID]cell.Rect
	outline chan *Node
}

type pickResult struct {
	tree Tree
	id   string
	err  error
}

// Run opens the inspector on the terminal and runs it until the person
// quits. It serves its own tree on TUIOS_UI_SOCKET, so an agent can inspect
// the inspector.
func Run(src Source) error {
	host, err := term.Open(term.Options{Theme: viewTheme(), Mouse: true})
	if err != nil {
		return err
	}
	defer host.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v := &view{src: src, host: host, ctx: ctx, cancel: cancel, known: map[string]bool{},
		buttons: map[hit.ID]cell.Rect{}, outline: make(chan *Node, 1)}
	v.rows = kit.Tree[string]{ID: idTree, Source: v, Label: v.label, Mark: v.mark,
		Icon: func(string, bool) rune { return -1 }}
	v.search = kit.Input{ID: idSearch, Name: "search", Icon: '/', Placeholder: "Find a role or a name"}
	v.split = kit.Split{ID: idSplit, Ratio: 0.55, Reset: 0.55, Min: 24}
	v.focus = idTree
	link := &agent.Link{Post: func(ev ui.Event) { go host.Send(ev) }}
	if ln, err := agent.ListenEnv(link); err == nil && ln != nil {
		defer ln.Close()
	}
	go v.watch()
	go v.outlines()
	err = host.Run(func(f *ui.Frame) {
		link.Begin(f)
		v.draw(f)
		link.End(f)
	}, v.update)
	cancel()
	off, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	_ = src.Outline(off, nil)
	return err
}

func viewTheme() func(color.Color) *token.Fitted {
	acc, ok := token.ParseHex(os.Getenv("KIT_ACCENT"))
	if !ok {
		acc = token.Hex("#bb9af7")
	}
	d := token.Color256
	switch {
	case os.Getenv("NO_COLOR") != "":
		d = token.NoColor
	case strings.EqualFold(os.Getenv("COLORTERM"), "truecolor"), strings.EqualFold(os.Getenv("COLORTERM"), "24bit"):
		d = token.TrueColor
	}
	return func(ground color.Color) *token.Fitted {
		th, err := token.Derive(token.Seeds{Ground: ground, Accent: acc})
		if err != nil {
			th = token.MustDerive(token.Seeds{Accent: acc})
		}
		return th.Fit(d)
	}
}

func (v *view) watch() {
	hash := ""
	for v.ctx.Err() == nil {
		t, err := v.src.Watch(v.ctx, hash)
		if v.ctx.Err() != nil {
			return
		}
		v.mu.Lock()
		if err != nil {
			v.failed = err.Error()
		} else {
			v.failed = ""
			v.incoming = &t
			hash = t.Hash()
		}
		v.mu.Unlock()
		v.host.Wake()
		if err != nil {
			select {
			case <-v.ctx.Done():
			case <-time.After(viewRetry):
			}
		}
	}
}

func (v *view) outlines() {
	for {
		select {
		case <-v.ctx.Done():
			return
		case n := <-v.outline:
			_ = v.src.Outline(v.ctx, n)
		}
	}
}

func (v *view) markNode(n *Node) {
	id := ""
	if n != nil {
		id = n.ID + n.Rect.String()
	}
	if id == v.marked {
		return
	}
	v.marked = id
	select {
	case <-v.outline:
	default:
	}
	v.outline <- n
}

func (v *view) Roots(out []string) []string {
	if !v.have {
		return out
	}
	return append(out, v.tree.Root.ID)
}

func (v *view) Children(k string, out []string) []string {
	n := v.nodes[k]
	if n == nil {
		return out
	}
	for i := range n.Kids {
		if v.filter == nil || v.filter[n.Kids[i].ID] {
			out = append(out, n.Kids[i].ID)
		}
	}
	return out
}

func (v *view) Branch(k string) bool {
	n := v.nodes[k]
	return n != nil && len(n.Kids) > 0
}

func (v *view) label(k string) string {
	n := v.nodes[k]
	if n == nil {
		return k
	}
	if n.Name != "" {
		return n.Name
	}
	if n.Value != "" {
		return n.Value
	}
	return n.ID
}

func (v *view) mark(k string) kit.Mark {
	n := v.nodes[k]
	if n == nil {
		return kit.Mark{}
	}
	tone := ui.Neutral
	if k == v.tree.Focus {
		tone = ui.Accent
	}
	return kit.Mark{Text: n.Role, Tone: tone}
}

func (v *view) take(t Tree) {
	if v.have {
		for _, c := range Diff(&v.tree, &t) {
			v.changes = append(v.changes, changeText(c, &v.tree, &t))
		}
		if len(v.changes) > viewChanges {
			v.changes = v.changes[len(v.changes)-viewChanges:]
		}
	}
	v.tree, v.have = t, true
	v.nodes = map[string]*Node{}
	v.tree.Walk(func(n *Node, depth int) bool {
		v.nodes[n.ID] = n
		if !v.known[n.ID] {
			v.known[n.ID] = true
			v.rows.SetOpen(n.ID, true)
		}
		return true
	})
	v.applyFilter()
	v.rows.Build(v)
}

func (v *view) applyFilter() {
	q := strings.ToLower(strings.TrimSpace(v.search.Value()))
	if q == "" || !v.have {
		v.filter = nil
		return
	}
	v.filter = map[string]bool{}
	var keep func(n *Node) bool
	keep = func(n *Node) bool {
		hit := n.Matches("", q)
		for i := range n.Kids {
			if keep(&n.Kids[i]) {
				hit = true
			}
		}
		if hit {
			v.filter[n.ID] = true
			v.rows.SetOpen(n.ID, true)
		}
		return hit
	}
	keep(&v.tree.Root)
}

func (v *view) selected() *Node {
	r, ok := v.rows.Current()
	if !ok {
		return nil
	}
	return v.nodes[r.Key]
}

func (v *view) say(s string) {
	v.status, v.statusT = s, time.Now()
}

func (v *view) poll() {
	v.mu.Lock()
	in, failed, picked, acted := v.incoming, v.failed, v.picked, v.acted
	v.incoming, v.picked, v.acted = nil, nil, ""
	v.mu.Unlock()
	v.fail = failed
	if in != nil {
		v.take(*in)
	}
	if acted != "" {
		v.say(acted)
	}
	if picked != nil {
		v.picking = false
		switch {
		case picked.err != nil:
			v.say(picked.err.Error())
		case picked.id == "":
			v.say("No part is under that cell.")
		default:
			v.take(picked.tree)
			v.reveal(picked.id)
			if n := v.nodes[picked.id]; n != nil {
				v.say("Picked " + n.Label() + ".")
			}
		}
	}
}

func (v *view) reveal(id string) {
	_, path, ok := v.tree.Find(id)
	if !ok {
		return
	}
	for _, p := range path {
		v.rows.SetOpen(p, true)
	}
	if v.filter != nil && !v.filter[id] {
		v.search.SetValue("")
		v.applyFilter()
	}
	v.rows.Build(v)
	v.rows.Select(id)
	v.rows.Scroll.Reveal(v.rows.Cursor, 1)
}

func (v *view) update(ev ui.Event) bool {
	v.host.Frame.Seen = max(v.host.Frame.Seen, ev.Agent)
	v.poll()
	switch ev.Kind {
	case ui.KeyEvent:
		return v.key(ev)
	case ui.PasteEvent:
		if v.focus == idSearch {
			v.search.Update(ev)
			v.applyFilter()
			v.rows.Build(v)
		}
	case ui.MouseEvent:
		v.mouse(ev)
	}
	return false
}

func (v *view) key(ev ui.Event) bool {
	if ev.Is("ctrl+c") {
		return true
	}
	if v.focus == idSearch {
		a := v.search.Update(ev)
		switch {
		case ev.Is("esc"):
			v.search.SetValue("")
			v.focus = idTree
		case ev.Is("enter", "down", "tab"):
			v.focus = idTree
		}
		if a.Kind == ui.Change || ev.Is("esc") {
			v.applyFilter()
			v.rows.Build(v)
		}
		return false
	}
	switch {
	case ev.Is("q", "esc"):
		if v.picking {
			v.picking = false
			return false
		}
		return true
	case ev.Is("/", "ctrl+f"):
		v.focus = idSearch
	case ev.Is("p"):
		v.startPick()
	case ev.Is("c"):
		v.copyPath()
	case ev.Is("y"):
		v.copyJSON()
	case ev.Is("x"):
		v.act(ActPress)
	case ev.Is("f"):
		v.act(ActFocus)
	case ev.Is("tab"):
		v.focus = idSearch
	default:
		v.rows.Focused = true
		v.rows.Update(ev)
	}
	return false
}

func (v *view) mouse(ev ui.Event) {
	m := ev.Mouse
	if v.split.Update(ev).Used() {
		return
	}
	if m.Action == ui.Press && m.Button == ui.Left {
		for id, r := range v.buttons {
			if r.X <= m.X && m.X < r.X+r.W && r.Y <= m.Y && m.Y < r.Y+r.H {
				v.press(id)
				return
			}
		}
	}
	if a := v.search.Update(ev); a.Used() {
		if m.Action == ui.Press {
			v.focus = idSearch
		}
		return
	}
	if a := v.rows.Update(ev); a.Used() && m.Action == ui.Press {
		v.focus = idTree
	}
}

func (v *view) press(id hit.ID) {
	switch id {
	case idPick:
		v.startPick()
	case idPath:
		v.copyPath()
	case idJSON:
		v.copyJSON()
	case idPress:
		v.act(ActPress)
	}
}

func (v *view) startPick() {
	if v.picking {
		return
	}
	v.picking = true
	v.say("Click a part of the screen to pick it. Press esc in tuios to stop.")
	go func() {
		t, id, err := v.src.Pick(v.ctx)
		v.mu.Lock()
		v.picked = &pickResult{tree: t, id: id, err: err}
		v.mu.Unlock()
		v.host.Wake()
	}()
}

func (v *view) act(action string) {
	n := v.selected()
	if n == nil {
		return
	}
	if !n.Can(action) {
		v.say(n.Label() + " does not take " + action + ".")
		return
	}
	id, label := n.ID, n.Label()
	go func() {
		msg := "Sent " + action + " to " + label + "."
		if err := v.src.Act(v.ctx, id, action, nil); err != nil {
			msg = err.Error()
		}
		v.mu.Lock()
		v.acted = msg
		v.mu.Unlock()
		v.host.Wake()
	}()
}

func (v *view) copyPath() {
	if n := v.selected(); n != nil {
		copyText(v.tree.Path(n.ID))
		v.say("Copied the path of " + n.Label() + ".")
	}
}

func (v *view) copyJSON() {
	if n := v.selected(); n != nil {
		b, _ := json.MarshalIndent(n, "", "  ")
		copyText(string(b))
		v.say("Copied the JSON of " + n.Label() + ".")
	}
}

func copyText(s string) {
	tty, err := os.OpenFile("/dev/tty", os.O_WRONLY, 0)
	if err != nil {
		return
	}
	defer tty.Close()
	_, _ = tty.WriteString("\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte(s)) + "\x07")
}

func (v *view) draw(f *ui.Frame) {
	v.poll()
	r := f.Rect()
	f.FillSlot(r, ui.Surface, 0)
	clear(v.buttons)
	v.drawHeader(f, cell.Rect{X: r.X, Y: r.Y, W: r.W, H: 1})
	body := cell.Rect{X: r.X + 1, Y: r.Y + 2, W: max(r.W-2, 1), H: max(r.H-4, 1)}
	left, right := v.split.Layout(f, body)
	var st token.State
	if v.focus == idSearch {
		st = token.Focused
	}
	v.search.Draw(f, cell.Rect{X: left.X + 1, Y: left.Y, W: max(left.W-2, 1), H: 1}, st)
	list := cell.Rect{X: left.X, Y: left.Y + 2, W: left.W, H: max(left.H-2, 1)}
	switch {
	case !v.have && v.fail != "":
		kit.Empty{Title: "No tree to show", Body: v.fail}.Draw(f, list)
	case !v.have:
		kit.Empty{Title: "Reading the tree", Body: "The tree shows here when it comes in."}.Draw(f, list)
	default:
		v.rows.Focused = v.focus == idTree
		v.rows.Draw(f, list)
	}
	n := v.selected()
	v.drawDetails(f, right, n)
	if !v.picking {
		v.markNode(n)
	}
	v.drawFooter(f, cell.Rect{X: r.X + 1, Y: r.Y + r.H - 1, W: max(r.W-2, 1), H: 1})
	if f.Reporting() {
		var fl ui.NodeFlag
		if v.picking {
			fl = ui.NodeChecked
		}
		for _, b := range []struct {
			id          hit.ID
			name, label string
			flags       ui.NodeFlag
		}{{idPick, "pick", "Pick", fl}, {idPath, "copy-path", "Copy path", 0}, {idJSON, "copy-json", "Copy JSON", 0}, {idPress, "press", "Press", 0}} {
			if r, ok := v.buttons[b.id]; ok {
				f.Report(&ui.Node{ID: b.id, Name: b.name, Kind: "button", Label: b.label, Rect: r, Acts: ui.CanPress, Flags: b.flags, Cursor: -1})
			}
		}
		sel := ""
		if n != nil {
			sel = n.ID
		}
		f.Report(&ui.Node{ID: idTree, Name: "tree", Kind: "tree", Label: "Tree", Value: sel, Rect: list, Cursor: -1})
		if v.status != "" {
			f.Report(&ui.Node{Name: "status", Kind: "text", Value: v.status, Cursor: -1})
		}
	}
	if v.status != "" {
		if left := viewStatusFor - time.Since(v.statusT); left > 0 {
			f.Wake(f.Now.Add(left))
		} else {
			v.status = ""
		}
	}
}

func (v *view) button(f *ui.Frame, x, y int, id hit.ID, key, label string, kind kit.ButtonKind) int {
	var st token.State
	if f.Hovered(id) {
		st |= token.Hover
	}
	if id == idPick && v.picking {
		kind = kit.Primary
	}
	w := kit.ButtonKeyWidth(key, label)
	r := cell.Rect{X: x, Y: y, W: w, H: 1}
	kit.ButtonKey(f, x, y, key, label, kind, st)
	f.Region(hit.Region{Rect: r, ID: id, Kind: hit.Button, Cursor: hit.CursorPointer})
	v.buttons[id] = r
	return w
}

func (v *view) drawHeader(f *ui.Frame, r cell.Rect) {
	x := r.X + 2
	x += f.Text(x, r.Y, "Inspect", f.Style(ui.TextStrong, 0), r.W) + 2
	x += kit.Badge(f, x, r.Y, v.src.Name(), ui.Accent) + 2
	if v.have {
		count := 0
		v.tree.Walk(func(*Node, int) bool { count++; return true })
		x += f.Text(x, r.Y, strconv.Itoa(count)+" nodes", f.Style(ui.TextMuted, 0), r.W-x)
	}
	type headerButton struct {
		id         hit.ID
		key, label string
	}
	all := []headerButton{{idPick, "p", "Pick"}, {idPath, "c", "Copy path"}, {idJSON, "y", "Copy JSON"}}
	room, shown := r.X+r.W-2-(x+2), all[:0:0]
	for _, b := range all {
		w := kit.ButtonKeyWidth(b.key, b.label) + 1
		if w > room {
			break
		}
		room -= w
		shown = append(shown, b)
	}
	bx := r.X + r.W - 2
	for _, b := range shown {
		bx -= kit.ButtonKeyWidth(b.key, b.label) + 1
	}
	for _, b := range shown {
		bx += v.button(f, bx+1, r.Y, b.id, b.key, b.label, kit.Secondary) + 1
	}
}

func (v *view) drawDetails(f *ui.Frame, r cell.Rect, n *Node) {
	card := cell.Rect{X: r.X + 1, Y: r.Y, W: max(r.W-1, 1), H: r.H}
	prev := kit.Card(f, card, token.Raised)
	defer f.Restore(prev)
	x, w := card.X+2, max(card.W-4, 1)
	y := card.Y + 1
	if n == nil {
		f.TextCut(x, y, "Select a node to see its details.", f.Style(ui.TextMuted, 0), w)
		return
	}
	f.TextCut(x, y, n.Label(), f.Style(ui.TextStrong, 0), w)
	y += 2
	row := func(label, value string) {
		if y >= card.Y+card.H-1 || value == "" {
			return
		}
		f.Text(x, y, label, f.Style(ui.TextMuted, 0), 10)
		f.TextCut(x+10, y, value, f.Style(ui.TextInk, 0), w-10)
		y++
	}
	row("Role", n.Role)
	row("Name", n.Name)
	row("Value", n.Value)
	row("ID", n.ID)
	row("Path", v.tree.Path(n.ID))
	if !n.Rect.Empty() {
		row("Rect", n.Rect.String())
	}
	if len(n.States) > 0 && y < card.Y+card.H-1 {
		f.Text(x, y, "States", f.Style(ui.TextMuted, 0), 10)
		bx := x + 10
		for _, s := range n.States {
			tone := ui.Neutral
			if s == "focused" || s == "selected" {
				tone = ui.Accent
			}
			if bx+kit.BadgeWidth(f, s) > x+w {
				break
			}
			bx += kit.Badge(f, bx, y, s, tone) + 1
		}
		y++
	}
	if len(n.Actions) > 0 && y < card.Y+card.H-1 {
		f.Text(x, y, "Actions", f.Style(ui.TextMuted, 0), 10)
		f.TextCut(x+10, y, strings.Join(n.Actions, ", "), f.Style(ui.TextInk, 0), w-10)
		y++
		if n.Can(ActPress) && y+1 < card.Y+card.H-1 {
			y++
			v.button(f, x+10, y, idPress, "x", "Press", kit.Primary)
			y++
		}
	}
	if len(v.changes) == 0 || y+3 >= card.Y+card.H {
		return
	}
	y++
	kit.Separator(f, cell.Rect{X: x, Y: y, W: w, H: 1})
	y++
	f.Text(x, y, "Changes", f.Style(ui.TextMuted, 0), w)
	y++
	for i := len(v.changes) - 1; i >= 0 && y < card.Y+card.H-1; i-- {
		f.TextCut(x, y, v.changes[i], f.Style(ui.TextFaint, 0), w)
		y++
	}
}

func (v *view) drawFooter(f *ui.Frame, r cell.Rect) {
	if v.status != "" {
		f.TextCut(r.X+1, r.Y, v.status, f.Style(ui.TextTone, 0), r.W-2)
		return
	}
	if v.fail != "" && v.have {
		f.TextCut(r.X+1, r.Y, v.fail, f.Style(ui.TextTone.Tone(ui.Danger), 0), r.W-2)
		return
	}
	kit.Hints(f, cell.Rect{X: r.X + 1, Y: r.Y, W: r.W - 2, H: 1}, []kit.Hint{
		{Key: "/", Label: "find", Priority: 5},
		{Key: "p", Label: "pick", Priority: 6},
		{Key: "x", Label: "press", Priority: 3},
		{Key: "f", Label: "focus", Priority: 2},
		{Key: "c", Label: "copy path", Priority: 4},
		{Key: "y", Label: "copy JSON", Priority: 3},
		{Key: "q", Label: "quit", Priority: 7},
	}, 3)
}

func changeText(c Change, before, after *Tree) string {
	name := func(id string) string {
		for _, t := range []*Tree{after, before} {
			if n, _, ok := t.Find(id); ok && n.Name != "" {
				return n.Name
			}
		}
		return orNone(id)
	}
	switch c.Field {
	case "added":
		return "added " + c.To
	case "removed":
		return "removed " + c.From
	case "focus":
		return "focus moved to " + name(c.To)
	}
	return name(c.ID) + " " + c.Field + ": " + c.From + " -> " + c.To
}
