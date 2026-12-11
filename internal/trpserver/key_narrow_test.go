package trpserver_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func TestNarrowedKeyLosesItsLiveSession(t *testing.T) {
	d := startFakeDaemon(t)
	k := newSigner(t)
	keys := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(keys, []byte(keyLine("", k)), 0o600); err != nil {
		t.Fatal(err)
	}
	srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()
	dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
	c, err := trpclient.Dial(dctx, trpclient.Options{Addr: srv.Addr().String(), Pin: srv.Pin(), Signers: []ssh.Signer{k}})
	dcancel()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	_, _ = c.Call("list-sessions", nil)
	if n := d.mainConns(); n != 1 {
		t.Fatalf("a plain key reached the main socket %d times, want 1", n)
	}

	if err := os.WriteFile(keys, []byte(keyLine(`command="tuios stdio-proxy --as laptop",restrict`, k)), 0o600); err != nil {
		t.Fatal(err)
	}
	var last error
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		_, last = c.Call("list-sessions", nil)
		if last != nil && strings.Contains(last.Error(), "host link streams only") {
			break
		}
	}
	if last == nil || !strings.Contains(last.Error(), "host link streams only") {
		t.Fatalf("ASSERTION: after the key became link-only, a verb got %v", last)
	}
	before := d.mainConns()
	for range 3 {
		_, _ = c.Call("list-sessions", nil)
	}
	if n := d.mainConns(); n != before {
		t.Fatalf("ASSERTION: a link-only key reached the main socket %d more times", n-before)
	}
}
