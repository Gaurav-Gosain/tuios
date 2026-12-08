package vt_test

import (
	"testing"

	"tuios.dev/vt"
)

// Semantic prompts proposal (freedesktop terminal-wg, start 2019-05-11):
// L is a fresh line, A and N start a prompt after a fresh line, P marks an
// extra prompt, I starts input like B, and D takes an exit code plus an err=
// option that wins over it.
func TestConform_OSC133SemanticPrompts(t *testing.T) {
	type mark struct {
		kind byte
		code int
	}
	cases := []struct {
		name  string
		seq   string
		x, y  int
		marks []mark
	}{
		{"L at column 0 does nothing", "\x1b]133;L\x07", 0, 0, nil},
		{"L after text moves to a new line", "abc\x1b]133;L\x07", 0, 1, nil},
		{"A does a fresh line", "abc\x1b]133;A\x07$ ", 2, 1, []mark{{'A', -1}}},
		{"A with options", "\x1b]133;A;aid=42;cl=m\x07", 0, 0, []mark{{'A', -1}}},
		{"N is a prompt start", "abc\x1b]133;N;aid=7\x07", 0, 1, []mark{{'A', -1}}},
		{"P records nothing", "\x1b]133;P;k=c\x07", 0, 0, nil},
		{"I starts input", "\x1b]133;I\x07", 0, 0, []mark{{'B', -1}}},
		{"D with no code", "\x1b]133;D\x07", 0, 0, []mark{{'D', -1}}},
		{"D with a code", "\x1b]133;D;2\x07", 0, 0, []mark{{'D', 2}}},
		{"err= wins over the code", "\x1b]133;D;0;err=1\x07", 0, 0, []mark{{'D', 1}}},
		{"empty err= is success", "\x1b]133;D;1;err=\x07", 0, 0, []mark{{'D', 0}}},
		{"err= that is not a number fails", "\x1b]133;D;err=CANCEL\x07", 0, 0, []mark{{'D', 1}}},
		{"err=0 is still an error", "\x1b]133;D;0;err=0\x07", 0, 0, []mark{{'D', 1}}},
		{"an option is not a code", "\x1b]133;D;aid=123\x07", 0, 0, []mark{{'D', -1}}},
		{"a negative code", "\x1b]133;D;-1\x07", 0, 0, []mark{{'D', -1}}},
		{"an unknown command is ignored", "abc\x1b]133;Z\x07", 3, 0, nil},
		{"a long command name is ignored", "abc\x1b]133;AB\x07", 3, 0, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			term := vt.New(20, 5)
			defer func() { _ = term.Close() }()
			var got []mark
			term.SetCallbacks(vt.Callbacks{SemanticMark: func(m vt.SemanticMarker) {
				got = append(got, mark{byte(m.Type), m.ExitCode})
			}})
			if _, err := term.Write([]byte(c.seq)); err != nil {
				t.Fatal(err)
			}
			if p := term.CursorPosition(); p.X != c.x || p.Y != c.y {
				t.Errorf("cursor at %d,%d, want %d,%d", p.X, p.Y, c.x, c.y)
			}
			if len(got) != len(c.marks) {
				t.Fatalf("marks %v, want %v", got, c.marks)
			}
			for i := range got {
				if got[i] != c.marks[i] {
					t.Errorf("mark %d is %c/%d, want %c/%d", i, got[i].kind, got[i].code, c.marks[i].kind, c.marks[i].code)
				}
			}
		})
	}
}
