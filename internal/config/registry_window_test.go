package config

import "testing"

func TestWindowTablePrecedence(t *testing.T) {
	cfg := &UserConfig{}
	kb := &cfg.Keybindings
	kb.WindowManagement = map[string][]string{"first": {"ctrl+a"}, "other": {"control+a"}}
	kb.Workspaces = map[string][]string{"second": {"control+a"}}
	kb.Layout = map[string][]string{"third": {"ctrl+a"}}
	kb.ModeControl = map[string][]string{"fourth": {"ctrl+a"}}
	kb.System = map[string][]string{"fifth": {"ctrl+a"}}
	kb.Navigation = map[string][]string{"sixth": {"ctrl+a"}}
	kb.RestoreMinimized = map[string][]string{"seventh": {"ctrl+a"}}
	kb.PrefixMode = map[string][]string{"prefix": {"ctrl+a"}}
	r := NewKeybindRegistry(cfg)
	for i, name := range []string{"first", "second", "third", "fourth", "fifth", "sixth", "seventh", "prefix"} {
		if got := r.Action(Table(i), "ctrl+a"); got != name {
			t.Fatalf("table %d gives %q, want %q", i, got, name)
		}
	}
	if got := r.GetAction("ctrl+a"); got != "seventh" {
		t.Fatalf("window mode gives %q, want seventh", got)
	}
	kb.RestoreMinimized = nil
	r.Reload(cfg)
	if got := r.GetAction("ctrl+a"); got != "sixth" {
		t.Fatalf("window mode after reload gives %q, want sixth", got)
	}
}
