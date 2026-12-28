package daemonclient

import "testing"

// TestExpectGoesOnlyToADaemonThatTakesIt: an older daemon refuses the whole verb
// for a parameter that it does not know.
func TestExpectGoesOnlyToADaemonThatTakesIt(t *testing.T) {
	x := Expect{Harness: "codex", NoQuestion: true}
	params := x.On(map[string]any{"window": "w1"})
	for _, c := range []struct {
		d    *DaemonHandshake
		p    map[string]any
		want bool
	}{
		{nil, params, false},
		{&DaemonHandshake{}, params, false},
		{&DaemonHandshake{Expect: true}, params, true},
		{&DaemonHandshake{Expect: true}, Expect{}.On(map[string]any{"window": "w1"}), false},
	} {
		got := forDaemon(c.d, c.p).(map[string]any)
		if _, has := got["expect"]; has != c.want || got["window"] != "w1" {
			t.Errorf("a daemon with %+v gets %v", c.d, got)
		}
	}
	if _, kept := params["expect"]; !kept {
		t.Error("the parameters of the caller changed")
	}
}

func TestExpectNamesAnotherAgent(t *testing.T) {
	for _, c := range []struct {
		saw, now Expect
		other    bool
	}{
		{Expect{Harness: "codex"}, Expect{Harness: "claude-code"}, true},
		{Expect{Harness: "codex", AgentSessionID: "A"}, Expect{Harness: "codex", AgentSessionID: "B"}, true},
		{Expect{Harness: "codex"}, Expect{Harness: "codex", AgentSessionID: "B"}, false},
		{Expect{Harness: "codex", AgentSessionID: "A"}, Expect{Harness: "codex"}, false},
		{Expect{Harness: "codex"}, Expect{}, false},
	} {
		if got := c.saw.Other(c.now); got != c.other {
			t.Errorf("%+v then %+v: another agent is %v", c.saw, c.now, got)
		}
	}
	err := &VerbCallError{Code: ErrVerbConditionFailed, Hint: &VerbHint{Param: "expect.no_question"}}
	if got := ExpectFailed(err); got != ExpectNoQuestion {
		t.Errorf("the failed condition is %q", got)
	}
}
