package trpserver_test

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

type linkPeer struct {
	Peer   string `json:"peer"`
	Pinned bool   `json:"pinned"`
}

type fakeDaemon struct {
	sock  string
	peers chan linkPeer
	mu    sync.Mutex
	main  int

	silent    atomic.Bool
	serveMain func(net.Conn)
	serveLink func(net.Conn, *bufio.Reader)
}

func startFakeDaemon(t *testing.T) *fakeDaemon {
	dir, err := os.MkdirTemp("", "trpl")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	d := &fakeDaemon{sock: filepath.Join(dir, "d.sock"), peers: make(chan linkPeer, 16)}
	link, err := net.Listen("unix", d.sock+".link")
	if err != nil {
		t.Fatal(err)
	}
	mainLn, err := net.Listen("unix", d.sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = link.Close(); _ = mainLn.Close() })
	go func() {
		for {
			c, err := mainLn.Accept()
			if err != nil {
				return
			}
			d.mu.Lock()
			d.main++
			serve := d.serveMain
			d.mu.Unlock()
			if serve != nil {
				go serve(c)
				continue
			}
			if d.silent.Load() {
				t.Cleanup(func() { _ = c.Close() })
				continue
			}
			_ = c.Close()
		}
	}()
	go func() {
		for {
			c, err := link.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = c.Close() }()
				br := bufio.NewReader(c)
				line, err := br.ReadBytes('\n')
				if err != nil {
					return
				}
				var req struct {
					Params linkPeer `json:"params"`
				}
				_ = jsonx.Unmarshal(line, &req)
				d.peers <- req.Params
				_, _ = io.WriteString(c, `{"id":0,"result":{}}`+"\n")
				d.mu.Lock()
				serve := d.serveLink
				d.mu.Unlock()
				if serve != nil {
					serve(c, br)
					return
				}
				_, _ = io.Copy(c, br)
			}()
		}
	}()
	return d
}

func (d *fakeDaemon) mainConns() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.main
}

func newSigner(t *testing.T) ssh.Signer {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	s, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func keyLine(options string, s ssh.Signer) string {
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(s.PublicKey())))
	if options != "" {
		line = options + " " + line
	}
	return line + "\n"
}

func echo(t *testing.T, c net.Conn) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := io.WriteString(c, "ping"); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 4)
	if _, err := io.ReadFull(c, b); err != nil || string(b) != "ping" {
		t.Fatalf("the link stream did not echo: %q %v", b, err)
	}
}

func refused(t *testing.T, c net.Conn, want string) {
	t.Helper()
	_ = c.SetDeadline(time.Now().Add(10 * time.Second))
	b, err := io.ReadAll(io.LimitReader(c, 4096))
	if !strings.Contains(string(b), want) && (err == nil || !strings.Contains(err.Error(), want)) {
		t.Fatalf("ASSERTION: the stream was not refused with %q: %q %v", want, b, err)
	}
}

