package app

import (
	"os"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type fileOnlyKey struct{ path, typ string }

func fileOnlyKeys(t *testing.T) []fileOnlyKey {
	t.Helper()
	data, err := os.ReadFile("../../docs/config-options.md")
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(data), "\n## Keys set in the file only\n")
	if !ok {
		t.Fatal("docs/config-options.md has no section \"Keys set in the file only\"")
	}
	row := regexp.MustCompile("(?m)^\\| <a id=\"([^\"]+)\"></a>`[^`]+` \\| ([a-z]+) \\|")
	var keys []fileOnlyKey
	for _, m := range row.FindAllStringSubmatch(section, -1) {
		keys = append(keys, fileOnlyKey{m[1], m[2]})
	}
	if len(keys) < 50 {
		t.Fatalf("found %d file-only keys in docs/config-options.md, want the whole section", len(keys))
	}
	return keys
}

// TestSettingsPageWritesFileKeysOnlyWhenItOwnsTheFile holds the line around
// the keys set in the file. The settings page changes one only on a client
// that owns config.toml. A client that does not own it, such as one over SSH
// or the web, keeps the config as it is. A key with a FileOnly reason is
// refused on every client, and the write that set-config and tape go through
// refuses every file key.
//
// Negative control: drop the ConfigReadOnly check from writeFileKey. The
// read-only client then changes the keys and this fails.
func TestSettingsPageWritesFileKeysOnlyWhenItOwnsTheFile(t *testing.T) {
	sample := func(k config.FileKey) string {
		switch {
		case len(k.Accepted) > 0:
			return k.Accepted[len(k.Accepted)-1]
		case k.Type == config.OptionBool:
			return "true"
		case k.Type == config.OptionInt:
			return "7"
		}
		return "sample"
	}
	ro := &OS{Settings: config.Global, Width: 120, Height: 40, UserConfig: config.DefaultConfig(), ConfigReadOnly: true}
	rw := &OS{Settings: config.Global, Width: 120, Height: 40, UserConfig: config.DefaultConfig()}
	wrote := 0
	for _, k := range config.FileKeys() {
		if !fileKeyScalar(k) {
			continue
		}
		path := strings.ReplaceAll(k.Path, "NAME", "sample")
		value := sample(k)
		set := func(cfg *config.UserConfig) error { return config.SetFileKeyText(cfg, path, value) }
		if ro.writeFileKey(path, set) {
			t.Errorf("a client that does not own the file wrote %s", path)
		}
		if k.FileOnly != "" {
			if rw.writeFileKey(path, set) {
				t.Errorf("the settings page wrote %s, which is kept in the file: %s", path, k.FileOnly)
			}
			continue
		}
		if !rw.writeFileKey(path, set) {
			t.Errorf("the settings page could not write %s", path)
			continue
		}
		if got := config.FileKeyText(rw.UserConfig, path); got != value {
			t.Errorf("%s reads %q after the settings page wrote %q", path, got, value)
		}
		wrote++
	}
	if wrote < 50 {
		t.Fatalf("the settings page wrote %d file keys, want every scalar one", wrote)
	}
	if !reflect.DeepEqual(ro.UserConfig, config.DefaultConfig()) {
		t.Error("the config of the client that does not own the file changed")
	}
	for _, k := range fileOnlyKeys(t) {
		path := strings.ReplaceAll(k.path, "NAME", "sample")
		if err := rw.setConfigFromRegistry(path, "1"); err == nil {
			t.Errorf("set-config and tape set %s, a key set in the file only", path)
		}
	}
}

func TestSettingsShowExplicitZeroCounts(t *testing.T) {
	cfg, err := config.ParseUserConfig([]byte("[ssh]\nmax_sessions = 0\nmax_handshakes = 0\n"))
	if err != nil {
		t.Fatal(err)
	}
	m := &OS{UserConfig: cfg}
	found := 0
	for _, k := range config.FileKeys() {
		if k.Path != "ssh.max_sessions" && k.Path != "ssh.max_handshakes" {
			continue
		}
		found++
		item, ok := m.fileKeyItem(k, k.Path)
		if !ok || item.value(m) != "0" || !m.settingDiffers(&item) {
			t.Errorf("%s does not show a resettable zero", k.Path)
		}
		if err := config.ResetFileKey(cfg, k.Path); err != nil || m.settingDiffers(&item) {
			t.Errorf("%s did not reset: %v", k.Path, err)
		}
	}
	if found != 2 {
		t.Fatalf("found %d SSH counts", found)
	}
}
