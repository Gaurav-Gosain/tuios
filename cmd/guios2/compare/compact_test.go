package compare

import "testing"

func TestFooterKeepsHintsOffButtons(t *testing.T) {
	tt, _, _ := tester(t, fixture(), "retry-2", true)
	defer tt.Close()
	wait(t, tt, "attempts", func() bool { return tt.HasExactText("fan/retry-b") })
	tt.Resize(444, 342)
	tt.Frame()
	b, ok := tt.Find("Read again")
	if !ok || b.X < 0 {
		t.Fatalf("read again: %v", b)
	}
	if hint, shown := tt.Find("step"); shown && hint.W > 0 && hint.X+hint.W > b.X {
		t.Errorf("hint %v overlaps controls %v", hint, b)
	}
}
