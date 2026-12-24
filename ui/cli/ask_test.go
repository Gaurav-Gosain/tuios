package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/uitest"
)

type running struct {
	*uitest.Host
	app    *tmlApp
	now    time.Time
	opened []string
	woken  chan struct{}
}

func start(t *testing.T, src string) *running {
	t.Helper()
	return startAs(t, false, src)
}

func startAs(t *testing.T, mine bool, src string) *running {
	t.Helper()
	doc, problems, err := tml.Check([]byte(src), nil)
	if err != nil {
		t.Fatal(problems, err)
	}
	s, err := loom.New(doc, nil)
	if err != nil {
		t.Fatal(err)
	}
	r := &running{now: time.Unix(100, 0), woken: make(chan struct{}, 100)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	r.app = &tmlApp{s: s, ctx: ctx, known: map[string]bool{}, clock: func() time.Time { return r.now },
		wake: func() { r.woken <- struct{}{} }, open: func(a string) error { r.opened = append(r.opened, a); return nil }}
	if mine {
		r.app.known = knownOf(doc)
	}
	r.app.startData(doc)
	r.Host = uitest.New(r.app, 90, 26, themer("")(nil))
	r.Advance(300 * time.Millisecond)
	return r
}

func (r *running) wait(d time.Duration) {
	r.now = r.now.Add(d)
	r.Advance(d)
}

func (r *running) until(t *testing.T, ok func() bool) {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		r.Send(ui.Event{})
		if ok() {
			return
		}
		select {
		case <-r.woken:
		case <-limit:
			t.Fatalf("it did not happen:\n%s", r.Text())
		}
	}
}

func (r *running) shows(t *testing.T, yes bool, words ...string) {
	t.Helper()
	for _, w := range words {
		if strings.Contains(r.Text(), w) != yes {
			t.Fatalf("%q on the screen: want %v\n%s", w, yes, r.Text())
		}
	}
}

func (r *running) press(t *testing.T, label string) {
	t.Helper()
	x, y, ok := r.Find(label)
	if !ok {
		t.Fatalf("no %q:\n%s", label, r.Text())
	}
	r.Click(x+1, y)
	r.Advance(300 * time.Millisecond)
}

func made(name string) bool {
	_, err := os.Stat(name)
	return err == nil
}

func TestProgramsAskFirst(t *testing.T) {
	dir := t.TempDir()
	one, two := filepath.Join(dir, "one"), filepath.Join(dir, "two")
	src := func(cmd string) string {
		return fmt.Sprintf(`<tml version="1"><state>{"a":"","b":""}</state><data bind="state.a" cmd="%s"/>
<col><text>got {state.a}{state.a_error}</text><button on-press="run('state.b', ['touch', '%s'])">Go now</button></col></tml>`, cmd, two)
	}
	first := "touch one; echo fine"
	t.Chdir(dir)

	r := start(t, src(first))
	r.shows(t, true, "This app wants to run a program", first, "Not now", "Run it")
	r.press(t, "Run it")
	r.shows(t, true, "Run it")
	r.wait(time.Second)
	r.Press("enter")
	r.shows(t, false, "Run it")
	r.shows(t, true, notAllowed)
	if made(one) {
		t.Fatal("it ran after Not now")
	}

	r = start(t, src(first))
	r.wait(time.Second)
	r.press(t, "Run it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "got fine") })
	r.press(t, "Go now")
	r.shows(t, true, "touch /")
	r.wait(time.Second)
	r.Press("esc")
	if made(two) {
		t.Fatal("it ran after Esc")
	}
	r.press(t, "Go now")
	r.wait(time.Second)
	r.press(t, "Run it")
	r.until(t, func() bool { return made(two) })

	r = start(t, src(first))
	r.shows(t, true, "Run it", "This app runs a program when it starts")
	r.wait(time.Second)
	r.Press("esc")
	_ = os.Remove(two)
	r.press(t, "Go now")
	r.shows(t, true, "The button \"Go now\" runs this program", "Run it")

	r = startAs(t, true, src(first))
	r.until(t, func() bool { return strings.Contains(r.Text(), "got fine") })
	r.press(t, "Go now")
	r.shows(t, false, "Run it")
	r.until(t, func() bool { return made(two) })
}

func TestMyAppAsksForWordsFromOutside(t *testing.T) {
	r := startAs(t, true, `<tml version="1" state='{"a":"","who":"x; rm y"}'><col><button on-press="run('state.a', 'echo ' + state.who)">Go now</button></col></tml>`)
	r.press(t, "Go now")
	r.shows(t, true, "echo x; rm y", "Run it")
}

func TestOnlyMyFilesAreMine(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	mine, theirs, src := &appFile{path: filepath.Join(dir, "mine.tml")}, filepath.Join(dir, "theirs.tml"), []byte("one")
	if _, err := mine.open(); err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"one", "two"} {
		if err := mine.save("", []byte(s)); err != nil || !isMine(mine.path, []byte(s)) {
			t.Fatal(s, err)
		}
	}
	if err := os.WriteFile(theirs, src, 0o600); err != nil {
		t.Fatal(err)
	}
	other := &appFile{path: theirs}
	if _, err := other.open(); err != nil {
		t.Fatal(err)
	}
	if err := other.save("", []byte("two")); err != nil {
		t.Fatal(err)
	}
	if isMine(theirs, []byte("two")) || isMine(mine.path, []byte("changed")) || isMine("-", src) {
		t.Fatal("a file from another person is mine")
	}
	Built(theirs, filepath.Join(dir, "a"), []byte("two"))
	Built(mine.path, filepath.Join(dir, "b"), []byte("two"))
	if isMine(filepath.Join(dir, "a"), []byte("two")) || !isMine(filepath.Join(dir, "b"), []byte("two")) {
		t.Fatal("the finished app does not follow its file")
	}
}

