package editor

import (
	"errors"
	"strings"
	"testing"

	"tuios.dev/ui"
)

const (
	joiner  = rune(0x200d)
	flagged = `<tml id="tuios-app" version="1" title="Emoji"><col gap="1" pad="1 3"><text>Hi FAMILY</text></col></tml>`
)

func family() string {
	return strings.Join([]string{"👨", "👩", "👧", "👦"}, string(joiner))
}

func TestOpeningAnOldFileChangesNothing(t *testing.T) {
	const old = `<tml version="1" title="Old"><col><card border="true" title="Hi" role="info-tint"><text>Hello</text></card></col></tml>`
	saved := 0
	_, h := host(t, Options{Source: []byte(old), Save: func(string, []byte) error { saved++; return nil }}, 100, 30)
	h.Press("ctrl+c")
	if saved > 0 {
		t.Fatal("the editor wrote the file with no change")
	}
}

func TestAnEmojiIsOneLetter(t *testing.T) {
	src := strings.Replace(flagged, "FAMILY", family(), 1)
	e, h := host(t, Options{Source: []byte(src)}, 120, 36)
	x, y := at(t, h, "Hi")
	for range 2 {
		mouse(h, ui.Press, x, y)
		mouse(h, ui.Release, x, y)
	}
	if e.typing == nil {
		t.Fatalf("a second click does not start to type:\n%s", h.Text())
	}
	h.Press("end", "left", "right", "backspace")
	h.Press("enter")
	if want := strings.Replace(flagged, "FAMILY", "", 1); string(e.Source()) != want {
		t.Fatalf("got %s", e.Source())
	}
	f := newField("a" + family() + "e" + string(rune(0x301)) + "z")
	f.put(3)
	if f.at != 1 {
		t.Fatalf("the caret is inside an emoji: %d", f.at)
	}
	f.put(len(f.text) - 1)
	f.key(ui.Event{Kind: ui.KeyEvent, Key: "backspace"})
	f.key(ui.Event{Kind: ui.KeyEvent, Key: "backspace"})
	if f.String() != "az" {
		t.Fatalf("%q", f.String())
	}
}

func TestAWayOutWhenSaveFails(t *testing.T) {
	bad := true
	var mended string
	e, h := host(t, Options{Source: []byte(flagged), Save: func(_ string, src []byte) error {
		if !bad {
			return nil
		}
		return &SaveError{Words: "This folder is read-only.", Fixes: []Fix{{"Save in Home", func(_ string, src []byte) ([]byte, string, error) {
			bad, mended = false, string(src)
			return nil, "Your app is now ~/shop.tml", nil
		}}, {"Try again", func(string, []byte) ([]byte, string, error) { return nil, "", errors.New("no") }}}}
	}}, 80, 24)
	x, y := at(t, h, "Hi")
	double2(h, x, y)
	h.Press("X")
	e.Leave()
	h.Draw()
	has(t, h, "This folder is read-only.", "Save in Home")
	h.Press("ctrl+c")
	if e.Done() {
		t.Fatal("it left without the last change")
	}
	has(t, h, "Press Ctrl+C again", "Save in Home")
	click(t, h, "Save in Home")
	has(t, h, "Your app is now ~/shop.tml")
	if !strings.Contains(mended, "X") || !e.Saved() {
		t.Fatal(mended)
	}
	h.Press("ctrl+c")
	if !e.Done() {
		t.Fatal("it does not leave")
	}
}
