package editor

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"path"
	"slices"
	stdsort "sort"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// File is one line of a Folder.
type File struct {
	Name, Path string
	Dir        bool
	Time       time.Time
}

// Folder is what the file picker shows. Up is the path of the folder above,
// or empty. Places are folders that a person knows, such as Downloads.
type Folder struct {
	Name, Up string
	Files    []File
	Places   []File
}

// ErrNotAllowed is the answer of Options.There for a file that the person did
// not allow this app to read. The editor then does not look for the file.
var ErrNotAllowed = errors.New("the person did not allow this file")

func fileOf(n *tml.Node) string { return n.AttrString("file") }

func baseName(name string) string {
	return path.Base(strings.ReplaceAll(name, "\\", "/"))
}

func feedOf(root *tml.Node, key string) (string, *tml.Node) {
	at, found := "", (*tml.Node)(nil)
	if key == "" {
		return "", nil
	}
	root.Walk(func(n *tml.Node, ptr string) bool {
		if n.Type == "data" && stateKey(n.AttrString("bind")) == key {
			at, found = ptr, n
		}
		return found == nil
	})
	return at, found
}

func feedOfPart(root, n *tml.Node) (key string, feed *tml.Node) {
	attr := rowsAttr(n)
	if attr != "" {
		key = stateKey(n.AttrString(attr))
	} else if l, _, _, ok := linkIn(n.AttrString("value")); ok {
		key = l.key
	}
	_, feed = feedOf(root, key)
	return key, feed
}

func feedName(feed *tml.Node) string {
	if name := fileOf(feed); name != "" {
		return baseName(name)
	}
	return "a program"
}

const errFeedField = plainSentence("The page already uses a field for the file status. Rename the rows in the TML file and try again.")

func hasFeedFields(st record, key string) bool {
	return st.vals[key+"_time"] != nil || st.vals[key+"_at"] != nil || st.vals[key+"_error"] != nil
}

func feedSlug(root *tml.Node, name string) string {
	st := stateOf(root)
	base := slug(root, name)
	key := base
	for i := 2; st.vals[key] != nil || hasFeedFields(st, key); i++ {
		key = base + strconv.Itoa(i)
	}
	return key
}

func setFeed(d *edit.Doc, key, name string, t *rows.Table, now time.Time) error {
	if _, n := feedOf(d.Root(), key); n == nil && hasFeedFields(stateOf(d.Root()), key) {
		return errFeedField
	}
	if err := fillFeed(d, key, t, now); err != nil {
		return err
	}
	if at, n := feedOf(d.Root(), key); at != "" {
		if n.AttrString("cmd") != "" {
			if err := d.Remove(at); err != nil {
				return err
			}
		} else {
			return d.Set(at, "file", name)
		}
	}
	_, err := d.Insert("", len(d.Root().Children), "<data "+edit.Attr("bind", "state."+key)+` format="csv" every="1m" `+edit.Attr("file", name)+"/>")
	return err
}

func fillFeed(d *edit.Doc, key string, t *rows.Table, now time.Time) error {
	list := make([]record, len(t.Rows))
	for i, row := range t.Rows {
		r := record{vals: map[string]json.RawMessage{}}
		for j, c := range t.Columns {
			r.keys = append(r.keys, c.Key)
			r.vals[c.Key] = tableValue(row[j])
		}
		list[i] = r
	}
	st := stateOf(d.Root())
	put := func(key string, v json.RawMessage) {
		if _, ok := st.vals[key]; !ok {
			st.keys = append(st.keys, key)
		}
		st.vals[key] = v
	}
	put(key, json.RawMessage(encode(list)))
	put(key+"_time", jsonText(now.Format("15:04")))
	put(key+"_at", json.RawMessage(strconv.FormatInt(now.Unix(), 10)))
	put(key+"_error", jsonText(""))
	return setState(d, st)
}

func tableValue(s string) json.RawMessage {
	if f, ok := rows.Number(s); ok {
		return json.RawMessage(strconv.FormatFloat(f, 'f', -1, 64))
	}
	return jsonText(tml.Sanitize(s))
}

func dropFeed(d *edit.Doc, key string) error {
	at, _ := feedOf(d.Root(), key)
	if at == "" {
		return nil
	}
	if err := d.Remove(at); err != nil {
		return err
	}
	st := stateOf(d.Root())
	for _, k := range []string{key + "_time", key + "_at", key + "_error"} {
		delete(st.vals, k)
		st.keys = slices.DeleteFunc(st.keys, func(s string) bool { return s == k })
	}
	return setState(d, st)
}

