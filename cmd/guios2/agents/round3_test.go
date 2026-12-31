package agents

import (
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestUnknownChoicesShowsAnswerInPaneButton(t *testing.T) {
	c := New("arch-btw", nil)
	opened := ""
	c.OnOpenPane = func(r Row) { opened = r.Session + ":" + r.Window }
	c.Rows.Set([]Row{{
		Key:     "local:Rillmap:w5",
		Session: "Rillmap",
		Window:  "w5",
		Name:    "Codex in work",
		Harness: "codex",
		Group:   appui.GroupNeeds,
		State:   dc.AgentNeedsInput,
		Preview: "Ship the tile cache patch to staging?",
		Item:    &dc.AttentionItem{ID: "a1", Kind: dc.AttentionApproval, Session: "Rillmap", Window: "w5", Summary: "Ship the tile cache patch to staging?"},
	}})
	c.Selected.Set("local:Rillmap:w5")

	tt := ui.NewTester(func() {
		theme.Apply()
		c.View()
	}, 1100, 720)
	t.Cleanup(tt.Close)
	tt.Frame()

	if !tt.HasText("Answer in the pane") {
		t.Fatalf("expected Answer in the pane button when choices are unknown, texts=%q", tt.Texts())
	}
	if err := tt.Click("Answer in the pane"); err != nil {
		t.Fatalf("click Answer in the pane: %v", err)
	}
	tt.Frame()
	if opened != "Rillmap:w5" {
		t.Fatalf("OnOpenPane = %q, want Rillmap:w5", opened)
	}
}

func TestBoardTopBarShowsBoardBreadcrumb(t *testing.T) {
	st := store.New(nil)
	c := New("arch-btw", nil)
	c.ViewMode.Set("board")

	tt := ui.NewTester(func() {
		theme.Apply()
		c.TopBar(st)
	}, 1000, 80)
	t.Cleanup(tt.Close)
	tt.Frame()

	if !tt.HasText("Board") {
		t.Fatalf("expected Board in top bar breadcrumb, texts=%q", tt.Texts())
	}
	if tt.HasText("Agents") {
		t.Fatalf("top bar breadcrumb still shows Agents on board view: %q", tt.Texts())
	}
}
