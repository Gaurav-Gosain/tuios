package editor

import (
	"context"
	_ "embed"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/token"
)

// Helper changes a page as the person asks for it in plain words.
type Helper struct {
	// Name is the name that the person knows, such as Claude.
	Name string
	// Ask sends text and returns the answer. The editor calls it outside of
	// the drawing. It must return soon after ctx ends.
	Ask func(ctx context.Context, text string) (string, error)
}

//go:embed wish.txt
var wishGuide string

const (
	outsideAsk = "This change needs a file, a program or a web address. Add that part yourself."
	decideNow  = "Choose Keep it or Put it back first."
)

type wish struct {
	f     *field
	on    bool
	stop  context.CancelFunc
	began time.Time
	turn  int
	look  bool
	base  edit.Doc
	said  string
}

func (e *Editor) hasWish() bool { return e.opt.Helper != nil && e.mode == building }

func (e *Editor) openWish() {
	if e.typing != nil && !e.endTyping(true) {
		return
	}
	e.menu, e.drag, e.press, e.wish.on = nil, nil, nil, true
	if e.wish.f == nil {
		e.wish.f = newField("")
	}
}

func (e *Editor) sendWish() {
	w := &e.wish
	words := strings.TrimSpace(w.f.String())
	if words == "" || w.stop != nil {
		return
	}
	e.closeSide()
	e.sel, e.focus = "", onCanvas
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Minute)
	w.stop, w.began = stop, e.now()
	w.turn++
	turn, base, ask := w.turn, *e.doc, e.opt.Helper.Ask
	go func() {
		d, said, err := grant(ctx, base, words, ask)
		stop()
		e.later(func() { e.gotWish(turn, base, d, said, err) })
	}()
}

func (e *Editor) gotWish(turn int, base, d edit.Doc, said string, err error) {
	w, name := &e.wish, e.opt.Helper.Name
	if w.turn != turn || w.stop == nil {
		return
	}
	w.stop = nil
	same := string(base.Source()) == string(d.Source())
	switch {
	case err != nil:
		e.fail(err)
	case same && said != "":
		e.note, e.bad = name+": "+said, false
	case same:
		e.note, e.bad = name+" changed nothing. Ask again in other words.", false
	case string(base.Source()) != string(e.doc.Source()):
		e.note, e.bad = "You changed the page at the same time. Press Enter to ask again.", true
	default:
		if e.typing != nil {
			e.endTyping(false)
		}
		e.closeSide()
		e.menu, e.drag, e.press, e.sizing = nil, nil, nil, nil
		e.sel, e.focus = "", onCanvas
		w.look, w.base, w.said, w.on = true, *e.doc, said, false
		if said == "" {
			w.said = "This is your page after the change."
		}
		*e.doc = d
		e.refresh()
	}
}

func (e *Editor) keepWish() {
	w := &e.wish
	if !w.look {
		return
	}
	w.look, w.f = false, nil
	e.changed(nil)
	if e.saved {
		e.note = "Kept. Press Ctrl+Z to take it back."
	}
}

func (e *Editor) dropWish() {
	w := &e.wish
	if w.stop != nil {
		w.stop()
		w.stop = nil
	}
	if w.look {
		w.look, w.on = false, true
		*e.doc = w.base
		e.refresh()
	}
}

func (e *Editor) wishKey(ev ui.Event) bool {
	w := &e.wish
	switch {
	case !e.hasWish() || e.menu != nil || e.drag != nil:
		return false
	case w.look && ev.Is("enter"):
		e.keepWish()
	case w.look && ev.Is("esc", "ctrl+z"):
		e.dropWish()
	case w.look:
		e.note = decideNow
	case w.on && (ev.Is("f5") || w.f.String() == "" && ev.Is("ctrl+z", "ctrl+y", "ctrl+shift+z", "ctrl+r")):
		return false
	case w.stop != nil && ev.Is("esc"):
		e.dropWish()
	case w.on && ev.Is("esc", "tab", "shift+tab"):
		w.on = false
		if ev.Is("tab") && e.side == nil {
			e.focus = onList
		}
	case w.on && ev.Is("enter"):
		e.sendWish()
	case w.on && w.stop == nil:
		w.f.key(ev)
	case w.on:
	case ev.Is("enter") && e.side == nil && e.focus == onCanvas && e.sel == "",
		ev.Is("tab") && e.side == nil && e.focus != onList:
		e.openWish()
	default:
		return false
	}
	return true
}

func grant(ctx context.Context, base edit.Doc, words string, ask func(context.Context, string) (string, error)) (edit.Doc, string, error) {
	sent, kept, err := withoutSources(base)
	if err != nil {
		return base, "", err
	}
	text := wishGuide + "\nThe page:\n" + string(sent.Source()) + "\n\nThe person says:\n" + words + "\n"
	answer, err := ask(ctx, text)
	if err != nil {
		return base, "", err
	}
	d, said, err := granted(base, kept, words, answer)
	if err == nil || errors.Is(err, errOutside) {
		return d, said, err
	}
	again, aerr := ask(ctx, text+"\nYou answered:\n"+answer+"\n\nThat document has an error: "+err.Error()+"\nWrite the whole answer again without the error.\n")
	if aerr != nil {
		return base, "", aerr
	}
	if d, said, err = granted(base, kept, words, again); err != nil && !errors.Is(err, errOutside) {
		err = plainSentence("The change did not work. Your page is as it was. Ask again in other words.")
	}
	return d, said, err
}

