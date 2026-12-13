package dockengine

import (
	"testing"
	"time"
)

// TestDockEngineOwnsItsComponents reads the caller's components while the
// engine runs them. The guios sidebars copy each component to draw its cell,
// so the engine must keep its run state in its own copies.
func TestDockEngineOwnsItsComponents(t *testing.T) {
	comps := []*Component{{Name: "custom/owned", Command: "echo owned"}}
	engine := New(comps, nil)
	t.Cleanup(engine.Stop)
	engine.Start()

	deadline := time.After(5 * time.Second)
	for {
		for _, c := range comps {
			copied := *c
			_ = copied
		}
		select {
		case u := <-engine.Updates():
			engine.ApplyUpdate(u)
			if got := engine.Text("custom/owned"); got != "owned" {
				t.Fatalf("cell text %q, want %q", got, "owned")
			}
			return
		case <-deadline:
			t.Fatal("the component never reported")
		default:
		}
	}
}
