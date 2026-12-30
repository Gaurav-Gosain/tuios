package app

import (
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func TestProfileRetryBeforeFailureDelivery(t *testing.T) {
	path := useTempConfig(t)
	const original = "[appearance]\ndockbar_position = 'top'\n"
	put := func(text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	put(original)
	cfg, err := config.LoadUserConfig()
	if err != nil {
		t.Fatal(err)
	}
	m := NewOS(OSOptions{UserConfig: cfg})
	first := m.writeProfile(config.ProfileSimple, nil, "")
	put(original + "[")
	failed := first().(welcomeSavedMsg)
	if failed.err == nil || failed.wrote {
		t.Fatal("The invalid file did not stop the first save.")
	}
	put(original)
	keys, err := config.SimpleOverrides(path)
	if err != nil || len(keys) != 1 {
		t.Fatalf("Want one setting. Got %v and %v.", keys, err)
	}
	retry := m.writeProfile(config.ProfileSimple, keys, "")
	m.handleWelcomeSaved(failed)
	if msg := retry().(welcomeSavedMsg); msg.err != nil {
		t.Fatal(msg.err)
	}
	const want = "profile = \"simple\"\n\n[appearance]\n"
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Fatalf("The retry must save the profile before removing the override. Got %q and %v.", got, err)
	}
}
