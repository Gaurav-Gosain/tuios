package diffview

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/charmbracelet/x/ansi"
)

func TestCodeRangesASCIIFastPathMatchesReference(t *testing.T) {
	pal := Palette{Depth: chromekit.DepthTrueColor, Syntax: DefaultSyntax()}
	th := NewTheme(pal)
	text := "    if err := step(ctx, \"value\", 42); err != nil { return err }"
	spans := Highlight("a.go", []string{text})[0]
	changed := []Range{{Start: 14, End: 18}, {Start: 24, End: 31}}
	for _, ascii := range []bool{false, true} {
		prev := chromekit.UseASCII()
		chromekit.SetASCII(ascii)
		for _, kind := range []Kind{Context, Add, Delete, MovedTo} {
			for _, cursor := range []bool{false, true} {
				for _, xOff := range []int{0, 4, 15, 30, len(text) - 2, len(text), len(text) + 5} {
					for _, width := range []int{1, 2, 3, 4, 10, 25, 60, 80} {
						got := th.CodeRanges(text, spans, changed, kind, cursor, xOff, width)
						want := referenceCodeRanges(th, text, spans, changed, kind, cursor, xOff, width)
						if ansi.Strip(got) != ansi.Strip(want) {
							t.Fatalf("ascii=%v kind=%d cur=%v xOff=%d w=%d:\n got=%q\nwant=%q", ascii, kind, cursor, xOff, width, ansi.Strip(got), ansi.Strip(want))
						}
						if gotW := ansi.StringWidth(got); gotW != width {
							t.Fatalf("ascii=%v xOff=%d w=%d: width=%d want %d", ascii, xOff, width, gotW, width)
						}
					}
				}
			}
		}
		chromekit.SetASCII(prev)
	}
}

func referenceCodeRanges(t *Theme, text string, spans []Span, changed []Range, kind Kind, cursor bool, xOff, width int) string {
	c := b2i(cursor)
	codes := &t.code[kind][c]
	var b strings.Builder
	si, ri := 0, 0
	for i := 0; i < len(text); {
		for si < len(spans) && spans[si].End <= i {
			si++
		}
		class, next := Plain, len(text)
		if si < len(spans) {
			if spans[si].Start <= i {
				class, next = spans[si].Class, spans[si].End
			} else {
				next = spans[si].Start
			}
		}
		word := false
		for ri < len(changed) && (changed[ri].End <= i || changed[ri].Empty()) {
			ri++
		}
		if ri < len(changed) {
			if i < changed[ri].Start {
				next = min(next, changed[ri].Start)
			} else {
				word = true
				next = min(next, changed[ri].End)
			}
		}
		next = max(min(next, len(text)), i+1)
		b.WriteString(codes[b2i(word)][class])
		b.WriteString(text[i:next])
		i = next
	}
	plain := codes[0][Plain]
	styled := b.String()
	left := len(text) - xOff
	if xOff > 0 && left > 0 {
		styled = ansi.TruncateLeft(styled, xOff, "")
	}
	ell := chromekit.Ellipsis()
	ellW := ansi.StringWidth(ell)
	known := left
	switch {
	case left <= 0:
		styled = ""
		known = 0
	case left > width && width > ellW:
		styled = ansi.Truncate(styled, width-ellW, "") + plain + ell
		known = width
	case left > width:
		styled = ansi.Truncate(styled, width, "")
		known = width
	}
	if known < width {
		styled += plain + strings.Repeat(" ", width-known)
	}
	return styled + reset
}

func TestHighlightLeavesUnknownAndHugeTextPlain(t *testing.T) {
	if Highlight("notes.unknownext", []string{"func x"}) != nil {
		t.Error("a file of no known type was highlighted")
	}
	if Highlight("big.go", []string{strings.Repeat("x", maxHighlightLine+1)}) != nil {
		t.Error("a line past the limit was tokenised")
	}
	if Enabled && Highlight("run", []string{"#!/bin/sh", "echo hi"}) == nil {
		t.Error("a script with a #! line was not highlighted")
	}
}
