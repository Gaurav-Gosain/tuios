package phone_test

import "testing"

func TestCompactRecipient(t *testing.T) {
	r := openBilling(t, smallPages[0].device, 2)
	r.tap(talkField)
	r.Type("Please check.")
	r.settle()
	box, ok := r.Find("To billing-split on devbox")
	if !ok || box.H < 60 || box.Y+box.H > r.box(talkField).Y {
		t.Fatalf("Recipient at %v", box)
	}
}
