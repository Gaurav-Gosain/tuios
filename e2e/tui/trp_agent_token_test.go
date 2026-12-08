package tuie2e

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTRPAgentTokens connects to a real TRP server with agent tokens only:
// the client has no SSH key the server takes. Each token gets only what it
// names, and each refusal has a control with another token or another verb.
//
// How it could pass wrongly, and what holds each case:
//   - A read token could reach every session: capture-pane of its own session
//     must work and of another session must be refused. list-sessions needs
//     admin and must be refused.
//   - A token could type where it may not: the typist types a command whose
//     output only the shell computes into its pane, and is refused another
//     pane. The reader is refused typing at all.
//   - The events of a subscribe could come from every session: the reader
//     subscribes for one window-created event, a window opens in the other
//     session and then in its own, and the one event must be its own.
//   - A stream the token does not name could open: the reader is refused a
//     download and an upload with tuios cp, and an admin token with transfer
//     copies a file, as a control.
//   - A revoked token could keep its session: the typist holds a subscribe
//     open, the person revokes it, and the client must lose the session with
//     the reason within a few seconds. A new call with it is then refused.
//   - A token with a changed secret must be refused.
//   - A revoked token could keep a detached session for the whole detach
//     grace: a client of the lingerer is killed, so its session waits for a
//     resume, and the revoke must end that session within a few seconds.
//   - A call that names no session could fall back to the most recent
//     session: the reader asks session-info with no session after a window
//     opens in the other session, and must get its own. The mover, which has
//     no session, must be told to name one.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP agent tokens over
// TRP").
func TestTRPAgentTokens(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	mustCLI(t, base, "new", "work", "--detach")
	waitForSessionInfo(t, base, "work")
	mustCLI(t, base, "new", "elsewhere", "--detach")
	waitForSessionInfo(t, base, "elsewhere")
	build := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", "work", "build", "--no-focus", "--print-id", "--grants", "read,write"))
	mustCLI(t, base, "new-window", "-s", "work", "side", "--no-focus", "--grants", "read,write")
	srv := startTRPServer(t, base)
	var report strings.Builder

	mint := func(args ...string) string {
		t.Helper()
		out := mustCLI(t, base, append([]string{"server", "token", "create"}, args...)...)
		m := trpTokenText.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("create printed no token:\n%s", out)
		}
		return m[0]
	}
	reader := mint("--grants", "read", "--session", "work", "--label", "reader")
	typist := mint("--grants", "read,write", "--session", "work", "--pane", "build", "--label", "typist")
	mover := mint("--grants", "admin", "--stream", "transfer", "--label", "mover")
	lingerer := mint("--grants", "read", "--session", "work", "--label", "lingerer")

	as := func(tok string, args ...string) (string, error) {
		t.Helper()
		return trpCLI(t, base, []string{"TUIOS_TRP_TOKEN=" + tok}, args...)
	}
	call := func(tok, verb, params string) (string, error) {
		t.Helper()
		args := []string{"connect", "--pin", srv.pin, srv.uri(""), "--call", verb}
		if params != "" {
			args = append(args, "--params", params)
		}
		return as(tok, args...)
	}
	ok := func(name, tok, verb, params string) string {
		t.Helper()
		out, err := call(tok, verb, params)
		fmt.Fprintf(&report, "%s: %s %s: %v\n%s\n", name, verb, params, err, clipText(out, 400))
		if err != nil {
			t.Fatalf("ASSERTION: %s: %s was refused: %v\n%s", name, verb, err, out)
		}
		return out
	}
	refused := func(name, want, tok, verb, params string) {
		t.Helper()
		out, err := call(tok, verb, params)
		fmt.Fprintf(&report, "%s: %s %s: %v\n%s\n", name, verb, params, err, clipText(out, 400))
		if err == nil || !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: %s: %s was not refused with %q: %v\n%s", name, verb, want, err, out)
		}
	}

	ok("reader reads its session", reader, "capture-pane", `{"session":"work"}`)
	refused("reader reads another session", "not the pane's own session", reader, "capture-pane", `{"session":"elsewhere"}`)
	refused("reader lists every session", "needs the admin grant", reader, "list-sessions", "")
	refused("reader types", "needs the write grant", reader, "send-text", `{"session":"work","window":"build","text":"x"}`)

	ok("typist types into its pane", typist, "send-text", `{"session":"work","window":"build","text":"echo TRP_TOKEN_TYPED_$((6*7))\n"}`)
	waitUntil(t, "the command the typist typed never ran", uiTimeout, func() (bool, string) {
		out, _ := tuiosCLI(t, base, "capture-pane", "-s", "work", "-w", build)
		return strings.Contains(out, "TRP_TOKEN_TYPED_42"), out
	})
	refused("typist types into another pane", "is not one of the panes of the token", typist, "send-text", `{"session":"work","window":"side","text":"x"}`)

	sub := exec.Command(tuiosBin, "connect", "--pin", srv.pin, srv.uri(""), "--call", "subscribe", "--params", `{"types":["window-created"]}`, "--count", "1")
	sub.Dir = workDirIn(t, base)
	sub.Env = trpEnv(base, "TUIOS_TRP_TOKEN="+reader)
	var subOut syncBuffer
	sub.Stdout, sub.Stderr = &subOut, &subOut
	if err := sub.Start(); err != nil {
		t.Fatalf("start the subscribe: %v", err)
	}
	subDone := make(chan error, 1)
	go func() { subDone <- sub.Wait() }()
	waitUntil(t, "the subscribe of the reader never started", uiTimeout, func() (bool, string) {
		return strings.Contains(subOut.String(), `"type":"subscribed"`), subOut.String()
	})
	mustCLI(t, base, "new-window", "-s", "elsewhere", "ev-other-pane", "--no-focus")
	mustCLI(t, base, "new-window", "-s", "work", "ev-own-pane", "--no-focus")
	select {
	case err := <-subDone:
		fmt.Fprintf(&report, "reader subscribes for one window-created event: %v\n%s\n", err, subOut.String())
		if err != nil || !strings.Contains(subOut.String(), "ev-own-pane") || strings.Contains(subOut.String(), "ev-other-pane") {
			t.Fatalf("ASSERTION: the reader got an event of another session, or not the one of its own: %v\n%s", err, subOut.String())
		}
	case <-time.After(uiTimeout):
		_ = sub.Process.Kill()
		t.Fatalf("ASSERTION: the subscribe of the reader never got the event of its own session:\n%s", subOut.String())
	}

	mustCLI(t, base, "new-window", "-s", "elsewhere", "most-recent", "--no-focus")
	own := ok("reader asks session-info with no session", reader, "session-info", "")
	if !strings.Contains(own, `"session_name": "work"`) && !strings.Contains(own, `"session_name":"work"`) {
		t.Fatalf("ASSERTION: session-info with no session did not answer the session of the token:\n%s", own)
	}
	refused("mover asks session-info with no session", "does not fall back to another session", mover, "session-info", "")

	src := filepath.Join(t.TempDir(), "payload.txt")
	if err := os.WriteFile(src, []byte("agent token payload\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	remote := filepath.Join(xdgDir(base, "HOME"), "payload.txt")
	cpRefused := func(name string, args ...string) {
		t.Helper()
		out, err := as(reader, append([]string{"cp"}, args...)...)
		fmt.Fprintf(&report, "%s: %v\n%s\n", name, err, out)
		if err == nil || !strings.Contains(out, "does not allow the stream transfer") {
			t.Fatalf("ASSERTION: %s was not refused for the transfer stream: %v\n%s", name, err, out)
		}
	}
	up, err := as(reader, "cp", src, srv.uri("/payload.txt"))
	fmt.Fprintf(&report, "reader uploads: %v\n%s\n", err, up)
	if log, _ := os.ReadFile(srv.log); err == nil || !bytes.Contains(log, []byte("refused a stream: the agent token does not allow the stream transfer")) {
		t.Fatalf("ASSERTION: the upload of the reader was not refused for the transfer stream: %v\n%s\n%s", err, up, log)
	}
	if _, err := os.Stat(remote); err == nil {
		t.Fatalf("ASSERTION: the refused upload wrote %s", remote)
	}
	if out, err := as(mover, "cp", src, srv.uri("/payload.txt")); err != nil {
		t.Fatalf("ASSERTION: the admin token with transfer could not upload: %v\n%s", err, out)
	}
	if b, _ := os.ReadFile(remote); string(b) != "agent token payload\n" {
		t.Fatalf("ASSERTION: the upload of the admin token wrote %q", b)
	}
	report.WriteString("control: the admin token with transfer uploads, and the file is on the server\n")
	cpRefused("reader downloads", srv.uri("/payload.txt"), filepath.Join(t.TempDir(), "got.txt"))

	hold := exec.Command(tuiosBin, "connect", "--pin", srv.pin, srv.uri(""), "--call", "subscribe")
	hold.Dir = workDirIn(t, base)
	hold.Env = trpEnv(base, "TUIOS_TRP_TOKEN="+typist)
	var holdOut syncBuffer
	hold.Stdout, hold.Stderr = &holdOut, &holdOut
	if err := hold.Start(); err != nil {
		t.Fatalf("start the held subscribe: %v", err)
	}
	holdDone := make(chan error, 1)
	go func() { holdDone <- hold.Wait() }()
	waitUntil(t, "the held subscribe of the typist never started", uiTimeout, func() (bool, string) {
		return strings.Contains(holdOut.String(), `"type":"subscribed"`), holdOut.String()
	})
	select {
	case err := <-holdDone:
		t.Fatalf("the held subscribe ended before the revoke: %v\n%s", err, holdOut.String())
	default:
	}
	typistID := trpTokenText.FindStringSubmatch(typist)[1]
	mustCLI(t, base, "server", "token", "revoke", typistID)
	revoked := time.Now()
	select {
	case err := <-holdDone:
		fmt.Fprintf(&report, "typist revoked while subscribed: the client ended after %s: %v\n%s\n", time.Since(revoked).Round(100*time.Millisecond), err, clipText(holdOut.String(), 600))
	case <-time.After(10 * time.Second):
		_ = hold.Process.Kill()
		t.Fatalf("ASSERTION: the session of a revoked token stayed open 10 s after the revoke:\n%s", holdOut.String())
	}
	refused("typist after the revoke", "refused the agent token: trp: the server does not accept this agent token. It may have expired or been revoked", typist, "capture-pane", `{"session":"work"}`)

	linger := exec.Command(tuiosBin, "connect", "--pin", srv.pin, srv.uri(""), "--call", "subscribe")
	linger.Dir = workDirIn(t, base)
	linger.Env = trpEnv(base, "TUIOS_TRP_TOKEN="+lingerer)
	var lingerOut syncBuffer
	linger.Stdout, linger.Stderr = &lingerOut, &lingerOut
	if err := linger.Start(); err != nil {
		t.Fatalf("start the subscribe of the lingerer: %v", err)
	}
	waitUntil(t, "the subscribe of the lingerer never started", uiTimeout, func() (bool, string) {
		return strings.Contains(lingerOut.String(), `"type":"subscribed"`), lingerOut.String()
	})
	_ = linger.Process.Kill()
	_ = linger.Wait()
	lingererID := trpTokenText.FindStringSubmatch(lingerer)[1]
	mustCLI(t, base, "server", "token", "revoke", lingererID)
	ends := "agent token " + lingererID + " no longer works"
	waitUntil(t, "the detached session of a revoked token did not end within a few seconds", 5*time.Second, func() (bool, string) {
		log, _ := os.ReadFile(srv.log)
		return bytes.Contains(log, []byte(ends)) && bytes.Contains(log, []byte("its detached session ends")), string(log)
	})
	report.WriteString("lingerer revoked while detached: its session ended\n")

	mid := len(reader) - 10
	swap := map[bool]string{true: "a", false: "b"}[reader[mid] != 'a']
	refused("a token with a changed secret", "refused the agent token: trp: the server does not accept this agent token. It may have expired or been revoked", reader[:mid]+swap+reader[mid+1:], "capture-pane", `{"session":"work"}`)
	const b32 = "abcdefghijklmnopqrstuvwxyz234567"
	padded := reader[:len(reader)-1] + string(b32[strings.IndexByte(b32, reader[len(reader)-1])^1])
	refused("a token whose last character only sets padding bits", "refused the agent token: trp: the server does not accept this agent token. It may have expired or been revoked", padded, "capture-pane", `{"session":"work"}`)

	log, _ := os.ReadFile(srv.log)
	if bytes.Contains(log, []byte(strings.SplitN(reader, "_", 3)[2])) {
		t.Fatalf("ASSERTION: the server log holds the secret of a token")
	}
	saveText(t, "trp-agent-tokens", trpTokenText.ReplaceAllString(report.String(), "tt1_${1}_<secret>"))
}

func clipText(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
