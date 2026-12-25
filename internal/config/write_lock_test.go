package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSettingsSaveKeepsMachineRevocation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[appearance]\ntheme = \"dark\"\n[hosts.laptop]\nallow = [\"list\", \"respond\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	layers, err := loadLayered(path, true)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := SetLinkAllowInFile(path, "laptop", LinkAllowRespond, false, false); err != nil {
		t.Fatal(err)
	}
	if _, err := applyChanges(layers, []configChange{{path: []string{"appearance", "theme"}, value: "light"}}); err != nil {
		t.Fatal(err)
	}
	hosts, err := HostsInFile(path)
	if err != nil || LinkPolicyFor(hosts, "laptop").Allows(LinkAllowRespond) {
		t.Fatalf("settings restored the old permission: %v, %v", hosts, err)
	}
}
