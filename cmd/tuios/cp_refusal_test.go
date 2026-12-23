package main

import (
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestARefusedCopyNamesTheCommandsThatWork: the hint of the daemon reaches the
// person who reads the output of tuios cp.
func TestARefusedCopyNamesTheCommandsThatWork(t *testing.T) {
	const ask, set = "tuios request-access files --reason '<why you need it>'", "tuios set-pane-grants -s work -w f99c589a --grants <names>"
	err := &session.VerbCallError{Code: session.ErrVerbForbidden, Message: "transfer-start is refused for this pane", Hint: &session.VerbHint{Command: ask, Detail: "The person can also run " + set}}
	got := explainCopyStart(cpPath{arg: "a"}, cpPath{arg: "b"}, err).Error()
	for _, want := range []string{"Fix: run: " + ask, set} {
		if !strings.Contains(got, want) {
			t.Errorf("the refusal does not say %q:\n%s", want, got)
		}
	}
	err.Hint = nil
	if got := explainCopyStart(cpPath{arg: "a"}, cpPath{arg: "b"}, err).Error(); !strings.Contains(got, "Fix: this is the decision of the person") {
		t.Errorf("a refusal without a hint says nothing to do: %s", got)
	}
}
