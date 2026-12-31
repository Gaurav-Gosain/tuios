package tuie2e

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"testing"
	"time"

	"tuios.dev/trp/relay"
	"tuios.dev/trp/transport"
)

type relayRecord struct{ URL, Pin string }

var relayLine = regexp.MustCompile(`TRP relay on \S+ .*URL: (\S+)\. (?:Pin: (\S+)\. )?Machines in the allow file`)

func lastRelayLine(log string) (relayRecord, bool) {
	m := relayLine.FindAllStringSubmatch(log, -1)
	if len(m) == 0 {
		return relayRecord{}, false
	}
	return relayRecord{URL: m[len(m)-1][1], Pin: m[len(m)-1][2]}, true
}

// TestTRPRelayPassesPacketsAndRefusesStrangers runs a scratch 'tuios relay'
// and drives it with the relay client of tuios.dev/trp: a server homes, a
// client with a ticket from the server trades packets with it, and a
// stranger is refused.
//
// What it must do, and how each check could pass wrongly:
//   - 300 packets go each way in lock step, and each side gets every packet
//     in order with the other side as the source. A relay that drops, mixes or forges the
//     source fails the count, the order or the source.
//   - A stranger with no ticket that sends to the server gets PeerGone
//     "ticket refused", and the server gets no packet from it. A relay that
//     routes without the ticket check passes the packet, and the test fails
//     on the packet the server got.
//   - The stranger with the ticket of the client (a stolen ticket) is
//     refused the same way.
//   - The stranger gets the same answer for a node that is not homed, so it
//     does not learn which servers are connected.
//   - The stranger cannot home: its node id is not in the allow file.
//   - On SIGTERM the relay sends Restarting to both peers.
//   - The relay log ends with the counters, and they agree with what the
//     test did.
//
// The artifacts are trp-relay.log (the relay log with its counters) and
// trp-relay.txt (each step and its result).
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the ticket check in Server.routeLocked in trp/relay/conn.go taken out,
//     the test fails at "a packet of the stranger reached the server".
func TestTRPRelayPassesPacketsAndRefusesStrangers(t *testing.T) {
	base := t.TempDir()
	key := func() ed25519.PrivateKey {
		_, k, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	serverKey, clientKey, strangerKey := key(), key(), key()
	serverNode, clientNode, strangerNode := relay.NodeOf(serverKey), relay.NodeOf(clientKey), relay.NodeOf(strangerKey)

	var transcript strings.Builder
	step := func(format string, args ...any) {
		fmt.Fprintf(&transcript, format+"\n", args...)
	}
	art := artifactDir(t)
	defer func() { _ = os.WriteFile(filepath.Join(art, "trp-relay.txt"), []byte(transcript.String()), 0o600) }()

	allowPath := filepath.Join(t.TempDir(), "relay-nodes")
	if err := os.WriteFile(allowPath, []byte("# the server of this test\n"+serverNode.String()+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	logPath := filepath.Join(art, "trp-relay.log")
	logFile, err := os.Create(logPath)
	if err != nil {
		t.Fatalf("create the relay log: %v", err)
	}
	cmd := exec.Command(tuiosBin, "relay", "--listen", "127.0.0.1:0", "--allow-nodes", allowPath, "--stats-every", "0")
	cmd.Dir = workDirIn(t, base)
	cmd.Env = trpEnv(base)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		t.Fatalf("start tuios relay: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-done
		_ = logFile.Close()
	})

	var rec relayRecord
	waitUntil(t, "tuios relay never said that it runs", bootTimeout, func() (bool, string) {
		log := trpReadLog(logPath)
		var ok bool
		rec, ok = lastRelayLine(log)
		return ok, log
	})
	pin, err := transport.ParsePin(rec.Pin)
	if err != nil {
		t.Fatalf("the relay record has no pin: %q", rec.Pin)
	}
	step("relay %s pin %s", rec.URL, rec.Pin)

	dial := func(k ed25519.PrivateKey, home bool) (*relay.Client, error) {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		c, err := relay.Dial(ctx, relay.ClientConfig{URL: rec.URL, Key: k, Home: home, Pin: pin, Build: "e2e"})
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		return c, err
	}
	next := func(c *relay.Client, what string) relay.Event {
		t.Helper()
		select {
		case ev, ok := <-c.Events():
			if !ok {
				t.Fatalf("ASSERTION: the connection ended while waiting for %s: %v", what, c.Err())
			}
			return ev
		case <-time.After(10 * time.Second):
			t.Fatalf("ASSERTION: no %s within 10 s", what)
		}
		return relay.Event{}
	}

	srv, err := dial(serverKey, true)
	if err != nil {
		t.Fatalf("ASSERTION: the server in the allow file cannot home: %v", err)
	}
	step("server %s homed", serverNode)
	cli, err := dial(clientKey, false)
	if err != nil {
		t.Fatalf("ASSERTION: the client cannot connect: %v", err)
	}
	ticket := relay.IssueTicket(serverKey, clientNode, time.Now().Add(relay.TicketLifetime))
	if err := cli.SendTicket(ticket); err != nil {
		t.Fatal(err)
	}
	step("client %s gave a ticket from the server", clientNode)

	const n = 300
	for i := range n {
		if err := cli.Send(serverNode, 0, fmt.Appendf(nil, "client to server %d", i)); err != nil {
			t.Fatal(err)
		}
		ev := next(srv, "a packet of the client")
		if ev.Kind != relay.EventPacket || ev.Peer != clientNode || string(ev.Packet) != fmt.Sprintf("client to server %d", i) {
			t.Fatalf("ASSERTION: packet %d at the server: kind %d from %s: %q", i, ev.Kind, ev.Peer, ev.Packet)
		}
		if err := srv.Send(clientNode, 0, fmt.Appendf(nil, "server to client %d", i)); err != nil {
			t.Fatal(err)
		}
		ev = next(cli, "a packet of the server")
		if ev.Kind != relay.EventPacket || ev.Peer != serverNode || string(ev.Packet) != fmt.Sprintf("server to client %d", i) {
			t.Fatalf("ASSERTION: packet %d at the client: kind %d from %s: %q", i, ev.Kind, ev.Peer, ev.Packet)
		}
	}
	step("%d packets went each way, in order", n)

	if _, err := dial(strangerKey, true); err == nil {
		t.Fatal("ASSERTION: a node that is not in the allow file homed")
	} else {
		step("stranger home refused: %v", err)
	}
	str, err := dial(strangerKey, false)
	if err != nil {
		t.Fatalf("ASSERTION: the stranger cannot connect as a peer: %v", err)
	}
	expectGone := func(what string, peer transport.NodeID, reason relay.GoneReason) {
		t.Helper()
		ev := next(str, what)
		if ev.Kind != relay.EventPeerGone || ev.Peer != peer || ev.Reason != reason {
			t.Fatalf("ASSERTION: %s: got kind %d for %s (%s), want PeerGone %s", what, ev.Kind, ev.Peer, ev.Reason, reason)
		}
		step("stranger: %s: PeerGone %s", what, ev.Reason)
	}
	noPacketAtServer := func() {
		t.Helper()
		select {
		case ev := <-srv.Events():
			t.Fatalf("ASSERTION: a packet of the stranger reached the server: kind %d from %s: %q", ev.Kind, ev.Peer, ev.Packet)
		case <-time.After(500 * time.Millisecond):
		}
	}
	if err := str.Send(serverNode, 0, []byte("stranger with no ticket")); err != nil {
		t.Fatal(err)
	}
	noPacketAtServer()
	expectGone("send with no ticket", serverNode, relay.GoneTicketRefused)
	if err := str.SendTicket(ticket); err != nil {
		t.Fatal(err)
	}
	expectGone("the ticket of the client", serverNode, relay.GoneTicketRefused)
	var nobody transport.NodeID
	nobody[0] = 7
	if err := str.Send(nobody, 0, []byte("anyone there")); err != nil {
		t.Fatal(err)
	}
	expectGone("send to a node that is not homed", nobody, relay.GoneTicketRefused)
	pause(t, "the relay sends one PeerGone a second for a node", 1100*time.Millisecond)
	if err := str.Send(serverNode, 0, []byte("stranger again")); err != nil {
		t.Fatal(err)
	}
	noPacketAtServer()
	expectGone("send after the stolen ticket", serverNode, relay.GoneTicketRefused)
	step("the server got no packet from the stranger %s", strangerNode)

	if err := cmd.Process.Signal(syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	for _, c := range []*relay.Client{srv, cli} {
		ev := next(c, "Restarting")
		if ev.Kind != relay.EventRestarting || ev.Restarting.ReconnectInMS == 0 {
			t.Fatalf("ASSERTION: the relay stopped with no Restarting: kind %d", ev.Kind)
		}
	}
	step("both peers got Restarting")
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("ASSERTION: the relay did not stop after SIGTERM")
	}

	logText, _ := os.ReadFile(logPath)
	var stats relay.Stats
	for line := range strings.Lines(string(logText)) {
		if _, js, ok := strings.Cut(line, "relay: stats "); ok {
			if err := json.Unmarshal([]byte(js), &stats); err != nil {
				t.Fatalf("ASSERTION: the counters line is not JSON: %q", line)
			}
		}
	}
	step("counters %+v", stats)
	if stats.Packets != 2*n || stats.HomesRefused != 1 || stats.TicketsRefused != 1 || stats.TicketsAccepted != 1 || stats.PeerGone != 4 || stats.DroppedQueue != 0 || stats.DroppedRate != 0 {
		t.Fatalf("ASSERTION: the counters do not agree with the test: %+v\nlog:\n%s", stats, logText)
	}
}

// TestTRPRelayTakesTheSocketOfSystemd starts the relay with an open socket, as a
// systemd socket unit does, so the service can run in a network with no way out.
//
//   - The relay answers on that socket. A relay that opens a socket of its own
//     leaves the request without an answer.
//   - With a LISTEN_PID of another process, the relay stops with an error. It
//     must not take a file that was not meant for it.
func TestTRPRelayTakesTheSocketOfSystemd(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	start := func(pid string) (*exec.Cmd, *os.File) {
		f, err := ln.(*net.TCPListener).File()
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = f.Close() }()
		log, err := os.Create(filepath.Join(artifactDir(t), "relay-"+strings.Trim(pid, "$")+".log"))
		if err != nil {
			t.Fatal(err)
		}
		base := t.TempDir()
		cmd := exec.Command("sh", "-c", "LISTEN_PID="+pid+" LISTEN_FDS=1 exec \"$0\" relay --listen systemd --behind-proxy --url https://relay.example.net/tuios/relay", tuiosBin)
		cmd.Dir, cmd.Env, cmd.ExtraFiles = workDirIn(t, base), trpEnv(base), []*os.File{f}
		cmd.Stdout, cmd.Stderr = log, log
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = cmd.Process.Kill(); _ = log.Close() })
		return cmd, log
	}

	other, log := start("1")
	if err := other.Wait(); err == nil || !strings.Contains(trpReadLog(log.Name()), "systemd gave no socket") {
		t.Fatalf("a relay with a socket for another process ended with %v:\n%s", err, trpReadLog(log.Name()))
	}

	_, log = start("$$")
	client := http.Client{Timeout: bootTimeout}
	resp, err := client.Get("http://" + ln.Addr().String() + "/tuios/relay")
	if err != nil {
		t.Fatalf("no answer on the socket: %v\n%s", err, trpReadLog(log.Name()))
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusUpgradeRequired {
		t.Fatalf("the relay answered %s, want 426", resp.Status)
	}
}
