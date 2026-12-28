package phonetest

import (
	"fmt"
	"image"
	"image/color"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// Page is what the app made since WatchPage: its texts, and the parts with a
// mark.
type Page struct {
	texts []pageText
	marks []pageMark
}

type pageText struct {
	el   ui.Element
	text func() string
}

type pageMark struct {
	el ui.Element
	as phone.Mark
}

// WatchPage collects the parts of the app. Stop it when the app closes.
func WatchPage() (seen *Page, stop func()) {
	seen = &Page{}
	was := phone.Drawn
	phone.Drawn = func(el ui.Element, text func() string, line func() float32) {
		seen.texts = append(seen.texts, pageText{el, text})
		if was != nil {
			was(el, text, line)
		}
	}
	phone.Marked = func(el ui.Element, as phone.Mark) { seen.marks = append(seen.marks, pageMark{el, as}) }
	return seen, func() { phone.Drawn, phone.Marked = was, nil }
}

var (
	rawPane  = regexp.MustCompile(`Terminal [0-9a-f]{8}`)
	aPath    = regexp.MustCompile(`^[~/][^ ]*/[^ ]+$`)
	longHome = regexp.MustCompile(`(^|, )(/home/|/Users/|/root/)`)
)

// keyboardHigh is the height of the keyboard of a phone.
const keyboardHigh = 336

func whole(b ui.Rect, top, end float32) bool { return b.H > 0 && b.Y >= top-1 && b.Y+b.H <= end+1 }

func shownAt(el ui.Element) ui.Rect { return ui.Untrack(el.Bounds) }

// Faults says what is out of reach or not in words on the page that shows in a
// window of size win: a pane with its raw id as its name, a path that is long or
// cut at its end, a name that is cut, and a button or a text box under the tabs
// or under the keyboard. It scrolls the page and opens the keyboard.
func (p *Page) Faults(tt *ui.Tester, win ui.Size, in ui.Insets) []string {
	var out []string
	say := func(format string, args ...any) {
		if s := fmt.Sprintf(format, args...); !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	p.words(say)
	p.underKeys(tt, win, in, say)
	underTabs(tt, win, say)
	return out
}

func (p *Page) words(say func(string, ...any)) {
	for _, t := range p.texts {
		if b := shownAt(t.el); b.W <= 0 || b.H <= 0 {
			continue
		}
		text := ui.Untrack(t.text)
		if rawPane.MatchString(text) {
			say("%q is not a name", text)
		}
		path := slices.ContainsFunc(p.marks, func(m pageMark) bool { return m.el == t.el && m.as == phone.MarkPath })
		switch {
		case path && longHome.MatchString(text):
			say("the path %q does not start with ~", text)
		case !path && aPath.MatchString(text) && ui.Untrack(t.el.Truncated().Get):
			say("the path %q is cut at its end", text)
		}
	}
	for _, m := range p.marks {
		if b := shownAt(m.el); m.as == phone.MarkWhole && b.H > 0 && ui.Untrack(m.el.Truncated().Get) {
			say("a name is cut at %.0f,%.0f", b.X, b.Y)
		}
	}
}

func textBoxes(tt *ui.Tester) []ui.AccessInfo {
	return slices.DeleteFunc(tt.AccessAll(), func(n ui.AccessInfo) bool {
		return n.Role != ui.RoleTextField || n.Offscreen || n.Bounds.H <= 0 || n.Name == ""
	})
}

func (p *Page) underKeys(tt *ui.Tester, win ui.Size, in ui.Insets, say func(string, ...any)) {
	pass := func() {
		for range 5 {
			tt.Advance(200 * time.Millisecond)
		}
	}
	for _, f := range textBoxes(tt) {
		var mains []ui.Element
		for _, n := range tt.AccessAll() {
			if n.Role != ui.RoleButton || n.Offscreen || n.Bounds != n.UnclippedBounds || n.Bounds.Y < f.Bounds.Y {
				continue
			}
			for _, m := range p.marks {
				if m.as == phone.MarkMain && shownAt(m.el) == n.Bounds {
					mains = append(mains, m.el)
				}
			}
		}
		if tt.Focus(f.Name) != nil {
			continue
		}
		end := win.Height - keyboardHigh
		tt.SetInsets(in.Top, in.Right, keyboardHigh, in.Left)
		pass()
		if now, ok := tt.AccessNamed(f.Name); ok && !whole(now.Bounds, in.Top, end) {
			say("the box %q is from %.0f to %.0f, and the keyboard is at %.0f", f.Name, now.Bounds.Y, now.Bounds.Y+now.Bounds.H, end)
		}
		for _, n := range tt.AccessAll() {
			mine := slices.ContainsFunc(mains, func(el ui.Element) bool { return n.Role == ui.RoleButton && shownAt(el) == n.UnclippedBounds })
			if mine && !whole(n.UnclippedBounds, in.Top, end) {
				say("the button %q is from %.0f to %.0f, and the keyboard is at %.0f", n.Name, n.UnclippedBounds.Y, n.UnclippedBounds.Y+n.UnclippedBounds.H, end)
			}
		}
		tt.SetInsets(in.Top, in.Right, in.Bottom, in.Left)
		pass()
	}
}

func underTabs(tt *ui.Tester, win ui.Size, say func(string, ...any)) {
	if _, ok := tt.AccessByRole(ui.RoleTab, "Projects"); !ok {
		return
	}
	for range 6 {
		tt.Scroll(ui.Point{X: win.Width / 2, Y: win.Height / 2}, 0, 4000)
		tt.Advance(200 * time.Millisecond)
	}
	tab, ok := tt.AccessByRole(ui.RoleTab, "Projects")
	if !ok || tab.Bounds.Y < win.Height/2 {
		return
	}
	bar := []string{"Home", "Projects", "Terminal", "More", "New"}
	for _, n := range tt.AccessAll() {
		r := n.UnclippedBounds
		if n.Offscreen || n.Role != ui.RoleButton && n.Role != ui.RoleTextField && n.Role != ui.RoleSwitch || slices.Contains(bar, strings.TrimSpace(n.Name)) {
			continue
		}
		if mid := r.Y + r.H/2; mid > tab.Bounds.Y && r.H > 0 && r.Y < win.Height {
			say("%q is under the tabs: %.0f to %.0f, and the tabs start at %.0f", n.Name, r.Y, r.Y+r.H, tab.Bounds.Y)
		}
	}
}

// Beside says where the picture of the page, drawn at scale, has something under
// the line of a question: the strip on both sides of the line has one color. A
// line that another page covers is not in the access tree.
func (p *Page) Beside(tt *ui.Tester, picture image.Image, scale float32) []string {
	var out []string
	for _, m := range p.marks {
		b := shownAt(m.el)
		if m.as != phone.MarkPill || b.H <= 0 || !slices.ContainsFunc(tt.AccessAll(), func(n ui.AccessInfo) bool { return !n.Offscreen && n.UnclippedBounds == b }) {
			continue
		}
		for _, x := range []float32{b.X - 6, b.X + b.W + 6} {
			at := func(y float32) image.Point { return image.Pt(int(x*scale), int(y*scale)) }
			if !at(b.Y).In(picture.Bounds()) {
				continue
			}
			first := picture.At(at(b.Y).X, at(b.Y).Y)
			for y := b.Y; y < b.Y+b.H; y += 1 / scale {
				if pt := at(y); pt.In(picture.Bounds()) && differs(first, picture.At(pt.X, pt.Y)) {
					out = append(out, fmt.Sprintf("something shows beside the line of a question at %.0f,%.0f", x, y))
					break
				}
			}
		}
	}
	return out
}

func differs(a, b color.Color) bool {
	const most = 24 << 8
	r, g, bl, _ := a.RGBA()
	r2, g2, bl2, _ := b.RGBA()
	return max(r, r2)-min(r, r2) > most || max(g, g2)-min(g, g2) > most || max(bl, bl2)-min(bl, bl2) > most
}

// Name is where a name that must be whole shows, and whether it is cut.
type Name struct {
	ui.Rect
	Cut bool
}

// Names are the names on the page that must be whole.
func (p *Page) Names() []Name {
	var out []Name
	for _, m := range p.marks {
		if b := shownAt(m.el); m.as == phone.MarkWhole && b.H > 0 {
			out = append(out, Name{b, ui.Untrack(m.el.Truncated().Get)})
		}
	}
	return out
}

// Empty is the size of the title and of the main button of a page with nothing on
// it, or false for another page.
func (p *Page) Empty() (title, button ui.Rect, ok bool) {
	for _, m := range p.marks {
		b := shownAt(m.el)
		switch {
		case b.H <= 0:
		case m.as == phone.MarkEmpty:
			title, ok = b, true
		case m.as == phone.MarkMain:
			button = b
		}
	}
	return title, button, ok
}
