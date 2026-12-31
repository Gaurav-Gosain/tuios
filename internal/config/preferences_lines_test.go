package config

import (
	"strings"
	"testing"
)

func TestPreferenceLineEndings(t *testing.T) {
	for _, tc := range []struct{ header, setting, tail string }{
		{"\n", "\n", ""},
		{"\r\n", "\r\n", ""},
		{"\r\n", "\n", "\n"},
		{"\n", "\r\n", "\n"},
		{"\n", "\n", "\nnotes = \"\"\"first\r\nsecond\nthird\"\"\" # keep\n"},
		{"\r\n", "\r\n", "\r\n"},
		{"\n", "\n", "\n\n"},
	} {
		src := "[appearance]" + tc.header + "focus_follows_mouse = false # pointer" + tc.setting + "future = 7" + tc.tail
		change := configChange{path: []string{"appearance", "focus_follows_mouse"}, value: true}
		got, err := editMain([]byte(src), []configChange{change}, "config.toml")
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.Replace(src, "false", "true", 1); string(got) != want {
			t.Errorf("saving %q wrote %d bytes, want %d", src, len(got), len(want))
		}
	}
}

func TestRemovePreferenceWithoutFinalNewline(t *testing.T) {
	const src = "[appearance]\nfuture = 7\r\nfocus_follows_mouse = false"
	change := configChange{path: []string{"appearance", "focus_follows_mouse"}, deleted: true}
	got, err := editMain([]byte(src), []configChange{change}, "config.toml")
	if err != nil {
		t.Fatal(err)
	}
	if want := "[appearance]\nfuture = 7"; string(got) != want {
		t.Errorf("got %q, want %q", got, want)
	}
}
