package termview

import (
	"net/url"
	"regexp"
	"strings"
)

var webAddress = regexp.MustCompile(`https?://[^\s<>"'\x60]+`)

const maxWrapRows = 16

// LinkAt is the web address at p: the OSC 8 link of the cell when it is an
// http or https one, else an http or https address written across p, in
// the row and the rows it wraps onto. It is empty when there is none.
func (t *Term) LinkAt(p Point) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	line := t.lineLocked(p.Row)
	if p.Col < 0 || p.Col >= len(line) {
		return ""
	}
	if u := line[p.Col].Link.URL; isWebLink(u) {
		return u
	}
	first, last := p.Row, p.Row
	for first > 0 && first > p.Row-maxWrapRows && t.wrappedLocked(first-1) {
		first--
	}
	for last < p.Row+maxWrapRows && t.wrappedLocked(last) {
		last++
	}
	var text strings.Builder
	at := -1
	for row := first; row <= last; row++ {
		for i, s := range lineCells(t.lineLocked(row)) {
			if row == p.Row && i == p.Col {
				at = text.Len()
			}
			text.WriteString(s)
		}
	}
	s := text.String()
	for _, m := range webAddress.FindAllStringIndex(s, -1) {
		u := strings.TrimRight(s[m[0]:m[1]], ".,;:!?)]}")
		if at >= m[0] && at < m[0]+len(u) && isWebLink(u) {
			return u
		}
	}
	return ""
}

func (t *Term) wrappedLocked(abs int64) bool {
	dropped := t.emu.HistoryDropped()
	n := int64(t.emu.ScrollbackLen())
	switch {
	case abs < dropped:
		return false
	case abs < dropped+n:
		w, _ := t.emu.ScrollbackSoftWrapped(int(abs - dropped))
		return w
	}
	y := int(abs - dropped - n)
	if y >= t.emu.Height() {
		return false
	}
	w, _ := t.emu.RowSoftWrapped(y)
	return w
}

func isWebLink(s string) bool {
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}