var errOutside = plainSentence(outsideAsk)

type keptValue struct{ ptr, name, stand, value string }

func withoutSources(d edit.Doc) (edit.Doc, []keptValue, error) {
	var kept []keptValue
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		stand := "kept-" + strconv.Itoa(len(kept))
		switch v := n.AttrString("cmd"); {
		case n.Type == "data" && v != "":
			kept = append(kept, keptValue{ptr, "cmd", stand, v})
		case n.Type == "image" && n.AttrString("src") != "":
			kept = append(kept, keptValue{ptr, "src", "file:" + stand, n.AttrString("src")})
		}
		return true
	})
	for _, k := range kept {
		if err := d.Set(k.ptr, k.name, k.stand); err != nil {
			return d, nil, err
		}
	}
	return d, kept, nil
}

func granted(base edit.Doc, kept []keptValue, words, answer string) (edit.Doc, string, error) {
	answer = strings.ReplaceAll(answer, "\r\n", "\n")
	from, to := strings.Index(answer, "<tml"), strings.LastIndex(answer, "</tml>")
	said := answer
	if from >= 0 {
		said = answer[:from]
	}
	said = firstWords(said)
	if from < 0 {
		return base, said, nil
	}
	if to < from {
		return base, "", errors.New("the end tag </tml> is missing")
	}
	d := base
	err := d.Group(func() error {
		if err := d.Rewrite(tidy([]byte(answer[from:to] + "</tml>\n"))); err != nil {
			return err
		}
		if id := base.Root().AttrString("id"); id != "" && d.Root().AttrString("id") != id {
			if err := d.Set("", "id", id); err != nil {
				return err
			}
		}
		if err := putBack(&d, kept); err != nil {
			return err
		}
		had := reaches(base.Root())
		for what := range reaches(d.Root()) {
			if !had[what] {
				return errOutside
			}
		}
		return markMadeUp(&d, base, words)
	})
	if err != nil {
		return base, "", err
	}
	return d, said, nil
}

func firstWords(s string) string {
	for line := range strings.Lines(s) {
		line = strings.TrimSpace(tml.Sanitize(line))
		if line != "" && !strings.HasPrefix(line, "```") {
			return line
		}
	}
	return ""
}

func putBack(d *edit.Doc, kept []keptValue) error {
	for {
		at, put := "", keptValue{}
		d.Root().Walk(func(n *tml.Node, ptr string) bool {
			for _, k := range kept {
				if at == "" && n.AttrString(k.name) == k.stand {
					at, put = ptr, k
				}
			}
			return at == ""
		})
		if at == "" {
			return nil
		}
		if err := d.Set(at, put.name, put.value); err != nil {
			return err
		}
	}
}

func reaches(root *tml.Node) map[string]bool {
	out := map[string]bool{}
	root.Walk(func(n *tml.Node, _ string) bool {
		if n.IsText() {
			return true
		}
		if n.Type == "data" {
			out[string(tml.FormatXML(&tml.Node{Type: n.Type, Attrs: n.Attrs}))] = true
			return true
		}
		for _, a := range n.Attrs {
			text := a.Value.Text()
			switch {
			case a.Name == "src", a.Name == "href", a.Name == "cmd":
				out[a.Name+" "+text] = true
			case strings.HasPrefix(a.Name, "on-"):
				acts, err := tml.ParseActions(text)
				if err != nil {
					out[text] = true
				}
				for i, act := range acts {
					end := len(text)
					if i+1 < len(acts) {
						end = acts[i+1].Off
					}
					switch act.Name {
					case "run", "refresh", "pane", "open":
						out[strings.Trim(text[act.Off:end], "; \n\t")] = true
					}
				}
			}
		}
		return true
	})
	return out
}

var numbersIn = regexp.MustCompile(`\d+(?:[.,]\d+)*`)

