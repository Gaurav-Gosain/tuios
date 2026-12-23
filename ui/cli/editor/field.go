package editor

import (
	"strings"

	"tuios.dev/tml"
	"tuios.dev/ui"
)

type field struct {
	text []rune
	at   int
	all  bool
}

func newField(s string) *field { return &field{text: []rune(s), at: len([]rune(s))} }

func (f *field) String() string { return string(f.text) }

func (f *field) insert(s string) {
	s = strings.NewReplacer("\r\n", " ", "\n", " ", "\t", " ").Replace(tml.Sanitize(s))
	if f.all {
		f.text, f.at, f.all = nil, 0, false
	}
	add := []rune(s)
	f.text = append(f.text[:f.at:f.at], append(add, f.text[f.at:]...)...)
	f.at += len(add)
}

func (f *field) key(ev ui.Event) {
	if ev.Printable() {
		f.insert(ev.Text)
		return
	}
	switch {
	case ev.Is("ctrl+a"):
		f.at, f.all = len(f.text), len(f.text) > 0
		return
	case ev.Is("backspace", "delete") && f.all, ev.Is("ctrl+u"):
		f.text, f.at = nil, 0
	case ev.Is("backspace") && f.at > 0:
		f.text = append(f.text[:f.at-1:f.at-1], f.text[f.at:]...)
		f.at--
	case ev.Is("delete") && f.at < len(f.text):
		f.text = append(f.text[:f.at:f.at], f.text[f.at+1:]...)
	case ev.Is("left"):
		f.at = max(f.at-1, 0)
	case ev.Is("right"):
		f.at = min(f.at+1, len(f.text))
	case ev.Is("home", "up"):
		f.at = 0
	case ev.Is("end", "ctrl+e", "down"):
		f.at = len(f.text)
	}
	f.all = false
}

func (p *paint) field(f *field, x, y, w int) {
	from, used := f.at, 0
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
		if i == f.at || f.all && i < len(f.text) {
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
