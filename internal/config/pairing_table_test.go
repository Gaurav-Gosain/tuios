package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

// TestPairingAgainKeepsTheOtherKeys: the table of a device that pairs again
// gets a new allow list and pairing id. Every other key stays, also an empty
// list, a key this build does not know, and a table in a drop-in file.
//
// Negative control: without the kept keys in addLinkPolicyLocked, the limits
// are gone from the file.
func TestPairingAgainKeepsTheOtherKeys(t *testing.T) {
	const limits = "hold_mail = true\nfiles_roots = []\nfiles_read_roots = [\"/srv/shared\"]\nfiles_min_free = \"50GiB\"\nfiles_max_entries = 5\nhosted_grace = \"1m\"\nlater_limit = \"strict\"\n"
	const table = "[hosts.Tablet]\nallow = [\"list\"]\npair = \"OLD\"\n" + limits
	const other = "[hosts.laptop]\nallow = [\"mail\"]\n"
	for name, tc := range map[string]struct {
		main, dropIn string
		old          []string
	}{
		"one file":     {main: other + "\n" + table, old: []string{"Tablet"}},
		"a drop-in":    {main: other, dropIn: table, old: []string{"Tablet"}},
		"two old ones": {main: table + "\n[hosts.tab]\nallow = [\"open\"]\nhold_mail = false\n\n" + other, old: []string{"Tablet", "tab"}},
	} {
		for _, device := range []string{"Tablet", "tablet", "phone"} {
			t.Run(name+" as "+device, func(t *testing.T) {
				dir := t.TempDir()
				path := filepath.Join(dir, "config.toml")
				if err := os.WriteFile(path, []byte(tc.main), 0o600); err != nil {
					t.Fatal(err)
				}
				if tc.dropIn != "" {
					if err := os.MkdirAll(filepath.Join(dir, DropInDirName), 0o700); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(dir, DropInDirName, "hosts.toml"), []byte(tc.dropIn), 0o600); err != nil {
						t.Fatal(err)
					}
				}
				if _, err := AddLinkPolicyInFile(path, device, tc.old, []string{"list", "mail"}, "NEW"); err != nil {
					t.Fatal(err)
				}
				data, err := readConfigMerged(path)
				if err != nil {
					t.Fatal(err)
				}
				var got, want struct {
					Hosts map[string]map[string]any `toml:"hosts"`
				}
				if err := toml.Unmarshal(data, &got); err != nil {
					t.Fatalf("%v\n%s", err, data)
				}
				if err := toml.Unmarshal([]byte("[hosts.x]\nallow = [\"list\", \"mail\"]\npair = \"NEW\"\n"+limits), &want); err != nil {
					t.Fatal(err)
				}
				if a, b := tomlOf(t, got.Hosts[device]), tomlOf(t, want.Hosts["x"]); a != b {
					t.Errorf("the table is\n%s\nwant\n%s", a, b)
				}
				if len(got.Hosts) != 2 || got.Hosts["laptop"] == nil {
					t.Errorf("the other tables changed:\n%s", data)
				}
			})
		}
	}
}

func tomlOf(t *testing.T, v any) string {
	t.Helper()
	out, err := toml.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestAPairingNeverTakesAnotherTable: a table that is not one of the earlier
// pairings of the device stays, and a device whose key has no table and no
// config file still gets its new table.
func TestAPairingNeverTakesAnotherTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if _, err := AddLinkPolicyInFile(path, "phone", []string{"phone"}, []string{"list"}, "A"); err != nil {
		t.Fatalf("with no config file: %v", err)
	}
	before, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(before), "pair = \"A\"") {
		t.Fatalf("%v\n%s", err, before)
	}
	for _, old := range [][]string{nil, {"tablet"}} {
		if _, err := AddLinkPolicyInFile(path, "Phone", old, []string{"open"}, "B"); err != ErrHostTableExists {
			t.Errorf("old %v: err = %v", old, err)
		}
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("the file changed:\n%s", after)
	}
}

// TestAPairingNeverBreaksTheFile: an old table that tuios cannot take out, here
// one with dotted keys, stops the write. The file stays as it was.
//
// Negative control: without oldHostsGone, the file has the table two times, or
// keeps the old one.
func TestAPairingNeverBreaksTheFile(t *testing.T) {
	const body = "hosts.phone.allow = [\"list\"]\nhosts.phone.hold_mail = true\n"
	for _, device := range []string{"phone", "tablet"} {
		path := filepath.Join(t.TempDir(), "config.toml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := AddLinkPolicyInFile(path, device, []string{"phone"}, []string{"list"}, "NEW"); err == nil {
			t.Errorf("%s: no error", device)
		}
		if after, _ := os.ReadFile(path); string(after) != body {
			t.Errorf("%s: the file changed:\n%s", device, after)
		}
	}
}
