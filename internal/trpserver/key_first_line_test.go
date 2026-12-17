package trpserver_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

// TestALaterKeyLineDoesNotWidenTheFirst gives one key a first line that sshd
// holds to a forced command, then a bare line. The key must not reach the main
// socket of the daemon.
func TestALaterKeyLineDoesNotWidenTheFirst(t *testing.T) {
	d := startFakeDaemon(t)
	k := newSigner(t)
	for _, first := range []string{
		`command="/usr/bin/rrsync -ro /srv",restrict,expiry-time="20991231"`,
		`command="/bin/true",restrict`,
		`command="tuios stdio-proxy --as laptop",restrict,permitopen="localhost:80"`,
	} {
		keys := filepath.Join(t.TempDir(), "authorized_keys")
		if err := os.WriteFile(keys, []byte(keyLine(first, k)+keyLine("", k)), 0o600); err != nil {
			t.Fatal(err)
		}
		srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		go func() { _ = srv.Serve(ctx) }()
		dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
		c, err := trpclient.Dial(dctx, trpclient.Options{Addr: srv.Addr().String(), Pin: srv.Pin(), Signers: []ssh.Signer{k}})
		dcancel()
		if err == nil {
			_, _ = c.Call("list-sessions", nil)
			_ = c.Close()
			t.Errorf("a key whose first line is %s connected through its later bare line", first)
		}
		cancel()
	}
	if n := d.mainConns(); n != 0 {
		t.Fatalf("the key reached the main socket %d times, want 0", n)
	}
}
