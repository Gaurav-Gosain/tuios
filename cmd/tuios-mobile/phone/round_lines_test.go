package phone_test

import "testing"

func TestLandscapeCaret(t *testing.T) {
	p := smallPages[1]
	for _, scale := range []float32{1, 1.3, 2} {
		r := openBilling(t, p.device, scale)
		r.write(talkField, "Keep the old name as an alias. Include a note in the changelog.")
		r.SetInsets(p.top, p.right, p.keyboard, p.left)
		r.settle()
		b := r.box(talkField)
		caret, ok := r.TextCaret()
		t.Logf("Scale %v, bounds %v, caret %v", scale, b, caret)
		if !ok || caret.Y < b.Y-1 || caret.Y+caret.H > b.Y+b.H+1 {
			t.Errorf("The last line is cut at %v", scale)
		}
	}
}
