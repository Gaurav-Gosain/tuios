package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestRexTheme: tuios_theme gives Rex the colours of a tuios theme. It writes
// the theme as a Ghostty theme file next to tuios's config.toml, sets the
// colours of each Rex block that shows a tuios pane, and asks the Rex app to
// import the file. With no theme argument it takes the theme config.toml sets.
//
// How it could pass wrongly, written down first:
//   - The file could hold another theme, or a theme Rex cannot read: it must
//     be byte for byte what tuios theme export dracula --format ghostty
//     prints, and that export must hold the 16 palette colours.
//   - The colours could never reach Rex: Rex refuses set_theme args that are
//     not its own form, so each tuios block must be counted as set with no
//     blocks_note. A plain Rex shell must not be counted.
//   - An unknown theme could still write a file: it must fail, and write
//     nothing.
//   - A run with no Rex app could claim the import: imported must be false,
//     with a note that names the file.
//
// NEGATIVE CONTROL: with the palette in tuios.lua written as "1:#rrggbb",
// Rex refuses set_theme, blocks is 0, and the test fails.
func TestRexTheme(t *testing.T) {
	requireReal(t, "it sets the colours of the blocks of a real Rex server")
	if _, err := exec.LookPath("rex"); err != nil {
		t.Skip("rex is not on PATH")
	}
	base := t.TempDir()
	killDaemon(t, base)
	cfgDir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.toml"), []byte("[appearance]\ntheme = \"dracula\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	want, err := tuiosCLI(t, base, "theme", "export", "dracula", "--format", "ghostty")
	if err != nil {
		t.Fatalf("theme export: %v\n%s", err, want)
	}
	saveText(t, "dracula-ghostty", want)
	for i := range 16 {
		if !strings.Contains(want, "palette = "+itoa(i)+"=#") {
			t.Fatalf("ASSERTION: the Ghostty export has no palette colour %d:\n%s", i, want)
		}
	}
	for _, k := range []string{"background = #", "foreground = #"} {
		if !strings.Contains(want, k) {
			t.Fatalf("ASSERTION: the Ghostty export has no %q:\n%s", k, want)
		}
	}

	rex := newRexBackend(t, base, ", backend = true")
	rex.run("new", "plain")
	rex.run("new", "work")
	var split struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&split, "do", "-s", "work", "tuios_split", "direction=right", "folder="+base)
	if len(split.Blocks) != 1 {
		t.Fatalf("tuios_split made %d blocks, want 1", len(split.Blocks))
	}
	waitTextOf(t, "the backend block's pane", uiTimeout*3, func() string {
		return rex.ownedPane(split.Blocks[0])
	}, func(s string) bool { return s != "" && backendPanes(t, base)[s] })
	waitTextOf(t, "the backend block in tuios's listing", uiTimeout*3, func() string {
		out, _ := tuiosCLI(t, base, "list-windows", "--all", "--json")
		return out
	}, func(s string) bool { return strings.Contains(s, split.Blocks[0]) })

	type result struct {
		Theme      string `json:"theme"`
		File       string `json:"file"`
		Blocks     int    `json:"blocks"`
		BlocksNote string `json:"blocks_note"`
		Imported   bool   `json:"imported"`
		ImportNote string `json:"import_note"`
	}
	themeRun := func(args ...string) (result, string, error) {
		t.Helper()
		out, err := rex.try(append([]string{"do", "-s", "plain", "tuios_theme"}, args...)...)
		var res result
		if i := strings.Index(out, "{"); i >= 0 {
			_ = json.NewDecoder(strings.NewReader(out[i:])).Decode(&res)
		}
		return res, out, err
	}

	res, out, _ := themeRun()
	saveText(t, "tuios-theme", out)
	if res.Theme != "dracula" || res.File == "" {
		t.Fatalf("ASSERTION: tuios_theme with no argument did not take the theme of config.toml: %s", out)
	}
	if !strings.HasPrefix(res.File, cfgDir+string(os.PathSeparator)) {
		t.Errorf("ASSERTION: the theme file %s is not next to config.toml in %s", res.File, cfgDir)
	}
	got, err := os.ReadFile(res.File)
	if err != nil || string(got) != want {
		t.Errorf("ASSERTION: the theme file is not the Ghostty export: %v\ngot:\n%s\nwant:\n%s", err, got, want)
	}
	if res.Blocks != 1 || res.BlocksNote != "" {
		t.Errorf("ASSERTION: Rex set the colours of %d blocks, want the 1 tuios block; note %q", res.Blocks, res.BlocksNote)
	}
	if res.Imported || !strings.Contains(res.ImportNote, res.File) {
		t.Errorf("ASSERTION: with no Rex app, imported is %v and the note is %q", res.Imported, res.ImportNote)
	}

	res, out, err = themeRun("theme=nope")
	saveText(t, "tuios-theme-nope", out)
	if err == nil || !strings.Contains(out, "not a theme") {
		t.Errorf("ASSERTION: an unknown theme did not fail with its reason: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(cfgDir, "rex-themes", "tuios-nope")); err == nil {
		t.Errorf("ASSERTION: an unknown theme wrote a file")
	}
}
