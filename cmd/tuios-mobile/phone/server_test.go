package phone_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

func serverPhone(t *testing.T) *rig {
	t.Helper()
	r := openSet(t, anIPhone, phone.Hooks{}, onlyTerminals(), plainPanes, func(b *phonetest.Backend) { b.Keyboard = true; b.Screen = "server $ " })
	r.pressStart("web,")
	r.until("terminal", func() bool { return r.onScreen("Terminal build") })
	r.settle()
	return r
}

// TestReviewPaste checks that the user can cancel a paste and that confirmation uses the original pane and text.
func TestReviewPaste(t *testing.T) {
	r := serverPhone(t)
	p := r.b.Pane("w1")
	paste := func(text string) {
		r.SetClipboard(text)
		r.Key(ui.Ctrl|ui.Shift, ui.KeyV)
		r.settle()
		if p.Got() != "" {
			t.Fatalf("sent before confirmation: %q", p.Got())
		}
		r.sees("Paste this text?")
	}
	paste("date\r")
	r.tap("Cancel")
	paste("pwd\nwhoami\n")
	r.b.LosePanes(phone.Offline)
	r.settle()
	r.tap("Paste")
	if p.Got() != "" {
		t.Fatalf("sent after disconnect: %q", p.Got())
	}
	r.b.LosePanes("")
	r.settle()
	_, _ = p.Term().Write([]byte("\x1b[?2004h"))
	const script = "pwd\r\nwhoami\n"
	paste(script)
	r.SetClipboard("other")
	r.tap("Paste")
	if got := p.Got(); got != "\x1b[200~"+script+"\x1b[201~" {
		t.Fatalf("bracketed paste %q", got)
	}
}

// TestServerHistory checks a hardware keyboard and copying a search result from long output.
func TestServerHistory(t *testing.T) {
	r := serverPhone(t)
	p := r.b.Pane("w1")
	term := p.Term()
	_, _ = term.Write([]byte("build 9172 failed\r\n" + strings.Repeat("task done\r\n", 1500) + "$ "))
	r.b.LosePanes("")
	r.settle()
	r.Key(ui.Shift, ui.KeyPageUp)
	r.settle()
	if term.Offset() == 0 || p.Got() != "" {
		t.Errorf("Page up: offset %d, sent %q", term.Offset(), p.Got())
	}
	back := term.Offset()
	r.Key(ui.Shift, ui.KeyPageDown)
	r.settle()
	if term.Offset() >= back || p.Got() != "" {
		t.Errorf("Page down: offset %d, sent %q", term.Offset(), p.Got())
	}
	r.Key(ui.Shift, ui.KeyPageUp)
	r.Key(ui.Shift, ui.KeyEnd)
	r.settle()
	if term.Offset() != 0 {
		t.Errorf("End: offset %d", term.Offset())
	}
	r.Key(ui.Ctrl|ui.Shift, ui.KeyF)
	r.settle()
	if !r.named("Close the search") {
		t.Fatalf("search did not open, sent %q", p.Got())
	}
	r.Type("9172")
	r.settle()
	r.tap("Previous match")
	if term.SelectedText() != "9172" || term.Offset() == 0 {
		t.Fatalf("match %q, offset %d", term.SelectedText(), term.Offset())
	}
	r.tap("Copy match")
	if r.Clipboard() != "9172" || p.Got() != "" {
		t.Fatalf("copied %q, sent %q", r.Clipboard(), p.Got())
	}
	r.tap("Close the search")
	r.tap("Go to the end")
	if term.Offset() != 0 {
		t.Fatal("did not return to the prompt")
	}
}

// TestServerHour walks a simulated hour on a phone using terminal output and mode changes.
func TestServerHour(t *testing.T) {
	r := serverPhone(t)
	p := r.b.Pane("w1")
	term := p.Term()
	start := r.Now()
	at := func(minutes int) { r.Advance(time.Duration(minutes)*time.Minute - r.Now().Sub(start)) }
	write := func(data string) { _, _ = term.Write([]byte(data)); r.b.LosePanes(""); r.settle() }
	at(4)
	r.b.LosePanes("Connection lost.")
	r.settle()
	r.sees("Connection lost.")
	at(6)
	r.b.LosePanes("")
	r.settle()
	r.hides("Connection lost.")
	at(10)
	write(strings.Repeat("server ready\r\n", 2500) + "$ ")
	r.Scroll(ui.Point{X: 150, Y: 330}, 0, -900)
	r.settle()
	if term.Offset() == 0 {
		t.Fatal("no scrollback")
	}
	term.SelectWord(term.PointAt(1, 5))
	r.b.LosePanes("")
	r.settle()
	r.tap("Copy")
	if r.Clipboard() != "server" || term.Offset() == 0 {
		t.Fatalf("copied %q at %d", r.Clipboard(), term.Offset())
	}
	r.tap("Go to the end")
	at(20)
	before, _ := term.Size()
	r.Resize(852, 393)
	r.SetInsets(0, 59, 21, 59)
	r.settle()
	after, _ := term.Size()
	t.Logf("portrait %d columns, landscape %d", before, after)
	if cols, _ := term.Size(); cols <= before {
		t.Errorf("rotation: %d to %d columns", before, cols)
	}
	r.Resize(anIPhone.w, anIPhone.h)
	r.SetInsets(anIPhone.top, 0, anIPhone.bottom, 0)
	r.until("portrait width", func() bool { cols, _ := term.Size(); return cols == before })
	r.settle()
	if cols, _ := term.Size(); cols != before {
		t.Errorf("portrait: %d to %d columns", before, cols)
	}
	at(30)
	write("\x1b[?1049h\x1b[?1h\x1b[?2004hvim\r\n~")
	r.Key(ui.Ctrl, ui.KeyF)
	r.Key(0, ui.KeyEscape)
	if !strings.HasSuffix(p.Got(), "\x06\x1b") {
		t.Errorf("vim received %q", p.Got())
	}
	r.Key(ui.Shift, ui.KeyPageUp)
	if !strings.HasSuffix(p.Got(), "\x1b[5;2~") {
		t.Errorf("vim did not receive Shift+Page Up: %q", p.Got())
	}
	at(40)
	write("\x1b[?1l\x1b[?2004l\x1b[Hless")
	r.Scroll(ui.Point{X: 150, Y: 330}, 0, 36)
	if !strings.HasSuffix(p.Got(), "\x1b[B\x1b[B") {
		t.Errorf("less received %q", p.Got())
	}
	at(50)
	write("\x1b[?1000h\x1b[?1006h\x1b[Hhtop")
	mark := len(p.Got())
	r.Scroll(ui.Point{X: 150, Y: 330}, 0, -36)
	if !strings.Contains(p.Got()[mark:], "\x1b[<64;") {
		t.Errorf("htop received %q", p.Got()[mark:])
	}
	r.Key(0, ui.KeyF10)
	if !strings.HasSuffix(p.Got(), "\x1b[21~") {
		t.Errorf("htop did not receive F10: %q", p.Got())
	}
	write("\x1b[?1000l\x1b[?1006l\x1b[?1049l")
	at(60)
	r.noAgents()
	if term.WheelMode().Alternate || term.WantsMouse() {
		t.Fatal("mouse or alternate screen still active")
	}
}
