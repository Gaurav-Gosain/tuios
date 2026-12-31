package composer

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

func testStyles() Styles {
	return Styles{
		Field:    lipgloss.Color("#1e1e2e"),
		Text:     lipgloss.Color("#cdd6f4"),
		Muted:    lipgloss.Color("#a6adc8"),
		Dim:      lipgloss.Color("#7f849c"),
		Key:      lipgloss.Color("#b4befe"),
		Accent:   lipgloss.Color("#89b4fa"),
		Warning:  lipgloss.Color("#f9e2af"),
		Selected: lipgloss.Color("#45475a"),
		Sigil:    "›",
	}
}

var testSurface = lipgloss.Color("#181825")

func key(s string) tea.KeyPressMsg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "delete":
		return tea.KeyPressMsg{Code: tea.KeyDelete}
	case "left":
		return tea.KeyPressMsg{Code: tea.KeyLeft}
	case "right":
		return tea.KeyPressMsg{Code: tea.KeyRight}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "home":
		return tea.KeyPressMsg{Code: tea.KeyHome}
	case "end":
		return tea.KeyPressMsg{Code: tea.KeyEnd}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "alt+left":
		return tea.KeyPressMsg{Code: tea.KeyLeft, Mod: tea.ModAlt}
	case "alt+z":
		return tea.KeyPressMsg{Code: 'z', Mod: tea.ModAlt}
	case "shift+enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift}
	}
	if c, ok := strings.CutPrefix(s, "ctrl+"); ok {
		return tea.KeyPressMsg{Code: rune(c[0]), Mod: tea.ModCtrl}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func typeText(m *Model, s string) {
	for _, r := range s {
		if r == ' ' {
			m.Update(key("space"), false)
			continue
		}
		m.Update(key(string(r)), false)
	}
}

func press(m *Model, keys ...string) {
	for _, k := range keys {
		m.Update(key(k), false)
	}
}

func lines(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "line %02d of the paste\n", i)
	}
	return b.String()
}

func TestPasteBlockIsOneUnit(t *testing.T) {
	m := New(Options{})
	typeText(m, "see")
	press(m, "space")
	paste := lines(42)
	m.Paste(paste, false)
	typeText(m, " ok")
	if got := m.Blocks(); got != 1 {
		t.Fatalf("a 42 line paste made %d blocks, want 1", got)
	}
	if m.cells[4].block.label != "[Pasted text #1 · 42 lines]" {
		t.Fatalf("label = %q", m.cells[4].block.label)
	}

	press(m, "left", "left", "left", "left")
	if m.cur != 4 {
		t.Fatalf("one left over the block left the cursor at %d, want 4", m.cur)
	}
	press(m, "delete")
	if m.Text() != "see  ok" {
		t.Fatalf("delete before the block left %q", m.Text())
	}
	press(m, "ctrl+z")
	if m.Text() != "see "+paste+" ok" {
		t.Fatalf("undo did not bring the block back whole: %q", m.Text())
	}

	press(m, "right")
	press(m, "ctrl+w")
	if m.Text() != "see  ok" {
		t.Fatalf("ctrl+w after the block left %q", m.Text())
	}
	press(m, "ctrl+z")

	press(m, "backspace")
	if m.Text() != "see  ok" || m.Blocks() != 0 {
		t.Fatalf("backspace after the block left %q", m.Text())
	}
}

func TestShortPasteKeepsLineBreaks(t *testing.T) {
	m := New(Options{})
	m.Paste("a\r\nb\rc\x1b[201~d", false)
	if got := m.Text(); got != "a\nb\nc[201~d" {
		t.Fatalf("short paste = %q, want line breaks kept and ESC gone", got)
	}
	if m.Blocks() != 0 {
		t.Fatal("a 3 line paste became a block")
	}
	m.Clear()
	long := strings.Repeat("x", 801)
	m.Paste(long, false)
	if m.Blocks() != 1 || m.cells[0].block.label != "[Pasted text #1 · 801 chars]" {
		t.Fatalf("an 801 character line: blocks %d", m.Blocks())
	}
}

func TestBlockNumbers(t *testing.T) {
	m := New(Options{})
	m.Paste(lines(5), false)
	m.Paste(lines(6), false)
	m.Paste(lines(7), false)
	press(m, "backspace")
	m.Paste(lines(8), false)
	if n := m.cells[2].block.n; n != 3 {
		t.Fatalf("after removing the last block a new one is #%d, want 3", n)
	}
	m.cur = 1
	press(m, "backspace")
	m.cur = len(m.cells)
	m.Paste(lines(9), false)
	if n := m.cells[len(m.cells)-1].block.n; n != 4 {
		t.Fatalf("a new block is #%d, want 4", n)
	}
}

