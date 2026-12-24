package session

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestListKeysHasThePersonsPrefix: list-keys gives the leader and the prefix
// keys of the config file as it is now, under the current action names. A
// program on another machine gets neither.
func TestListKeysHasThePersonsPrefix(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[keybindings]\nleader_key = \"ctrl+a\"\n[keybindings.prefix_mode]\nsplit_vertical = [\"v\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	d, _ := startTestDaemonWith(t, &DaemonConfig{ConfigPath: path})
	read := func(cs *connState) (leader any, keys map[string][]string) {
		t.Helper()
		res, verr := d.verbListKeys(cs, nil)
		if verr != nil {
			t.Fatal(verr)
		}
		out := res.(map[string]any)
		keys, _ = out["prefix_keys"].(map[string][]string)
		return out["leader"], keys
	}
	for name, cs := range map[string]*connState{"here": {}, "a person's device": {viaLink: true, linkHuman: true}} {
		leader, keys := read(cs)
		if leader != "ctrl+a" || !slices.Equal(keys["split_vertical"], []string{"v"}) || !slices.Equal(keys["new_window"], []string{"c"}) {
			t.Errorf("%s: leader %v, split_vertical %v, new_window %v", name, leader, keys["split_vertical"], keys["new_window"])
		}
	}
	if leader, keys := read(&connState{viaLink: true}); leader != nil || keys != nil {
		t.Errorf("a program on another machine got %v and %v", leader, keys)
	}
}