// TestLinkStreamsHoldTheirKeys checks who may open a host link stream over
// TRP, and what the daemon is told about the hub.
//
// How it could pass wrongly, and what holds each case:
//   - A link-only key could reach the daemon some other way: the fake
//     daemon counts every connection to its main socket, and the count must
//     stay zero after the key tried a daemon stream, an attach and a verb.
//   - A link-only key could claim another name: it sends from=mallory, and
//     the daemon must be told laptop, pinned.
//   - The attach of a host link could go to the main socket, which has no
//     link policy: the daemon must see it on the link socket, with the name
//     of the hub.
//   - The refusals could be a server that takes no link stream at all: a
//     plain key opens one and the daemon sees the name the hub claimed.
//   - A forced command other than the proxy, or restrict with no command,
//     could be taken as a plain key: both must fail to connect.
//   - An agent token with every stream and admin could open a link stream:
//     it must be refused, and the daemon must see no new link connection.
func TestLinkStreamsHoldTheirKeys(t *testing.T) {
	d := startFakeDaemon(t)
	plain, link, other, restricted, shell := newSigner(t), newSigner(t), newSigner(t), newSigner(t), newSigner(t)
	dir := t.TempDir()
	keys := filepath.Join(dir, "authorized_keys")
	body := keyLine("", plain) +
		keyLine(`command="'/opt/My Apps/tuios' stdio-proxy --as laptop",restrict`, link) +
		keyLine(`command="sh -c tuios stdio-proxy --as laptop",restrict`, shell) +
		keyLine(`command="bash",restrict`, other) +
		keyLine("restrict", restricted)
	if err := os.WriteFile(keys, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	store := &trptoken.Store{Path: filepath.Join(dir, "tokens.json")}
	tok, _, err := store.Create(trptoken.Spec{Grants: []string{"admin"}, Streams: trptoken.StreamNames}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: d.sock, Tokens: store})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = srv.Serve(ctx) }()

	dial := func(o trpclient.Options) (*trpclient.Client, error) {
		o.Addr, o.Pin = srv.Addr().String(), srv.Pin()
		dctx, dcancel := context.WithTimeout(ctx, 10*time.Second)
		defer dcancel()
		c, err := trpclient.Dial(dctx, o)
		if err == nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		return c, err
	}
	nextPeer := func() linkPeer {
		t.Helper()
		select {
		case p := <-d.peers:
			return p
		case <-time.After(10 * time.Second):
			t.Fatal("the daemon saw no link connection")
		}
		return linkPeer{}
	}

	pc, err := dial(trpclient.Options{Signers: []ssh.Signer{plain}})
	if err != nil {
		t.Fatal(err)
	}
	lc, err := pc.OpenLink(ctx, federation.StreamOpen{From: "hub"})
	if err != nil {
		t.Fatal(err)
	}
	echo(t, lc)
	if p := nextPeer(); p.Peer != "hub" || p.Pinned {
		t.Fatalf("ASSERTION: a plain key's link told the daemon %+v, want hub, not pinned", p)
	}

	kc, err := dial(trpclient.Options{Signers: []ssh.Signer{link}})
	if err != nil {
		t.Fatal(err)
	}
	klc, err := kc.OpenLink(ctx, federation.StreamOpen{From: "mallory"})
	if err != nil {
		t.Fatal(err)
	}
	echo(t, klc)
	if p := nextPeer(); p.Peer != "laptop" || !p.Pinned {
		t.Fatalf("ASSERTION: a link-only key claimed %+v, want laptop, pinned", p)
	}
	hc, err := dial(trpclient.Options{Signers: []ssh.Signer{plain}, HostAttach: true})
	if err != nil {
		t.Fatal(err)
	}
	hat, err := hc.AttachLink(federation.StreamOpen{From: "hub"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hat.Close() }()
	if p := nextPeer(); p.Peer != "hub" || p.Pinned {
		t.Fatalf("ASSERTION: the attach of a host link told the daemon %+v, want hub, not pinned", p)
	}
	if n := d.mainConns(); n != 0 {
		t.Fatalf("ASSERTION: the attach of a host link reached the main socket %d times", n)
	}
	ds, err := kc.Open(ctx, daemonclient.OpenOptions{})
	if err != nil {
		t.Fatal(err)
	}
	refused(t, ds, "host link streams only")
	if at, err := kc.Attach(); err == nil {
		_ = at.SetDeadline(time.Now().Add(10 * time.Second))
		if b, _ := io.ReadAll(io.LimitReader(at, 4096)); len(b) > 0 {
			t.Fatalf("ASSERTION: a link-only key got %d bytes from an attach", len(b))
		}
	}
	if _, err := kc.Call("list-sessions", nil); err == nil || !strings.Contains(err.Error(), "host link streams only") {
		t.Fatalf("ASSERTION: a link-only key ran a verb: %v", err)
	}
	if n := d.mainConns(); n != 0 {
		t.Fatalf("ASSERTION: a link-only key reached the main socket %d times", n)
	}

	for name, s := range map[string]ssh.Signer{"another forced command": other, "restrict with no command": restricted, "a shell around the proxy": shell} {
		if _, err := dial(trpclient.Options{Signers: []ssh.Signer{s}}); err == nil {
			t.Fatalf("ASSERTION: a key with %s connected", name)
		}
	}

	tc, err := dial(trpclient.Options{Token: []byte(tok)})
	if err != nil {
		t.Fatal(err)
	}
	tlc, err := tc.OpenLink(ctx, federation.StreamOpen{From: "hub"})
	if err != nil {
		t.Fatal(err)
	}
	_ = tlc.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := tlc.Read(make([]byte, 1)); !errors.Is(err, trpclient.ErrLinkRefused) {
		t.Fatalf("ASSERTION: an agent token opened a link stream: %v", err)
	}
	select {
	case p := <-d.peers:
		t.Fatalf("ASSERTION: an agent token reached the link socket as %+v", p)
	default:
	}
}
