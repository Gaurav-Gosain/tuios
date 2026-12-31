package app

import "testing"

func TestStandalonePreviewKeepsKeysAfterOldReply(t *testing.T) {
	m := &OS{}
	if m.OpenQuickLookPath("one.txt", 0, false) == nil {
		t.Fatal("The first read did not start.")
	}
	first := m.quickLook.target
	m.CloseQuickLook()
	m.OpenQuickLookPath("two.txt", 0, false)
	second := m.quickLook.target
	if m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: first, kind: "text"}}) == nil {
		t.Fatal("The second read did not start.")
	}
	m.applyQuickLook(quickLookMsg{res: &quickLookResult{target: second, kind: "text"}})
	if !m.QuickLookInside() || m.quickLook.res == nil || m.quickLook.res.target != second {
		t.Fatal("The second preview lost keyboard input.")
	}
}
