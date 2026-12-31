package app

import "testing"

func TestQuickLookDetailsFailureKeepsOtherViewsReachable(t *testing.T) {
	m := &OS{}
	q := &m.quickLook
	q.open = true
	q.res = &quickLookResult{kind: "text", previewers: []string{"plain"}}
	q.view = quickLookViewRun + "plain"
	m.QuickLookNextView()
	if q.view != quickLookViewMain || m.QuickLookNextView() == nil {
		t.Fatal("Quick Look did not request the file details.")
	}
	m.applyQuickLookDetails(quickLookDetailsMsg{details: &quickLookDetails{failed: "timeout"}})
	if q.status != "timeout" {
		t.Fatal("Quick Look lost the error.")
	}
	if m.QuickLookNextView() != nil || q.view != quickLookViewRun+"plain" {
		t.Fatal("The previewer was unreachable after a timeout.")
	}
	m.QuickLookNextView()
	q.res.previewers = nil
	if m.QuickLookNextView() != nil || q.view != quickLookViewMain || q.status != "timeout" {
		t.Fatal("Quick Look hid the only available view.")
	}
}
