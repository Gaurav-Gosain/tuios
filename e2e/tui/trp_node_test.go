package tuie2e

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestTRPKeepsTheNodeAndConnectsByIt checks node ids: a client that connects
// by address and pin keeps the node id from Welcome in known_nodes, and then
// reaches the same server by tuios://NODE with no address and no pin.
//
// What it must do, and how each check could pass wrongly:
//   - The first connect gives a pin and an address. known_nodes then holds
//     the node id that the server wrote to its own record, with that
//     address. A node id the client made up, or one of another key, differs.
//   - tuios://NODE/ reaches the far daemon: list-sessions over it gives the
//     far session, which this client's own daemon does not have.
//   - A node id that the client never met is refused, so a link with a node
//     id can only reach a server the person reached before.
//   - A node id with a port is refused.
//   - --forget on the node drops the node and the pin of its address, and
//     the node URI is refused again.
//
// The artifact is trp-node.txt: each command and its output.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the client.Keep call in runConnect taken out, the test fails at
//     "known_nodes does not hold the node of the server".
func TestTRPKeepsTheNodeAndConnectsByIt(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	if len(srv.node) != 52 {
		t.Fatalf("ASSERTION: the server record has no node id: %q", srv.node)
	}

	var transcript strings.Builder
	run := func(args ...string) (string, error) {
		out, err := trpCLI(t, base, nil, args...)
		transcript.WriteString("$ tuios " + strings.Join(args, " ") + "\n" + out)
		if err != nil {
			transcript.WriteString("[exit: " + err.Error() + "]\n")
		}
		transcript.WriteString("\n")
		return out, err
	}
	defer func() {
		_ = os.WriteFile(filepath.Join(artifactDir(t), "trp-node.txt"), []byte(transcript.String()), 0o600)
	}()

	if out, err := run("connect", "--pin", srv.pin, srv.uri(""), "--call", "list-sessions"); err != nil || !strings.Contains(out, `"name":"work"`) {
		t.Fatalf("ASSERTION: connect by address and pin: %v: %s", err, out)
	}
	nodesPath := filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "trp", "known_nodes")
	nodes, _ := os.ReadFile(nodesPath)
	transcript.WriteString("known_nodes:\n" + string(nodes) + "\n")
	want := srv.node + " - 127.0.0.1:" + strconv.Itoa(srv.port)
	if !strings.Contains(string(nodes), want+"\n") {
		t.Fatalf("ASSERTION: known_nodes does not hold the node of the server: want %q in:\n%s", want, nodes)
	}

	byNode := "tuios://" + srv.node + "/"
	if out, err := run("connect", byNode, "--call", "list-sessions"); err != nil || !strings.Contains(out, `"name":"work"`) {
		t.Fatalf("ASSERTION: connect by node id: %v: %s", err, out)
	}

	stranger := "b" + strings.Repeat("a", 51)
	if out, err := run("connect", "tuios://"+stranger+"/", "--call", "list-sessions"); err == nil || !strings.Contains(out, "no address is kept for the node") {
		t.Fatalf("ASSERTION: a node id that the client never met was not refused: %v: %s", err, out)
	}
	if out, err := run("connect", "tuios://"+srv.node+":"+strconv.Itoa(srv.port)+"/", "--call", "list-sessions"); err == nil || !strings.Contains(out, "has no port") {
		t.Fatalf("ASSERTION: a node id with a port was not refused: %v: %s", err, out)
	}

	if out, err := run("connect", "--forget", byNode); err != nil || !strings.Contains(out, "Forgot the node") || !strings.Contains(out, "Forgot the pin") {
		t.Fatalf("ASSERTION: --forget on the node: %v: %s", err, out)
	}
	if out, err := run("connect", byNode, "--call", "list-sessions"); err == nil || !strings.Contains(out, "no address is kept for the node") {
		t.Fatalf("ASSERTION: the node URI worked after --forget: %v: %s", err, out)
	}
	if out, err := run("connect", srv.uri(""), "--call", "list-sessions"); err == nil || !strings.Contains(out, "no pin is kept") {
		t.Fatalf("ASSERTION: the pin of the address stayed after --forget on the node: %v: %s", err, out)
	}
}
