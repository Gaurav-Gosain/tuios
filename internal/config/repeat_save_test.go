package config

import "testing"

func TestSaveDistinguishesNoRepeatFromDefault(t *testing.T) {
	for _, items := range [][]string{nil, {}} {
		cfg := DefaultConfig()
		if err := SetFileKeyItems(cfg, "keybindings.repeat", items); err != nil {
			t.Fatal(err)
		}
		data, err := MarshalUserConfig(cfg)
		if err != nil {
			t.Fatal(err)
		}
		loaded, err := ParseUserConfig(data)
		if err != nil {
			t.Fatal(err)
		}
		if got := NewKeybindRegistry(loaded).PrefixRepeats("next_window"); got != (items == nil) {
			t.Fatalf("The saved list %#v gives repeat %t.", items, got)
		}
	}
}
