package tuie2e

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestTRPTokenForwardPorts gives agent tokens the forward stream, with and
// without a port allow list, and opens forwards with them over a real TRP
// server. The client holds no SSH key the server takes.
//
// How it could pass wrongly, and what holds each case:
//   - A token with forward and one port could reach every port: it forwards
//     its port and gets the answer of the far program, and it is refused a
//     second port where a program listens too. The refusal must name the
//     port, and the server must log no forward to that port.
//   - The second port could fail for a reason other than the token: an admin
//     token with forward and no port list reaches it, as a control.
//   - A token without the forward stream could open a forward: a read token
//     is refused with the reason, and the port it asked for is a port the
//     first token reaches, as a control.
//   - A token could get every port with no admin: forward with no port list
//     and no admin is refused when it is made, and so is a port list with no
//     forward stream.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP forwards of agent
// tokens").
func TestTRPTokenForwardPorts(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	mustCLI(t, base, "new", "work", "--detach")
	waitForSessionInfo(t, base, "work")
	srv := startTRPServer(t, base)
	art := artifactDir(t)
	var report strings.Builder
	defer func() {
		fmt.Fprintf(&report, "--- the TRP server log\n%s", trpReadLog(srv.log))
		_ = os.WriteFile(filepath.Join(art, "trp-token-forward.txt"), []byte(report.String()), 0o644)
	}()

	allowed := farEcho(t)
	other := farEcho(t)
	mint := func(args ...string) string {
		t.Helper()
		out := mustCLI(t, base, append([]string{"server", "token", "create"}, args...)...)
		fmt.Fprintf(&report, "$ tuios server token create %s\n%s\n", strings.Join(args, " "), trpTokenText.ReplaceAllString(out, "tt1_<secret>"))
		m := trpTokenText.FindStringSubmatch(out)
		if m == nil {
			t.Fatalf("create printed no token:\n%s", out)
		}
		return m[0]
	}
	notMade := func(name, want string, args ...string) {
		t.Helper()
		out, err := tuiosCLI(t, base, append([]string{"server", "token", "create"}, args...)...)
		fmt.Fprintf(&report, "%s: $ tuios server token create %s: %v\n%s\n", name, strings.Join(args, " "), err, out)
		if err == nil || !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: %s: the token was made, or refused without %q: %v\n%s", name, want, err, out)
		}
	}
	porter := mint("--stream", "forward", "--port", strconv.Itoa(allowed), "--label", "porter")
	opener := mint("--grants", "admin", "--stream", "forward", "--label", "opener")
	reader := mint("--grants", "read", "--session", "work", "--label", "reader")

	listed := mustCLI(t, base, "server", "token", "list")
	fmt.Fprintf(&report, "$ tuios server token list\n%s\n", listed)
	if !strings.Contains(listed, strconv.Itoa(allowed)) {
		t.Fatalf("ASSERTION: the token list does not show the port of porter:\n%s", listed)
	}

	forwardOK := func(name, tok string, port int) {
		t.Helper()
		_, addr := startTRPForwardWith(t, base, []string{"TUIOS_TRP_TOKEN=" + tok}, "--pin", srv.pin, srv.uri(""), "--forward", strconv.Itoa(port), "--local", "0")
		line := name + " says hello"
		got := askThrough(t, addr, line)
		fmt.Fprintf(&report, "%s: forward to %d: sent %q, got %q\n", name, port, line, got)
		if got != "far:"+line {
			t.Fatalf("ASSERTION: %s: the forward to %d answered %q, want %q", name, port, got, "far:"+line)
		}
	}
	forwardRefused := func(name, want, tok string, port int) {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, tuiosBin, "connect", "--pin", srv.pin, srv.uri(""), "--forward", strconv.Itoa(port), "--local", "0")
		cmd.Dir = workDirIn(t, base)
		cmd.Env = trpEnv(base, "TUIOS_TRP_TOKEN="+tok)
		ownTuiosEnvGuard(t, cmd.Env)
		outb, err := cmd.CombinedOutput()
		out := string(outb)
		fmt.Fprintf(&report, "%s: forward to %d: %v\n%s\n", name, port, err, out)
		if err == nil || !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: %s: the forward to %d was not refused with %q: %v\n%s", name, port, want, err, out)
		}
	}

	forwardOK("porter", porter, allowed)
	forwardRefused("porter", "does not allow a forward to port "+strconv.Itoa(other), porter, other)
	log := trpReadLog(srv.log)
	if !strings.Contains(log, "refused a forward to port "+strconv.Itoa(other)) {
		t.Fatalf("ASSERTION: the server log does not show the refusal of port %d:\n%s", other, log)
	}
	if strings.Contains(log, "a forward to port "+strconv.Itoa(other)+" opened") {
		t.Fatalf("ASSERTION: the server opened a forward to port %d for porter:\n%s", other, log)
	}
	forwardOK("opener (control: the other port answers)", opener, other)

	forwardRefused("reader", "the agent token does not allow the stream forward", reader, allowed)

	notMade("forward to every port with no admin", "needs the admin grant", "--stream", "forward")
	notMade("ports with no forward stream", "ports need the stream forward", "--grants", "admin", "--port", "8080")
	notMade("port out of range", "65535", "--stream", "forward", "--port", "70000")
}
