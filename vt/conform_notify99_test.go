package vt_test

import (
	"strings"
	"testing"

	"tuios.dev/vt"
)

type note99 struct{ title, body string }

func notify99(t *testing.T, chunks ...string) ([]note99, string) {
	t.Helper()
	return notify99Focused(t, nil, chunks...)
}

func notify99Focused(t *testing.T, focused func() bool, chunks ...string) ([]note99, string) {
	t.Helper()
	term := vt.New(80, 24)
	t.Cleanup(func() { _ = term.Close() })
	var got []note99
	term.SetCallbacks(vt.Callbacks{
		Notify:  func(title, body string) { got = append(got, note99{title, body}) },
		Focused: focused,
	})
	for _, c := range chunks {
		if _, err := term.Write([]byte(c)); err != nil {
			t.Fatalf("write %q: %v", c, err)
		}
	}
	if _, err := term.Write([]byte("\x1b[5n")); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	buf := make([]byte, 4096)
	for !strings.HasSuffix(b.String(), "\x1b[0n") {
		n, err := term.Read(buf)
		b.Write(buf[:n])
		if err != nil {
			break
		}
	}
	return got, strings.TrimSuffix(b.String(), "\x1b[0n")
}

// The cases follow the kitty desktop notifications protocol (OSC 99), as of
// its change of 2026-11-13: https://sw.kovidgoyal.net/kitty/desktop-notifications/
func TestConform_KittyNotifications(t *testing.T) {
	const st = "\x1b\\"
	cases := []struct {
		name   string
		chunks []string
		want   []note99
		reply  string
	}{
		{"one line", []string{"\x1b]99;;Hello world" + st}, []note99{{"Hello world", ""}}, ""},
		{"title then body", []string{"\x1b]99;i=1:d=0;Hello world" + st, "\x1b]99;i=1:p=body;This is cool" + st},
			[]note99{{"Hello world", "This is cool"}}, ""},
		{"chunks of one title are joined", []string{"\x1b]99;i=4:d=0;Hel" + st, "\x1b]99;i=4:d=0;lo" + st, "\x1b]99;i=4:p=body;x" + st},
			[]note99{{"Hello", "x"}}, ""},
		{"base64 with and without padding", []string{"\x1b]99;i=6:d=0:e=1;SGk=" + st, "\x1b]99;i=6:p=body:e=1;dGhlcmU" + st},
			[]note99{{"Hi", "there"}}, ""},
		{"query ST", []string{"\x1b]99;i=a:p=?;" + st}, nil, "\x1b]99;i=a:p=?;p=title,body:o=always,unfocused" + st},
		{"query BEL", []string{"\x1b]99;i=a:p=?;\x07"}, nil, "\x1b]99;i=a:p=?;p=title,body:o=always,unfocused\x07"},
		{"query id is cleaned", []string{"\x1b]99;i=a]b:p=?;" + st}, nil, "\x1b]99;i=ab:p=?;p=title,body:o=always,unfocused" + st},
		{"close is not a notification", []string{"\x1b]99;i=1:p=close;" + st}, nil, ""},
		{"alive is not a notification", []string{"\x1b]99;i=1:p=alive;" + st}, nil, ""},
		{"icon data is not text", []string{"\x1b]99;i=2:d=0:p=icon:e=1;iVBORw0KGgo=" + st, "\x1b]99;i=2;Title" + st},
			[]note99{{"Title", ""}}, ""},
		{"buttons are not text", []string{"\x1b]99;i=7:d=0:p=buttons;Yes\u2028No" + st, "\x1b]99;i=7;Pick" + st},
			[]note99{{"Pick", ""}}, ""},
		{"no title and no body", []string{"\x1b]99;i=3;" + st}, nil, ""},
		{"held back until done", []string{"\x1b]99;i=8:d=0;Wait" + st}, nil, ""},
		{"a reset drops a held notification", []string{"\x1b]99;i=5:d=0;Old" + st, "\x1bc", "\x1b]99;i=5;New" + st},
			[]note99{{"New", ""}}, ""},
		{"a new note keeps an open one writable", []string{"\x1b]99;d=0;a" + st, "\x1b]99;i=1;b" + st, "\x1b]99;d=0;c" + st},
			[]note99{{"b", ""}}, ""},
		{"a done note in the middle keeps later ones writable", []string{"\x1b]99;i=1:d=0;a" + st, "\x1b]99;i=2:d=0;b" + st,
			"\x1b]99;i=3:d=0;c" + st, "\x1b]99;i=2;B" + st, "\x1b]99;i=3:p=body;C" + st, "\x1b]99;i=1;A" + st},
			[]note99{{"bB", ""}, {"c", "C"}, {"aA", ""}}, ""},
		{"controls in base64 text are removed", []string{"\x1b]99;e=1;ZG9uZQcbWzJK" + st}, []note99{{"done[2J", ""}}, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, reply := notify99(t, c.chunks...)
			if reply != c.reply {
				t.Errorf("reply %q, want %q", reply, c.reply)
			}
			if len(got) != len(c.want) {
				t.Fatalf("notifications %q, want %q", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("notification %d: %q, want %q", i, got[i], c.want[i])
				}
			}
		})
	}
}

// A notification sent with o=unfocused shows only while the terminal does not
// have focus. The occasion is given on the first chunk and holds for the rest.
func TestConform_KittyNotificationsOnlyUnfocused(t *testing.T) {
	const st = "\x1b\\"
	yes := func() bool { return true }
	no := func() bool { return false }
	cases := []struct {
		name    string
		focused func() bool
		chunks  []string
		want    []note99
	}{
		{"unfocused note while focused", yes, []string{"\x1b]99;o=unfocused;Hi" + st}, nil},
		{"unfocused note while not focused", no, []string{"\x1b]99;o=unfocused;Hi" + st}, []note99{{"Hi", ""}}},
		{"unfocused note with no focus callback", nil, []string{"\x1b]99;o=unfocused;Hi" + st}, []note99{{"Hi", ""}}},
		{"always note while focused", yes, []string{"\x1b]99;o=always;Hi" + st}, []note99{{"Hi", ""}}},
		{"occasion on the first chunk holds for the body", yes,
			[]string{"\x1b]99;i=1:d=0:o=unfocused;Hi" + st, "\x1b]99;i=1:p=body;there" + st}, nil},
		{"occasion on the first chunk holds while not focused", no,
			[]string{"\x1b]99;i=1:d=0:o=unfocused;Hi" + st, "\x1b]99;i=1:p=body;there" + st}, []note99{{"Hi", "there"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := notify99Focused(t, c.focused, c.chunks...)
			if len(got) != len(c.want) {
				t.Fatalf("notifications %q, want %q", got, c.want)
			}
			for i := range got {
				if got[i] != c.want[i] {
					t.Errorf("notification %d: %q, want %q", i, got[i], c.want[i])
				}
			}
		})
	}
}
