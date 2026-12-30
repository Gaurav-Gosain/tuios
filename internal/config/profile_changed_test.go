package config

import (
	"os"
	"testing"
)

func TestSimpleRemovalWhenAnotherClientSelectsKeyboard(t *testing.T) {
	const settings = "[appearance]\ndockbar_position = 'top'\n"
	path := writeTemp(t, settings)
	keys, err := SimpleOverrides(path)
	if err != nil || len(keys) != 1 {
		t.Fatalf("Expected one setting. Got %v and %v.", keys, err)
	}
	for _, data := range []string{"profile = 'simple'\n" + settings, settings} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	_, err = RemoveConfigKeys(path, keys)
	if got := readFile(t, path); err == nil || got != settings {
		t.Errorf("The old Simple choice changed the Keyboard settings. Got %q and %v.", got, err)
	}
}
