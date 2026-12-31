package config

import (
	"strings"
	"testing"
)

func TestPreferencesPreserveFutureSettings(t *testing.T) {
	for _, v := range []string{"nan", "[1.0, -nan]", "{ x = +nan }"} {
		src := "[appearance]\nfocus_follows_mouse = false # pointer\n[future]\n\"panel.width\" = " + v + " # keep\n"
		change := configChange{path: []string{"appearance", "focus_follows_mouse"}, value: true}
		got, err := editMain([]byte(src), []configChange{change}, "config.toml")
		if err != nil {
			t.Fatal(err)
		}
		if want := strings.Replace(src, "false", "true", 1); string(got) != want {
			t.Errorf("saving next to %s rewrote unrelated lines: got %d bytes, want %d", v, len(got), len(want))
		}
	}
}
