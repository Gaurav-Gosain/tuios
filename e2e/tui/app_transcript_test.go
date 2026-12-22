package tuie2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

// The apps' conversation view, end to end over the phone's SSH link: a
// device that may only list is told which capability it lacks and in which
// config table, the owner grants it, and the app reads the newest page,
// every page above it, and what the agent writes after that. Each entry is
// held once, in the order of the file.
//
// The artifact is app-transcript.txt under artifactDir: the refusal and the
// entries held after each step.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with MissingGrant (internal/appui) reading no hint, the test fails at
//     "the refusal names".
//   - with the EventTranscript case cut from Model.Apply, the test fails at
//     "the app hears of new lines".
//   - with TakeOlder adding a page below the held entries, the test fails
//     at "the whole conversation".
func TestAppModelReadsAConversationOverSSH(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	allow := func(caps string) {
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte("[hosts.phone]\nallow = ["+caps+"]\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
	}
	allow(`"list"`)
	if out, err := tuiosCLI(t, base, "new", "convo", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}

	var log strings.Builder
	step := func(format string, args ...any) { fmt.Fprintf(&log, format+"\n", args...) }
	defer func() {
		path := filepath.Join(artifactDir(t), "app-transcript.txt")
		if err := os.WriteFile(path, []byte(log.String()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()

	path := filepath.Join(atProjects(base), "demo", "app-talk.jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	var want []string
	write := func(n int) {
		t.Helper()
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		for range n {
			i := len(want) + 1
			want = append(want, fmt.Sprintf("Line %d.", i))
			if _, err := fmt.Fprintf(f, `{"isSidechain":false,"sessionId":"app-talk","type":"assistant","uuid":"a%d","timestamp":"2026-10-09T10:00:00.000Z","message":{"id":"m%d","type":"message","role":"assistant","content":[{"type":"text","text":"Line %d."}]}}`+"\n", i, i, i); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(250)

	signer, _, err := dial.LoadKey(t.TempDir(), "e2e-phone")
	if err != nil {
		t.Fatalf("make the device key: %v", err)
	}
	srv := startAppSSHServer(t, base, signer.PublicKey())
	link, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		KnownHostFile: filepath.Join(t.TempDir(), "known_host"), ClientVersion: "e2e",
	})
	if err != nil {
		t.Fatalf("start the link: %v", err)
	}
	remote := daemonclient.NewRemote(link, "e2e")
	defer remote.Close()
	model := appui.NewModel(remote, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go model.Watch(ctx)

	hook := func(win string) {
		t.Helper()
		cmd := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", "convo", "--window", win)
		cmd.Dir = workDirIn(t, base)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
		for _, key := range xdgKeys {
			cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
		}
		cmd.Stdin = strings.NewReader(string(hookPayload(path, "app-talk")))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("agent-hook SessionStart: %v\n%s", err, out)
		}
	}
	win := newPaneRunning(t, base, "convo", "talker", "cat")
	hook(win)
	waitUntil(t, "the app lists the agent", uiTimeout, func() (bool, string) {
		st := model.State()
		return st.Up && slices.ContainsFunc(st.Agents, func(a daemonclient.Agent) bool { return a.Window == win }), fmt.Sprintf("up=%v agents=%+v err=%s", st.Up, st.Agents, st.Err)
	})

	apply := func(caps string) {
		t.Helper()
		allow(caps)
		if out, err := tuiosCLI(t, base, "config", "apply"); err != nil {
			t.Fatalf("config apply: %v\n%s", err, out)
		}
	}
	for _, caps := range []string{`"list"`, `"list", "mail"`} {
		apply(caps)
		_, err = model.Transcript("convo", win, "", "")
		g := appui.MissingGrant(err)
		step("with %s: %v, missing %v in %s", caps, err, g.Missing, g.Table)
		if !slices.Contains(g.Missing, "transcripts") || g.Table != "[hosts.phone]" {
			t.Fatalf("with %s the refusal names %v in %q, want transcripts in [hosts.phone]: %v", caps, g.Missing, g.Table, err)
		}
	}
	apply(`"list", "mail", "transcripts"`)
	var talk appui.Conversation
	read := func(after, before string) appui.Page {
		t.Helper()
		p, err := model.Transcript("convo", win, after, before)
		if err != nil {
			t.Fatalf("read after %q before %q: %v", after, before, err)
		}
		return p
	}
	check := func(what string) {
		t.Helper()
		var got []string
		for _, e := range talk.Entries {
			got = append(got, e.Text)
		}
		step("%s: %d entries", what, len(got))
		if !slices.Equal(got, want) {
			t.Fatalf("%s: the app holds %d entries, want %d in order: %q", what, len(got), len(want), got)
		}
	}
	talk.Take(read("", ""))
	if n := len(talk.Entries); n == 0 || n >= len(want) {
		t.Fatalf("the newest page has %d entries of %d", n, len(want))
	}
	for talk.Older() != "" {
		talk.TakeOlder(read("", talk.Older()))
	}
	check("the whole conversation")

	mark := model.State().Mark(win)
	write(130)
	waitUntil(t, "the app hears of new lines", shellTimeout, func() (bool, string) {
		now := model.State().Mark(win)
		return now != mark, fmt.Sprintf("mark %d", now)
	})
	for {
		p := read(talk.Cursor(), "")
		talk.Take(p)
		if !p.More {
			break
		}
	}
	check("the conversation after 130 more lines")
}
