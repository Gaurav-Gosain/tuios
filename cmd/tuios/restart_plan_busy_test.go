package main

import (
	"context"
	"os/exec"
	"runtime"
	"strconv"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/hostsync"
)

func startPaneProcess(t *testing.T, name string, args ...string) int {
	t.Helper()
	cmd := exec.Command(name, args...)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = stdin.Close()
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
	})
	return cmd.Process.Pid
}

func probePanes(t *testing.T, pids ...int) map[int]paneProc {
	t.Helper()
	args := make([]string, len(pids))
	for i, pid := range pids {
		args[i] = strconv.Itoa(pid)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, _, err := hostsync.LocalRunner{}.Run(ctx, hostsync.PaneScript(), args, nil)
	if err != nil {
		t.Fatalf("the pane probe failed: %v\n%s", err, out)
	}
	return parsePaneProcs(out)
}

// TestAShellThatRunsAScriptIsAProgramTheRestartStops: a pane whose own
// process is sh -c with a loop is busy, and a shell that waits for input is
// not, with the facts the probe reads from real processes.
func TestAShellThatRunsAScriptIsAProgramTheRestartStops(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the pane probe is a POSIX shell script")
	}
	loop := startPaneProcess(t, "/bin/sh", "-c", "while :; do sleep 0.2; done")
	idle := startPaneProcess(t, "/bin/sh")
	time.Sleep(100 * time.Millisecond)
	procs := probePanes(t, loop, idle)
	if _, ok := procs[loop]; !ok {
		t.Fatalf("ASSERTION: the probe did not report the loop pane %d: %+v", loop, procs)
	}
	if program, busy := paneBusy(paneFacts{pid: loop}, procs); !busy || program != "sh" {
		t.Errorf("ASSERTION: sh -c with a loop read as idle (program %q, busy %v); the restart plan would not list it: %+v", program, busy, procs[loop])
	}
	if program, busy := paneBusy(paneFacts{pid: idle}, procs); busy {
		t.Errorf("ASSERTION: a shell waiting for input read as busy with %q: %+v", program, procs[idle])
	}
}

// TestTheRestartPlanTellsAScriptShellFromAnInteractiveOne: the probe lines of
// the shells tuios starts for a pane read as idle, and a shell given a
// command or a script file reads as busy.
func TestTheRestartPlanTellsAScriptShellFromAnInteractiveOne(t *testing.T) {
	cases := []struct {
		line string
		busy bool
	}{
		{"42|-zsh||-zsh", false},
		{"42|zsh||zsh -l", false},
		{"42|/bin/bash||/bin/bash --rcfile /home/u/.local/state/tuios/shell-integration/abc/bash/tuios.bash", false},
		{"42|bash||bash -l", false},
		{"42|fish||fish -l", false},
		{"42|nu||nu -l", false},
		{"42|pwsh||pwsh -NoLogo -ExecutionPolicy Bypass", false},
		{"42|sh||-sh", false},
		{"42|bash|", false},
		{"42|bash||bash -c while :; do date; sleep 0.2; done", true},
		{"42|sh||sh -c while :; do sleep 1; done", true},
		{"42|bash||bash -lc make watch", true},
		{"42|bash||bash -o vi -c ./run.sh", true},
		{"42|/bin/sh||/bin/sh ./loop.sh", true},
		{"42|fish||fish --command=watch", true},
		{"42|nu||nu --commands ls", true},
		{"42|pwsh||pwsh -NoLogo -Command Get-Date", true},
		{"42|pwsh||pwsh -File ./run.ps1", true},
	}
	for _, c := range cases {
		procs := parsePaneProcs("pane=42|" + c.line + "\n")
		if len(procs) != 1 {
			t.Fatalf("ASSERTION: the probe line %q did not parse", c.line)
		}
		if program, busy := paneBusy(paneFacts{pid: 42}, procs); busy != c.busy {
			t.Errorf("ASSERTION: %q read as busy=%v (program %q), want %v", c.line, busy, program, c.busy)
		}
	}
}
