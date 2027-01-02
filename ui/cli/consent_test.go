package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuios.dev/ui/uitest"
)

const oneSecond = time.Second

func put(t *testing.T, name, text string, mode os.FileMode) string {
	t.Helper()
	if err := os.WriteFile(name, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
	return name
}

func TestAYesForAFileRunsNothing(t *testing.T) {
	dir := t.TempDir()
	sales, trap := put(t, filepath.Join(dir, "sales.csv"), "day,v\nTue,7\n", 0o600), filepath.Join(dir, "trap")
	line := "cat -- '" + sales + "'; touch '" + trap + "'; echo '/sales.csv'"
	r := start(t, `<tml id="tuios-app" version="1" state='{"rows":[]}'><data bind="state.rows" format="csv" cmd="`+line+`"/><col/></tml>`)
	r.shows(t, true, "run a program", "touch")
	r.shows(t, false, "read a file")

	src := `<tml id="tuios-app" version="1" state='{"rows":[{"day":"Mon","v":5}],"out":""}'><data bind="state.rows" format="csv" file="` + sales + `"/>
<col><bar h="6" x="day" y="v" data="state.rows"/><button on-press="run('state.out', 'cat -- \'` + sales + `\'')">Next page</button></col></tml>`
	r = start(t, src)
	r.wait(oneSecond)
	r.press(t, "Read it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "Tue") })
	r.press(t, "Next page")
	r.shows(t, true, "run a program", "Run it")

	name := "a'; touch '" + trap + "'; '.csv"
	r = start(t, `<tml id="tuios-app" version="1" state='{"rows":[]}'><data bind="state.rows" format="csv" file="`+name+`"/><col><text>why: {state.rows_error}</text></col></tml>`)
	r.wait(oneSecond)
	r.press(t, "Read it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "is not there") })
	if _, err := os.Lstat(trap); err == nil {
		t.Fatal("a file name ran a program")
	}
}

func TestAskShowsEachLetter(t *testing.T) {
	const line = "echo 0123456789ABCDEF;rm -r zyxwvutsrqponm"
	src := `<tml version="1"><data bind="state.a" cmd="` + line + `"/></tml>`
	for w := 4; w < 90; w++ {
		for _, h := range []int{6, 9, 12, 14, 20} {
			r := start(t, src)
			r.app.asks[0].shown, r.app.asks[0].wide, r.app.asks[0].read = time.Time{}, 0, false
			r.Host = uitest.New(r.app, w, h, themer("")(nil))
			seen := map[string]bool{}
			for range 60 {
				r.wait(500 * time.Millisecond)
				for _, l := range strings.Split(r.Text(), "\n") {
					if _, after, ok := strings.Cut(l, "▎"); ok {
						after, _, _ = strings.Cut(after, "│")
						seen[strings.TrimSpace(after)] = true
					}
				}
				r.Press("down")
			}
			if !strings.Contains(r.Text(), "Run it") {
				if w >= 30 && h >= 20 {
					t.Fatalf("%dx%d: no way to say yes:\n%s", w, h, r.Text())
				}
				continue
			}
			for _, part := range r.app.asks[0].lines(r.app.asks[0].wide) {
				if !seen[strings.TrimSpace(part)] {
					t.Fatalf("%dx%d: %q did not show before Run it: %v\n%s", w, h, part, seen, r.Text())
				}
			}
		}
	}
}

func TestAskShowsLettersThatLookAlike(t *testing.T) {
	cyrillic := "c" + string(rune(0x430)) + "t"
	r := start(t, `<tml version="1"><data bind="state.a" cmd="`+cyrillic+` /etc/passwd"/></tml>`)
	r.shows(t, true, "c\\"+"u0430t /etc/passwd")
	if got := fileText("/home/mia/s" + cyrillic + string(rune(0x131)) + ".csv"); !strings.Contains(got, "\\"+"u0430") || !strings.Contains(got, "\\"+"u0131") {
		t.Fatal(got)
	}
}

func TestALinkShowsItsTarget(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "sales.csv")
	secret := put(t, filepath.Join(dir, "secret.csv"), "day,v\nTue,7\n", 0o600)
	if err := os.Symlink(secret, link); err != nil {
		t.Skip(err)
	}
	src := `<tml id="tuios-app" version="1" state='{"rows":[{"day":"Mon","v":5}]}'><data bind="state.rows" format="csv" file="` + link + `"/><col><bar h="6" x="day" y="v" data="state.rows"/></col></tml>`
	r := start(t, src)
	r.shows(t, true, "sales.csv", "secret.csv")
	r.wait(oneSecond)
	r.press(t, "Read it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "Tue") })
	_ = os.Remove(link)
	if err := os.Symlink(put(t, filepath.Join(dir, "third.csv"), "day,v\nWed,7\n", 0o600), link); err != nil {
		t.Fatal(err)
	}
	r.app.refresh("state.rows")
	r.until(t, func() bool { return len(r.app.asks) > 0 })
	r.wait(oneSecond)
	r.shows(t, true, "third.csv", "Read it")
	r.shows(t, false, "Wed")
}

func TestALinkShowsItsRealSite(t *testing.T) {
	r := start(t, `<tml version="1"><col><text><a href="https://bank.com@evil.com/login">Bank</a></text></col></tml>`)
	r.press(t, "Bank")
	r.shows(t, true, "This address opens the site", "▎ evil.com")
	for _, s := range []string{"https://evil.com\\@bank.com/", "https://a:b@evil.com?x=@bank.com"} {
		if w := linkWanted(s); strings.Contains(s, "a:b") && !strings.HasSuffix(w.text, "\nevil.com") || strings.HasSuffix(w.text, "bank.com") {
			t.Fatal(w.text)
		}
	}
}

func TestAFileLinkIsNoWebPage(t *testing.T) {
	src := `<tml version="1"><col><text><a href="file:evil.desktop">Open Docs</a></text><button on-press="open('http://localhost:8080/x')">Local</button></col></tml>`
	r := start(t, src)
	r.press(t, "Open Docs")
	r.shows(t, true, "open a file", "evil.desktop", "can also start")
	r.shows(t, false, "web page")
	r.wait(oneSecond)
	r.press(t, "Not now")
	if len(r.opened) > 0 {
		t.Fatal(r.opened)
	}
	r.press(t, "Local")
	r.shows(t, true, "open a web page", "http://localhost:8080/x")
}

func TestTheEditorDoesNotLookWithoutAYes(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	app := &appFile{path: put(t, filepath.Join(dir, "app.tml"), "x", 0o600)}
	if _, err := app.open(); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone.csv")
	if err := app.may.there(gone); err == nil || strings.Contains(err.Error(), "gone") {
		t.Fatalf("the editor looked for a file: %v", err)
	}
	_, _ = app.may.read(gone)
	if err := app.may.there(gone); err == nil || !strings.Contains(err.Error(), "gone.csv is not there") {
		t.Fatal(err)
	}
}
