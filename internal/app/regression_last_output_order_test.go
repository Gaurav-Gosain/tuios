package app

import "testing"

func TestLateCommandOutputCannotReplaceANewerCopy(t *testing.T) {
	m := inboxOS(t, zeroSettle())
	m.CancelPendingCopy()
	old := lastOutputMsg{seq: m.selectionSeq, text: "first"}
	m.CopyToClipboard("second")
	if cmd := m.applyLastOutput(old); cmd != nil {
		t.Fatal("A late reply queued a clipboard write.")
	}
	if cmd := m.applyLastOutput(lastOutputMsg{seq: m.selectionSeq, text: "third"}); cmd == nil {
		t.Fatal("The current reply did not queue a copy.")
	}
}
