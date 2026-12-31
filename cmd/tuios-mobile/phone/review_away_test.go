package phone

import (
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"testing"
)

func TestReviewWaitsForTheAppToReturn(t *testing.T) {
	r := newSendRig(t, nil)
	a := r.a
	r.b.call = func(string, any) error { return nil }
	st := a.reviewOf(sendTo)
	st.waits = true
	tt := ui.NewTester(func() { a.followReview(st); ui.Text("Review") }, 320, 568)
	defer tt.Close()
	tt.Frame()
	a.SetAway(true)
	a.step()
	tt.Frame()
	a.change(func() { st.waits = false })
	tt.Frame()
	if st.busy {
		(<-a.pending)()
		t.Fatal("Review tried to read changes in the background.")
	}
	a.SetAway(false)
	a.step()
	tt.Frame()
	if !st.busy {
		t.Fatal("Review did not read changes when the app returned.")
	}
	(<-a.pending)()
	if !st.loaded {
		t.Fatal("Review did not show the reply.")
	}
}
