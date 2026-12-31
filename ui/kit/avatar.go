package kit

import (
	"strconv"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

var (
	avatarFill = ui.DefineSlot("avatar", ui.Spec{Bg: ui.Tint, Fg: ui.Text, Attrs: cell.Bold})
	avatarCap  = ui.DefineSlot("avatar.cap", ui.Spec{Bg: ui.Fill, Fg: ui.Tint})
)

var avatarTones = [...]ui.Tone{ui.Accent, ui.Info, ui.Success, ui.Warning}

// AvatarWidth is the width Avatar draws at.
const AvatarWidth = 4

// Avatar draws the initials of name as a round chip and returns its width.
// The tone comes from the name, so a name keeps its colour on every screen.
// At 16 colours it draws the initials in brackets.
func Avatar(f *ui.Frame, x, y int, name string) int {
	r0, r1 := initialsRunes(name)
	tone := AvatarTone(name)
	if f.Flat() || f.Glyph.CapL == ' ' {
		st := f.Style(ui.TextTone.Tone(tone), 0)
		f.Set(x, y, '[', st)
		f.Set(x+1, y, r0, st)
		f.Set(x+2, y, r1, st)
		f.Set(x+3, y, ']', st)
		return AvatarWidth
	}
	cp := f.Style(avatarCap.Tone(tone), 0)
	fill := f.Style(avatarFill.Tone(tone), 0)
	f.Set(x, y, f.Glyph.CapL, cp)
	f.Set(x+1, y, r0, fill)
	f.Set(x+2, y, r1, fill)
	f.Set(x+3, y, f.Glyph.CapR, cp)
	return AvatarWidth
}

// AvatarGroup draws the avatars of names as an overlapping stack and returns
// its width. Past most avatars it draws a "+N" chip for the rest. Two
// neighbours in one tone, and every avatar at 16 colours, do not overlap.
func AvatarGroup(f *ui.Frame, x, y int, names []string, most int) int {
	x0 := x
	flat := f.Flat() || f.Glyph.CapL == ' '
	shown := names
	if most > 0 && len(names) > most {
		shown = names[:most]
	}
	tab := f.Buf.Tab
	for i, name := range shown {
		lap := i > 0 && !flat && AvatarTone(name) != AvatarTone(shown[i-1])
		if lap {
			x--
		}
		w := Avatar(f, x, y, name)
		if lap {
			s := tab.StyleOf(f.Style(avatarCap.Tone(AvatarTone(name)), 0))
			s.Bg = tab.StyleOf(f.Style(avatarFill.Tone(AvatarTone(shown[i-1])), 0)).Bg
			f.Set(x, y, f.Glyph.CapL, tab.Style(s))
		}
		x += w
		if flat {
			x++
		}
	}
	if rest := len(names) - len(shown); rest > 0 {
		if !flat {
			x++
		}
		x += Badge(f, x, y, plusText(rest), ui.Neutral)
	}
	return x - x0
}

var (
	plusSmallOnce sync.Once
	plusSmallVal  *[100]string
)

func plusSmall() *[100]string {
	plusSmallOnce.Do(func() {

		var a [100]string
		for i := range a {
			a[i] = "+" + strconv.Itoa(i)
		}
		plusSmallVal = &a
		return
	})
	return plusSmallVal
}

func plusText(n int) string {
	table := plusSmall()
	if n >= 0 && n < len(table) {
		return table[n]
	}
	return "+" + strconv.Itoa(n)
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func initialsRunes(name string) (rune, rune) {
	var w00, w01, w10 rune
	words := 0
	inWord := false
	wordLen := 0
	for i := 0; i < len(name); {
		var r rune
		var sz int
		if b := name[i]; b < utf8.RuneSelf {
			r, sz = rune(b), 1
		} else {
			r, sz = utf8.DecodeRuneInString(name[i:])
		}
		i += sz
		if isWordRune(r) {
			if !inWord {
				inWord = true
				words++
				wordLen = 1
				if words == 1 {
					w00 = r
				} else if words == 2 {
					w10 = r
					break
				}
			} else if words == 1 && wordLen == 1 {
				w01 = r
				wordLen = 2
			}
		} else {
			inWord = false
		}
	}
	switch {
	case words == 0:
		return '?', ' '
	case words == 1:
		if w01 == 0 {
			return unicode.ToUpper(w00), ' '
		}
		return unicode.ToUpper(w00), unicode.ToUpper(w01)
	default:
		return unicode.ToUpper(w00), unicode.ToUpper(w10)
	}
}

// AvatarTone is the tone Avatar draws name in.
func AvatarTone(name string) ui.Tone {
	h := uint32(2166136261)
	for i := 0; i < len(name); i++ {
		h = (h ^ uint32(name[i])) * 16777619
	}
	return avatarTones[h%uint32(len(avatarTones))]
}

// Initials is two letters for name: the first letters of its first two
// words, or the first two letters of a single word, in upper case.
func Initials(name string) string {
	words := strings.FieldsFunc(name, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
	var out []rune
	switch {
	case len(words) == 0:
		return "? "
	case len(words) == 1:
		out = []rune(words[0])
		if len(out) > 2 {
			out = out[:2]
		}
	default:
		out = []rune{[]rune(words[0])[0], []rune(words[1])[0]}
	}
	s := strings.ToUpper(string(out))
	if len(out) == 1 {
		s += " "
	}
	return s
}
