package vt

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func ringLinks(t *testing.T, sb *Scrollback) (bytes, rows int) {
	t.Helper()
	for i := -sb.headOff; i < sb.Len(); i++ {
		data := sb.lineBytes(i)
		seen := []uv.Link{}
		_, at := lineWidth(data)
		for at < len(data) {
			var ok bool
			switch data[at] {
			case sbStyle:
				_, at, ok = readStyle(data, at+1)
			case sbLink:
				_, seen, at, ok = readLink(data, at+1, seen)
			case sbCell:
				at, ok = skipContent(data, at+2)
			case sbSpaces:
				at, ok = at+2, at+2 <= len(data)
			default:
				at, ok = skipContent(data, at)
			}
			if !ok {
				t.Fatalf("line %d does not decode", i)
			}
		}
		for _, l := range seen {
			bytes += len(l.URL) + len(l.Params)
		}
		if len(seen) > 0 {
			rows++
		}
	}
	return bytes, rows
}

func writeLinkRows(t *testing.T, e *Emulator, from, n, cols int) {
	t.Helper()
	pad := strings.Repeat("a", 2000)
	for y := from; y < from+n; y++ {
		var b strings.Builder
		for x := range cols {
			fmt.Fprintf(&b, "\x1b]8;;http://v/%d/%d/%s\x1b\\%c", y, x, pad, 'a'+x%26)
		}
		b.WriteString("\x1b]8;;\x1b\\\r\n")
		if _, err := e.WriteString(b.String()); err != nil {
			t.Fatal(err)
		}
	}
}

// TestTheHistoryHoldsABoundedAmountOfLinks: a program that prints another
// long link on each cell must not fill the memory through the history. The
// text stays, and the newest lines keep their links.
func TestTheHistoryHoldsABoundedAmountOfLinks(t *testing.T) {
	const cols = 60
	e := NewEmulator(cols+1, 10)
	e.SetScrollbackMaxLines(500)
	writeLinkRows(t, e, 0, 1200, cols)
	sb := e.Scrollback()
	runtime.GC()
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	if m.HeapAlloc > 64<<20 {
		t.Errorf("ASSERTION: the heap holds %d MB after 1200 lines of links", m.HeapAlloc>>20)
	}
	check := func(when string) {
		t.Helper()
		got, rows := ringLinks(t, sb)
		if got != sb.linkBytes || rows != len(sb.linkRows) {
			t.Errorf("%s: the ring counts %d bytes of links on %d lines, and holds %d on %d", when, sb.linkBytes, len(sb.linkRows), got, rows)
		}
		if got > maxRingLinks {
			t.Errorf("ASSERTION: %s: the ring holds %d bytes of links, over %d", when, got, maxRingLinks)
		}
	}
	check("after the flood")
	if c := sb.Line(sb.Len() - 1)[0]; c.Link.URL == "" {
		t.Error("ASSERTION: the newest history line lost its link")
	}
	first := sb.Line(0)
	if first[0].Link.URL != "" || first[0].Content != "a" || first[cols-1].Content != string(rune('a'+(cols-1)%26)) {
		t.Errorf("ASSERTION: the oldest line is %q with link %q, want its text and no link", first[0].Content, first[0].Link.URL)
	}
	e.Resize(cols/2, 10)
	check("after a narrower resize")
	e.Resize(cols+1, 20)
	check("after a taller resize")
	sb.SetMaxLines(100)
	writeLinkRows(t, e, 0, 3, 5)
	check("after a smaller limit")
	if _, err := e.WriteString(strings.Repeat("plain\r\n", 3*sbChunkLines)); err != nil {
		t.Fatal(err)
	}
	check("after plain lines")
	if sb.linkBytes != 0 {
		t.Errorf("ASSERTION: %d bytes of links are still counted when every line with one is gone", sb.linkBytes)
	}
	big := 0
	for _, c := range sb.chunks {
		big += cap(c.data)
	}
	if big > 256<<10 {
		t.Errorf("ASSERTION: plain lines keep %d bytes of the storage of old lines", big)
	}
}

// TestALineReadWhileTheHistoryDropsOneStaysRight: a trim callback that read a
// line got the old bytes of its chunk back when the same push took the links
// out of that chunk.
func TestALineReadWhileTheHistoryDropsOneStaysRight(t *testing.T) {
	const cols, limit = 60, 6000
	text := func(l uv.Line) string {
		var b strings.Builder
		for _, c := range l {
			b.WriteString(c.Content)
		}
		return b.String()
	}
	line := func(y int) uv.Line {
		l := make(uv.Line, cols)
		for x := range l {
			l[x] = uv.Cell{Content: string(rune('a' + (x+y)%26)), Width: 1}
			l[x].Link.URL = fmt.Sprintf("http://v/%d/%d/%040d", y, x, 0)
		}
		return l
	}
	sb := NewScrollback(limit)
	at := 0
	sb.SetOnTrim(func(int) {
		if len(sb.linkRows) > 0 {
			at = max(0, int(sb.linkRows[0].row-(sb.stored-int64(sb.length))))
			sb.Line(at)
		}
	})
	for y := range limit + 3000 {
		sb.PushLine(line(y))
		if y < limit {
			continue
		}
		for i := max(0, at-3); i < at+3; i++ {
			if got, want := text(sb.Line(i)), text(line(y+1-sb.Len()+i)); got != want {
				t.Fatalf("ASSERTION: after push %d, line %d is %q, want %q", y, i, got, want)
			}
		}
	}
}
