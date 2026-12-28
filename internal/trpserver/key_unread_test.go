package trpserver_test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

// TestASessionOutlivesAShortReadErrorOfTheKeys: a key file that is away for a
// moment does not end the session of its key. A key that leaves the file ends
// it, and so does a file that stays away.
func TestASessionOutlivesAShortReadErrorOfTheKeys(t *testing.T) {
	for name, remove := range map[string]func(keys string) error{
		"the key leaves the file": func(keys string) error { return os.WriteFile(keys, []byte("# no keys\n"), 0o600) },
		"the file stays away":     os.Remove,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := startFakeDaemon(t)
			k := newSigner(t)
			keys := filepath.Join(t.TempDir(), "authorized_keys")
			if err := os.WriteFile(keys, []byte(keyLine("", k)), 0o600); err != nil {
				t.Fatal(err)
			}
			ended := make(chan struct{}, 16)
			logf := func(format string, args ...any) {
				if strings.Contains(fmt.Sprintf(format, args...), "the authorized_keys line of key") {
					ended <- struct{}{}
				}
			}
			srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock, Logf: logf})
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

			if err := os.Rename(keys, keys+".away"); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ended:
				t.Fatal("ASSERTION: the session ended while the file was away for a moment")
			case <-time.After(2500 * time.Millisecond):
			}
			if err := os.Rename(keys+".away", keys); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ended:
				t.Fatal("ASSERTION: the session ended after the file came back")
			case <-time.After(4 * time.Second):
			}
			if err := remove(keys); err != nil {
				t.Fatal(err)
			}
			select {
			case <-ended:
			case <-time.After(20 * time.Second):
				t.Fatal("ASSERTION: the session goes on without its key")
			}
		})
	}
}
