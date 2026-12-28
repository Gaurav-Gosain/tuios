package main

import (
	"maps"
	"os"
	"path/filepath"
	"testing"
)

// TestTheAppTakesOverItsTestBuild: the machines of the test build come to the app
// that is installed over it, and nothing is lost: not what the app had, not after a
// stop in the middle, and not when the app knows a machine already.
func TestTheAppTakesOverItsTestBuild(t *testing.T) {
	const paired, other, none = `[{"name": "studio"}]`, `[{"name": "devbox"}]`, "[]"
	for name, tc := range map[string]struct {
		before, after map[string]string
	}{
		"the first start": {
			map[string]string{"tuios-test/machines.json": paired, "tuios-test/files/a.txt": "a"},
			map[string]string{"tuios/machines.json": paired, "tuios/files/a.txt": "a"}},
		"the app has settings and no machine": {
			map[string]string{"tuios-test/machines.json": paired, "tuios/machines.json": none, "tuios/settings.json": "{}"},
			map[string]string{"tuios/machines.json": paired, "tuios.before/machines.json": none, "tuios.before/settings.json": "{}"}},
		"after a stop in the middle": {
			map[string]string{"tuios-test/machines.json": paired, "tuios.before/settings.json": "{}"},
			map[string]string{"tuios/machines.json": paired, "tuios.before/settings.json": "{}"}},
		"a stop, and a start that made a new folder": {
			map[string]string{"tuios-test/machines.json": paired, "tuios.before/settings.json": "{}", "tuios/settings.json": "new"},
			map[string]string{"tuios/machines.json": paired, "tuios.before/settings.json": "{}", "tuios.before2/settings.json": "new"}},
		"the app knows a machine": {
			map[string]string{"tuios-test/machines.json": paired, "tuios/machines.json": other},
			map[string]string{"tuios-test/machines.json": paired, "tuios/machines.json": other}},
		"the machines of the app are damaged": {
			map[string]string{"tuios-test/machines.json": paired, "tuios/machines.json": "[{"},
			map[string]string{"tuios-test/machines.json": paired, "tuios/machines.json": "[{"}},
		"the test build knew no machine": {
			map[string]string{"tuios-test/machines.json": none, "tuios/settings.json": "{}"},
			map[string]string{"tuios-test/machines.json": none, "tuios/settings.json": "{}"}},
		"no test build": {
			map[string]string{"tuios/settings.json": "{}"},
			map[string]string{"tuios/settings.json": "{}"}},
	} {
		root := t.TempDir()
		for file, data := range tc.before {
			path := filepath.Join(root, file)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		for _, start := range []string{"the first start", "the second start"} {
			if err := takeOver(filepath.Join(root, "tuios")); err != nil {
				t.Fatalf("%s, %s: %v", name, start, err)
			}
			got := map[string]string{}
			_ = filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
				if err == nil && !d.IsDir() {
					data, _ := os.ReadFile(path)
					file, _ := filepath.Rel(root, path)
					got[file] = string(data)
				}
				return err
			})
			if !maps.Equal(got, tc.after) {
				t.Errorf("%s, %s: %v, want %v", name, start, got, tc.after)
			}
		}
	}
	dir := filepath.Join(t.TempDir(), testFolder)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "machines.json"), []byte(paired), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := takeOver(dir); err != nil || !hasMachines(dir, false) {
		t.Fatalf("the test build moves its own folder: %v", err)
	}
}
