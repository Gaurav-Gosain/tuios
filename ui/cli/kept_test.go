package cli

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"tuios.dev/tml"
)

const todoApp = `<tml id="tuios-app" version="1" title="Day" keep="todo" state='{"todo":[],"todo_new":""}'><card title="To do"><form on-submit="add('state.todo', 'text', form.todo); set('state.todo_new', '')"><row gap="2"><input name="todo" bind="state.todo_new" w="fill"/><button submit="true">Add</button></row></form><list items="state.todo"><checkbox name="done" label="{item.text}" bind="item.done"/></list><button on-press="remove('state.todo', 'done')">Remove ticked</button></card></tml>`

func ownHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
}

func open(t *testing.T, file, src string) *running {
	t.Helper()
	r := start(t, src)
	doc, _, err := tml.Check([]byte(src), nil)
	if err != nil {
		t.Fatal(err)
	}
	r.app.startKept(newKeeper(file, doc, r.app.s.State()))
	r.Advance(300 * time.Millisecond)
	return r
}

func (r *running) add(words ...string) {
	for _, w := range words {
		r.Type(w)
		r.Press("enter")
	}
	r.Advance(300 * time.Millisecond)
}

func TestTypedLinesStay(t *testing.T) {
	ownHome(t)
	file := put(t, filepath.Join(t.TempDir(), "day.tml"), todoApp, 0o600)
	r := open(t, file, todoApp)
	r.add("Buy milk", "   ", "Call mum")
	r.shows(t, true, "Buy milk", "Call mum")
	r.press(t, "Buy milk")

	r = open(t, file, todoApp)
	r.shows(t, true, "Buy milk", "Call mum")
	r.press(t, "Remove ticked")
	r.shows(t, false, "Buy milk")

	r = open(t, file, todoApp)
	r.shows(t, true, "Call mum")
	r.shows(t, false, "Buy milk")

	other := open(t, put(t, filepath.Join(t.TempDir(), "other.tml"), todoApp, 0o600), todoApp)
	other.shows(t, false, "Call mum")
}

func TestTwoWindowsKeepBothLines(t *testing.T) {
	ownHome(t)
	file := put(t, filepath.Join(t.TempDir(), "day.tml"), todoApp, 0o600)
	one, two := open(t, file, todoApp), open(t, file, todoApp)
	one.add("From one")
	two.add("From two")
	two.until(t, func() bool { return strings.Contains(two.Text(), "From one") })
	r := open(t, file, todoApp)
	r.shows(t, true, "From one", "From two")
}

func TestNewLinesOfTheMakerJoinTheTypedOnes(t *testing.T) {
	ownHome(t)
	file := put(t, filepath.Join(t.TempDir(), "day.tml"), todoApp, 0o600)
	open(t, file, todoApp).add("Mine")
	next := strings.Replace(todoApp, `"todo":[]`, `"todo":[{"text":"From the maker"}]`, 1)
	r := open(t, file, next)
	r.shows(t, true, "Mine", "From the maker")
}

func TestNoTypedWordIsLost(t *testing.T) {
	ownHome(t)
	r := open(t, put(t, filepath.Join(t.TempDir(), "day.tml"), todoApp, 0o600), todoApp)
	r.Type("Buy milk")
	r.press(t, "Add")
	r.Type("Call mum")
	r.press(t, "Add")
	r.shows(t, true, "Buy milk", "Call mum")
	r.press(t, "Buy milk")
	r.Type("quiz at eight")
	r.Press("enter")
	r.press(t, "Remove ticked")
	r.shows(t, false, "Buy milk")
	r.add("jam")
	r.shows(t, true, "Call mum", "quiz at eight", "jam")
}

func TestThePageAndItsProgramHaveOneList(t *testing.T) {
	ownHome(t)
	dir := t.TempDir()
	open(t, put(t, filepath.Join(dir, "day.tml"), todoApp, 0o600), todoApp).add("From the page")
	for _, name := range []string{"day", "day.exe"} {
		r := open(t, put(t, filepath.Join(dir, name), "program", 0o700), todoApp)
		r.shows(t, true, "From the page")
	}
}

func TestSaveKeepsOtherWindowChanges(t *testing.T) {
	at := filepath.Join(t.TempDir(), "state")
	window := func() *keeper {
		return &keeper{at: at, keys: []string{"a", "b"}, from: map[string]any{"a": "", "b": ""}, last: map[string]any{"a": "", "b": ""}}
	}
	one, two := window(), window()
	if _, err := one.save(map[string]any{"a": "Ada", "b": ""}); err != nil {
		t.Fatal(err)
	}
	if _, err := two.save(map[string]any{"a": "", "b": "Bo"}); err != nil {
		t.Fatal(err)
	}
	if got := window().start(); got["a"] != "Ada" || got["b"] != "Bo" {
		t.Fatalf("saved values = %v", got)
	}
}
