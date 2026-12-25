package trpserver_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func refusalRig(t *testing.T, options string, lim trpserver.Limits) (dial func() (*trpclient.Client, error), counted <-chan struct{}) {
	t.Helper()
	d := startFakeDaemon(t)
	d.silent.Store(true)
	k := newSigner(t)
	keys := filepath.Join(t.TempDir(), "authorized_keys")
	if err := os.WriteFile(keys, []byte(keyLine(options, k)), 0o600); err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	logf := func(format string, args ...any) {
		if strings.HasPrefix(fmt.Sprintf(format, args...), "trp: new session from ") {
			select {
			case started <- struct{}{}:
			default:
			}
		}
	}
	srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock, Limits: lim, Logf: logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()
	return func() (*trpclient.Client, error) {
		dctx, stop := context.WithTimeout(ctx, 10*time.Second)
		defer stop()
		c, err := trpclient.Dial(dctx, trpclient.Options{Addr: srv.Addr().String(), Pin: srv.Pin(), Signers: []ssh.Signer{k}})
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		return c, err
	}, started
}

func attachReason(t *testing.T, c *trpclient.Client) error {
	t.Helper()
	nc, err := c.Attach()
	if err != nil {
		return err
	}
	_ = nc.SetDeadline(time.Now().Add(5 * time.Second))
	_, err = nc.Read(make([]byte, 1))
	return err
}

func wantReason(t *testing.T, what string, err error, want string) {
	t.Helper()
	if got, _ := trpclient.Refusal(err); !strings.HasPrefix(got, want) {
		t.Errorf("%s ended with %v, want the reason %q", what, err, want)
	}
}

// TestTheReasonOfTheServerReachesTheCaller: a key that opens host links only
// gets that reason from an attach, a verb and an upload.
func TestTheReasonOfTheServerReachesTheCaller(t *testing.T) {
	dial, _ := refusalRig(t, `command="tuios stdio-proxy --as laptop",restrict`, trpserver.Limits{})
	c, err := dial()
	if err != nil {
		t.Fatal(err)
	}
	wantReason(t, "the attach", attachReason(t, c), trplink.ReasonLinkOnly)
	_, err = c.Call("list-sessions", nil)
	wantReason(t, "the verb", err, trplink.ReasonLinkOnly)
	src := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		_, err = c.Put(t.Context(), src, "f", nil)
		wantReason(t, "the upload", err, trplink.ReasonLinkOnly)
	}
}

// TestASessionOverTheLimitEnds: the server closes a session over the limit of
// the key. The client gives that reason, and does not connect again and again.
//
// A dial returns before the server counts its session, so a second session can
// take the place of the first. The test waits until the first one is counted.
func TestASessionOverTheLimitEnds(t *testing.T) {
	dial, counted := refusalRig(t, "", trpserver.Limits{MaxSessions: 1})
	first, err := dial()
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-counted:
	case <-time.After(10 * time.Second):
		t.Fatal("the server never started the first session")
	}
	for range 10 {
		c, err := dial()
		if err == nil {
			err = attachReason(t, c)
		}
		wantReason(t, "the attach", err, trplink.ReasonSessions)
		if c, err = dial(); err == nil {
			_, err = c.CallWithTimeout("list-sessions", nil, 5*time.Second)
		}
		wantReason(t, "the verb", err, trplink.ReasonSessions)
	}
	if err := attachReason(t, first); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Errorf("the attach of the first session ended with %v", err)
	}
}
