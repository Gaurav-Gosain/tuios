package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfileRemovalChecksEachFileAgain(t *testing.T) {
	const main = "include = ['shared.toml']\n[appearance]\ndockbar_position = 'top'\nfocus_follows_mouse = false\n"
	path := writeTemp(t, main)
	other := filepath.Join(filepath.Dir(path), "shared.toml")
	put := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put(other, "[appearance]\ndockbar_position = 'top'\n")
	keys, err := SimpleOverrides(path)
	if err != nil || len(keys) != 2 {
		t.Fatalf("The dialog needs two settings. Got %v and %v.", keys, err)
	}
	const changed = "[appearance]\ndockbar_position = 'hidden'\n"
	put(other, changed)
	put(path, "profile = 'simple'\n"+main)
	if _, err := RemoveConfigKeys(path, keys); err == nil || !strings.Contains(err.Error(), "dockbar_position") {
		t.Fatalf("The removal missed the change. Got %v.", err)
	}
	if readFile(t, other) != changed || readFile(t, path) != "profile = 'simple'\n"+main {
		t.Fatal("The removal changed a file after the conflict.")
	}
	keys, err = SimpleOverrides(path)
	if err != nil || len(keys) != 2 {
		t.Fatal("The dialog lost a setting.")
	}
	put(path, "profile = 'simple'\n"+main+"border_style = 'thick'\n")
	if _, err := RemoveConfigKeys(path, keys); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(readFile(t, other)+readFile(t, path), "dockbar_position") || !strings.Contains(readFile(t, path), "border_style") {
		t.Fatal("The removal did not keep the unrelated edit.")
	}
}
