package agents

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	tv "github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"testing"
)

func TestConversationKeepsAnswerInPlace(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	c.Rows.Set([]Row{{Key: "one", Name: "Cache", Group: appui.GroupNeeds, State: dc.AgentNeedsInput, Item: &dc.AttentionItem{ID: "q", Kind: dc.AttentionAsk, Summary: "When should tiles expire?", Options: []string{"Today", "Tomorrow"}}}})
	c.Selected.Set("one")
	tt := ui.NewTester(func() { theme.Apply(); c.View() }, 1100, 720)
	defer tt.Close()
	tt.Frame()
	tt.Advance(AskSettle)
	before, ok := tt.Find("Today")
	if !ok || before.H < 20 || before.Y+before.H > 720 {
		t.Fatal(before, tt.Texts())
	}
	c.SetSeedConversation("one", []appui.Entry{{ID: "1", Role: tv.RoleUser, Kind: tv.KindText, Text: "Check the cache."}})
	tt.Advance(AskSettle)
	after, ok := tt.Find("Today")
	if !ok || before != after || !tt.HasText("Check the cache.") {
		t.Fatal(before, after, tt.Texts())
	}
}

func TestConfirmSentChoice(t *testing.T) {
	if got := answerConfirmation("Cache", "once", 0); got != "Sent “Allow once” to Cache." {
		t.Fatal(got)
	}
	if got := answerConfirmation("Cache", "once", -1); got != "Sent “once” to Cache." {
		t.Fatal(got)
	}
}

func TestReviewRecipientStaysOnMachine(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	c.Rows.Set([]Row{{Key: "other", Session: "Atlas", Host: "lab"}, {Key: "local", Session: "Atlas"}})
	if r, ok := c.FindAgentForSession("", "Atlas"); !ok || r.Key != "local" {
		t.Fatal(r)
	}
	if _, ok := c.FindAgentForSession("office", "Atlas"); ok {
		t.Fatal("wrong machine")
	}
}

func TestEmptyInboxReturnsToPanes(t *testing.T) {
	c := New("Local", nil)
	defer c.Close()
	c.Rows.Set([]Row{{Key: "a", Name: "Cache", Group: appui.GroupWorking}})
	c.Filter.Set("needs")
	back := false
	c.OnBack = func() { back = true }
	tt := ui.NewTester(func() { theme.Apply(); c.View() }, 1100, 720)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("No agents need you. Press Escape to return.") {
		t.Fatal(tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !back {
		t.Fatal("Escape did not leave Inbox")
	}
}