func TestLongProgramIsReadFirst(t *testing.T) {
	cmd := "echo hello" + strings.Repeat("; echo and so on", 80) + "; echo THE END"
	r := start(t, `<tml version="1"><state>{"a":""}</state><data bind="state.a" cmd="`+cmd+`"/><text>{state.a}</text></tml>`)
	r.wait(time.Second)
	r.shows(t, true, "echo hello", "more lines below")
	r.shows(t, false, "THE END", "Run it")
	for range 10 {
		r.Press("pgdown")
	}
	r.shows(t, true, "THE END", "Run it")
	hidden := "a" + string(rune(0x202e)) + "b" + string(rune(0x1b)) + "[2J"
	if got := plainly(hidden); got != "a\\"+"u202eb\\x1b[2J" {
		t.Fatal(got)
	}
}

func TestWebPagesAskFirst(t *testing.T) {
	const src = `<tml version="1"><col><button on-press="open('https://example.com/a/long/way?x=1')">Read more</button></col></tml>`
	r := start(t, src)
	r.wait(time.Second)
	r.shows(t, false, "Open it")
	r.press(t, "Read more")
	r.shows(t, true, "This app wants to open a web page", "https://example.com/a/long/way?x=1")
	if len(r.opened) > 0 {
		t.Fatal("it opened before the answer")
	}
	r.wait(time.Second)
	r.press(t, "Open it")
	r.press(t, "Read more")
	if len(r.opened) != 2 {
		t.Fatal(r.opened)
	}
	for _, bad := range []string{"ftp://x.com", "javascript:alert(1)", "https://bank.com@evil.com/", "https://", "https://a b", "file:///etc/passwd"} {
		if _, err := tml.ParseActions("open('" + bad + "')"); err == nil {
			t.Errorf("open takes %s", bad)
		}
	}
	if _, err := tml.ParseActions("open('http://localhost:8080/x@y')"); err != nil {
		t.Error(err)
	}
}

func TestPickedFileNeedsNoQuestion(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	app, sales := filepath.Join(dir, "app.tml"), filepath.Join(dir, "sales.csv")
	src := `<tml version="1" id="tuios-app"><state>{"s":[{"day":"Mon","cups":1}],"s_time":"09:00","s_error":""}</state>
<data bind="state.s" format="csv" every="1m" file="` + sales + `"/><col><bar data="state.s" x="day" y="cups"/><text>why: {state.s_error}</text></col></tml>`
	for _, f := range []string{app, sales} {
		if err := os.WriteFile(f, []byte("day,cups\nTue,7\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r := start(t, src)
	r.shows(t, true, "This app wants to read a file", "Read it")
	r = startAs(t, true, src)
	r.shows(t, false, "Read it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "Tue") })
	_ = os.Remove(sales)
	r.app.refresh("state.s")
	r.until(t, func() bool { return strings.Contains(r.Text(), "why: sales.csv is not there") })
	r.shows(t, true, "Tue")
}

func TestAppPicksItsFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir)
	t.Setenv("HOME", dir)
	t.Setenv("AppData", dir)
	app, was, now := filepath.Join(dir, "app.tml"), filepath.Join(dir, "sales.csv"), filepath.Join(dir, "moved.csv")
	src := `<tml version="1" id="tuios-app"><state>{"s":[{"day":"Mon","cups":1}],"s_time":"09:00","s_error":""}</state>
<data bind="state.s" format="csv" every="1m" file="` + was + `"/>
<col><card title="Total"><stat label="" value="{round(sum(state.s, 'cups'), 2)}"/></card><card title="Days"><bar h="8" data="state.s" x="day" y="cups"/></card></col></tml>`
	for f, s := range map[string]string{app: src, now: "day,cups\nTue,7\n"} {
		if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	setMine(app, []byte(src))
	r := startAs(t, isMine(app, []byte(src)), src)
	r.app.doc, r.app.file = r.app.s.Document(), app
	r.app.marks = &editor.Marks{Pick: true}
	r.app.list = (&appFile{path: app}).list
	r.until(t, func() bool { return strings.Contains(r.Text(), "sales.csv is not there") })
	r.shows(t, true, "From 09:00", "Mon", "Pick file")
	r.press(t, "Try again")
	r.shows(t, true, "sales.csv is still not there")
	r.press(t, "Pick file")
	r.press(t, "moved.csv")
	r.until(t, func() bool { return strings.Contains(r.Text(), "Tue") })
	r.shows(t, false, "Try again", "Read it")
	b, err := os.ReadFile(app)
	if err != nil || !strings.Contains(string(b), `file="`+now+`"`) {
		t.Fatalf("the app does not remember the new place: %v\n%s", err, b)
	}
	r = startAs(t, isMine(app, b), string(b))
	r.shows(t, false, "Read it")
	r.until(t, func() bool { return strings.Contains(r.Text(), "Tue") })
}
