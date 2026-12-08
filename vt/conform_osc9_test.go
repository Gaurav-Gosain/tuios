package vt_test

import (
	"testing"

	"tuios.dev/vt"
)

// OSC 9 is two protocols on one number: the iTerm2 notification, whose text
// is the message, and the ConEmu sub-commands 1 to 12. kitty's notifications
// document (2026-11-13) reads 9;4 as progress and 9;9 as the working folder,
// and shows no notification for the other sub-commands.
func TestConform_OSC9ConEmuCommandsAreNotNotifications(t *testing.T) {
	cases := []struct {
		seq    string
		notify []string
	}{
		{"\x1b]9;Build finished\x1b\\", []string{"Build finished"}},
		{"\x1b]9;1;1000\x1b\\", nil},
		{"\x1b]9;2;Message box\x1b\\", nil},
		{"\x1b]9;3;Tab title\x1b\\", nil},
		{"\x1b]9;5\x1b\\", nil},
		{"\x1b]9;6;guimacro\x1b\\", nil},
		{"\x1b]9;12\x1b\\", nil},
		{"\x1b]9;13;not a sub-command\x1b\\", []string{"13;not a sub-command"}},
		{"\x1b]9;10 green bottles\x1b\\", []string{"10 green bottles"}},
		{"\x1b]9;4;1;40\x1b\\", nil},
	}
	for _, c := range cases {
		term := vt.New(80, 24)
		var got []string
		term.SetCallbacks(vt.Callbacks{Notify: func(_, body string) { got = append(got, body) }})
		if _, err := term.Write([]byte(c.seq + "\x1b[5n")); err != nil {
			t.Fatal(err)
		}
		buf := make([]byte, 64)
		_, _ = term.Read(buf)
		_ = term.Close()
		if len(got) != len(c.notify) || (len(got) == 1 && got[0] != c.notify[0]) {
			t.Errorf("%q: notifications %q, want %q", c.seq, got, c.notify)
		}
	}
}
