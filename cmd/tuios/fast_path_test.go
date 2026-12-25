package main

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/app"
)

func TestFastPathCarriesFlagsAfterCommandRelease(t *testing.T) {
	prevRun, prevAttach, prevFlags := ranCommand, attachCommand, savedCarriedFlags
	prevInterface, prevServer, prevProfile := interfaceFlags, serverName, cpuProfile
	defer func() {
		ranCommand, attachCommand, savedCarriedFlags = prevRun, prevAttach, prevFlags
		interfaceFlags, serverName, cpuProfile = prevInterface, prevServer, prevProfile
	}()
	for _, name := range []string{"a", "n"} {
		args := []string{"--server", "demo", name, "--theme=nord", "--cpuprofile=profile", "-d", "work"}
		root := selectRootCommand(args)
		cmd, rest, err := root.Find(args)
		if err != nil || cmd == root {
			t.Fatalf("find %q returned %v", name, err)
		}
		if err := cmd.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		ranCommand = cmd
		snapshotCarriedFlags()
		ranCommand, attachCommand = nil, nil
		want := []string{"--server=demo", "--theme=nord"}
		if got := carriedFlags(); !slices.Equal(got, want) {
			t.Errorf("%q carried %v, want %v", name, got, want)
		}
		_ = restartAttachArgs("work")
		if got := upgradeAttachArgs(&app.UpgradeExec{Session: "work", Version: "next"}); !slices.Equal(got, append(want, "attach", "--after-upgrade=next", "--", "work")) {
			t.Errorf("%q upgrade arguments changed to %v", name, got)
		}
	}
}

func TestFastPathLeavesDiscoveryToFullTree(t *testing.T) {
	for _, args := range [][]string{{"daemon", "--help"}, {"list-windows", "--help"}, {"--skill", "new"}, {"__complete", "attach"}, {"--version"}, {"--", "new"}} {
		if _, ok := fastPathTarget(args); ok {
			t.Errorf("%v selected the reduced command tree", args)
		}
	}
}

func TestFastPathShortCLICommands(t *testing.T) {
	for _, tc := range [][]string{
		{"list-windows", "--json"},
		{"ls", "--json"},
		{"list-sessions"},
		{"capture-pane", "--ansi"},
		{"send-keys", "-l", "hi"},
		{"send-text", "hi"},
		{"new-window", "work"},
		{"kill-server"},
		{"send-agent-message", "hello"},
		{"read-agent-messages", "--peek"},
		{"agent-hook", "claude-code", "stop"},
		{"agent-statusline", "claude-code"},
		{"whoami"},
	} {
		target, ok := fastPathTarget(tc)
		if !ok || target == "" {
			t.Fatalf("%v did not match fast path", tc)
		}
		root := selectRootCommand(tc)
		if len(root.Commands()) != 1 {
			t.Fatalf("%v built %d subcommands, want 1", tc, len(root.Commands()))
		}
		cmd, rest, err := root.Find(tc)
		if err != nil || cmd == root {
			t.Fatalf("find %v failed: %v", tc, err)
		}
		if err := cmd.ParseFlags(rest); err != nil {
			t.Fatalf("parse flags for %v failed: %v", tc, err)
		}
	}
}
