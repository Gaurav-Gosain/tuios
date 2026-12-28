package droid

import (
	"crypto/ed25519"
	"crypto/rand"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/pairclient"
)

// TestMachine: the machine of the walk does what the steps count on, without a
// device.
func TestMachine(t *testing.T) {
	if os.Getenv("TUIOS_BIN") == "" {
		t.Skip("set TUIOS_BIN to a built tuios")
	}
	m := startMachine(t)
	m.open("alpha")
	if !m.has("alpha") || m.has("beta") {
		t.Fatalf("the panes are %+v", m.panes())
	}
	m.run("send-text", "-s", "shop", "-w", "alpha", "echo walk $((40+2))\n")
	soon(t, "the shell answers", func() bool { return strings.Contains(m.screen("alpha"), "walk 42") })
	m.run("close-window", "-s", "shop", m.id("alpha"))
	soon(t, "the pane closes", func() bool { return !m.has("alpha") })
	m.open("writer", "claude")
	soon(t, "the agent starts", func() bool { return strings.Contains(m.screen("writer"), "agent in") })
	m.agent("writer", "idle", "", "")
	m.talks("writer", 2)
	m.asks("tester", "go test ./...")
	soon(t, "the question waits", func() bool { return strings.Contains(m.run("list-attention", "--json"), "go test") })
	if got := m.answer("tester", 0); got != "" {
		t.Fatalf("an answer before one was given: %q", got)
	}
}

func soon(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); !ok(); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("not in 20 seconds: %s", what)
		}
	}
}

// TestMachinePairs: a device pairs with the link of tuios pair, and its key
// then opens the link that the pairing gave it.
func TestMachinePairs(t *testing.T) {
	if os.Getenv("TUIOS_BIN") == "" {
		t.Skip("set TUIOS_BIN to a built tuios")
	}
	m := startMachine(t)
	port := m.listen()
	p := m.pair(func(string) string { return "127.0.0.1" })
	_, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.NewSignerFromKey(private)
	if err != nil {
		t.Fatal(err)
	}
	link, err := pairclient.Parse(p.link)
	if err != nil {
		t.Fatal(err)
	}
	key := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(signer.PublicKey())))
	done := make(chan error, 1)
	go func() {
		_, err := link.Pair(t.Context(), "tablet", key)
		done <- err
	}()
	if code := p.accept(t, func() {}); code != link.Check(key) {
		t.Fatalf("the machine shows %s and the device %s", code, link.Check(key))
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	m.allow()
	c, err := ssh.Dial("tcp", "127.0.0.1:"+port, &ssh.ClientConfig{User: "qa", Auth: []ssh.AuthMethod{ssh.PublicKeys(signer)}, HostKeyCallback: ssh.InsecureIgnoreHostKey()})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.StdinPipe(); err != nil {
		t.Fatal(err)
	}
	if err := s.Start("anything"); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- s.Wait() }()
	select {
	case err := <-ended:
		t.Fatalf("the link of the paired key ends at once: %v", err)
	case <-time.After(1500 * time.Millisecond):
	}
}
