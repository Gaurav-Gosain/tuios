package scrollback_test

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/scrollback"
	"tuios.dev/vt"
)

const maxFallbackLines = 64

func parse(t *testing.T, input string) (vt.Terminal, []scrollback.CommandBlock) {
	t.Helper()
	term := vt.NewWithScrollback(80, 24, 10000)
	if _, err := term.Write([]byte(input)); err != nil {
		t.Fatalf("write: %v", err)
	}
	return term, scrollback.ParseBlocks(term)
}

// TestFallbackCommandIsBounded is a security boundary: a pane's output
// decides how far the browser reads. It writes a prompt, a command line, 1000
// lines of output and only then the C mark, so the C captures nothing and the
// browser reads the command from the buffer. It must read at most 64 lines,
// and still start at the command. A command of three lines with no C mark is
// read whole.
func TestFallbackCommandIsBounded(t *testing.T) {
	const prompt = "\x1b]133;A\x07$ \x1b]133;B\x07"
	const done = "\x1b]133;D;0\x07"

	t.Run("1000 lines before the C mark", func(t *testing.T) {
		const lines = 1000
		input := prompt + "cat build.log\r\n" +
			strings.Repeat(strings.Repeat("x", 78)+"\r\n", lines) +
			"\x1b]133;C\x07ok\r\n" + done + prompt
		term, blocks := parse(t, input)
		if c := term.SemanticMarkers().Last(vt.MarkerCommandExecuted); c == nil || c.CapturedText != "" {
			t.Fatalf("the C mark %d lines after B captured text, want none, so the browser reads the buffer", lines)
		}
		if len(blocks) != 1 {
			t.Fatalf("got %d blocks, want 1", len(blocks))
		}
		cmd := blocks[0].Command
		if got := strings.Count(cmd, "\n") + 1; got > maxFallbackLines {
			t.Errorf("the command read from the buffer has %d lines (%d bytes), want at most %d", got, len(cmd), maxFallbackLines)
		}
		if !strings.HasPrefix(cmd, "cat build.log\n") {
			t.Errorf("the command read from the buffer starts %q, want the line after the prompt", cmd[:min(len(cmd), 40)])
		}
	})

	t.Run("a command of three lines with no C mark", func(t *testing.T) {
		_, blocks := parse(t, prompt+"for i in 1 2\r\n> do echo $i\r\n> done\r\n"+done+prompt)
		if len(blocks) != 1 {
			t.Fatalf("got %d blocks, want 1", len(blocks))
		}
		want := "for i in 1 2\n> do echo $i\n> done"
		if got := blocks[0].Command; got != want {
			t.Errorf("the command read from the buffer is %q, want %q", got, want)
		}
	})
}

type cellOnlySource struct {
	vt.Terminal
}

func TestParseRegexWideCharSpacingMatchesLiveScreen(t *testing.T) {
	term := vt.NewWithScrollback(80, 3, 100)
	_, _ = term.Write([]byte("$ 界a\r\nout\r\n\r\n\r\n\r\n"))
	if term.ScrollbackLen() == 0 {
		t.Fatal("expected prompt to scroll into history")
	}
	got := scrollback.ParseBlocks(term)
	want := scrollback.ParseBlocks(cellOnlySource{term})
	if len(got) != 1 || len(want) != 1 {
		t.Fatalf("got %d blocks, want %d", len(got), len(want))
	}
	if got[0].Command != want[0].Command || got[0].Command != "界 a" {
		t.Fatalf("command = %q, want %q", got[0].Command, want[0].Command)
	}
}

func TestParseStyledOutputOmitsConcealAndOSC8Links(t *testing.T) {
	const prompt = "\x1b]133;A\x07$ \x1b]133;B\x07"
	const done = "\x1b]133;D;0\x07"
	input := prompt + "echo test\r\n\x1b]133;C\x07" +
		"\x1b[8msecret\x1b[0m \x1b]8;;https://example.com\x1b\\link\x1b]8;;\x1b\\ \x1b[1;32mok\x1b[0m\r\n" +
		strings.Repeat("pad\r\n", 10) +
		done + prompt
	term := vt.NewWithScrollback(80, 4, 100)
	_, _ = term.Write([]byte(input))
	if term.ScrollbackLen() == 0 {
		t.Fatal("expected output to scroll into history")
	}
	got := scrollback.ParseBlocks(term)
	want := scrollback.ParseBlocks(cellOnlySource{term})
	if len(got) != 1 || len(want) != 1 {
		t.Fatalf("got %d blocks, want %d", len(got), len(want))
	}
	if got[0].StyledOutput != want[0].StyledOutput {
		t.Fatalf("StyledOutput mismatch:\n got: %q\nwant: %q", got[0].StyledOutput, want[0].StyledOutput)
	}
	if strings.Contains(got[0].StyledOutput, "\x1b[8m") || strings.Contains(got[0].StyledOutput, "\x1b]8;") {
		t.Fatalf("StyledOutput retained conceal or OSC8: %q", got[0].StyledOutput)
	}
}
