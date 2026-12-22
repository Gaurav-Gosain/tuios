package locales

import (
	"encoding/json"
	"io/fs"
	"strings"
	"testing"
)

func TestCatalogCoverage(t *testing.T) {
	read := func(name string) map[string]json.RawMessage {
		t.Helper()
		data, err := files.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		var entries map[string]json.RawMessage
		if err = json.Unmarshal(data, &entries); err != nil {
			t.Fatal(err)
		}
		return entries
	}
	english := read("en.json")
	names, err := fs.Glob(files, "*.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name == "en.json" {
			continue
		}
		entries := read(name)
		for key := range english {
			if !strings.HasPrefix(key, "@") && entries[key] == nil {
				t.Errorf("%s lacks %s", name, key)
			}
		}
	}
}
