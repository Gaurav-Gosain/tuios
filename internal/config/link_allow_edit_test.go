package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// TestSetLinkAllowKeepsTheRestOfTheFile: one word goes into the allow list of
// one machine. The other entries, the defaults, the comments and the other
// tables stay as they are.
func TestSetLinkAllowKeepsTheRestOfTheFile(t *testing.T) {
	const others = "# mine\n[appearance]\ntheme = \"nord\"\n\n"
	defaults := `"list", "mail", "open", "write", "files", "transcripts", "x11"`
	for name, tc := range map[string]struct {
		before, after, word, host string
		off                       bool
	}{
		"a list on one line": {
			before: others + "[hosts.mac]\naddr = \"mac\" # home\nallow = [\"list\", \"mail\"] # few\ncolor = \"red\"\n",
			after:  others + "[hosts.mac]\naddr = \"mac\" # home\nallow = [\"list\", \"mail\", \"respond\"] # few\ncolor = \"red\"\n",
		},
		"a list on many lines, with a bracket in a comment": {
			before: others + "[hosts.mac]\nallow = [\n  \"list\", # read ]\n  \"mail\",\n]\n\n[hosts.pi]\naddr = \"pi\"\n",
			after:  others + "[hosts.mac]\nallow = [\"list\", \"mail\", \"respond\"]\n\n[hosts.pi]\naddr = \"pi\"\n",
		},
		"a table with no list keeps the defaults": {
			before: others + "[hosts.mac]\naddr = \"mac\"\n",
			after:  others + "[hosts.mac]\nallow = [" + defaults + ", \"respond\"]\naddr = \"mac\"\n",
		},
		"a table with no list keeps what every machine may do": {
			before: "[hosts.\"*\"]\nallow = [\"list\"]\n\n[hosts.mac]\naddr = \"mac\"\n",
			after:  "[hosts.\"*\"]\nallow = [\"list\"]\n\n[hosts.mac]\nallow = [\"list\", \"respond\"]\naddr = \"mac\"\n",
		},
		"a machine with no table": {
			before: others,
			after:  others[:len(others)-1] + "\n[hosts.mac]\nallow = [" + defaults + ", \"respond\"]\n",
		},
		"another case of the name": {
			host:   "MAC",
			before: "[hosts.mac]\nallow = []\n",
			after:  "[hosts.mac]\nallow = [\"respond\"]\n",
		},
		"taken away": {
			off:    true,
			before: "[hosts.mac]\nallow = [\"list\", \"respond\", \"mail\"]\n",
			after:  "[hosts.mac]\nallow = [\"list\", \"mail\"]\n",
		},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.toml")
			if err := os.WriteFile(path, []byte(tc.before), 0o600); err != nil {
				t.Fatal(err)
			}
			host := tc.host
			if host == "" {
				host = "mac"
			}
			hosts, _, err := SetLinkAllowInFile(path, host, LinkAllowRespond, !tc.off)
			if err != nil {
				t.Fatal(err)
			}
			got, _ := os.ReadFile(path)
			if string(got) != tc.after {
				t.Errorf("ASSERTION: the file is\n%s\nwant\n%s", got, tc.after)
			}
			if has := slices.Contains(LinkPolicyFor(hosts, "mac").Allow, LinkAllowRespond); has == tc.off {
				t.Errorf("ASSERTION: respond allowed is %v after the edit", has)
			}
		})
	}
}

// TestSetLinkAllowLeavesATableItCannotRead: a host in an inline table is not
// changed, and the file stays as it was.
func TestSetLinkAllowLeavesATableItCannotRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	const before = "[hosts]\nmac = { addr = \"mac\" }\n"
	if err := os.WriteFile(path, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetLinkAllowInFile(path, "mac", LinkAllowRespond, true); err == nil {
		t.Error("ASSERTION: an inline table was reported as changed")
	}
	if got, _ := os.ReadFile(path); string(got) != before {
		t.Errorf("ASSERTION: the file changed:\n%s", got)
	}
}