func markMadeUp(d *edit.Doc, base edit.Doc, words string) error {
	known := map[string]bool{}
	for _, s := range numbersIn.FindAllString(string(base.Source())+" "+words, -1) {
		known[strings.ReplaceAll(s, ",", "")] = true
	}
	fresh := func(s string) bool {
		for _, n := range numbersIn.FindAllString(s, -1) {
			if !known[strings.ReplaceAll(n, ",", "")] {
				return true
			}
		}
		return false
	}
	mark := func(raw []byte) (string, bool) {
		list, ok := records(raw)
		if !ok {
			return "", false
		}
		changed := false
		for i, r := range list {
			if r.vals == nil || r.sample() {
				continue
			}
			for _, k := range r.keys {
				if isNumber(r.vals[k]) && fresh(string(r.vals[k])) {
					r.keys = append(r.keys, sampleKey)
					r.vals[sampleKey] = []byte("true")
					list[i], changed = r, true
					break
				}
			}
		}
		return encode(list), changed
	}
	st, changed := stateOf(d.Root()), false
	for _, k := range st.keys {
		if s, ok := mark(st.vals[k]); ok {
			st.vals[k], changed = []byte(s), true
		}
	}
	if changed {
		if err := setState(d, st); err != nil {
			return err
		}
	}
	type change struct{ ptr, name, value string }
	var todo []change
	d.Root().Walk(func(n *tml.Node, ptr string) bool {
		if n.IsText() {
			return true
		}
		if attr := rowsAttr(n); attr != "" {
			if s, ok := mark([]byte(n.AttrString(attr))); ok {
				todo = append(todo, change{ptr, attr, s})
			}
		}
		switch n.Type {
		case "stat", "gauge", "progress":
			if v := n.AttrString("value"); !isLive(v) && n.AttrString("id") == "" && fresh(v) {
				todo = append(todo, change{ptr, "id", ""})
			}
		}
		return true
	})
	for _, c := range todo {
		if c.name == "id" {
			c.value = freshSample(d.Root())
		}
		if err := d.Set(c.ptr, c.name, c.value); err != nil {
			return err
		}
	}
	return nil
}

func (e *Editor) wishIdea() string {
	try := "add a list of my friends"
	e.doc.Root().Walk(func(n *tml.Node, _ string) bool {
		if n.Type == "bar" {
			try = "make the bars green"
		}
		return true
	})
	return try
}

func (e *Editor) drawWish() {
	r := e.geo.ask
	if r.W < 30 || r.H < 1 {
		return
	}
	p, h, w := &e.p, e.p.h, &e.wish
	lilac := h.readable(h.lilac, h.bg)
	y := r.Y + r.H/2
	if r.H == 3 {
		p.box(r, h.lilac, "", h.ink, solidLine)
	}
	if w.look {
		e.targets = e.targets[:0]
	}
	e.hit(r, "wish", -1, func() {
		if !w.look && w.stop == nil {
			e.openWish()
		}
	})
	eyes := "• •"
	if p.plain {
		eyes = "o o"
	}
	x, end := r.X+2, r.X+r.W-2
	x += p.pill(x, y, eyes, h.lilac, h.on) + 1
	button := func(label string, bg, fg token.RGB, do func()) {
		end -= ui.Width(label) + 2
		p.pill(end, y, label, bg, fg)
		e.hit(cell.Rect{X: end, Y: y, W: ui.Width(label) + 2, H: 1}, "wish", -1, do)
		end--
	}
	link := func(label string, do func()) {
		end -= ui.Width(label)
		p.text(end, y, label, lilac, w.on || w.stop != nil)
		e.hit(cell.Rect{X: end, Y: y, W: ui.Width(label), H: 1}, "wish", -1, do)
		end -= 2
	}
	name := e.opt.Helper.Name
	switch {
	case w.look:
		button(" Put it back ", token.Mix(h.bg, h.dim, 0.5), h.ink, e.dropWish)
		button(" Keep it ", h.green, h.on, e.keepWish)
		s := w.said
		if ui.Width(s) > end-x-1 {
			s = "Do you like it?"
		}
		p.text(x+1, y, s, h.ink, true)
	case w.stop != nil:
		link("Esc to stop", e.dropWish)
		s := name + " changes your page..."
		if n := int(e.now().Sub(w.began).Seconds()); n > 0 {
			s += " " + strconv.Itoa(n) + " s"
		}
		p.text(x+1, y, cut(s, end-x-1), h.ink, false)
	case w.on:
		link("Enter to ask", e.sendWish)
		p.field(w.f, x+1, y, end-x-1)
	default:
		link("Enter to ask", func() {
			e.openWish()
			e.sendWish()
		})
		s := "Or tell me what to change. Try: " + e.wishIdea()
		if w.f != nil && len(w.f.text) > 0 {
			s = w.f.String()
		} else if ui.Width(s) > end-x-1 {
			s = "Or tell me what to change"
		}
		p.text(x+1, y, cut(s, end-x-1), h.dim, false)
	}
}

func (e *Editor) wishHints() []string {
	w, name := &e.wish, e.opt.Helper.Name
	switch {
	case w.look && ui.Width(w.said) > e.geo.ask.W-40:
		return []string{cut(w.said, e.geo.w-e.geo.pad-6), ""}
	case w.look:
		return []string{"Enter", "to keep it", "Esc", "to put the old page back"}
	case w.stop != nil:
		return []string{"Esc", "to stop", "Your page", "does not change until you say so"}
	}
	gets := "gets this page and its numbers, no other files"
	if e.geo.w < 100 {
		gets = "gets only this page"
	}
	return []string{"Enter", "to ask", "Esc", "to go back", name, gets}
}
