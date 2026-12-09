package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestTRPTokenGrantsOnTheDaemon holds daemon connections to the grants of an
// agent token with restrict-to-grants, the verb the TRP server calls before
// the first verb of a token. Each refusal has a control on the same daemon: an
// unrestricted connection, or the same token connection on the verb it may
// call.
//
// How it could pass wrongly, and what holds each case:
//   - A read token could reach another session: capture-pane of a second
//     session must be refused while the same capture of its own session works.
//     This runs before any pane holds grants of its own, when the daemon skips
//     the grant check for every caller that is no pane, plugin or token.
//   - A read token could type: send-text must be refused without write.
//   - What a token types runs with the grants of the pane it types into, so a
//     token without admin is refused a pane that holds admin, even one of its
//     own panes, as a pane is.
//   - A token bound to one pane could type elsewhere: send-text into another
//     pane, with no window, or into another session is refused, and
//     clear-history on its own pane is refused because it does more than type. The typing it
//     may do must reach the shell: the shell computes a marker that only the
//     typed command prints.
//   - A read token could see the events of every session: it subscribes, a
//     pane opens in the other session and then in its own, and the event of
//     its own session must arrive with none of the other before it.
//   - A token with no grant must reach nothing but the open verbs.
//   - A read token could name another session by an identifier other than
//     session: stream-pane with the session_id of the other session is
//     refused.
//   - A token could call a verb that is not on its list: display-env, which
//     a read grant reaches for a pane, is refused while the control reads it.
//   - A mail token could list and mail the agents of every session:
//     list-agents with all_sessions, select or the other session, and
//     send-agent-message with select or the other session, are refused, while
//     the control lists the agent of the other session.
//   - A files token could read any file of this machine: wait-for file on a
//     file the control sees is refused, by the list and by wait-for itself.
//   - A restriction could be widened: a second restrict-to-grants is refused.
//   - A token could mint tokens and outlive its own expiry: an admin token is
//     refused trp-token-list.
//   - A pane could drop its own grants for a token's: a pane caller is refused.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP agent tokens").
func TestTRPTokenGrantsOnTheDaemon(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess, other = "work", "elsewhere"
	mustCLI(t, base, "new", sess, "--detach")
	waitForSessionInfo(t, base, sess)
	mustCLI(t, base, "new", other, "--detach")
	waitForSessionInfo(t, base, other)
	art := &atArtifact{t: t, name: "trp-token-grants.txt"}
	defer art.save()
	sock := hubSocket(base)

	req := func(verb string, params map[string]any) string {
		b, _ := json.Marshal(map[string]any{"id": 1, "verb": verb, "params": params})
		return string(b)
	}
	ok := func(c *lineConn, why, verb string, params map[string]any) lineReply {
		t.Helper()
		r := c.call(req(verb, params))
		if r.code != "" {
			t.Fatalf("ASSERTION: %s: %s was refused: %s", why, verb, r.reply)
		}
		return r
	}
	refused := func(c *lineConn, why, want, verb string, params map[string]any) {
		t.Helper()
		r := c.call(req(verb, params))
		if r.code != "forbidden" || !strings.Contains(r.reply, want) {
			t.Fatalf("ASSERTION: %s: %s was not refused with %q: %s", why, verb, want, r.reply)
		}
	}
	restrict := func(params map[string]any) *lineConn {
		t.Helper()
		c := dialLines(t, sock, art)
		ok(c, "restrict", "restrict-to-grants", params)
		return c
	}

	control := dialLines(t, sock, art)
	ok(control, "control", "capture-pane", map[string]any{"session": other})
	ok(control, "control", "list-sessions", nil)

	reader := restrict(map[string]any{"grants": []string{"read"}, "session": sess, "label": "reader"})
	ok(reader, "a read token reads its session", "capture-pane", map[string]any{"session": sess})
	refused(reader, "a read token reads another session", "is not the pane's own session", "capture-pane", map[string]any{"session": other})
	refused(reader, "a read token lists every session", "needs the admin grant", "list-sessions", nil)
	refused(reader, "a read token types", "needs the write grant", "send-text", map[string]any{"session": sess, "text": "x"})
	refused(reader, "a second restriction widens", "cannot call restrict-to-grants", "restrict-to-grants", map[string]any{"grants": []string{"admin"}})
	info := ok(control, "control", "session-info", map[string]any{"session": other})
	var infoReply struct {
		Result struct {
			SessionID string `json:"session_id"`
		} `json:"result"`
	}
	_ = json.Unmarshal([]byte(info.reply), &infoReply)
	otherID := infoReply.Result.SessionID
	if otherID == "" {
		t.Fatalf("no session id in session-info: %s", info.reply)
	}
	streamer := restrict(map[string]any{"grants": []string{"read"}, "session": sess, "label": "streamer"})
	refused(streamer, "a read token streams another session by its id", "elsewhere", "stream-pane", map[string]any{"session": sess, "session_id": otherID, "window": "0"})
	ok(control, "control", "display-env", map[string]any{"session": sess})
	refused(reader, "a read token calls a verb that is not on its list", "cannot call display-env", "display-env", map[string]any{"session": sess})
	secret := filepath.Join(base, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOKEN_FILE_SECRET\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ok(control, "control", "wait-for", map[string]any{"condition": "file", "path": secret, "timeout": 2000})
	filer := restrict(map[string]any{"grants": []string{"read", "files"}, "session": sess, "label": "filer"})
	refused(filer, "a files token reads a file of this machine", "path reaches past the session of the token", "wait-for", map[string]any{"condition": "file", "path": secret, "timeout": 2000})

	for _, s := range []string{sess, other} {
		mustCLI(t, base, "set-agent-state", "working", "--harness", "claude-code", "-s", s, "-w", "0")
	}
	if r := ok(control, "control", "list-agents", map[string]any{"all_sessions": true}); !strings.Contains(r.reply, other) {
		t.Fatalf("the control does not list the agent of the other session: %s", r.reply)
	}
	mailer := restrict(map[string]any{"grants": []string{"mail"}, "session": sess, "label": "mailer"})
	own := ok(mailer, "a mail token lists the agents of its session", "list-agents", nil)
	if strings.Contains(own.reply, other) {
		t.Fatalf("ASSERTION: list-agents of a mail token shows the other session: %s", own.reply)
	}
	if r := ok(mailer, "a mail token mails a pane of its session", "send-agent-message", map[string]any{"to": "0", "text": "hello from the token"}); !strings.Contains(r.reply, "message") {
		t.Fatalf("ASSERTION: send-agent-message of a mail token did not send: %s", r.reply)
	}
	const outside = "the session of the token"
	refused(mailer, "a mail token lists agents of every session", outside, "list-agents", map[string]any{"all_sessions": true})
	refused(mailer, "a mail token lists agents by select", outside, "list-agents", map[string]any{"select": "state:working"})
	refused(mailer, "a mail token lists the agents of another session", outside, "list-agents", map[string]any{"session": other})
	refused(mailer, "a mail token mails by select", outside, "send-agent-message", map[string]any{"select": "state:working", "text": "x"})
	refused(mailer, "a mail token mails another session", outside, "send-agent-message", map[string]any{"session": other, "to": "0", "text": "x"})

	build := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "build", "--no-focus", "--print-id", "--grants", "read,write"))
	side := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "side", "--no-focus", "--print-id", "--grants", "read,write"))
	boss := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "boss", "--no-focus", "--print-id"))
	mustCLI(t, base, "set-agent-state", "working", "--harness", "claude-code", "-s", sess, "-w", build)
	queuer := restrict(map[string]any{"grants": []string{"read", "write", "fan"}, "session": sess, "label": "queuer"})
	ok(queuer, "a write token queues a prompt in its session", "queue-prompt", map[string]any{"session": sess, "window": build, "text": "queued by the token"})

	typist := restrict(map[string]any{"grants": []string{"read", "write"}, "session": sess, "panes": []string{"build", "boss"}, "label": "typist"})
	ok(typist, "a pane-bound token types into its pane", "send-text", map[string]any{"session": sess, "window": build, "text": "echo TOKEN_TYPED_$((6*7))\n"})
	waitUntil(t, "the typed command never ran in the pane of the token", uiTimeout, func() (bool, string) {
		r := control.call(req("capture-pane", map[string]any{"session": sess, "window": build}))
		return strings.Contains(r.reply, "TOKEN_TYPED_42"), r.reply
	})
	refused(typist, "a token without admin types into a pane that holds admin", "holds admin, more than", "send-text", map[string]any{"session": sess, "window": boss, "text": "x"})
	refused(typist, "a pane-bound token types into another pane", "is not one of the panes of the token", "send-text", map[string]any{"session": sess, "window": side, "text": "x"})
	refused(typist, "a pane-bound token types with no window", "name the pane with window", "send-text", map[string]any{"session": sess, "text": "x"})
	refused(typist, "a pane-bound token types into another session", "types only into its panes, in session", "send-text", map[string]any{"session": other, "window": "0", "text": "x"})
	refused(typist, "a pane-bound token clears the history of its pane", "does more than type into a pane", "clear-history", map[string]any{"session": sess, "window": build})

	watcher := restrict(map[string]any{"grants": []string{"read"}, "session": sess, "label": "watcher"})
	ok(watcher, "a read token subscribes", "subscribe", nil)
	mustCLI(t, base, "new-window", "-s", other, "ev-other-pane", "--no-focus")
	mustCLI(t, base, "new-window", "-s", sess, "ev-own-pane", "--no-focus")
	var seen strings.Builder
	_ = watcher.conn.SetReadDeadline(time.Now().Add(uiTimeout))
	for !strings.Contains(seen.String(), "ev-own-pane") {
		line, err := watcher.br.ReadString('\n')
		if err != nil {
			t.Fatalf("ASSERTION: the read token never got the event of its own session: %v\n%s", err, seen.String())
		}
		seen.WriteString(line)
	}
	art.add("events a read token of session "+sess+" got", seen.String())
	if strings.Contains(seen.String(), "ev-other-pane") || strings.Contains(seen.String(), `"session":"`+other+`"`) {
		t.Fatalf("ASSERTION: a read token got an event of another session:\n%s", seen.String())
	}

	none := restrict(map[string]any{"grants": []string{"none"}, "label": "none"})
	ok(none, "a token with no grant calls an open verb", "list-verbs", nil)
	refused(none, "a token with no grant reads", "needs the read grant", "capture-pane", map[string]any{"session": sess})

	admin := restrict(map[string]any{"grants": []string{"admin"}, "label": "admin"})
	ok(admin, "an admin token lists every session", "list-sessions", nil)
	refused(admin, "an admin token lists tokens", "cannot make, list or revoke tokens", "trp-token-list", nil)

	paneOut := paneResult(t, paneRun(t, base, sess, side, "pane-token", `echo "TOK=$TUIOS_PANE_TOKEN"`), "the pane never printed its token")
	paneTok := strings.TrimPrefix(firstLineWith(paneOut, "TOK="), "TOK=")
	asSide := dialLines(t, sock, art)
	ok(asSide, "the connection takes the pane token of side", "pane-grants", map[string]any{"pane_id": side, "pane_token": paneTok})
	refused(asSide, "a read pane streams another session by its id", "is not the pane's own session", "stream-pane", map[string]any{"session_id": otherID, "window": "0"})
	bin := tuiosBin
	fromPane := paneResult(t, paneRun(t, base, sess, side, "pane-restrict", bin+` call restrict-to-grants '{"grants":["admin"]}'`), "the pane never ran restrict-to-grants")
	art.add("a pane takes the grants of a token", fromPane)
	if !strings.Contains(fromPane, "runs in a pane") {
		t.Fatalf("ASSERTION: a pane took the grants of a token:\n%s", fromPane)
	}
}
