package main

import "testing"

func TestAttachPreservesShellArguments(t *testing.T) {
	for _, tc := range []struct{ name, arg string }{
		{"build\u2764\ufe0f", `"$(printf '\142\165\151\154\144\342\235\244\357\270\217')"`},
		{"=ls", "'=ls'"},
		{"%self", "'%self'"},
	} {
		if got := agentAttachCommand("", tc.name); got != "tuios attach "+tc.arg {
			t.Errorf("session %q needs %s, got %s", tc.name, tc.arg, got)
		}
	}
}
