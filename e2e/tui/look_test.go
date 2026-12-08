package tuie2e

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestLookTakeOverAndRemove drives `tuios look apply` against a config whose
// config.toml, and a config.d file after look.toml, already set keys the look
// sets. A look applied with --yes alone must leave every file as it was. The
// take-over, answered on a real terminal, must remove those keys, keep the
// comments, leave a read-only file alone and name it, and change what a
// running client draws. `tuios look remove` must put every file back byte for
// byte.
//
// How this could pass wrongly, written down first:
//   - The client could draw a rounded border for another reason. It draws the
//     double border of config.toml first, and the test waits for that.
//   - config.toml could come back equal because tuios never changed it. The
//     test checks the take-over removed theme and border_style first.
//   - The prompt could take the first answer for both questions. The test
//     waits for each question on screen before it answers it.
func TestLookTakeOverAndRemove(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	mainBody := `# my config, by hand

[appearance]
# dracula since 2024
theme = "dracula"
border_style = "double" # I like double
gap = 0

[startup]
tiled = true
`
	writeConfig(t, base, mainBody)
	mineBody := "# mine\n[appearance]\nborder_focused_color = \"#ff0000\"\n"
	mine := writeConfigPart(t, base, filepath.Join("config.d", "zz-mine.toml"), mineBody)
	lockedBody := "# locked\n[appearance]\nborder_unfocused_color = \"#00ff00\"\n"
	locked := writeConfigPart(t, base, filepath.Join("config.d", "zz-locked.toml"), lockedBody)
	if err := os.Chmod(locked, 0o444); err != nil {
		t.Fatalf("make zz-locked.toml read-only: %v", err)
	}
	lookFile := filepath.Join(base, "amber.look.toml")
	if err := os.WriteFile(lookFile, []byte(`look = 1
name = "Amber test"

[appearance]
theme = "nord"
border_style = "rounded"
border_focused_color = "#ffb000"
border_unfocused_color = "#553300"
`), 0o600); err != nil {
		t.Fatalf("write the look: %v", err)
	}
	mainPath := configPathIn(base)
	saved := filepath.Join(configDirIn(base), "config.d", "look.saved.json")

	var transcript strings.Builder
	run := func(args ...string) string {
		t.Helper()
		out, err := tuiosCLI(t, base, args...)
		fmt.Fprintf(&transcript, "$ tuios %s\n%s\n", strings.Join(args, " "), out)
		if err != nil {
			t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	themeFrom := func(file string) {
		t.Helper()
		out := run("config", "origin", "appearance.theme")
		if !originLine(out, "appearance.theme", file) {
			t.Fatalf("ASSERTION: appearance.theme does not come from %s:\n%s", file, out)
		}
	}

	term := startIn(t, base, startOpts{cols: 120, rows: 40, shippedLooks: true})
	waitBoot(t, term)
	newWindow(t, term)
	if err := term.WaitForText("╔", uiTimeout); err != nil {
		t.Fatalf("the double border of config.toml is not on screen: %v\n%s", err, term.Snapshot())
	}

	out := run("look", "apply", lookFile, "--yes")
	if !strings.Contains(out, "These keys are set in a later file") {
		t.Fatalf("ASSERTION: apply did not name the hidden keys:\n%s", out)
	}
	if got := readFileString(t, mainPath); got != mainBody {
		t.Fatalf("ASSERTION: apply --yes changed config.toml:\n%s", got)
	}
	if got := readFileString(t, mine); got != mineBody {
		t.Fatalf("ASSERTION: apply --yes changed zz-mine.toml:\n%s", got)
	}
	if _, err := os.Stat(saved); err == nil {
		t.Fatal("ASSERTION: apply --yes saved values, so it took keys over")
	}
	themeFrom("config.toml")

	cli := startIn(t, base, startOpts{cols: 120, rows: 40, shippedLooks: true, animations: true,
		args: []string{"look", "apply", lookFile}})
	answer := func(question string) {
		t.Helper()
		if err := cli.WaitForText(question, uiTimeout); err != nil {
			t.Fatalf("the question %q is not on screen: %v\n%s", question, err, cli.Snapshot())
		}
		if err := cli.Type("y\r"); err != nil {
			t.Fatalf("answer %q: %v", question, err)
		}
	}
	answer("Apply this look? [y/N]")
	answer("Let the look set these keys?")
	if err := cli.WaitForText("The look is applied", uiTimeout); err != nil {
		t.Fatalf("the take-over did not finish: %v\n%s", err, cli.Snapshot())
	}
	if _, err := cli.WaitExit(uiTimeout); err != nil {
		t.Fatalf("look apply did not exit: %v", err)
	}
	prompt := cli.Snapshot()
	transcript.WriteString("--- the take-over on a terminal\n" + prompt + "\n")
	saveArtifact(t, cli, artifactDir(t), "take-over-prompt")
	savePNG(t, cli.Screen(), shot.XTermPalette(), artifactDir(t), "take-over-prompt")
	if !strings.Contains(prompt, "cannot change config.d/zz-locked.toml") {
		t.Fatalf("ASSERTION: the take-over did not name the read-only file that keeps its key:\n%s", prompt)
	}

	taken := readFileString(t, mainPath)
	for _, gone := range []string{"theme =", "border_style ="} {
		if strings.Contains(taken, gone) {
			t.Fatalf("ASSERTION: the take-over kept %q in config.toml:\n%s", gone, taken)
		}
	}
	for _, kept := range []string{"# my config, by hand", "# dracula since 2024", "gap = 0", "tiled = true"} {
		if !strings.Contains(taken, kept) {
			t.Fatalf("ASSERTION: the take-over lost %q from config.toml:\n%s", kept, taken)
		}
	}
	if strings.Contains(readFileString(t, mine), "border_focused_color") {
		t.Fatalf("ASSERTION: the take-over kept border_focused_color in zz-mine.toml")
	}
	if got := readFileString(t, locked); got != lockedBody {
		t.Fatalf("ASSERTION: the take-over wrote the read-only zz-locked.toml:\n%s", got)
	}
	themeFrom("look.toml")
	if err := term.WaitForText("╭", configWatchTimeout); err != nil {
		t.Fatalf("ASSERTION: the running client does not draw the look's rounded border: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, artifactDir(t), "client-after-take-over")

	run("look", "remove", "--yes")
	if got := readFileString(t, mainPath); got != mainBody {
		t.Fatalf("ASSERTION: look remove did not put config.toml back byte for byte:\n--- got\n%s--- want\n%s", got, mainBody)
	}
	if got := readFileString(t, mine); got != mineBody {
		t.Fatalf("ASSERTION: look remove did not put zz-mine.toml back byte for byte:\n%s", got)
	}
	if _, err := os.Stat(saved); err == nil {
		t.Fatal("ASSERTION: look remove left the saved values behind")
	}
	themeFrom("config.toml")
	if err := term.WaitForText("╔", configWatchTimeout); err != nil {
		t.Fatalf("ASSERTION: the running client did not go back to the double border: %v\n%s", err, term.Snapshot())
	}

	run("look", "apply", lookFile, "--yes", "--take-over")
	edited := strings.Replace(readFileString(t, mainPath), "gap = 0\n", "gap = 0\nborder_style = \"thick\"\n", 1)
	saveConfigLikeAnEditor(t, base, edited)
	out = run("look", "remove", "--yes")
	if !strings.Contains(out, "tuios keeps your newer values") || !strings.Contains(out, "appearance.border_style") {
		t.Fatalf("ASSERTION: look remove did not say it keeps the newer border_style:\n%s", out)
	}
	after := readFileString(t, mainPath)
	if !strings.Contains(after, `border_style = "thick"`) || strings.Contains(after, `border_style = "double"`) {
		t.Fatalf("ASSERTION: look remove did not keep the newer border_style:\n%s", after)
	}
	if !strings.Contains(after, `theme = "dracula"`) {
		t.Fatalf("ASSERTION: look remove did not put the theme back:\n%s", after)
	}
	themeFrom("config.toml")

	transcript.WriteString("--- config.toml at the end\n" + after)
	saveSyncArtifact(t, "look-take-over.txt", transcript.String())
	alive(t, term, "after the look came and went")
}

type lookCase struct {
	t     *testing.T
	base  string
	looks map[string]string
}

func newLookCase(t *testing.T, main string, looks map[string]string) *lookCase {
	t.Helper()
	base := t.TempDir()
	useShippedLooks(base)
	writeConfig(t, base, main)
	c := &lookCase{t: t, base: base, looks: map[string]string{}}
	for name, body := range looks {
		path := filepath.Join(base, name+".look.toml")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatalf("write the look %s: %v", name, err)
		}
		c.looks[name] = path
	}
	return c
}

func (c *lookCase) run(args ...string) string {
	c.t.Helper()
	out, err := tuiosCLI(c.t, c.base, args...)
	if err != nil {
		c.t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (c *lookCase) main() string { return readFileString(c.t, configPathIn(c.base)) }

func (c *lookCase) dropIn(name string) string {
	return filepath.Join(configDirIn(c.base), "config.d", name)
}

// TestLookTakeOverKeepsLaterEdits holds the take-over to the rule that it
// never loses what the person wrote: an edit made after one take-over and
// before the next, an edit made while tuios asks, a look file deleted by
// hand, and a second look applied over the first.
func TestLookTakeOverKeepsLaterEdits(t *testing.T) {
	const amber = "look = 1\nname = \"Amber\"\n\n[appearance]\ntheme = \"nord\"\nborder_style = \"rounded\"\nborder_focused_color = \"#ffb000\"\n"

	t.Run("second take-over after an edit", func(t *testing.T) {
		c := newLookCase(t, "[appearance]\ngap = 0\n", map[string]string{"amber": amber})
		only := c.dropIn("zz-only.toml")
		if err := os.MkdirAll(filepath.Dir(only), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(only, []byte("[appearance]\nborder_focused_color = \"#ff0000\"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		c.run("look", "apply", c.looks["amber"], "--yes", "--take-over")
		if got := readFileString(t, only); got != "" {
			t.Fatalf("the take-over did not leave zz-only.toml empty, so this cannot test it:\n%q", got)
		}
		edited := "[appearance]\nborder_focused_color = \"#00ff00\"\n\n[startup]\ntiled = true\n"
		if err := os.WriteFile(only, []byte(edited), 0o600); err != nil {
			t.Fatal(err)
		}
		c.run("look", "apply", c.looks["amber"], "--yes", "--take-over")
		out := c.run("look", "remove", "--yes")
		got := readFileString(t, only)
		if !strings.Contains(got, "tiled = true") {
			t.Fatalf("ASSERTION: the remove wrote back the copy from before the first take-over and lost startup.tiled:\n%s\n%s", got, out)
		}
		if !strings.Contains(got, `"#00ff00"`) || strings.Contains(got, `"#ff0000"`) {
			t.Fatalf("ASSERTION: the remove put back the older border_focused_color, not the one set again:\n%s\n%s", got, out)
		}
	})

	t.Run("edit during the question", func(t *testing.T) {
		c := newLookCase(t, "[appearance]\ntheme = \"dracula\"\n", map[string]string{"amber": amber})
		cli := startIn(t, c.base, startOpts{cols: 120, rows: 40, shippedLooks: true, animations: true,
			args: []string{"look", "apply", c.looks["amber"], "--take-over"}})
		if err := cli.WaitForText("Apply this look? [y/N]", uiTimeout); err != nil {
			t.Fatalf("the question is not on screen: %v\n%s", err, cli.Snapshot())
		}
		edited := "# edited while tuios asked\n[appearance]\ntheme = \"dracula\"\ngap = 2\n"
		saveConfigLikeAnEditor(t, c.base, edited)
		if err := cli.Type("y\r"); err != nil {
			t.Fatal(err)
		}
		if err := cli.WaitForText("changed while tuios asked", uiTimeout); err != nil {
			t.Fatalf("ASSERTION: the take-over did not stop on the edit: %v\n%s", err, cli.Snapshot())
		}
		if got := c.main(); got != edited {
			t.Fatalf("ASSERTION: the take-over wrote over the edit made while it asked:\n%s", got)
		}
		if _, err := os.Stat(c.dropIn("look.toml")); err == nil {
			t.Fatal("ASSERTION: the stopped take-over still applied the look")
		}
		for _, dir := range []string{configDirIn(c.base), filepath.Dir(c.dropIn("x"))} {
			entries, _ := os.ReadDir(dir)
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".tmp") || e.Name() == "look.saved.json" {
					t.Fatalf("ASSERTION: the stopped take-over left %s in %s", e.Name(), dir)
				}
			}
		}
	})

	t.Run("look file deleted by hand", func(t *testing.T) {
		mainBody := "# mine\n[appearance]\ntheme = \"dracula\" # keep\nborder_style = \"double\"\n"
		c := newLookCase(t, mainBody, map[string]string{"amber": amber})
		c.run("look", "apply", c.looks["amber"], "--yes", "--take-over")
		if strings.Contains(c.main(), "theme =") {
			t.Fatalf("the take-over kept the theme, so this cannot test it:\n%s", c.main())
		}
		if err := os.Remove(c.dropIn("look.toml")); err != nil {
			t.Fatal(err)
		}
		out := c.run("look", "remove", "--yes")
		if got := c.main(); got != mainBody {
			t.Fatalf("ASSERTION: with look.toml gone, the remove did not put config.toml back:\n%s\n--- output\n%s", got, out)
		}
		if _, err := os.Stat(c.dropIn("look.saved.json")); err == nil {
			t.Fatal("ASSERTION: the remove left the saved values behind")
		}
	})

	t.Run("second look over a take-over", func(t *testing.T) {
		const plain = "look = 1\nname = \"Plain\"\n\n[appearance]\nborder_style = \"thick\"\n"
		c := newLookCase(t, "[appearance]\ntheme = \"dracula\"\nborder_style = \"double\"\n",
			map[string]string{"amber": amber, "plain": plain})
		c.run("look", "apply", c.looks["amber"], "--yes", "--take-over")
		c.run("look", "apply", c.looks["plain"], "--yes", "--take-over")
		out, err := tuiosCLI(t, c.base, "config", "origin", "appearance.theme")
		if err != nil || !originLine(out, "appearance.theme", "config.toml") || !strings.Contains(c.main(), `theme = "dracula"`) {
			t.Fatalf("ASSERTION: the second look did not give the theme back to config.toml: %v\n%s\n--- config.toml\n%s", err, out, c.main())
		}
		c.run("look", "remove", "--yes")
		if got := c.main(); !strings.Contains(got, `border_style = "double"`) || !strings.Contains(got, `theme = "dracula"`) {
			t.Fatalf("ASSERTION: the remove of the second look did not put border_style back:\n%s", got)
		}
	})
}

type galleryFeedLook struct{ id, title, login, text string }

func fakeGallery(t *testing.T, looks []galleryFeedLook) (*httptest.Server, *sync.Map) {
	t.Helper()
	type file struct {
		Label string `json:"label"`
		Text  string `json:"text"`
	}
	type entry struct {
		ID    string            `json:"id"`
		Login string            `json:"login"`
		Title string            `json:"title"`
		Files []file            `json:"files"`
		Look  map[string]string `json:"look"`
	}
	feed := struct {
		Version int     `json:"version"`
		Updated string  `json:"updated"`
		Entries []entry `json:"entries"`
	}{Version: 1, Updated: "2026-10-22T00:00:00Z"}
	byPath := map[string]string{}
	for _, l := range looks {
		feed.Entries = append(feed.Entries, entry{ID: l.id, Login: l.login, Title: l.title,
			Files: []file{{Label: "toml", Text: l.text}}, Look: map[string]string{"id": l.id}})
		byPath["/r/"+l.id+".toml"] = l.text
	}
	feed.Entries = append(feed.Entries, entry{ID: "999", Login: "someone", Title: "Just a picture"})
	feedJSON, err := json.Marshal(feed)
	if err != nil {
		t.Fatalf("encode the feed: %v", err)
	}
	hits := &sync.Map{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Store(r.URL.Path, true)
		if r.URL.Path == "/gallery/feed" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(feedJSON)
			return
		}
		if text, ok := byPath[r.URL.Path]; ok {
			_, _ = w.Write([]byte(text))
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv, hits
}

// TestLookPickAppliesAGalleryLook serves a fake gallery and drives the look
// list: `tuios look list` names each look, a gallery that does not answer is
// one sentence and a failed exit, and `tuios look pick` on a terminal applies
// the look the person moves to, through the same questions as apply.
//
// How this could pass wrongly, written down first:
//   - The pick could apply the first look whatever the cursor says. The test
//     moves to the second look, and only the second sets a rounded border.
//   - The look could come from somewhere other than the gallery. The test
//     checks the server served the second look's file.
func TestLookPickAppliesAGalleryLook(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	writeConfig(t, base, "[appearance]\nborder_style = \"double\"\n")
	alpha := "look = 1\nname = \"Alpha\"\n\n[appearance]\ngap = 1\n"
	beta := `look = 1
name = "Beta"

[appearance]
border_style = "rounded"

[theme]
id = "beta"
bg = "#101820"
fg = "#f2aa4c"
red = "#e05050"
green = "#50e050"
blue = "#5050e0"
`
	srv, hits := fakeGallery(t, []galleryFeedLook{
		{id: "101", title: "Alpha", login: "ann", text: alpha},
		{id: "202", title: "Beta", login: "bob", text: beta},
	})
	env := []string{"TUIOS_LOOK_GALLERY=" + srv.URL}

	out, err := tuiosCLIEnv(t, base, env, "look", "list")
	if err != nil {
		t.Fatalf("tuios look list: %v\n%s", err, out)
	}
	for _, want := range []string{"101", "Alpha", "ann", "202", "Beta", "bob"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: look list does not show %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Just a picture") {
		t.Fatalf("ASSERTION: look list shows an entry with no look:\n%s", out)
	}
	asJSON, err := tuiosCLIEnv(t, base, env, "look", "list", "--json")
	var listed []struct {
		ID, Name, Author string
		Colors           []string
	}
	if err != nil || json.Unmarshal([]byte(asJSON), &listed) != nil || len(listed) != 2 ||
		listed[1].Name != "Beta" || len(listed[1].Colors) != 5 || listed[1].Colors[0] != "#101820" {
		t.Fatalf("ASSERTION: look list --json is not the two looks with Beta's colours: %v\n%s", err, asJSON)
	}

	offline, err := tuiosCLIEnv(t, base, []string{"TUIOS_LOOK_GALLERY=http://127.0.0.1:1"}, "look", "list")
	if err == nil || strings.Count(strings.TrimSpace(offline), "\n") != 0 || !strings.Contains(offline, "cannot get the look list") {
		t.Fatalf("ASSERTION: with no gallery, look list did not fail with one sentence: %v\n%s", err, offline)
	}

	cli := startIn(t, base, startOpts{cols: 100, rows: 30, shippedLooks: true, animations: true, env: env,
		args: []string{"look", "pick"}})
	if err := cli.WaitForText("Choose a look", uiTimeout); err != nil {
		t.Fatalf("the look list is not on screen: %v\n%s", err, cli.Snapshot())
	}
	if err := cli.Type("j"); err != nil {
		t.Fatalf("move down: %v", err)
	}
	if err := cli.WaitForText("2 of 2", uiTimeout); err != nil {
		t.Fatalf("the cursor did not move to Beta: %v\n%s", err, cli.Snapshot())
	}
	saveArtifact(t, cli, artifactDir(t), "look-pick")
	savePNG(t, cli.Screen(), shot.XTermPalette(), artifactDir(t), "look-pick")
	if err := cli.Type("\r"); err != nil {
		t.Fatalf("choose Beta: %v", err)
	}
	for _, q := range []string{"Apply this look? [y/N]", "Let the look set these keys?"} {
		if err := cli.WaitForText(q, uiTimeout); err != nil {
			t.Fatalf("the question %q is not on screen: %v\n%s", q, err, cli.Snapshot())
		}
		if err := cli.Type("y\r"); err != nil {
			t.Fatalf("answer %q: %v", q, err)
		}
	}
	if err := cli.WaitForText("The look is applied", uiTimeout); err != nil {
		t.Fatalf("the pick did not apply the look: %v\n%s", err, cli.Snapshot())
	}
	saveArtifact(t, cli, artifactDir(t), "look-pick-applied")
	savePNG(t, cli.Screen(), shot.XTermPalette(), artifactDir(t), "look-pick-applied")
	if _, ok := hits.Load("/r/202.toml"); !ok {
		t.Fatal("ASSERTION: tuios did not download Beta's look file from the gallery")
	}
	show, err := tuiosCLI(t, base, "look", "show")
	if err != nil || !strings.Contains(show, "Beta") || !strings.Contains(show, "look-beta") {
		t.Fatalf("ASSERTION: look show does not name Beta and its theme: %v\n%s", err, show)
	}
	origin, err := tuiosCLI(t, base, "config", "origin", "appearance.border_style")
	if err != nil || !originLine(origin, "appearance.border_style", "look.toml") {
		t.Fatalf("ASSERTION: border_style does not come from the look after the take-over: %v\n%s", err, origin)
	}
	saveSyncArtifact(t, "look-pick-transcript.txt", out+"\n"+asJSON+"\n"+offline+"\n--- the pick\n"+cli.Snapshot()+"\n--- look show\n"+show)
}

// TestLookShareRoundTrip covers export and share. It exports a look that
// carries a theme of its own, applies the file in a fresh config and checks
// that the second config exports the same file. Then it runs "Share my look"
// from the palette of a running client and `tuios look share` from the CLI,
// with gh and the browser stubbed.
//
// How this could pass wrongly, written down first:
//   - The export could leave keys out, and the round trip would still match.
//     The test checks the keys the config sets are in the file.
//   - The clipboard write could be some other copy. The test reads the OSC 52
//     write off the wire and checks it is the comment --print gives.
//   - The screenshot line could name a file that is not there. The test
//     checks the file is a PNG.
//   - The browser could open nothing. The stub writes the address it got.
func TestLookShareRoundTrip(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	home := filepath.Join(base, "home")
	stubs := filepath.Join(base, "stubs")
	opened := filepath.Join(base, "opened.txt")
	for _, dir := range []string{home, stubs} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub := func(name, body string) {
		if err := os.WriteFile(filepath.Join(stubs, name), []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeStub("gh", `echo e2e-user`)
	writeStub("browser", `echo "$1" >> `+opened)
	env := []string{"HOME=" + home, "PATH=" + stubs + ":" + os.Getenv("PATH"), "BROWSER=" + filepath.Join(stubs, "browser"),
		"WAYLAND_DISPLAY=", "DISPLAY="}

	writeConfigPart(t, base, filepath.Join("themes", "neon.json"),
		`{"id":"neon","base":"dracula","bg":"#101020","chrome":{"accent":"#ff00aa"}}`)
	writeConfig(t, base, "[appearance]\ntheme = \"neon\"\nborder_style = \"double\"\ngap = 1\n\n[dock]\nright = [\"notifications\", \"clock\", \"custom/foo\"]\n")

	var transcript strings.Builder
	cli := func(b string, args ...string) string {
		t.Helper()
		out, err := tuiosCLIEnv(t, b, env, args...)
		fmt.Fprintf(&transcript, "$ tuios %s\n%s\n", strings.Join(args, " "), out)
		if err != nil {
			t.Fatalf("tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}

	file := filepath.Join(base, "neon.look.toml")
	cli(base, "look", "export", "-o", file, "--name", "Neon 84")
	exported := readFileString(t, file)
	for _, want := range []string{"name = 'Neon 84'", "author = 'e2e-user'", "border_style = 'double'",
		"theme = 'neon'", "[theme]", "accent = '#ff00aa'", "right = ['notifications', 'clock']"} {
		if !strings.Contains(exported, want) {
			t.Fatalf("ASSERTION: the export does not hold %q:\n%s", want, exported)
		}
	}
	other := t.TempDir()
	useShippedLooks(other)
	cli(other, "look", "apply", file, "--yes")
	again := cli(other, "look", "export", "--name", "Neon 84")
	if again != exported {
		t.Fatalf("ASSERTION: the applied look does not export the same file:\n--- first\n%s--- after apply\n%s", exported, again)
	}
	noNotes := func(s string) string {
		var keep []string
		for line := range strings.Lines(s) {
			if !strings.HasPrefix(line, "Note: ") {
				keep = append(keep, line)
			}
		}
		return strings.Join(keep, "")
	}
	if all1, all2 := noNotes(cli(base, "look", "export", "--all")), noNotes(cli(other, "look", "export", "--all")); all1 != all2 {
		t.Fatalf("ASSERTION: the values of the look keys differ after the apply:\n--- first\n%s--- after apply\n%s", all1, all2)
	}
	printed := cli(base, "look", "share", "--print")

	out := &lockedBuffer{}
	term := startIn(t, base, startOpts{cols: 120, rows: 36, shippedLooks: true, out: out, env: env, args: []string{"new", "share"}})
	waitBoot(t, term)
	newWindow(t, term)
	from := len(clipboardWrites(out))
	runPaletteRow(t, term, "share my look", "Share my look", "Share my look")
	if err := term.WaitForText("Look copied. Paste it in the browser page.", 60*time.Second); err != nil {
		t.Fatalf("the share did not finish: %v\n%s", err, term.Snapshot())
	}
	saveArtifact(t, term, artifactDir(t), "share-toast")
	if strings.Contains(term.Snapshot(), "more") {
		t.Fatalf("ASSERTION: the dock cuts the share message at 120 columns:\n%s", term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "share-toast-120")
	waitClipboardSequence(t, term, out, from, strings.TrimSpace(printed))

	shots, _ := filepath.Glob(filepath.Join(xdgDir(base, "XDG_CACHE_HOME"), "tuios", "share", "tuios-look-*.png"))
	if len(shots) != 1 {
		t.Fatalf("ASSERTION: want one screenshot in the cache folder, got %v", shots)
	}
	data, err := os.ReadFile(shots[0])
	if err != nil || !strings.HasPrefix(string(data), "\x89PNG") {
		t.Fatalf("ASSERTION: the screenshot is not a PNG: %v", err)
	}
	_ = os.WriteFile(filepath.Join(artifactDir(t), "share-screenshot.png"), data, 0o644)

	if err := term.SendKeys(tuitest.Ctrl('b'), "N"); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitForText("into the discussion. Drag the", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the full message does not name the screenshot: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "share-toast-full")
	if err := term.SendKeys(tuitest.Esc); err != nil {
		t.Fatal(err)
	}

	shared := cli(base, "look", "share")
	lines := strings.Split(strings.TrimSpace(shared), "\n")
	if len(lines) > 3 || lines[0] != "The comment is on your clipboard. Paste it into the discussion." ||
		!strings.HasPrefix(lines[1], "Drag the screenshot into the comment: ") {
		t.Fatalf("ASSERTION: look share did not print the two lines:\n%s", shared)
	}
	path := strings.TrimSuffix(strings.TrimPrefix(lines[1], "Drag the screenshot into the comment: "), ".")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("ASSERTION: look share names a screenshot that is not there: %v", err)
	}
	if got := readFileString(t, opened); strings.Count(got, "https://github.com/Gaurav-Gosain/tuios/discussions/849") != 2 {
		t.Fatalf("ASSERTION: the browser did not open the discussion twice:\n%s", got)
	}
	if err := term.Resize(80, 24); err != nil {
		t.Fatal(err)
	}
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		c, _ := s.Size()
		return c == 80 && strings.Contains(s.Text(), "Look copied. Paste it in the browser page.")
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the share message is cut or gone at 80 columns: %v\n%s", err, term.Snapshot())
	}
	if strings.Contains(term.Snapshot(), "more") {
		t.Fatalf("ASSERTION: the dock cuts the share message at 80 columns:\n%s", term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "share-toast-80")
	saveSyncArtifact(t, "look-share-transcript.txt", transcript.String()+"--- comment\n"+printed)
	alive(t, term, "after the share")
}

// TestLookApplyRequires covers the requires key: the lowest tuios a look
// works on. A release build older than that refuses the look and writes
// nothing, a look that requires an older release applies, and a source build
// applies every look. The gallery list marks the look that needs a newer
// tuios, and Enter on it gives the same refusal.
//
// How this could pass wrongly, written down first:
//   - The refusal could come from some other error. The test checks the whole
//     sentence, with both versions in it.
//   - "Nothing written" could hold because the look has nothing to write. The
//     far look carries a theme and a border, and the old look, which writes,
//     shows the same command writes when it is allowed to.
//   - The test binary is a source build, which applies every look. The
//     refusal runs a build stamped as release 0.13.3.
func TestLookApplyRequires(t *testing.T) {
	const stamped = "0.13.3"
	release := stampedTuios(t, stamped)
	far := `look = 1
name = "Far"
requires = "99.0.0"

[appearance]
border_style = "rounded"

[theme]
id = "far"
base = "nord"
bg = "#101820"
`
	old := "look = 1\nname = \"Old\"\nrequires = \"0.1.0\"\n\n[appearance]\nborder_style = \"thick\"\n"
	mainBody := "[appearance]\ngap = 0\n"
	c := newLookCase(t, mainBody, map[string]string{"far": far, "old": old})
	asRelease := func(fn func()) {
		t.Helper()
		prev := tuiosBin
		tuiosBin = release
		defer func() { tuiosBin = prev }()
		fn()
	}
	var transcript strings.Builder
	lookFile := c.dropIn("look.toml")
	themeFile := filepath.Join(configDirIn(c.base), "themes", "look-far.json")

	asRelease(func() {
		out, err := tuiosCLI(t, c.base, "look", "apply", c.looks["far"], "--yes")
		fmt.Fprintf(&transcript, "$ tuios look apply far.look.toml --yes   (release %s)\n%s\n", stamped, out)
		want := "look needs tuios 99.0.0 or later. You have 0.13.3. Run tuios update first"
		if err == nil || !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: release %s did not refuse a look that requires 99.0.0 with %q: %v\n%s", stamped, want, err, out)
		}
		if _, err := os.Stat(lookFile); err == nil {
			t.Fatal("ASSERTION: the refused look wrote config.d/look.toml")
		}
		if _, err := os.Stat(themeFile); err == nil {
			t.Fatal("ASSERTION: the refused look installed its theme")
		}
		if got := c.main(); got != mainBody {
			t.Fatalf("ASSERTION: the refused look changed config.toml:\n%s", got)
		}

		out, err = tuiosCLI(t, c.base, "look", "apply", c.looks["old"], "--yes")
		fmt.Fprintf(&transcript, "$ tuios look apply old.look.toml --yes   (release %s)\n%s\n", stamped, out)
		if err != nil || !strings.Contains(out, "The look is applied") {
			t.Fatalf("ASSERTION: release %s did not apply a look that requires 0.1.0: %v\n%s", stamped, err, out)
		}
		if got := readFileString(t, lookFile); !strings.Contains(got, `border_style = 'thick'`) {
			t.Fatalf("ASSERTION: the old look is not in config.d/look.toml:\n%s", got)
		}
	})

	out := c.run("look", "apply", c.looks["far"], "--yes")
	fmt.Fprintf(&transcript, "$ tuios look apply far.look.toml --yes   (source build)\n%s\n", out)
	if got := readFileString(t, lookFile); !strings.Contains(got, `border_style = 'rounded'`) {
		t.Fatalf("ASSERTION: a source build did not apply the far look:\n%s", got)
	}
	c.run("look", "remove", "--yes")

	srv, _ := fakeGallery(t, []galleryFeedLook{
		{id: "101", title: "Old", login: "ann", text: old},
		{id: "202", title: "Far", login: "bob", text: far},
	})
	env := []string{"TUIOS_LOOK_GALLERY=" + srv.URL}
	var cli *tuitest.Terminal
	asRelease(func() {
		cli = startIn(t, c.base, startOpts{cols: 100, rows: 30, shippedLooks: true, animations: true, env: env,
			args: []string{"look", "pick", "--hold"}})
	})
	if err := cli.WaitForText("Needs tuios 99.0.0 or later", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the gallery list does not mark the far look: %v\n%s", err, cli.Snapshot())
	}
	list := cli.Snapshot()
	if strings.Count(list, "Needs tuios") != 1 {
		t.Fatalf("ASSERTION: the gallery list marks a look other than the far one:\n%s", list)
	}
	saveArtifact(t, cli, artifactDir(t), "look-pick-requires")
	savePNG(t, cli.Screen(), shot.XTermPalette(), artifactDir(t), "look-pick-requires")
	if err := cli.Type("j"); err != nil {
		t.Fatalf("move down: %v", err)
	}
	if err := cli.WaitForText("2 of 2", uiTimeout); err != nil {
		t.Fatalf("the cursor did not move to Far: %v\n%s", err, cli.Snapshot())
	}
	if err := cli.Type("\r"); err != nil {
		t.Fatalf("choose Far: %v", err)
	}
	if err := cli.WaitForText("Run tuios update first", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the pick did not refuse the far look: %v\n%s", err, cli.Snapshot())
	}
	saveArtifact(t, cli, artifactDir(t), "look-pick-requires-refused")
	savePNG(t, cli.Screen(), shot.XTermPalette(), artifactDir(t), "look-pick-requires-refused")
	if _, err := os.Stat(lookFile); err == nil {
		t.Fatal("ASSERTION: the refused pick wrote config.d/look.toml")
	}
	saveSyncArtifact(t, "look-requires.txt", transcript.String()+"--- the list\n"+list+"\n--- after Enter\n"+cli.Snapshot())
}

// TestLookPickHoldClosesOnEsc covers the look picker that guios opens in a
// pane: "tuios look pick --hold". Esc closes the list, and the hold then keeps
// the pane open on the result. One more key, Esc too, must end the command.
// Before the fix the hold read a whole line, so Esc printed ^[ and the pane
// stayed until Enter.
//
// How this could pass wrongly, written down first:
//   - The command could end before the hold, so the second Esc never reaches
//     it. The test waits for the hold line first.
//   - The command could end on an error. The test wants exit status 0.
//   - The first Esc could end the command and skip the hold. The test checks
//     that the command still runs after the first Esc.
func TestLookPickHoldClosesOnEsc(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	writeConfig(t, base, "[appearance]\ngap = 0\n")
	srv, _ := fakeGallery(t, []galleryFeedLook{
		{id: "101", title: "Alpha", login: "ann", text: "look = 1\nname = \"Alpha\"\n\n[appearance]\ngap = 1\n"},
	})
	cli := startIn(t, base, startOpts{cols: 100, rows: 30, shippedLooks: true, animations: true,
		env: []string{"TUIOS_LOOK_GALLERY=" + srv.URL}, args: []string{"look", "pick", "--hold"}})
	if err := cli.WaitForText("1 of 1", uiTimeout); err != nil {
		t.Fatalf("the gallery list did not show: %v\n%s", err, cli.Snapshot())
	}
	if err := cli.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("esc: %v", err)
	}
	if err := cli.WaitForText("to close.", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: Esc did not close the list onto the hold line: %v\n%s", err, cli.Snapshot())
	}
	if _, exited := cli.ExitStatus(); exited {
		t.Fatalf("ASSERTION: the first Esc ended the command; the hold did not wait:\n%s", cli.Snapshot())
	}
	saveArtifact(t, cli, artifactDir(t), "look-pick-hold")
	if err := cli.SendKeys(tuitest.Esc); err != nil {
		t.Fatalf("esc: %v", err)
	}
	waitUntil(t, "Esc on the hold line ends the command", uiTimeout, func() (bool, string) {
		_, exited := cli.ExitStatus()
		return exited, cli.Snapshot()
	})
	if st, _ := cli.ExitStatus(); st.Code != 0 || st.Signaled {
		t.Fatalf("ASSERTION: the hold ended with %s:\n%s", st, cli.Snapshot())
	}
	if strings.Contains(cli.Snapshot(), "^[") {
		t.Fatalf("ASSERTION: the hold line echoed Esc as ^[:\n%s", cli.Snapshot())
	}
}
