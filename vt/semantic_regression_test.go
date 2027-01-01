package vt

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	uv "github.com/charmbracelet/ultraviolet"
)

func TestSemanticFirstValidKeyWins(t *testing.T) {
	for _, code := range []string{"A", "B", "C", "D;err=2"} {
		cmd, ok := parseSemanticOSC([]byte("133;" + code + ";tuios=;tuios=second"))
		if !ok || cmd.key != "" {
			t.Errorf("%s: first key was empty, got %q", code, cmd.key)
		}
	}
}

func TestSplitSemanticAndRetainedTail(t *testing.T) {
	e := NewEmulator(400, 8)
	defer e.Close()
	e.SetScrollbackMaxLines(75)
	var marks []SemanticMarker
	e.SetCallbacks(Callbacks{SemanticMark: func(m SemanticMarker) { marks = append(marks, m) }})
	feed := func(s string) {
		t.Helper()
		if _, err := e.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
	}
	feed("界e\u0301\tZ\r\nlast\x1b]13")
	saved := e.TailText(8)
	want := slices.Clone(saved)
	for i := range want {
		want[i] = strings.Clone(want[i])
	}
	feed("3;B;tuios=" + strings.Repeat("x", 1<<18) + ";tuios=first\x1b")
	feed("\\" + strings.Repeat("a", maxCommandBytes-1) + "界Z\r\n\x1b]133;C\x07")
	feed("\x1b]133;D;err=99999999999999999999999\x07\x1b]133;bad\x07")
	if len(marks) != 3 || marks[0].Key != "first" || marks[2].ExitCode != 1 {
		t.Fatalf("unexpected marks: %d", len(marks))
	}
	if s := marks[1].CapturedText; len(s) != maxCommandBytes-1 || !utf8.ValidString(s) {
		t.Fatalf("invalid command boundary at %d", len(s))
	}
	feed("\x1b[?1049hOTHER\x1b[?1049l\x1b[2J\x1b[3J")
	e.Resize(17, 3)
	feed(strings.Repeat("new\r\n", 200))
	if len(want) != 2 || !slices.Equal(saved, want) {
		t.Fatalf("tail changed to %q", saved)
	}
}

func TestCaptureInvalidFirstRow(t *testing.T) {
	e := NewEmulator(24, 2)
	defer e.Close()
	e.SetCell(0, 0, &uv.Cell{Content: "a\xff\xfeb", Width: 1})
	for _, end := range []int{1, 2} {
		if got := extractCommandTextFrom(e, 0, 0, end); !utf8.ValidString(got) || !strings.HasPrefix(got, "a\ufffd\ufffdb") {
			t.Errorf("got %q for %d lines", got, end)
		}
	}
}
