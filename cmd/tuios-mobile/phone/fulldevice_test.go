package phone

import (
	"errors"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// TestAFullDeviceStopsNoMessage: a message that the device cannot save does not
// stay in Sending. It says why it waits, and goes when there is room again.
func TestAFullDeviceStopsNoMessage(t *testing.T) {
	r := newSendRig(t, func(dc.QueuedPrompt) (string, error) { return "q1", nil })
	r.add("unique")
	keep := r.a.out.keep
	full := func([]byte) error { return errors.New("full") }
	r.a.out.keep = full
	r.a.step()
	if u := r.a.out.all()[0]; u.State != sendWaits || r.a.unsentWhy(u, true) != noRoom {
		t.Fatalf("%s: %s", u.State, r.a.unsentWhy(u, true))
	}
	r.a.out.keep = keep
	r.now = r.now.Add(sendAgain + time.Second)
	r.until("the message goes", func() bool { return len(r.a.out.all()) == 0 })

	id := r.add("two")
	if err := r.a.out.change(id, func(u *Unsent) { u.State = sendGoing }); err != nil {
		t.Fatal(err)
	}
	r.a.out.keep = full
	r.a.sendDone(r.a.out.all()[0], false, false, "", dc.ErrOtherDaemon)
	if r.state(id) != sendAsks {
		t.Errorf("after the call the message is %q", r.state(id))
	}
}

// TestAFullDeviceKeepsTheAttachment: the last picture of a draft stays when the
// device cannot save that it is gone.
func TestAFullDeviceKeepsTheAttachment(t *testing.T) {
	a := newSendRig(t, nil).a
	u := Unsent{ID: "one", State: sendDraft, Images: [][]byte{{1}}}
	if err := a.out.add(u); err != nil {
		t.Fatal(err)
	}
	a.out.keep = func([]byte) error { return errors.New("full") }
	u.Images = nil
	if a.storeDraft(&u) == nil || len(a.out.records()) != 1 {
		t.Fatal("the picture is gone")
	}
}
