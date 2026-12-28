package vt

import (
	"bytes"
	"fmt"
	"reflect"
	"sync"
	"testing"
)

func TestScrollbackDeferCompressAndSameStyleParity(t *testing.T) {
	ref := NewEmulator(60, 12)
	got := NewEmulator(60, 12)
	ref.SetScrollbackMaxLines(1024)
	got.SetScrollbackMaxLines(1024)
	got.SetScrollbackDeferCompress(true)

	var buf bytes.Buffer
	for i := range 1600 {
		switch i % 6 {
		case 0:
			fmt.Fprintf(&buf, "\x1b[32mINFO\x1b[0m line-%04d \x1b[38;2;%d;%d;%dmcolored-run-text\x1b[0m\r\n", i, i%256, (i*3)%256, (i*7)%256)
		case 1:
			fmt.Fprintf(&buf, "\x1b[48;5;%dmwide-中文-🚀-%04d-wrap-pad-0123456789012345678901234567890123456789\x1b[0m\r\n", i%256, i)
		case 2:
			fmt.Fprintf(&buf, "\x1b]8;;https://example.com/%d\x07link-%04d\x1b]8;;\x07 plain tail\r\n", i, i)
		case 3:
			fmt.Fprintf(&buf, "plain-ascii-line-%04d   with spaces   \r\n", i)
		case 4:
			fmt.Fprintf(&buf, "\x1b[1;3;4;31mstyled-wrap-%04d-%s\x1b[0m\r\n", i, bytes.Repeat([]byte("x"), 70))
		default:
			buf.WriteString("\r\n")
		}
	}
	_, _ = ref.Write(buf.Bytes())
	_, _ = got.Write(buf.Bytes())
	got.SetScrollbackDeferCompress(false)

	sbGot := got.scrs[0].Scrollback()
	coldEnd := len(sbGot.chunks) - sbHotChunks
	for ci := range coldEnd {
		if !sbGot.chunks[ci].compressed && len(sbGot.chunks[ci].data) > 0 {
			t.Fatalf("cold chunk %d remained uncompressed after SetScrollbackDeferCompress(false)", ci)
		}
	}

	if ref.ScrollbackLen() != got.ScrollbackLen() {
		t.Fatalf("scrollback len mismatch: got %d want %d", got.ScrollbackLen(), ref.ScrollbackLen())
	}
	for i := range ref.ScrollbackLen() {
		rl := ref.ScrollbackLine(i)
		gl := got.ScrollbackLine(i)
		if !reflect.DeepEqual(rl, gl) {
			t.Fatalf("scrollback line %d differs", i)
		}
		if ref.Scrollback().LineWrapped(i) != got.Scrollback().LineWrapped(i) {
			t.Fatalf("scrollback wrap %d differs", i)
		}
	}
}

func TestScrollbackLazyGramMaskSearchRace(t *testing.T) {
	e := NewEmulator(60, 10)
	e.SetScrollbackMaxLines(2048)
	var buf bytes.Buffer
	for i := range 1500 {
		if i == 300 {
			buf.WriteString("needle-alpha-unique\r\n")
		} else if i == 1100 {
			buf.WriteString("NEEDLE-BETA-UPPER\r\n")
		} else {
			fmt.Fprintf(&buf, "filler-row-%05d-abcdefgh\r\n", i)
		}
	}
	_, _ = e.Write(buf.Bytes())

	var wg sync.WaitGroup
	for g := range 8 {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for range 10 {
				var hits []int
				query := "needle-alpha"
				cs := id%2 == 0
				if id%3 == 0 {
					query = "needle-beta"
					cs = false
				}
				e.SearchScrollback(0, e.ScrollbackLen(), query, cs, func(line, _, _ int) bool {
					hits = append(hits, line)
					return true
				})
				if len(hits) != 1 {
					t.Errorf("goroutine %d query %q got %d hits, want 1", id, query, len(hits))
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
