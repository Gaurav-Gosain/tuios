package session

import (
	"fmt"
	"strings"
	"testing"

	"tuios.dev/vt"
)

func TestUnwrapAfterWideningPane(t *testing.T) {
	term := vt.NewEmulator(10, 4)
	defer term.Close()
	term.SetScrollbackMaxLines(200)
	const line = "0123456789ABCDEFGHIJend"
	_, _ = fmt.Fprint(term, strings.Repeat(line+"\r\n", 40))
	term.Resize(16, 4)
	p := &PTY{terminal: term}
	got, _ := p.CaptureContentMeta(true, false, true)
	first, _, _ := strings.Cut(got, "\n")
	if first != line {
		t.Fatalf("got %q, want %q", first, line)
	}
}
