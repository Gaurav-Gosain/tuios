package editor

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/tml"
	"tuios.dev/ui"
)

type field struct {
	text []rune
	at   int
	mark int
}

func newField(s string) *field {
	n := len([]rune(s))
	return &field{text: []rune(s), at: n, mark: n}
}

func (f *field) marked() (int, int) { return min(f.at, f.mark), max(f.at, f.mark) }

func (f *field) starts() []int {
	at := []int{0}
	for s := string(f.text); s != ""; {
		one, _ := ansi.FirstGraphemeCluster(s, ansi.GraphemeWidth)
		if one == "" {
			break
		}
		at, s = append(at, at[len(at)-1]+utf8.RuneCountInString(one)), s[len(one):]
	}
	return at
}

func (f *field) before(at int) int {
	starts := f.starts()
	i, _ := slices.BinarySearch(starts, at)
	return starts[max(i-1, 0)]
}

func (f *field) after(at int) int {
	for _, s := range f.starts() {
		if s > at {
			return s
		}
	}
	return len(f.text)
}

func (f *field) put(at int) {
	if at = min(max(at, 0), len(f.text)); at < len(f.text) {
		at = f.before(at + 1)
	}
	f.at, f.mark = at, at
}

func (f *field) all() { f.mark, f.at = 0, len(f.text) }

func sort(r rune) int {
	switch {
	case unicode.IsSpace(r):
		return 0
	case unicode.IsLetter(r), unicode.IsDigit(r), r == '\'', r == '’':
		return 1
	}
	return 2
}

func (f *field) word(i int) {
	starts := f.starts()
	n := len(starts) - 1
	if n == 0 {
		return
	}
	i, _ = slices.BinarySearch(starts, min(max(i, 0), len(f.text)))
	i = min(i, n-1)
	kind := func(j int) int { return sort(f.text[starts[j]]) }
	if kind(i) == 0 && i+1 < n {
		i++
	} else if kind(i) == 0 && i > 0 {
		i--
	}
	from, to := i, i+1
	for from > 0 && kind(from-1) == kind(i) {
		from--
	}
	for to < n && kind(to) == kind(i) {
		to++
	}
	f.mark, f.at = starts[from], starts[to]
}

func (f *field) cut(from, to int) {
	f.text = slices.Delete(slices.Clone(f.text), from, to)
	f.put(from)
}

func (f *field) String() string { return string(f.text) }

func (f *field) insert(s string) {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\t", " ").Replace(tml.Sanitize(s))
	f.cut(f.marked())
	add := []rune(s)
	f.text = slices.Insert(f.text, f.at, add...)
	f.put(f.at + len(add))
}

func (f *field) key(ev ui.Event) {
	if ev.Printable() {
		f.insert(ev.Text)
		return
	}
	from, to := f.marked()
	switch {
	case ev.Is("ctrl+a"):
		f.all()
	case ev.Is("ctrl+u"):
		f.cut(0, len(f.text))
	case ev.Is("backspace", "delete") && from != to:
		f.cut(from, to)
	case ev.Is("backspace") && f.at > 0:
		f.cut(f.before(f.at), f.at)
	case ev.Is("delete") && f.at < len(f.text):
		f.cut(f.at, f.after(f.at))
	case ev.Is("left") && from != to:
		f.put(from)
	case ev.Is("right") && from != to:
		f.put(to)
	case ev.Is("left"):
		f.put(f.before(f.at))
	case ev.Is("right"):
		f.put(f.after(f.at))
	case ev.Is("shift+left"):
		f.at = f.before(f.at)
	case ev.Is("shift+right"):
		f.at = f.after(f.at)
	case ev.Is("shift+home"):
		f.at = 0
	case ev.Is("shift+end"):
		f.at = len(f.text)
	case ev.Is("home", "up"):
		f.put(0)
	case ev.Is("end", "ctrl+e", "down"):
		f.put(len(f.text))
	}
}

func (p *paint) field(f *field, x, y, w int) {
	p.fieldAt(f, x, y, w, -1)
}

func (p *paint) fieldAt(f *field, x, y, w, first int) int {
	starts := f.starts()
	one := func(i int) string {
		if i+1 >= len(starts) {
			return " "
		}
		return string(f.text[starts[i]:starts[i+1]])
	}
	from, used := 0, 0
	for from+1 < len(starts) && starts[from] < f.at {
		from++
	}
	a, b := f.marked()
	for from > 0 && used+ui.Width(one(from-1)) < w-1 {
		from--
		used += ui.Width(one(from))
	}
	if first >= 0 {
		from, _ = slices.BinarySearch(starts, min(first, len(f.text)))
	}
	at := x
	for i := from; i < len(starts) && at < x+w; i++ {
		s := one(i)
		n := ui.Width(s)
		if at+n > x+w {
			break
		}
		fg, bg := p.h.ink, p.typeBg()
		if starts[i] == f.at || starts[i] >= a && starts[i] < b {
			fg, bg = p.h.bg, p.h.ink
		}
		p.over(at, y, s, fg, bg, true)
		at += n
	}
	if at < x+w {
		p.over(at, y, strings.Repeat(" ", x+w-at), p.h.ink, p.typeBg(), false)
	}
	return starts[from]
}

func isLive(s string) bool { return strings.Contains(strings.ReplaceAll(s, "{{", ""), "{") }

func plain(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "{{", "{"), "}}", "}")
}

func literal(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "{", "{{"), "}", "}}")
}