func keyOfFile(root *tml.Node, name string) string {
	key := ""
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" && key == "" && fileOf(n) == name {
			key = stateKey(n.AttrString("bind"))
		}
		return key == ""
	})
	return key
}

func (e *Editor) readFile(name string) (*rows.Table, bool) {
	b, err := e.opt.Read(name)
	if err != nil {
		e.fail(sentence(err))
		return nil, false
	}
	t, err := rows.Parse(string(b))
	if err != nil {
		e.fail(sentence(err))
		return nil, false
	}
	return t, true
}

type picker struct {
	e      *Editor
	in     string
	folder Folder
	pick   int
	top    int
	room   int
	find   string
	lost   string
	photo  bool
	back   func()
	take   func(name string)
}

func (e *Editor) pickFile(in string, back func(), take func(string)) {
	e.pick(&picker{e: e, in: in, back: back, take: take})
}

func (e *Editor) pick(k *picker) {
	if k.enter("") {
		e.openSide(k)
	}
}

func (e *Editor) choosePicture(in string) {
	e.pick(&picker{e: e, in: in, photo: true, back: func() {}, take: func(name string) {
		b, err := e.opt.Picture(name)
		if err != nil {
			e.fail(sentence(err))
			return
		}
		e.closeSide()
		e.changed(e.doc.Group(func() error {
			if isSample(e.doc.Root().At(in)) {
				if err := e.doc.Unset(in, "id"); err != nil {
					return err
				}
			}
			return e.doc.Set(in, "src", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(b))
		}))
	}})
}

func (k *picker) opens(name string) bool {
	if !k.photo {
		return tabular(name)
	}
	switch strings.ToLower(path.Ext(name)) {
	case ".png", ".jpg", ".jpeg":
		return true
	}
	return false
}

func (k *picker) enter(dir string) bool {
	f, err := k.e.opt.List(dir)
	if err != nil {
		k.e.fail(sentence(err))
		return false
	}
	stdsort.SliceStable(f.Files, func(i, j int) bool {
		a, b := f.Files[i], f.Files[j]
		if a.Dir != b.Dir {
			return !a.Dir
		}
		if a.Dir {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return b.Time.Before(a.Time)
	})
	k.folder, k.pick, k.top, k.find = f, 0, 0, ""
	if list, _ := k.shown(); f.Up != "" && len(list) > 1 {
		k.pick = 1
	}
	return true
}

func tabular(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".csv", ".tsv", ".txt", ".xlsx":
		return true
	}
	return false
}

func (k *picker) shown() (list []File, hidden int) {
	if k.folder.Up != "" && k.find == "" {
		list = append(list, File{Name: "The folder above", Path: k.folder.Up, Dir: true})
	}
	for _, f := range k.folder.Files {
		switch {
		case strings.HasPrefix(f.Name, "."):
		case !f.Dir && !k.opens(f.Name):
			hidden++
		case strings.Contains(strings.ToLower(f.Name), strings.ToLower(k.find)):
			list = append(list, f)
		}
	}
	return list, hidden
}

func (k *picker) part() string { return k.in }
func (k *picker) title() string {
	if k.lost != "" {
		return "Where is " + baseName(k.lost) + "?"
	}
	if k.photo {
		return "Choose a picture"
	}
	return "Open a file"
}
func (k *picker) reload() bool    { return k.e.doc.Root().At(k.in) != nil }
func (k *picker) close()          {}
func (k *picker) press(t *target) {}

func (k *picker) undo() bool {
	k.leave()
	return true
}

func (k *picker) leave() {
	if k.e.doc == nil {
		k.back()
		return
	}
	k.e.closeSide()
	k.back()
}

func (k *picker) hints() []string {
	if k.photo {
		return []string{"Click", "a picture to use it", "Type", "to find a name", "Esc", "to go back"}
	}
	return []string{"Arrows", "to look", "Enter", "to open a file", "Type", "to find a name", "Esc", "to go back"}
}

func (k *picker) choose(f File) {
	if f.Dir {
		k.enter(f.Path)
		return
	}
	k.take(f.Path)
}

