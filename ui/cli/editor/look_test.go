package editor

import (
	"strings"
	"testing"

	"tuios.dev/ui/token"
	"tuios.dev/ui/uitest"
)

func TestFirstThemeKeyWorksOnADarkTerminal(t *testing.T) {
	for _, c := range [][3]string{{"#17162a", ThemeNight, ThemeDay}, {"#fbf6ec", ThemeDay, ThemeOwn}} {
		e, err := New(Options{Source: []byte(pressApp)})
		if err != nil {
			t.Fatal(err)
		}
		h := uitest.New(e, 100, 30, token.MustDerive(token.Seeds{Ground: token.Hex(c[0]), Accent: token.Hex("#7aa2f7")}).Fit(token.TrueColor))
		h.Draw()
		if e.theme != c[1] {
			t.Fatalf("on %s the theme is %q", c[0], e.theme)
		}
		h.Press("f2")
		if e.theme != c[2] {
			t.Fatalf("on %s the first F2 gives %q", c[0], e.theme)
		}
	}
}

func TestSmallWindowShowsTheWayBack(t *testing.T) {
	e, h := host(t, Options{Source: idea2(t, "shop"), Command: func() string { return "tuios tml run " + strings.Repeat("long/", 30) + "shop.tml" }}, 80, 24)
	has(t, h, "Undo", "Redo", "Build", "Try it")
	h.Press("f5")
	has(t, h, "F5 to go back and build")
	h.Press("f5")
	e.p.fill(e.p.f.Rect())
	e.keys([]string{"Open it now", "to use it", "Change", strings.Repeat("a long hint ", 5), "Esc", "to go on building"}, 2, 3)
	if s := h.Text(); !strings.Contains(s, "Esc to go on building") {
		t.Fatalf("no way back in\n%s", s)
	}
}

func TestIdeasShowEveryPartInASmallWindow(t *testing.T) {
	for name, words := range map[string][]string{
		"garden":   {"Rose", "Mint", "Fern", "Lily", "Rain this week", "Cut the old roses", "Thu"},
		"day":      {"24 degrees", "with Sam", "of 8,000", "Sleep this week"},
		"computer": {"processor", "of 16 GB", "GB free", "Notes"},
	} {
		_, h := host(t, Options{Source: idea2(t, name)}, 80, 24)
		has(t, h, words...)
		if strings.ContainsAny(h.Text(), "…") {
			t.Fatalf("%s cuts words:\n%s", name, h.Text())
		}
	}
}

func TestToolbarKeepsTheBorderAbove(t *testing.T) {
	_, h := host(t, Options{Source: []byte(`<tml id="tuios-app" version="1" title="Shop"><col gap="1" pad="1 3"><card title="Cups" role="error"><stat label="" value="12" role="error"/></card><button kind="primary">Press here</button></col></tml>`)}, 120, 36)
	click(t, h, "Press here")
	has(t, h, "When pressed", "Remove", strings.Repeat("─", 60)+"╯")
}

func TestProgramShowsItsResult(t *testing.T) {
	e, h := pressHost(t)
	for range 2 {
		click(t, h, "Run a program")
		h.Type("date")
		h.Press("enter")
	}
	src := string(e.Source())
	valid(t, e.Source())
	if n := strings.Count(src, `title="Result"`); n != 1 {
		t.Fatalf("%d parts show the result in\n%s", n, src)
	}
	has(t, h, "Result", "Nothing yet")
}

func TestFileWithoutATimeHasNoComma(t *testing.T) {
	src := strings.Replace(pressApp, "<col", `<data bind="state.cups" format="csv" file="sales.csv"/><col`, 1)
	_, h := host(t, Options{Source: []byte(src)}, 120, 36)
	click(t, h, "Cups by hour")
	click(t, h, "Edit numbers")
	has(t, h, "From sales.csv", "Fill by hand")
	if strings.Contains(h.Text(), "sales.csv,") {
		t.Fatalf("a comma with no time:\n%s", h.Text())
	}
}