func TestUndoRedo(t *testing.T) {
	m := New(Options{})
	typeText(m, "hello world")
	press(m, "ctrl+z")
	if got := m.Text(); got != "hello" {
		t.Fatalf("one undo = %q, want the last word gone", got)
	}
	press(m, "alt+z")
	if got := m.Text(); got != "hello world" {
		t.Fatalf("redo = %q", got)
	}
	m.Paste(lines(10), false)
	press(m, "backspace")
	if m.Blocks() != 0 || m.Text() != "hello world" {
		t.Fatalf("remove: blocks %d text %q", m.Blocks(), m.Text())
	}
	press(m, "ctrl+z")
	if m.Blocks() != 1 || m.Text() != "hello world"+lines(10) {
		t.Fatal("undo of a remove did not bring the block back with its text")
	}
	press(m, "ctrl+z")
	if m.Text() != "hello world" {
		t.Fatalf("undo of the paste = %q", m.Text())
	}
	press(m, "alt+z", "alt+z")
	if m.Text() != "hello world" || m.Blocks() != 0 {
		t.Fatalf("two redos = %q blocks %d", m.Text(), m.Blocks())
	}
	press(m, "ctrl+z")
	typeText(m, "x")
	if m.Redo() {
		t.Fatal("redo after a new edit did something")
	}
	for range undoSteps + 50 {
		press(m, "ctrl+j")
	}
	if len(m.undo) > undoSteps {
		t.Fatalf("undo holds %d steps, bound %d", len(m.undo), undoSteps)
	}
}

