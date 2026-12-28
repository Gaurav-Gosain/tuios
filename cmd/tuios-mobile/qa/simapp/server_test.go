package simapp

import (
	"crypto/ed25519"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
)

// TestTheServerOfATest: the SSH server that a phone connects to takes one key,
// gives no shell, and ends with its test and the daemon behind it, also when the
// test is killed and cannot clean up.
func TestTheServerOfATest(t *testing.T) {
	m := startMachine(t, looks)
	key := func() (ssh.Signer, string) {
		public, private, err := ed25519.GenerateKey(nil)
		if err != nil {
			t.Fatal(err)
		}
		signer, err := ssh.NewSignerFromKey(private)
		if err != nil {
			t.Fatal(err)
		}
		line, err := ssh.NewPublicKey(public)
		if err != nil {
			t.Fatal(err)
		}
		return signer, string(ssh.MarshalAuthorizedKey(line))
	}
	mine, line := key()
	other, _ := key()
	m.allow(line)
	addr := m.listen()
	dial := func(k ssh.Signer) (*ssh.Client, error) {
		return ssh.Dial("tcp", addr, &ssh.ClientConfig{User: "qa", Auth: []ssh.AuthMethod{ssh.PublicKeys(k)}, HostKeyCallback: ssh.InsecureIgnoreHostKey(), Timeout: 5 * time.Second})
	}
	if host, _, err := net.SplitHostPort(addr); err != nil || host != "127.0.0.1" {
		t.Fatalf("the server listens on %s", addr)
	}
	if c, err := dial(other); err == nil {
		_ = c.Close()
		t.Fatal("the server takes another key")
	}
	c, err := dial(mine)
	if err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Shell(); err == nil {
		t.Fatal("the server gives a shell")
	}
	if s, err = c.NewSession(); err != nil {
		t.Fatal(err)
	}
	if out, _ := s.Output("echo from-a-shell"); len(out) > 0 && string(out) == "from-a-shell\n" {
		t.Fatal("the server runs the command of the client")
	}

	lives := func() bool { return m.command("list-windows", "-s", "web").Run() == nil }
	if !lives() {
		t.Fatal("the daemon does not answer before the test ends")
	}
	if err := m.leash.Close(); err != nil {
		t.Fatal(err)
	}
	m.until("the server ends with its test", func() bool {
		c, err := net.DialTimeout("tcp", addr, time.Second)
		if err == nil {
			_ = c.Close()
		}
		return err != nil
	})
	m.until("the daemon ends with its test", func() bool { return !lives() })
}
