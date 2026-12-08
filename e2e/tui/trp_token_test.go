package tuie2e

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var trpTokenText = regexp.MustCompile(`tt1_([a-z2-7]{16})_([a-z2-7]{52})`)

// TestTRPTokenStore drives the agent tokens of the TRP server through the CLI:
// make, list, revoke, and every refusal of a token that would grant nothing
// or more than its maker holds.
//
// How it could pass wrongly, and what holds each case:
//   - A token with no grant and no stream could be made and later grant
//     something by accident: the refusal must name it (default deny).
//   - attach and transfer reach past the grants: without admin they are
//     refused, and admin cannot be bound to a session. A grant other than
//     admin reaches the session of its holder, so it needs a session.
//   - A pane could mint a token with more than it holds: a pane without admin
//     is refused, and an admin pane is refused respond, which admin does not
//     imply. The admin pane then makes a read token, so the refusals are not
//     a pane that cannot reach the daemon at all.
//   - The secret could be kept: the token file must hold the hash and not the
//     secret, and only the owner may read it.
//   - A session bound by name would follow a new session with the old name:
//     after a rename, the token lists the new name.
//   - A revoke could leave the record: list must not show it, and a second
//     revoke must say no token has the id.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP agent tokens").
func TestTRPTokenStore(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	const sess = "work"
	mustCLI(t, base, "new", sess, "--detach")
	waitForSessionInfo(t, base, sess)
	var report strings.Builder
	build := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "build", "--no-focus", "--print-id"))
	writer := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "writer", "--no-focus", "--print-id", "--grants", "read,write"))
	admin := strings.TrimSpace(mustCLI(t, base, "new-window", "-s", sess, "admin", "--no-focus", "--print-id", "--grants", "admin"))

	refused := func(why, want string, args ...string) {
		t.Helper()
		out, err := tuiosCLI(t, base, append([]string{"server", "token", "create"}, args...)...)
		fmt.Fprintf(&report, "%s: %v\n%s\n", why, err, out)
		if err == nil || !strings.Contains(out, want) || trpTokenText.MatchString(out) {
			t.Fatalf("ASSERTION: %s was not refused with %q: %v\n%s", why, want, err, out)
		}
	}
	refused("no grant and no stream", "grant nothing")
	refused("attach without admin", "needs the admin grant", "--grants", "read", "--stream", "attach")
	refused("transfer without admin", "needs the admin grant", "--grants", "write", "--stream", "transfer")
	refused("admin bound to a session", "cannot be bound", "--grants", "admin", "--session", sess)
	refused("panes without a session", "give the session too", "--grants", "write", "--pane", build)
	refused("panes with only read", "write, fan or respond", "--grants", "read", "--session", sess, "--pane", build)
	refused("a pane of another session", "is not in session", "--grants", "write", "--session", sess, "--pane", "no-such-pane")
	refused("read without a session", "give the token a session", "--grants", "read")
	refused("an expiry over 30 days", "30 days", "--grants", "read", "--session", sess, "--expires", "31d")
	refused("an unknown grant", "unknown grant", "--grants", "root")

	bin := tuiosBin
	fromWriter := paneResult(t, paneRun(t, base, sess, writer, "writer-create", bin+" server token create --grants read --session "+sess), "the writer pane never ran create")
	fmt.Fprintf(&report, "a pane with read,write makes a read token:\n%s\n", fromWriter)
	if !strings.Contains(fromWriter, "needs the admin grant") || trpTokenText.MatchString(fromWriter) {
		t.Fatalf("ASSERTION: a pane without admin made a token:\n%s", fromWriter)
	}
	fromAdmin := paneResult(t, paneRun(t, base, sess, admin, "admin-respond", bin+" server token create --grants respond --session "+sess), "the admin pane never ran create")
	fmt.Fprintf(&report, "an admin pane makes a respond token:\n%s\n", fromAdmin)
	if !strings.Contains(fromAdmin, "cannot give more than its maker holds") || trpTokenText.MatchString(fromAdmin) {
		t.Fatalf("ASSERTION: an admin pane made a token with respond, which admin does not hold:\n%s", fromAdmin)
	}
	adminRead := paneResult(t, paneRun(t, base, sess, admin, "admin-read", bin+" server token create --grants read --session "+sess+" --label from-admin"), "the admin pane never ran create")
	fmt.Fprintf(&report, "control: an admin pane makes a read token:\n%s\n", adminRead)
	if !strings.Contains(adminRead, "EXIT=0") || !trpTokenText.MatchString(adminRead) {
		t.Fatalf("ASSERTION: the admin pane could not make a read token:\n%s", adminRead)
	}

	out := mustCLI(t, base, "server", "token", "create", "--label", "ci reader", "--grants", "read,write", "--session", sess, "--pane", "build", "--expires", "8h")
	fmt.Fprintf(&report, "create:\n%s\n", trpTokenText.ReplaceAllString(out, "tt1_${1}_<secret>"))
	m := trpTokenText.FindStringSubmatch(out)
	if m == nil || !strings.Contains(out, "shown only this time") {
		t.Fatalf("ASSERTION: create printed no token:\n%s", out)
	}
	id, secret := m[1], m[2]

	path := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp", "tokens.json")
	st, err := os.Stat(path)
	if err != nil {
		t.Fatalf("the token file: %v", err)
	}
	data, _ := os.ReadFile(path)
	if strings.Contains(string(data), secret) || !strings.Contains(string(data), id) {
		t.Fatalf("ASSERTION: the token file keeps the secret, or not the id:\n%s", data)
	}
	if st.Mode().Perm() != 0o600 {
		t.Fatalf("ASSERTION: the token file has mode %v, want 0600", st.Mode().Perm())
	}
	fmt.Fprintf(&report, "token file mode %v, holds the id and not the secret\n", st.Mode().Perm())

	var created struct {
		Scopes []string `json:"scopes"`
	}
	raw := mustCLI(t, base, "server", "token", "create", "--grants", "read", "--session", sess, "--json")
	if err := json.Unmarshal([]byte(raw), &created); err != nil || len(created.Scopes) != 2 || created.Scopes[0] != "read" || !strings.HasPrefix(created.Scopes[1], "session:") {
		t.Fatalf("ASSERTION: the scopes of a read token bound to a session are wrong: %v %s", err, raw)
	}

	list := mustCLI(t, base, "server", "token", "list")
	fmt.Fprintf(&report, "list:\n%s\n", list)
	if !strings.Contains(list, id) || !strings.Contains(list, "ci reader") || !strings.Contains(list, "read, write") || !strings.Contains(list, build[:8]) || strings.Contains(list, secret) {
		t.Fatalf("ASSERTION: list does not show the token, or shows its secret:\n%s", list)
	}

	mustCLI(t, base, "rename-session", sess, "renamed")
	list = mustCLI(t, base, "server", "token", "list")
	fmt.Fprintf(&report, "list after the session was renamed:\n%s\n", list)
	if !strings.Contains(list, "renamed") {
		t.Fatalf("ASSERTION: the token did not follow its session by id:\n%s", list)
	}

	out = mustCLI(t, base, "server", "token", "revoke", id)
	fmt.Fprintf(&report, "revoke:\n%s\n", out)
	list = mustCLI(t, base, "server", "token", "list")
	if strings.Contains(list, id) {
		t.Fatalf("ASSERTION: a revoked token is still listed:\n%s", list)
	}
	out, err = tuiosCLI(t, base, "server", "token", "revoke", id)
	fmt.Fprintf(&report, "revoke again: %v\n%s\n", err, out)
	if err == nil || !strings.Contains(out, "no token has id") {
		t.Fatalf("ASSERTION: a second revoke did not say the token is gone: %v\n%s", err, out)
	}
	saveText(t, "trp-token-store", trpTokenText.ReplaceAllString(report.String(), "tt1_${1}_<secret>"))
}
