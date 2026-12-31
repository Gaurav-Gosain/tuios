package phone

import "testing"

func TestConfirmedAnswerDoesNotReturnAsADraft(t *testing.T) {
	r := newSendRig(t, nil)
	h := (&keptFiles{}).hooks()
	r.a.Hooks = h
	key := "last-answer"
	d := r.a.draft(key)
	d.Set("Use the shorter name")
	if err := r.a.saveDrafts(); err != nil {
		t.Fatal(err)
	}
	v := &askView{}
	if !r.a.answer(Row{Machine: sendTo.Machine}, v, "answer", "Sent", d, func() error { return nil }) {
		t.Fatal("The app did not send the answer.")
	}
	r.until("confirmation", func() bool { return v.done != "" })
	if got := New(r.b, h, Settings{}).draft(key).Peek(); got != "" {
		t.Errorf("The app restored the confirmed answer %q.", got)
	}
}
