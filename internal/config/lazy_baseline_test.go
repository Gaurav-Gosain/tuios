package config

import (
	"bytes"
	"reflect"
	"testing"
)

func TestBaselineOwnsInputBeforeFirstEdit(t *testing.T) {
	src := []byte("profile = 'simple'\n[appearance]\nscrollback_lines = 2400\n[daemon]\npersist_scrollback = false\n")
	cfg, err := ParseUserConfig(src)
	if err != nil {
		t.Fatal(err)
	}
	want, err := MarshalUserConfig(cfg)
	if err != nil {
		t.Fatal(err)
	}
	clear(src)
	cfg.Appearance.ScrollbackLines = 3000
	if got := cfg.resolveBaseline(); !bytes.Equal(got, want) {
		t.Fatal("the first edit changed the configuration baseline")
	}
}

func TestDaemonDefaultsMatchClient(t *testing.T) {
	for _, src := range []string{"", "profile = 'simple'", "[daemon]\npersist_scrollback = false\n[appearance]\nscrollback_lines = 3100\n[keybindings]\nleader_key = 'ctrl+a'"} {
		client, err := parseUserConfigInternal([]byte(src), false)
		if err != nil {
			t.Fatal(err)
		}
		daemon, err := parseUserConfigInternal([]byte(src), true)
		if err != nil {
			t.Fatal(err)
		}
		client.Keybindings = daemon.Keybindings
		if !reflect.DeepEqual(client, daemon) {
			t.Errorf("the daemon and client disagree outside keybindings for %q", src)
		}
	}
}
