package phone_test

import "testing"

func TestCompactControls(t *testing.T) {
	r := openBilling(t, smallPages[0].device, 2)
	r.tap(talkField)
	r.Type("Please check.")
	r.settle()
	var end float32
	for _, name := range []string{plusName, "Add photos", "Speak", "Stop", "Send"} {
		b := r.box(name)
		if b.X < end+8 || b.W < 44 || b.H < 44 || b.X+b.W > 360 {
			t.Errorf("%s at %v after %g", name, b, end)
		}
		end = b.X + b.W
	}
}