func (k *picker) key(ev ui.Event) {
	list, _ := k.shown()
	switch {
	case ev.Is("esc") && k.find != "":
		k.find, k.pick, k.top = "", 0, 0
	case ev.Is("esc", "ctrl+z"):
		k.leave()
	case ev.Is("down", "tab"):
		k.pick = min(k.pick+1, len(list)-1)
	case ev.Is("up", "shift+tab"):
		k.pick = max(k.pick-1, 0)
	case ev.Is("pgdown"):
		k.pick = min(k.pick+max(k.room, 1), len(list)-1)
	case ev.Is("pgup"):
		k.pick = max(k.pick-max(k.room, 1), 0)
	case ev.Is("enter"):
		if k.pick >= 0 && k.pick < len(list) {
			k.choose(list[k.pick])
		}
		return
	case ev.Is("backspace") && k.find != "":
		r := []rune(k.find)
		k.find, k.pick, k.top = string(r[:len(r)-1]), 0, 0
	case ev.Is("backspace", "left"):
		if k.folder.Up != "" {
			k.enter(k.folder.Up)
		}
		return
	case ev.Printable():
		k.find, k.pick, k.top = k.find+ev.Text, 0, 0
	}
	if k.room > 0 {
		k.top = max(min(max(k.top, k.pick-k.room+1), k.pick), 0)
	}
}

func fileTime(t, now time.Time) string {
	switch d := now.Sub(t); {
	case t.IsZero():
		return ""
	case d < time.Minute && d > -time.Minute:
		return "just now"
	case t.YearDay() == now.YearDay() && t.Year() == now.Year():
		return t.Format("15:04")
	case t.Year() == now.Year():
		return t.Format("2 Jan")
	}
	return t.Format("2006")
}

func (k *picker) draw() {
	e := k.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	gap := 0
	if r.H >= 34 {
		gap = 1
	}
	y, last := r.Y+1+gap, r.Y+r.H-2-gap
	words := k.folder.Name
	if k.find != "" {
		words = "Find: " + k.find
	}
	p.text(x, y, cut(words, end-x), h.ink, true)
	y += 1 + gap
	px := x
	for _, f := range k.folder.Places {
		s := " " + f.Name + " "
		if px+ui.Width(s)+2 > end+1 {
			break
		}
		bg, fg := token.Mix(h.bg, h.dim, 0.5), h.ink
		if f.Name == k.folder.Name {
			bg, fg = h.lilac, h.on
		}
		n := p.pill(px, y, s, bg, fg)
		e.hit(cell.Rect{X: px, Y: y, W: n, H: 1}, "side", -1, func() { k.enter(f.Path) })
		px += n + 1
	}
	if px > x {
		y += 1 + gap
	}
	list, hidden := k.shown()
	k.room = max(last-1-gap-y, 1)
	k.top = max(min(k.top, len(list)-k.room), 0)
	now := e.p.f.Now
	files := 0
	for _, f := range list {
		if !f.Dir {
			files++
		}
	}
	for i := k.top; i < len(list) && i < k.top+k.room; i++ {
		f := list[i]
		bg, ink := h.bg, h.ink
		if f.Dir {
			ink = h.dim
		}
		if i == k.pick {
			bg, ink = token.Mix(h.bg, h.lilac, 0.22), h.ink
			p.over(x-1, y, pad("", end-x+2), h.ink, bg, false)
		}
		mark, hue := "▪", h.green
		if f.Dir {
			mark, hue = "▸", h.yellow
			if i == 0 && f.Path == k.folder.Up {
				mark = "◂"
			}
		}
		if p.plain {
			mark = map[bool]string{true: ">", false: "-"}[f.Dir]
		}
		p.over(x, y, mark, hue, bg, true)
		when := ""
		if !f.Dir {
			when = fileTime(f.Time, now)
		}
		p.over(x+2, y, cut(f.Name, end-x-3-len(when)), ink, bg, !f.Dir)
		p.over(end-len(when), y, when, h.dim, bg, false)
		e.hit(cell.Rect{X: x - 1, Y: y, W: end - x + 2, H: 1}, "side", -1, func() { k.choose(f) })
		y++
	}
	foot, kinds := "It opens CSV and Excel files.", "CSV and Excel"
	if k.photo {
		foot, kinds = "It opens PNG and JPG pictures.", "PNG and JPG"
	}
	switch {
	case len(list) == 0 && k.find != "":
		foot = "No file has this name."
	case files == 0 && k.find == "":
		foot = "No " + strings.Replace(kinds, "and", "or", 1) + " file is here."
	case hidden > 0 && end-x >= 34:
		foot = "It shows only " + kinds + " files."
	}
	if ui.Width(foot) > end-x {
		foot = kinds + " files"
		if files == 0 {
			foot = "No " + strings.Replace(kinds, "and", "or", 1) + " here"
		}
	}
	p.text(x, last, cut(foot, end-x), h.dim, false)
}

