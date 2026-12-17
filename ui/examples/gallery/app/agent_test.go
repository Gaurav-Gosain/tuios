package app

import (
	"context"
	"strings"
	"testing"

	"tuios.dev/ui"
	uiagent "tuios.dev/ui/agent"
)

// TestAgentOrdersAFruitBox drives the agent page the way an agent does:
// a snapshot, then steps by ref through the link. The model takes each step
// as clicks and keys, as Bubble Tea would hand them over.
func TestAgentOrdersAFruitBox(t *testing.T) {
	m := New(120, 36)
	in := make(chan ui.Event, 1024)
	link := m.Agent(func(ev ui.Event) { in <- ev })
	for i, name := range PageNames() {
		if name == "agent" {
			m.Show(i, ThemeIndex("dark"), 0)
		}
	}

	type out struct {
		r   uiagent.Result
		err error
	}
	done := make(chan out, 1)
	go func() {
		r, err := link.Act(context.Background(), []uiagent.Step{
			{Ref: "pages", Action: "select", Args: []string{"textarea"}},
			{Ref: "pages", Action: "select", Args: []string{"agent"}},
			{Ref: "mode", Action: "select", Args: []string{"Delivery"}},
			{Ref: "fruit", Action: "select", Args: []string{"Strawberry"}},
			{Ref: "note", Action: "fill", Args: []string{"leave", "it", "at", "the", "door"}},
			{Ref: "size", Action: "select", Args: []string{"Large"}},
			{Ref: "gift", Action: "toggle"},
			{Ref: "order", Action: "press"},
		})
		done <- out{r, err}
	}()
	var res out
	for running := true; running; {
		select {
		case ev := <-in:
			m.Update(ev)
		case res = <-done:
			running = false
		}
	}
	if res.err != nil {
		t.Fatalf("act: %v\n%s", res.err, res.r.Tree.Text())
	}
	text := res.r.Tree.Text()
	for _, want := range []string{
		`tabs pages = "agent"`,
		`tabs mode = "Delivery"`,
		`list fruit = "Strawberry"`,
		`input note "A note for the shop" = "leave it at the door"`,
		`select size = "Large"`,
		`checkbox gift "Gift wrap" (checked)`,
		"Last agent input: click at",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the tree has no %q:\n%s", want, text)
		}
	}
	for i, name := range PageNames() {
		if d, ok := m.demos[i].(*agentDemo); ok && name == "agent" && d.placed != "Ordered a large box of Strawberry." {
			t.Errorf("placed %q", d.placed)
		}
	}
	if len(res.r.Changes) < 6 {
		t.Errorf("changes %+v", res.r.Changes)
	}
}
