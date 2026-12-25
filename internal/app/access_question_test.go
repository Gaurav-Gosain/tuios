package app

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func questionScreen(t *testing.T, w, h int) *AccessQuestion {
	t.Helper()
	it := session.AttentionItem{
		Summary: "Let laptop answer agents on alpha?", Options: []string{"No", "Yes"},
		Access: &session.AccessAsk{
			Kind: session.AccessMachine, Access: config.LinkAllowRespond, Machine: "laptop", Listed: "macbook", Wants: "answer agents on alpha",
			Meaning: []string{"You can then do this on alpha:", "- Approve commands."}, Warning: "Say Yes only if you just pressed an answer on that machine.",
		},
	}
	known := cachedCapabilities.Swap(nil)
	defer cachedCapabilities.Store(known)
	q := NewAccessQuestion(config.DefaultConfig(), nil, it, "alpha")
	if cachedCapabilities.Load() != nil {
		t.Error("the question asks the terminal what it can do before it shows, so a key pressed then is lost")
	}
	q.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return q
}

func screenWords(q *AccessQuestion) string {
	return strings.Join(strings.Fields(ansi.Strip(q.View().Content)), " ")
}

// TestTheAccessQuestionTakesOnlyItsKeys: no answer counts until the question
// was on the screen for a moment. Then y is Yes, n is No, and esc or the end of
// the time answers nothing. On a short screen, Yes waits for the last line.
func TestTheAccessQuestionTakesOnlyItsKeys(t *testing.T) {
	key := func(s string) tea.Msg {
		if code := map[string]rune{"esc": tea.KeyEscape, "enter": tea.KeyEnter, "down": tea.KeyDown}[s]; code != 0 {
			return tea.KeyPressMsg{Code: code}
		}
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	for _, c := range []struct {
		height int
		msgs   []tea.Msg
		answer string
		ends   bool
	}{
		{24, []tea.Msg{key("y")}, "", false},
		{24, []tea.Msg{key("n")}, "", false},
		{24, []tea.Msg{accessWait(true), key("enter")}, "", false},
		{24, []tea.Msg{accessWait(true), tea.PasteMsg{Content: "y"}}, "", false},
		{24, []tea.Msg{accessWait(true), key("y")}, "Yes", true},
		{24, []tea.Msg{accessWait(true), key("n")}, "No", true},
		{24, []tea.Msg{accessWait(true), key("esc")}, "", true},
		{24, []tea.Msg{accessWait(true), accessWait(false)}, "", true},
		{10, []tea.Msg{accessWait(true), key("y")}, "", false},
		{10, []tea.Msg{accessWait(true), key("down"), key("down"), key("down"), key("down"), key("down"), key("down"), key("y")}, "Yes", true},
	} {
		q := questionScreen(t, 80, c.height)
		q.View()
		var cmd tea.Cmd
		for _, msg := range c.msgs {
			_, cmd = q.Update(msg)
			q.View()
		}
		if q.Answer != c.answer || (cmd != nil) != c.ends {
			t.Errorf("at %d rows %v answers %q and ends %v, want %q and %v", c.height, c.msgs, q.Answer, cmd != nil, c.answer, c.ends)
		}
	}
}

// TestTheAccessQuestionIsTheAccessDialog: the question of another machine shows
// where it is from, every line that the daemon gave, and the keys.
func TestTheAccessQuestionIsTheAccessDialog(t *testing.T) {
	q := questionScreen(t, 80, 24)
	text := screenWords(q)
	at := 0
	for _, want := range []string{
		"This question is from alpha.", "Let laptop answer agents on alpha?", "Machine laptop (macbook in your list)", "You can then do this on alpha:", "- Approve commands.",
		"Say Yes only if you just pressed an answer on that machine.", "n No", "y Yes", "answer later",
	} {
		i := strings.Index(text[at:], want)
		if i < 0 {
			t.Fatalf("the question does not say %q after the lines before it:\n%s", want, text)
		}
		at += i
	}
	q.m.access.item.Access.Machine = "lap\x1b[2Jtop"
	if strings.Contains(q.View().Content, "\x1b[2J") {
		t.Error("the name of a machine reaches the terminal with its control characters")
	}
}
