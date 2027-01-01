//go:build !windows

package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

func writeRexStub(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rex-stub")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatalf("write the stub: %v", err)
	}
	return path
}

func useRexStub(t *testing.T, path string) {
	t.Helper()
	prev := rexAttachSelf
	rexAttachSelf = func() string { return path }
	t.Cleanup(func() { rexAttachSelf = prev })
}

func rexPaneAt(t *testing.T, d *Daemon, sess *Session, params string) (*WindowState, *PTY) {
	t.Helper()
	out, verr := d.verbNewWindow(nil, json.RawMessage(params))
	if verr != nil {
		t.Fatalf("verbNewWindow: %v", verr)
	}
	id := out.(map[string]any)["window_id"].(string)
	win, ok := findWindowState(sess.GetState(), id)
	if !ok {
		t.Fatalf("window %s is not in the session", id)
	}
	pty := sess.GetPTY(win.PTYID)
	if pty == nil || pty.cmd == nil {
		t.Fatalf("window %s has no process", id)
	}
	return &win, pty
}

// A new pane starts a shell of [rex] new_pane's server, as new-window --rex
// does. The daemon used to run the pane's own shell whatever the setting said.
func TestRexNewPaneStartsRexShell(t *testing.T) {
	stub := writeRexStub(t, "exec sleep 600")
	useRexStub(t, stub)

	uc := config.DefaultConfig()
	uc.Rex.NewPane = "local"
	d, _ := startTestDaemonWith(t, DaemonConfigFromUser(uc))
	sess, err := d.manager.CreateSession("rex-pane", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	_, pty := rexPaneAt(t, d, sess, `{"session":"rex-pane","name":"build"}`)
	if want := []string{stub, "rex-attach", "local"}; pty.cmd.Path != stub || !reflect.DeepEqual(pty.cmd.Args, want) {
		t.Errorf("ASSERTION: a new pane ran %q %q, want the Rex shell %q", pty.cmd.Path, pty.cmd.Args, want)
	}
}

// A pane that names its own program keeps it, and with new_pane empty a new
// pane runs its shell.
func TestRexNewPaneKeepsAnExplicitCommand(t *testing.T) {
	stub := writeRexStub(t, "exec sleep 600")
	useRexStub(t, stub)

	uc := config.DefaultConfig()
	uc.Rex.NewPane = "local"
	d, _ := startTestDaemonWith(t, DaemonConfigFromUser(uc))
	sess, err := d.manager.CreateSession("rex-cmd", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	_, pty := rexPaneAt(t, d, sess, `{"session":"rex-cmd","name":"build","command":["sleep","600"]}`)
	if pty.cmd.Path == stub || pty.cmd.Args[0] != "sleep" {
		t.Errorf("ASSERTION: a pane that named sleep ran %q %q", pty.cmd.Path, pty.cmd.Args)
	}

	off, _ := startTestDaemonWith(t, DaemonConfigFromUser(config.DefaultConfig()))
	shellSess, err := off.manager.CreateSession("rex-off", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	_, shellPTY := rexPaneAt(t, off, shellSess, `{"session":"rex-off","name":"build"}`)
	if slices.Contains(shellPTY.cmd.Args, "rex-attach") {
		t.Errorf("ASSERTION: with new_pane empty a new pane ran %q", shellPTY.cmd.Args)
	}
}

// The window of a Rex shell closes when that shell exits, as the pane of
// new-window --rex does.
func TestRexNewPaneClosesWhenItsShellExits(t *testing.T) {
	stub := writeRexStub(t, "exit 0")
	useRexStub(t, stub)

	uc := config.DefaultConfig()
	uc.Rex.NewPane = "local"
	d, _ := startTestDaemonWith(t, DaemonConfigFromUser(uc))
	sess, err := d.manager.CreateSession("rex-exit", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	out, verr := d.verbNewWindow(nil, json.RawMessage(`{"session":"rex-exit","name":"build"}`))
	if verr != nil {
		t.Fatalf("verbNewWindow: %v", verr)
	}
	id := out.(map[string]any)["window_id"].(string)
	waitUntil(t, func() bool {
		_, ok := findWindowState(sess.GetState(), id)
		return !ok
	}, "the window of a Rex shell that exited stayed open")
}

// A config reload reaches the next pane of a session that already exists.
func TestRexNewPaneReloadReachesTheNextPane(t *testing.T) {
	stub := writeRexStub(t, "exec sleep 600")
	useRexStub(t, stub)

	d, _ := startTestDaemonWith(t, DaemonConfigFromUser(config.DefaultConfig()))
	sess, err := d.manager.CreateSession("rex-reload", &SessionConfig{}, 80, 24)
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}

	next := config.DefaultConfig()
	next.Rex.NewPane = "studio"
	d.onConfigReload(next, nil)

	_, pty := rexPaneAt(t, d, sess, `{"session":"rex-reload","name":"build"}`)
	if want := []string{stub, "rex-attach", "studio"}; !reflect.DeepEqual(pty.cmd.Args, want) {
		t.Errorf("ASSERTION: after a config reload a new pane ran %q, want %q", pty.cmd.Args, want)
	}
}

// rexPaneDefault leaves a window alone when it names a program, runs on
// another machine, or is a popup, scratch terminal, rail pane, renderer
// window, kept-open window or agent window.
func TestRexPaneDefaultLeavesOtherPanesAlone(t *testing.T) {
	uc := config.DefaultConfig()
	uc.Rex.NewPane = "local"
	d := NewDaemon(DaemonConfigFromUser(uc))

	for _, tc := range []struct {
		name string
		edit func(*NewWindowOptions)
	}{
		{"a command", func(o *NewWindowOptions) { o.Command = []string{"sleep", "600"} }},
		{"another machine", func(o *NewWindowOptions) { o.Host = "box" }},
		{"a popup", func(o *NewWindowOptions) { o.Popup = true }},
		{"a scratch terminal", func(o *NewWindowOptions) { o.Scratch = true }},
		{"a rail pane", func(o *NewWindowOptions) { o.Rail = "rail" }},
		{"a view window", func(o *NewWindowOptions) { o.Kind = "view" }},
		{"a kept-open window", func(o *NewWindowOptions) { o.keepOpen = true }},
		{"an agent window", func(o *NewWindowOptions) { o.startsAgent = true }},
	} {
		var opts NewWindowOptions
		tc.edit(&opts)
		if d.rexPaneDefault(&opts) {
			t.Errorf("%s: rexPaneDefault took the window", tc.name)
		}
		if len(opts.Command) != 0 && tc.name != "a command" {
			t.Errorf("%s: rexPaneDefault changed the command to %q", tc.name, opts.Command)
		}
	}

	var plain NewWindowOptions
	plain.Kind = "terminal"
	if !d.rexPaneDefault(&plain) {
		t.Fatal("ASSERTION: a plain terminal window was not given the Rex shell")
	}
	if want := []string{rexAttachSelf(), "rex-attach", "local"}; !reflect.DeepEqual(plain.Command, want) {
		t.Errorf("ASSERTION: the plain window got %q, want %q", plain.Command, want)
	}
	if !plain.closeOnExit {
		t.Error("ASSERTION: the Rex window does not close when its shell exits")
	}
}