func (e *Editor) fileSource(name string) (source, bool) {
	t, ok := e.readFile(name)
	if !ok {
		return source{}, false
	}
	s := source{kind: "file", name: baseName(name), file: name, table: t, role: "info"}
	for _, row := range t.Rows {
		r := record{vals: map[string]json.RawMessage{}}
		for j, c := range t.Columns {
			r.keys = append(r.keys, c.Key)
			r.vals[c.Key] = tableValue(row[j])
		}
		s.rows = append(s.rows, r)
	}
	s.fields = numberFields(s.rows)
	if t.Y >= 0 && fieldName().MatchString(t.Columns[t.Y].Key) {
		s.field = t.Columns[t.Y].Key
	} else if len(s.fields) > 0 {
		s.field = s.fields[0]
	}
	return s, true
}

func numberFields(list []record) []string {
	var out []string
	if len(list) == 0 {
		return nil
	}
	for _, k := range list[0].keys {
		if k != sampleKey && fieldName().MatchString(k) && allNumbers(list, k) {
			out = append(out, k)
		}
	}
	return out
}

func (e *Editor) feeds() []source {
	var out []source
	root := e.doc.Root()
	st := stateOf(root)
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.Type != "data" {
			return true
		}
		key := stateKey(n.AttrString("bind"))
		parts, _ := usesKey(root, key)
		list, ok := records(st.vals[key])
		if key == "" || len(parts) > 1 || !ok || len(list) == 0 {
			return true
		}
		s := source{kind: "file", name: feedName(n), key: key, role: "info", rows: list, fields: numberFields(list)}
		if len(s.fields) > 0 {
			s.field = s.fields[0]
		}
		out = append(out, s)
		return true
	})
	return out
}

func (e *Editor) canOpen() bool { return e.opt.List != nil && e.opt.Read != nil }

func (e *Editor) fileForRows(in string) {
	e.pickFile(in, func() { e.openGrid(in, 0) }, func(name string) { e.lookAtFile(in, name) })
}

func (e *Editor) lookAtFile(in, name string) {
	t, ok := e.readFile(name)
	if !ok {
		return
	}
	l := &pasted{e: e, in: in, file: name}
	l.start(t)
	e.openSide(l)
	l.base = *e.doc
	l.show()
}

type offer struct {
	e           *Editor
	in, to      string
	name, there string
	file        string
}

func (e *Editor) offerFile(in, name string) {
	root := e.doc.Root()
	for _, s := range e.sources() {
		if s.made == 0 || s.kind != "bar" && s.kind != "line" && s.kind != "area" {
			continue
		}
		here, _ := partName(root, in)
		e.openSide(&offer{e: e, in: in, to: s.in, name: here, there: s.name, file: name})
		return
	}
}

func (o *offer) part() string    { return o.in }
func (o *offer) title() string   { return "Use the file again?" }
func (o *offer) press(t *target) {}
func (o *offer) undo() bool      { return false }
func (o *offer) close()          {}
func (o *offer) reload() bool {
	root := o.e.doc.Root()
	n := root.At(o.to)
	if n == nil || root.At(o.in) == nil {
		return false
	}
	_, feed := feedOfPart(root, root.At(o.in))
	return feed != nil
}

func (o *offer) hints() []string {
	return []string{"Enter", "to look at the rows there", "Esc", "to close"}
}

func (o *offer) key(ev ui.Event) {
	switch {
	case ev.Is("esc"):
		o.e.closeSide()
	case ev.Is("enter", "space"):
		o.use()
	case ev.Is("ctrl+z"):
		o.e.undo()
	}
}

func (o *offer) use() {
	e := o.e
	for _, u := range e.sc.units {
		if u.in == o.to {
			e.closeSide()
			e.sel = u.ptr
			e.lookAtFile(o.to, o.file)
			return
		}
	}
}

func (o *offer) draw() {
	e := o.e
	p, h, r := &e.p, e.p.h, e.geo.list
	x, end := r.X+2, r.X+r.W-2
	gap := 0
	if r.H >= 34 {
		gap = 1
	}
	y := r.Y + 1 + gap
	say := func(s string, ink token.RGB, bold bool) {
		for _, s := range wrap(s, end-x) {
			p.text(x, y, s, ink, bold)
			y++
		}
		y++
	}
	say(o.name+" comes from "+baseName(o.file)+".", h.green, true)
	say(o.there+" still shows samples. The same file can fill it.", h.ink, false)
	n := p.pill(x, y, "  Show me  ", h.green, h.on)
	e.hit(cell.Rect{X: x, Y: y, W: n, H: 1}, "side", -1, o.use)
	n2 := p.pill(x+n+1, y, " Not now ", token.Mix(h.bg, h.dim, 0.5), h.ink)
	e.hit(cell.Rect{X: x + n + 1, Y: y, W: n2, H: 1}, "side", -1, e.closeSide)
}
