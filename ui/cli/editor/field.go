package editor

import (
	"slices"
	"strings"
	"unicode"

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

func (f *field) put(at int) { f.at = min(max(at, 0), len(f.text)); f.mark = f.at }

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
	n := len(f.text)
	if n == 0 {
		return
	}
	i = min(max(i, 0), n-1)
	if sort(f.text[i]) == 0 && i+1 < n {
		i++
	} else if sort(f.text[i]) == 0 && i > 0 {
		i--
	}
	from, to := i, i
	for from > 0 && sort(f.text[from-1]) == sort(f.text[i]) {
		from--
	}
	for to < n && sort(f.text[to]) == sort(f.text[i]) {
		to++
	}
	f.mark, f.at = from, to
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
		f.cut(f.at-1, f.at)
	case ev.Is("delete") && f.at < len(f.text):
		f.cut(f.at, f.at+1)
	case ev.Is("left") && from != to:
		f.put(from)
	case ev.Is("right") && from != to:
		f.put(to)
	case ev.Is("left"):
		f.put(f.at - 1)
	case ev.Is("right"):
		f.put(f.at + 1)
	case ev.Is("shift+left"):
		f.at = max(f.at-1, 0)
	case ev.Is("shift+right"):
		f.at = min(f.at+1, len(f.text))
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
	from, used := f.at, 0
	a, b := f.marked()
	for from > 0 && used+ui.Width(string(f.text[from-1])) < w-1 {
		from--
		used += ui.Width(string(f.text[from]))
	}
	at := x
	for i := from; i <= len(f.text) && at < x+w; i++ {
		s := " "
		if i < len(f.text) {
			s = string(f.text[i])
		}
		n := ui.Width(s)
		if at+n > x+w {
			break
		}
		fg, bg := p.h.ink, p.typeBg()
		if i == f.at || i >= a && i < b {
			fg, bg = p.h.bg, p.h.ink
		}
		p.over(at, y, s, fg, bg, true)
		at += n
	}
	if at < x+w {
		p.over(at, y, strings.Repeat(" ", x+w-at), p.h.ink, p.typeBg(), false)
	}
}

func isLive(s string) bool { return strings.Contains(strings.ReplaceAll(s, "{{", ""), "{") }

func plain(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "{{", "{"), "}}", "}")
}

func literal(s string) string {
	return strings.ReplaceAll(strings.ReplaceAll(s, "{", "{{"), "}", "}}")
}
