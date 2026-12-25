package main

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/envvars"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
)

// TestAccessAnswerNeedsATerminalOutsideEveryPane: the command stops before it
// talks to the daemon when it runs in a pane or with no terminal.
//
// Negative control: without the inPane check, the pane gets the words about
// the terminal.
func TestAccessAnswerNeedsATerminalOutsideEveryPane(t *testing.T) {
	for _, name := range []string{envvars.PaneID, envvars.WindowID} {
		t.Setenv(envvars.PaneID, "")
		t.Setenv(envvars.WindowID, "")
		t.Setenv(name, "7f3c")
		if err := runAccessAnswer("once", "alpha"); err == nil || !strings.Contains(err.Error(), "a pane cannot answer") {
			t.Errorf("with %s set the command says %v", name, err)
		}
	}
	t.Setenv(envvars.PaneID, "")
	t.Setenv(envvars.WindowID, "")
	if err := runAccessAnswer("once", "alpha"); err == nil || !strings.Contains(err.Error(), "needs a terminal") {
		t.Errorf("with no terminal the command says %v", err)
	}
}

// TestTheAccessQuestionTakesOnlyItsKeys: no key counts until the question was
// on the screen for a moment. Then y is Yes, n is No, and esc or the end of
// the time answers nothing.
func TestTheAccessQuestionTakesOnlyItsKeys(t *testing.T) {
	key := func(s string) tea.Msg {
		if s == "esc" {
			return tea.KeyPressMsg{Code: tea.KeyEscape}
		}
		if s == "enter" {
			return tea.KeyPressMsg{Code: tea.KeyEnter}
		}
		return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
	}
	for _, c := range []struct {
		msgs   []tea.Msg
		answer string
		ends   bool
	}{
		{[]tea.Msg{key("y")}, "", false},
		{[]tea.Msg{accessReadyMsg{}, key("enter")}, "", false},
		{[]tea.Msg{accessReadyMsg{}, tea.PasteMsg{Content: "y"}}, "", false},
		{[]tea.Msg{accessReadyMsg{}, key("y")}, "Yes", true},
		{[]tea.Msg{accessReadyMsg{}, key("n")}, "No", true},
		{[]tea.Msg{accessReadyMsg{}, key("esc")}, "", true},
		{[]tea.Msg{accessReadyMsg{}, accessOverMsg{}}, "", true},
	} {
		m := &accessAskModel{here: "alpha", pal: theme.UI(), width: 80, height: 24}
		var cmd tea.Cmd
		for _, msg := range c.msgs {
			_, cmd = m.Update(msg)
		}
		if m.answer != c.answer || (cmd != nil) != c.ends {
			t.Errorf("%v answers %q and ends %v, want %q and %v", c.msgs, m.answer, cmd != nil, c.answer, c.ends)
		}
	}
}

// TestTheAccessQuestionNamesBothMachines: the question names the machine that
// asks and the one that is asked, says that a name was not checked, and shows
// no control character of a name.
func TestTheAccessQuestionNamesBothMachines(t *testing.T) {
	m := &accessAskModel{q: accessQuestion{Machine: "lap\x1b[2Jtop", Listed: "macbook"}, here: "alpha", pal: theme.UI(), width: 80, height: 24}
	text := func() string {
		return strings.Join(strings.Fields(strings.ReplaceAll(ansi.Strip(m.View().Content), "│", " ")), " ")
	}
	if strings.Contains(m.View().Content, "\x1b[2J") {
		t.Error("the name of a machine reaches the terminal with its control characters")
	}
	m.q.Machine = "laptop"
	for _, want := range []string{
		"This question is from alpha.", "Let laptop answer agents on alpha?",
		"You and the agents on laptop can then approve commands on alpha.",
		"It says that it is your machine macbook. Check that you pressed the answer on macbook.",
		"Say Yes only if you just pressed an answer on laptop.",
	} {
		if !strings.Contains(text(), want) {
			t.Errorf("the question does not say %q:\n%s", want, text())
		}
	}
	m.q.Listed, m.q.Pinned = "", true
	if got := text(); strings.Contains(got, "It says") || strings.Contains(got, "Say Yes only") {
		t.Errorf("a machine with a checked key and one name shows:\n%s", got)
	}
}
