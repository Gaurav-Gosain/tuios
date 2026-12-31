package tuie2e

import (
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSettingsAgentTokens makes, lists, copies and revokes an agent token on
// the settings page, Daemon › Agent tokens, and reads the token store with
// tuios server token list after each step.
//
// How it could pass wrongly, and what holds each case:
//   - The page could show a token the daemon never made: the CLI must list
//     it with the grants and the session typed on the form.
//   - A refusal could pass for a success: a token with read and no session is
//     refused, the page says why, and the store holds no token after it.
//   - Revoke could only change the page: the CLI must no longer list the id.
//   - The secret could stay in memory and show again: after the page is left
//     and opened again, and after the settings close and open again, the
//     secret of the token must not be on the screen.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Agent tokens in the
// settings").
func TestSettingsAgentTokens(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	mustCLI(t, base, "new", "work", "--detach")
	waitForSessionInfo(t, base, "work")
	term := attachIn(t, base, "work", startOpts{cols: 120, rows: 40, shippedLooks: true})
	keys := func(k ...any) {
		t.Helper()
		if err := term.SendKeys(k...); err != nil {
			t.Fatal(err)
		}
	}
	wait := func(why string, want ...string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool {
			for _, w := range want {
				if !strings.Contains(s.Text(), w) {
					return false
				}
			}
			return true
		}, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", why, err, term.Snapshot())
		}
	}
	gone := func(why, text string) {
		t.Helper()
		if err := term.WaitFor(func(s tuitest.Screen) bool { return !strings.Contains(s.Text(), text) }, uiTimeout); err != nil {
			t.Fatalf("ASSERTION: %s: %v\n%s", why, err, term.Snapshot())
		}
	}
	field := func(text string) {
		t.Helper()
		keys(tuitest.Enter)
		if err := term.Type(text); err != nil {
			t.Fatal(err)
		}
		keys(tuitest.Enter)
	}
	storeList := func() string {
		t.Helper()
		return mustCLI(t, base, "server", "token", "list")
	}

	keys(tuitest.Ctrl('b'), ",")
	wait("the settings never opened", "Settings")
	keys("/")
	if err := term.Type("agent tokens"); err != nil {
		t.Fatal(err)
	}
	wait("the search found no Agent tokens row", "Agent tokens  Daemon")
	keys(tuitest.Enter)
	wait("the Agent tokens page never opened", "Make a token", "No tokens")
	railShot(t, term, "settings-agent-tokens-empty")

	keys(tuitest.Enter)
	wait("the form never opened", "Grants", "Streams", "Expires", "1h")
	keys(tuitest.Down)
	field("read")
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down)
	keys(tuitest.Enter)
	wait("a read token with no session was not refused on the page", "The token was not made", "give the token a session.")
	if list := storeList(); !strings.Contains(list, "No agent tokens") && strings.Contains(list, "read") {
		t.Fatalf("ASSERTION: the refused token is in the store:\n%s", list)
	}
	railShot(t, term, "settings-agent-tokens-refused")

	keys(tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up)
	field("ui reader")
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down)
	field("work")
	keys(tuitest.Down, tuitest.Down, tuitest.Down)
	wait("the cursor is not on Make", "ui reader", "work", "Make the token.")
	if strings.Contains(term.Snapshot(), "The token was not made") {
		t.Fatalf("ASSERTION: the old refusal still shows after the form changed:\n%s", term.Snapshot())
	}
	railShot(t, term, "settings-agent-tokens-form")
	keys(tuitest.Enter)
	wait("the made token never showed on the page", "New token", "ui reader", "until", "--token-file.")
	list := storeList()
	if !strings.Contains(list, "ui reader") || !strings.Contains(list, "read") || !strings.Contains(list, "work") {
		t.Fatalf("ASSERTION: the store does not hold the token the page made:\n%s", list)
	}
	railShot(t, term, "settings-agent-tokens-made")

	keys(tuitest.Enter)
	wait("the copy row did not copy", "The token is on the clipboard.")
	secret := madeSecret(t, term.Snapshot())
	keys(tuitest.Esc)
	gone("esc did not leave the Agent tokens page", "Make a token")
	keys(tuitest.Enter)
	wait("the Agent tokens page never opened again", "Make a token", "ui reader")
	if s := term.Snapshot(); strings.Contains(s, secret) || strings.Contains(s, "New token") {
		t.Fatalf("ASSERTION: the secret shows again after the page was left:\n%s", s)
	}

	keys(tuitest.Down)
	wait("the cursor is not on the token", "Id ", "open it.")
	railShot(t, term, "settings-agent-tokens-list")
	keys(tuitest.Enter)
	wait("the token page never opened", "Revoke", "Scope", "Grants: read.")
	keys(tuitest.Down, tuitest.Down, tuitest.Enter)
	wait("enter on Revoke did not ask first", "Revoke ui reader?", "esc keep")
	if list := storeList(); !strings.Contains(list, "ui reader") {
		t.Fatalf("ASSERTION: one enter on Revoke revoked the token before it asked:\n%s", list)
	}
	railShot(t, term, "settings-agent-tokens-confirm")
	keys(tuitest.Esc)
	wait("esc did not go back to the list", "Make a token", "ui reader")
	if list := storeList(); !strings.Contains(list, "ui reader") {
		t.Fatalf("ASSERTION: esc on the question revoked the token:\n%s", list)
	}
	keys(tuitest.Enter)
	wait("the token page did not open again", "Revoke", "Grants: read.")
	if strings.Contains(term.Snapshot(), "Revoke ui reader?") {
		t.Fatalf("ASSERTION: the old question still shows when the page opens again:\n%s", term.Snapshot())
	}
	keys(tuitest.Down, tuitest.Down, tuitest.Enter)
	wait("enter on Revoke did not ask first", "Revoke ui reader?")
	keys(tuitest.Enter)
	wait("the revoke never finished", "Revoked the token.")
	if list := storeList(); strings.Contains(list, "ui reader") {
		t.Fatalf("ASSERTION: the store still lists the revoked token:\n%s", list)
	}
	wait("the page still shows the revoked token", "No tokens")
	railShot(t, term, "settings-agent-tokens-revoked")

	keys(tuitest.Ctrl('c'))
	gone("ctrl+c did not close the settings", "Make a token")
	openTokens := func() {
		t.Helper()
		keys(tuitest.Ctrl('b'), ",")
		wait("the settings never opened", "Settings")
		keys("/")
		if err := term.Type("agent tokens"); err != nil {
			t.Fatal(err)
		}
		wait("the search found no Agent tokens row", "Agent tokens  Daemon")
		keys(tuitest.Enter)
		wait("the Agent tokens page never opened", "Make a token")
	}
	openTokens()
	keys(tuitest.Enter)
	wait("the form never opened", "Grants", "Expires")
	keys(tuitest.Down)
	field("read")
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down)
	field("work")
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Enter)
	wait("the second token never showed on the page", "New token", "--token-file.")
	second := madeSecret(t, term.Snapshot())
	keys(tuitest.Ctrl('c'))
	gone("ctrl+c did not close the settings", "Make a token")
	openTokens()
	if s := term.Snapshot(); strings.Contains(s, second) || strings.Contains(s, "New token") {
		t.Fatalf("ASSERTION: the secret shows again after the settings closed:\n%s", s)
	}

	keys(tuitest.Enter)
	wait("the form never opened", "Ports", "Expires")
	keys(tuitest.Down, tuitest.Down)
	field("forward")
	keys(tuitest.Down, tuitest.Down)
	field("80x")
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Enter)
	wait("a port that is not a number was not refused on the page", "The token was not made. Port 80x is not a number.")
	keys(tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Up, tuitest.Enter, tuitest.Backspace, tuitest.Backspace, tuitest.Backspace)
	if err := term.Type("8080"); err != nil {
		t.Fatal(err)
	}
	keys(tuitest.Enter)
	keys(tuitest.Down, tuitest.Down, tuitest.Down, tuitest.Down)
	wait("the cursor is not on Make", "forward", "8080", "Make the token.")
	railShot(t, term, "settings-agent-tokens-forward-form")
	keys(tuitest.Enter)
	wait("the forward token never showed on the page", "New token", "--token-file.")
	if list := storeList(); !strings.Contains(list, "forward") || !strings.Contains(list, "8080") {
		t.Fatalf("ASSERTION: the store does not hold the forward token with its port:\n%s", list)
	}
	found := false
	for range 5 {
		keys(tuitest.Down)
		if term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "Ports: 8080.") }, 2*time.Second) == nil {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("ASSERTION: the token list never showed Ports: 8080.\n%s", term.Snapshot())
	}
	railShot(t, term, "settings-agent-tokens-forward-list")
}

func madeSecret(t *testing.T, screen string) string {
	t.Helper()
	m := trpTokenText.FindStringSubmatch(strings.Join(strings.Fields(screen), ""))
	if m == nil {
		t.Fatalf("no token on the screen:\n%s", screen)
	}
	return m[2][:24]
}
