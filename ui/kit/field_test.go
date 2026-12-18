package kit

import (
	"strings"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/ui/token"
)

func TestCheckShowsMessages(t *testing.T) {
	need := func(s string) string {
		if s == "" {
			return "Type a value."
		}
		return ""
	}
	a := Input{Validate: need, Quiet: true}
	b := Input{Validate: need}
	b.SetValue("ok")
	if Check(&a, &b) {
		t.Fatal("Check passed with an empty required input")
	}
	if a.Message() != "Type a value." || b.Message() != "" {
		t.Fatalf("messages %q %q", a.Message(), b.Message())
	}
	if a.Height() != 1 {
		t.Fatalf("a quiet input uses %d rows, want 1", a.Height())
	}
	a.SetValue("x")
	if !Check(&a, &b) {
		t.Fatal("Check failed with valid inputs")
	}
}

func TestFieldWrapsNotes(t *testing.T) {
	fl := Field{Label: "Name", Error: "Use letters, digits and dashes only, with no spaces."}
	h := fl.Height(24, 1)
	if h < 7 {
		t.Fatalf("a long error in 24 cells uses %d rows, want it wrapped", h)
	}
	f := testFrame(24, h, token.TrueColor)
	fl.Draw(f, cell.Rect{W: 24, H: h}, 1)
	s := screen(f)
	if !strings.Contains(s, "spaces.") || strings.Contains(s, "…") {
		t.Fatalf("the error was cut:\n%s", s)
	}
	fl.Error = ""
	fl.Help = "Shown on the pane and in the rail."
	if got := fl.Height(40, 1); got != 5 {
		t.Fatalf("a short help text uses %d rows, want 5", got)
	}
}