func TestNewLineKeys(t *testing.T) {
	m := New(Options{})
	typeText(m, "a")
	press(m, "ctrl+j")
	typeText(m, "b")
	press(m, "shift+enter")
	typeText(m, `c\`)
	if ev := m.Update(key("enter"), false); ev != EventNone {
		t.Fatalf("enter after a backslash = %v, want a new line", ev)
	}
	typeText(m, "d")
	if got := m.Text(); got != "a\nb\nc\nd" {
		t.Fatalf("text = %q", got)
	}
	if ev := m.Update(key("enter"), false); ev != EventSend {
		t.Fatalf("enter = %v, want send", ev)
	}
}

func TestWrapWithWideCharacters(t *testing.T) {
	m := New(Options{})
	typeText(m, "日本語版")
	rows := m.rows(7)
	if len(rows) != 2 || rows[0].end != 3 {
		t.Fatalf("rows at width 7 = %+v, want 3 wide characters then 1", rows)
	}
	if r := rowOf(rows, m.cur); r != 1 || m.colOf(rows[r], m.cur, 7) != 2 {
		t.Fatalf("cursor row %d", r)
	}
	m.width = 7
	press(m, "up")
	if m.cur != 1 {
		t.Fatalf("up from column 2 put the cursor at %d, want 1", m.cur)
	}
	m.Clear()
	typeText(m, "ab cd ")
	m.Update(tea.KeyPressMsg{Code: '👩', Text: "👩"}, false)
	m.Update(tea.KeyPressMsg{Code: 0x200d, Text: "\u200d"}, false)
	m.Update(tea.KeyPressMsg{Code: '💻', Text: "💻"}, false)
	typeText(m, " ef")
	rows = m.rows(6)
	got := []string{}
	for _, r := range rows {
		var b strings.Builder
		for _, c := range m.cells[r.start:r.end] {
			b.WriteString(c.s)
		}
		got = append(got, b.String())
	}
	if strings.Join(got, "|") != "ab cd |👩\u200d💻 ef" {
		t.Fatalf("rows = %q", got)
	}
}

func TestSubmitExpandsBlocksInPlace(t *testing.T) {
	m := New(Options{})
	paste := lines(42)
	typeText(m, "before ")
	m.Paste(paste, false)
	typeText(m, " [Pasted text #1 · 42 lines]")
	text, ok := m.Submit()
	if !ok {
		t.Fatal("submit refused a clean draft")
	}
	want := "before " + paste + " [Pasted text #1 · 42 lines]"
	if text != want {
		t.Fatalf("message = %q, want %q", text, want)
	}
	if strings.Count(text, "\n") != 42 {
		t.Fatalf("message has %d line breaks, want 42", strings.Count(text, "\n"))
	}
}

func TestSubmitStopsOnInvisibleCharacters(t *testing.T) {
	m := New(Options{})
	typeText(m, "run it")
	m.Paste("x\u200b\u202ey"+strings.Repeat("\n", 5)+"\U000E0041", false)
	if _, ok := m.Submit(); ok {
		t.Fatal("submit sent a draft with invisible characters")
	}
	if !strings.Contains(m.Notice(), "Removed 3 invisible characters") {
		t.Fatalf("notice = %q", m.Notice())
	}
	text, ok := m.Submit()
	if !ok || text != "run itxy"+strings.Repeat("\n", 5) {
		t.Fatalf("second submit = %q %v", text, ok)
	}
	m.Clear()
	typeText(m, "👩\u200d💻")
	if text, ok := m.Submit(); !ok || text != "👩\u200d💻" {
		t.Fatalf("emoji = %q %v", text, ok)
	}
}

func TestRemoteKeysMarkTheDraft(t *testing.T) {
	m := New(Options{})
	m.Update(key("a"), true)
	if !m.Automated() {
		t.Fatal("a key from send-keys did not mark the draft")
	}
	m = New(Options{})
	m.Paste("x", true)
	if !m.Automated() {
		t.Fatal("a paste from send-keys did not mark the draft")
	}
}

// A one-row single-line editor scrolls its row sideways: a word wider than
// the row shows the text next to the cursor, never the last wrapped piece
// of it under a scroll mark. Home, end, up and down go to the ends of the
// line, and a click lands on the character drawn under it. A single-line
// editor of more rows still wraps.
func TestOneRowSingleLineScrollsSideways(t *testing.T) {
	const width = 20
	textW := width - gutter - 1
	path := "/tmp/" + strings.Repeat("abcdefghij", 4) + "/001/other"
	m := New(Options{SingleLine: true, MaxRows: 1})
	m.SetText(path)
	shown := func() string {
		out := m.Render(width, testStyles(), testSurface)
		if len(out) != 1 {
			t.Fatalf("a one-row editor drew %d lines, want 1", len(out))
		}
		return ansi.Strip(out[0])
	}
	if got, want := shown(), "› "+path[len(path)-(textW-1):]+"  "; got != want {
		t.Fatalf("cursor at the end draws %q, want %q", got, want)
	}
	if c, _ := m.Caret(); c.Col != gutter+textW-1 {
		t.Fatalf("cursor at the end has its caret at column %d, want %d", c.Col, gutter+textW-1)
	}
	press(m, "home")
	if got, want := shown(), "› "+path[:textW]+" "; m.cur != 0 || got != want {
		t.Fatalf("home puts the cursor at %d and draws %q, want 0 and %q", m.cur, got, want)
	}
	press(m, "down")
	if m.cur != len(path) {
		t.Fatalf("down puts the cursor at %d, want the end %d", m.cur, len(path))
	}
	press(m, "up")
	if m.cur != 0 {
		t.Fatalf("up puts the cursor at %d, want 0", m.cur)
	}
	press(m, "end")
	if m.cur != len(path) {
		t.Fatalf("end puts the cursor at %d, want the end %d", m.cur, len(path))
	}
	shown()
	m.Click(0, gutter+3, 1, false)
	if want := len(path) - (textW - 1) + 3; m.cur != want {
		t.Fatalf("a click on the fourth character drawn puts the cursor at %d, want %d", m.cur, want)
	}

	wrapped := New(Options{SingleLine: true, MaxRows: 3})
	wrapped.SetText(path)
	if out := wrapped.Render(width, testStyles(), testSurface); len(out) != 3 {
		t.Fatalf("a three-row single-line editor drew %d lines, want the path wrapped on 3", len(out))
	}
}

func TestSendNowKey(t *testing.T) {
	for _, enabled := range []bool{true, false} {
		m := New(Options{SendNow: enabled})
		typeText(m, "reply")
		want := EventNone
		if enabled {
			want = EventSendNow
		}
		if got := m.Update(key("ctrl+s"), false); got != want {
			t.Fatalf("SendNow=%v: ctrl+s gave %v", enabled, got)
		}
		if got := m.Update(key("enter"), false); got != EventSend {
			t.Fatalf("enter gave %v", got)
		}
	}
}
