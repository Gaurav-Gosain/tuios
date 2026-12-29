package app

import "testing"

func TestGoToDeleteRequiresVisibleQuestionAndYes(t *testing.T) {
	m := hostsOS(t, false)
	m.OpenGotoPickerWith("#host:build")
	gotoPickerKeys(m, "ctrl+d")
	m.renderGotoPicker()
	if !m.gotoPicker.killShown || m.gotoPicker.killing.session != "api" {
		t.Fatal("The picker did not show the question for api.")
	}
	gotoPickerKeys(m, "enter")
	if m.gotoPicker.killing.session != "api" {
		t.Fatal("Enter confirmed the deletion.")
	}
	m.Height, m.EffectiveHeight = 8, 8
	m.renderGotoPicker()
	if m.gotoPicker.killShown {
		t.Fatal("The picker still accepts confirmation after hiding the question.")
	}
	before := len(m.LogMessages)
	gotoPickerKeys(m, "y")
	if m.gotoPicker.killing.node.ID != "" || len(m.LogMessages) <= before {
		t.Fatal("The picker did not cancel the hidden request and warn the user.")
	}
}
