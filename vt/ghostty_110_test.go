//go:build ghostty

package vt

import (
	"fmt"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestGhostty110EraseDisplayDuringCommandKeepsScrollback(t *testing.T) {
	term := NewGhosttyTerminal(40, 8)
	defer func() { _ = term.Close() }()

	_, _ = term.Write([]byte("\x1b]133;A\x07$ \x1b]133;B\x07clear\r\n\x1b]133;C\x07\x1b[3J\x1b[H\x1b[2J"))
	if got := term.ScrollbackLen(); got != 0 {
		t.Fatalf("ScrollbackLen after ED 3 + CUP + ED 2 during running command = %d, want 0", got)
	}
}

func TestGhostty110PromptUnwrapsPreviousRow(t *testing.T) {
	term := NewGhosttyTerminal(10, 6)
	defer func() { _ = term.Close() }()

	_, _ = term.Write([]byte("0123456789 \r\x1b]133;A\x07$ "))
	term.Resize(20, 6)
	if got := rowString(term, 0); strings.Contains(got, "$") {
		t.Fatalf("widening joined prompt onto wrapped row above: row 0 = %q", got)
	}
	if got := rowString(term, 1); got != "$" {
		t.Fatalf("row 1 after widening = %q, want %q", got, "$")
	}
}

func TestGhostty110XTQModKeysAndDECDSR(t *testing.T) {
	term := NewGhosttyTerminal(80, 24)
	defer func() { _ = term.Close() }()

	check := func(name, in, want string) {
		t.Helper()
		_ = term.TakeResponses()
		if _, err := term.Write([]byte(in)); err != nil {
			t.Fatalf("%s: write: %v", name, err)
		}
		if got := string(term.TakeResponses()); got != want {
			t.Errorf("%s (%q): reply = %q, want %q", name, in, got, want)
		}
	}

	check("XTQMODKEYS default", "\x1b[?4m", "\x1b[>4;1m")
	check("XTQMODKEYS state 2", "\x1b[>4;2m\x1b[?4m", "\x1b[>4;2m")
	check("XTQMODKEYS reset", "\x1b[>4;0m\x1b[?4m", "\x1b[>4;1m")
	check("DECDSR printer", "\x1b[?15n", "\x1b[?13n")
	check("DECDSR UDK", "\x1b[?25n", "\x1b[?21n")
	check("DECDSR keyboard", "\x1b[?26n", "\x1b[?27;0n")
	check("DECDSR locator", "\x1b[?55n", "\x1b[?50n")
	check("DECDSR locator type", "\x1b[?56n", "\x1b[?57;0n")
	check("DECDSR macro space", "\x1b[?62n", "\x1b[0*{")
	check("DECDSR checksum", "\x1b[?63;7n", "\x1bP7!~0000\x1b\\")
	check("DECDSR data integrity", "\x1b[?75n", "\x1b[?70n")
	check("DECDSR multiple sessions", "\x1b[?85n", "\x1b[?83n")
}

func TestGhostty110SnapshotLongGraphemeAndHyperlinkStress(t *testing.T) {
	term := NewGhosttyTerminal(80, 24)
	defer func() { _ = term.Close() }()

	const family = "👨\u200d👩\u200d👧\u200d👦"
	var b strings.Builder
	for i := range 200 {
		fmt.Fprintf(&b, "%s \x1b]8;;https://example.invalid/item/%d\x1b\\L%d\x1b]8;;\x1b\\\r\n", family, i, i)
	}
	for i := range 2500 {
		fmt.Fprintf(&b, "\x1b]8;;https://example.invalid/h/%d\x1b\\x\x1b]8;;\x1b\\", i)
		if (i+1)%40 == 0 {
			b.WriteString("\r\n")
		}
	}
	if _, err := term.Write([]byte(b.String())); err != nil {
		t.Fatalf("write: %v", err)
	}
	sb := term.CopyScrollback(0, term.ScrollbackLen())
	if sb == nil || sb.Len() < 100 {
		t.Fatalf("CopyScrollback len = %d, want >= 100", sb.Len())
	}
	foundFamily := false
	sb.Rows(0, min(sb.Len(), 200), func(_ int, line uv.Line) bool {
		if len(line) > 0 && line[0].Content == family {
			foundFamily = true
			return false
		}
		return true
	})
	if !foundFamily {
		t.Fatalf("CopyScrollback lost 7-codepoint family grapheme %q", family)
	}
	if _, err := term.Write([]byte("\x1b[H\x1b[5L\x1b[5M")); err != nil {
		t.Fatalf("IL/DL: %v", err)
	}
	term.Resize(40, 24)
	term.Resize(120, 30)
}
