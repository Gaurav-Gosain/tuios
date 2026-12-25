package editor

import (
	"errors"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/tml/rows"
	"tuios.dev/ui"
)

const lookEvery = time.Minute

func (e *Editor) why(key string) string {
	if len(e.lost) > 0 {
		if s := e.lost[e.files()[key]]; s != "" {
			return s
		}
	}
	if e.mode != trying || e.surf == nil {
		return ""
	}
	s, _ := e.surf.State()[key+"_error"].(string)
	return s
}

func (e *Editor) files() map[string]string {
	out := map[string]string{}
	if e.doc == nil {
		return out
	}
	e.doc.Root().Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "data" {
			if name, key := fileOf(n), stateKey(n.AttrString("bind")); name != "" && key != "" {
				out[key] = name
			}
		}
		return true
	})
	return out
}

func (e *Editor) watch(now time.Time) {
	if e.opt.There == nil || e.mode == starting {
		return
	}
	files := e.files()
	if len(files) == 0 {
		return
	}
	names := ""
	keyKeys := make([]string, 0, len(files))
	for k := range files {
		keyKeys = append(keyKeys, k)
	}
	slices.Sort(keyKeys)
	for _, key := range keyKeys {
		names += key + "\n" + files[key] + "\n"
	}
	if names == e.looked && now.Sub(e.lookedAt) < lookEvery {
		e.p.f.Wake(e.lookedAt.Add(lookEvery))
		return
	}
	e.looked, e.lookedAt = names, now
	e.p.f.Wake(now.Add(lookEvery))
	go func() {
		lost := map[string]string{}
		for _, name := range files {
			lost[name] = ""
			if err := e.opt.There(name); err != nil && !errors.Is(err, ErrNotAllowed) {
				lost[name] = err.Error()
			}
		}
		e.later(func() {
			if e.lost == nil {
				e.lost = map[string]string{}
			}
			maps.Copy(e.lost, lost)
		})
	}()
}

func (e *Editor) markHit(r cell.Rect, what, key, in string) {
	do := func() { e.again(key, in) }
	if what == pickFile {
		do = func() { e.pickFor(key, in) }
	}
	e.hit(r, "mark", -1, do)
}

func (e *Editor) selectPart(in string) {
	for _, u := range e.sc.units {
		if u.in == in {
			e.sel = u.ptr
			return
		}
	}
}

func (e *Editor) again(key, in string) {
	name := e.files()[key]
	if e.opt.There != nil && errors.Is(e.opt.There(name), ErrNotAllowed) {
		e.pickFor(key, in)
		return
	}
	b, err := e.opt.Read(name)
	var t *rows.Table
	if err == nil {
		t, err = rows.Parse(string(b))
	}
	if err != nil {
		if e.lost == nil {
			e.lost = map[string]string{}
		}
		if e.lost[name] == err.Error() {
			err = plainSentence(strings.Replace(err.Error(), " is not there", " is still not there", 1))
		} else {
			e.lost[name] = err.Error()
		}
		e.fail(sentence(err))
		return
	}
	e.refill(key, in, name, t)
}

func (e *Editor) pickFor(key, in string) {
	e.try(false)
	e.selectPart(in)
	was := e.files()[key]
	e.pickFile(in, func() {}, func(name string) {
		if t, ok := e.readFile(name); ok {
			e.closeSide()
			e.refill(key, in, name, t)
		}
	})
	if k, ok := e.side.(*picker); ok {
		k.lost = was
	}
}

func (e *Editor) refill(key, in, name string, t *rows.Table) {
	if !fits(e.doc.Root(), key, t) {
		if n := e.doc.Root().At(in); !e.hasRows(n) {
			e.fail(plainSentence(baseName(name) + " has other columns. Pick another file."))
			return
		}
		e.selectPart(in)
		e.lookAtFile(in, name)
		return
	}
	now := e.now()
	err := e.doc.Group(func() error { return setFeed(e.doc, key, name, t, now) })
	delete(e.lost, name)
	e.looked = ""
	e.changed(err)
	if err == nil {
		e.note, e.bad = "Your app has the numbers of "+baseName(name)+" again.", false
	}
}

