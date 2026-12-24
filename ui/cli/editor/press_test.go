package editor

import (
	"strings"
	"testing"
	"time"

	"tuios.dev/ui/uitest"
)

const pressApp = `<tml version="1" title="Shop" state='{"cups":[{"time":"9 am","cups":5},{"time":"10 am","cups":8}]}'>
  <col gap="1" pad="1 3">
    <card title="Cups today" role="error"><stat label="" value="{round(sum(state.cups, 'cups'), 2)}" role="error"/></card>
    <card title="Money in" role="success"><stat id="sample-1" label="" value="$412" role="success"/></card>
    <card title="Cups by hour" role="warning"><bar h="6" x="time" y="cups" role="warning" data="state.cups"/></card>
    <row><button kind="primary">+1 cup</button></row>
  </col>
</tml>`

func pressHost(t *testing.T) (*Editor, *uitest.Host) {
	t.Helper()
	e, h := host(t, Options{Source: []byte(pressApp)}, 150, 44)
	e.clock = func() time.Time { return time.Date(2026, 12, 22, 10, 20, 0, 0, time.UTC) }
	x, y := at(t, h, "+1 cup")
	tap(h, x, y)
	x, y = at(t, h, "When pressed")
	tap(h, x, y)
	return e, h
}

func click(t *testing.T, h *uitest.Host, s string) {
	t.Helper()
	x, y := at(t, h, s)
	tap(h, x, y)
}

func has(t *testing.T, h *uitest.Host, words ...string) {
	t.Helper()
	for _, s := range words {
		if _, _, ok := h.Find(s); !ok {
			t.Fatalf("%q is not on the screen:\n%s", s, h.Text())
		}
	}
}

func onPress(t *testing.T, e *Editor, want string) {
	t.Helper()
	valid(t, e.Source())
	if src := string(e.Source()); !strings.Contains(src, want) {
		t.Fatalf("no %s in\n%s", want, src)
	}
}

func TestWhenPressed(t *testing.T) {
	e, h := pressHost(t)
	has(t, h, "What can it do", "Nothing yet")
	was := string(e.Source())

	click(t, h, "9 am")
	onPress(t, e, `on-press="tally('state.cups', 'time', 'cups', 1)"`)
	has(t, h, "this hour", "The count starts again")
	one := string(e.Source())

	click(t, h, "Press it now")
	has(t, h, "+1 at this hour")
	if string(e.Source()) != one {
		t.Fatal("a press in the editor changed the file")
	}
	click(t, h, "Press it now")
	has(t, h, "+2 at this hour")
	h.Press("esc")
	if _, _, ok := h.Find("+2"); ok {
		t.Fatal("the numbers do not go back")
	}

	click(t, h, "this hour")
	click(t, h, "This hour, now 10 am")
	click(t, h, "this hour")
	h.Press("down", "down", "enter")
	onPress(t, e, `tally('state.cups', 'time', 'cups', 1, '9 am')`)

	click(t, h, "Show a message")
	has(t, h, "One more!")
	h.Press("ctrl+u")
	h.Type("It's done")
	h.Press("enter")
	onPress(t, e, `say('It\'s done')`)

	click(t, h, "Open a web page")
	h.Type("nothing")
	h.Press("enter")
	has(t, h, "Type a web address")
	h.Press("ctrl+u")
	h.Type("tuios.dev")
	h.Press("enter")
	onPress(t, e, `open('https://tuios.dev')`)
	click(t, h, "Run a program")
	h.Type("date")
	h.Press("enter")
	onPress(t, e, `run('state.program', 'date')`)
	click(t, h, "Close the app")
	onPress(t, e, `; close()`)
	click(t, h, "Press it now")
	has(t, h, "It's done", "closes it")
	h.Press("esc", "esc")
	if e.side != nil {
		t.Fatal("Esc does not close the panel")
	}
	for range 7 {
		h.Press("ctrl+z")
	}
	if string(e.Source()) != was {
		t.Fatalf("undo gives\n%s", e.Source())
	}
}

func TestCounterOfAButton(t *testing.T) {
	e, h := pressHost(t)
	click(t, h, "Make a new counter")
	onPress(t, e, `on-press="set('state.count', state.count + 1)"`)
	onPress(t, e, `<stat label="" value="{state.count}" role="warning"/>`)
	has(t, h, "From a button")
	click(t, h, "Press it now")
	has(t, h, "+1")
	h.Press("esc")

	x, y := at(t, h, "Money in")
	tap(h, x, y+2)
	onPress(t, e, `value="${state.money_in}"`)
	onPress(t, e, `on-press="set('state.money_in', state.money_in + 1)"`)
	h.Press("esc")

	x, y = at(t, h, "Money in")
	tap(h, x, y)
	h.Press("delete")
	valid(t, e.Source())
	if src := string(e.Source()); strings.Contains(src, "on-press") || strings.Contains(src, "money_in") {
		t.Fatalf("the button still adds to a part that is gone:\n%s", src)
	}
}

func TestSmallPress(t *testing.T) {
	_, h := pressHost(t)
	click(t, h, "9 am")
	for _, s := range [][2]int{{80, 24}, {60, 20}, {40, 12}, {200, 60}} {
		h.Resize(s[0], s[1])
		if s[0] >= 80 {
			has(t, h, "this hour", "Press it", "and then")
		}
	}
}
