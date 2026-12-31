package main

import "testing"

func TestWaitAnyKeepsExplicitTargets(t *testing.T) {
	for _, flags := range [][]string{
		{"--any-session", "-w", "api"},
		{"--select", "name:api", "-s", "work"},
	} {
		cmd := newWaitForCommand()
		if err := cmd.ParseFlags(append(flags, "--until", "done")); err != nil {
			t.Fatal(err)
		}
		if _, err := waitChoices(cmd, []string{"agent-state", "file", "ready"}); err == nil {
			t.Errorf("The wait ignores a target in %q.", flags)
		}
		got, err := waitChoices(cmd, []string{"agent-state", "window-exit"})
		if err != nil {
			t.Fatal(err)
		}
		if got[0].params["session"] != nil || got[0].params["window"] != nil ||
			(flags[0] == "--select" && got[1].params["session"] != "work") ||
			(flags[0] == "--any-session" && got[1].params["window"] != "api") {
			t.Errorf("Unexpected targets for %q. Got %v.", flags, got)
		}
	}
}