func fits(root *tml.Node, key string, t *rows.Table) bool {
	number := map[string]bool{}
	for i, c := range t.Columns {
		number[c.Key] = true
		for _, r := range t.Rows {
			if _, ok := rows.Number(r[i]); !ok && strings.TrimSpace(r[i]) != "" {
				number[c.Key] = false
			}
		}
	}
	ok := true
	need := func(field string, num bool) {
		is, there := number[field]
		ok = ok && there && (is || !num)
	}
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.IsText() {
			return true
		}
		if l, _, _, linked := linkIn(n.AttrString("value")); linked && l.key == key && l.op != "count" {
			need(l.field, true)
		}
		if attr := rowsAttr(n); attr == "" || stateKey(n.AttrString(attr)) != key {
			return true
		}
		for _, a := range []string{"x", "label", "y", "v"} {
			for f := range strings.SplitSeq(n.AttrString(a), ",") {
				if f = strings.TrimSpace(f); f != "" {
					need(f, a == "y" || a == "v")
				}
			}
		}
		for _, c := range n.Children {
			if f := c.AttrString("field"); f != "" {
				need(f, false)
			}
		}
		return true
	})
	return ok
}

// MoveFile returns src with each data part that reads the file from changed to
// read the file to.
func MoveFile(src []byte, from, to string) ([]byte, error) {
	d, err := edit.Open(src)
	if err != nil {
		return nil, err
	}
	var at []string
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		if n.Type == "data" && fileOf(n) == from {
			at = append(at, ptr)
		}
		return true
	})
	for _, ptr := range at {
		if err := d.Set(ptr, "file", to); err != nil {
			return nil, err
		}
	}
	return d.Source(), nil
}

// FilePicker lets a person pick a CSV or Excel file, on the whole frame.
type FilePicker struct {
	e    *Editor
	k    *picker
	name string
	done bool
}

// NewFilePicker makes a FilePicker that starts in the folder of was, the file
// that is gone. list is as in Options.
func NewFilePicker(list func(dir string) (Folder, error), was string) (*FilePicker, error) {
	fp := &FilePicker{e: &Editor{opt: Options{List: list}, theme: ThemeOwn, hot: -1}}
	fp.k = &picker{e: fp.e, lost: was, back: func() { fp.done = true }, take: func(name string) { fp.name, fp.done = name, true }}
	if dir := path.Dir(was); dir == "." || !path.IsAbs(dir) || !fp.k.enter(dir) {
		fp.e.note = ""
		if !fp.k.enter("") {
			return nil, plainSentence(fp.e.note)
		}
	}
	fp.e.side = fp.k
	return fp, nil
}

// Done reports whether the person is finished, and the file, or empty when
// they picked none.
func (fp *FilePicker) Done() (name string, done bool) { return fp.name, fp.done || fp.e.side == nil }

// Draw draws the picker on the whole frame.
func (fp *FilePicker) Draw(f *ui.Frame) {
	e := fp.e
	e.p.begin(f, ownHues(f.Theme))
	e.targets = e.targets[:0]
	e.p.fill(f.Rect())
	w := min(f.Buf.W-4, 64)
	e.geo = geometry{w: f.Buf.W, h: f.Buf.H, hint: f.Buf.H - 1, list: cell.Rect{X: (f.Buf.W - w) / 2, Y: 1, W: w, H: min(f.Buf.H-3, 34)}}
	e.geo.pad = e.geo.list.X
	if e.side != nil {
		e.drawSide()
		e.drawHints()
	}
}

// Update takes one event of the person.
func (fp *FilePicker) Update(ev ui.Event) ui.Action {
	e := fp.e
	switch ev.Kind {
	case ui.KeyEvent:
		e.note = ""
		fp.k.key(ev)
	case ui.MouseEvent:
		switch m := ev.Mouse; {
		case m.Button == ui.WheelDown:
			fp.k.top++
		case m.Button == ui.WheelUp:
			fp.k.top--
		case m.Action == ui.Press && m.Button == ui.Left:
			e.note = ""
			if t := e.targetAt(m.X, m.Y); t != nil && t.do != nil {
				t.do()
			}
		}
	}
	return ui.Action{Kind: ui.Handled}
}
