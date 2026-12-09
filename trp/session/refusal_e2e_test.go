package session

import (
	"bytes"
	"context"
	"crypto/tls"
	"net"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

func authResultFor(t *testing.T, r *limitRig, blob []byte) string {
	t.Helper()
	ctx := ctx10(t)
	c, err := r.dialer().Dial(ctx, r.l.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.CloseWithError(0, "") }()
	st, err := openControl(ctx, c)
	if err != nil {
		t.Fatal(err)
	}
	a := Auth{Sig: blob}
	if err := frame.NewWriter(st).WriteFrame(frame.TypeAuth, a.Append(nil)); err != nil {
		t.Fatal(err)
	}
	_ = st.SetReadDeadline(time.Now().Add(5 * time.Second))
	rd := frame.NewReader(st)
	for {
		f, err := rd.Next()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if f.Type == frame.TypeAuthResult {
			var res AuthResult
			_ = res.Decode(f.Body)
			return res.Message
		}
	}
}

// TestE2EAuthRefusalDoesNotTellKeysApart is a security boundary test. A
// peer with no private key sends a proof that names a public key and
// carries a bad signature. The answer must be the same for a key the server
// takes and for a key it does not know, so the peer learns nothing about
// authorized_keys before it proves a key.
func TestE2EAuthRefusalDoesNotTellKeysApart(t *testing.T) {
	alice, mallory, carol := newSigner(t), newSigner(t), newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newLimitRig(t, cfg)
	forge := func(victim []byte) []byte {
		blob, err := SignProof(mallory, []byte("not the exporter"))
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Replace(blob, mallory.PublicKey().Marshal(), victim, 1)
	}
	known := authResultFor(t, r, forge(alice.PublicKey().Marshal()))
	unknown := authResultFor(t, r, forge(carol.PublicKey().Marshal()))
	t.Logf("authorized key: %q", known)
	t.Logf("unknown key:    %q", unknown)
	if known != unknown {
		t.Fatalf("a peer with no private key tells an authorized key from an unknown one: %q and %q", known, unknown)
	}
}

// TestE2EPendingFloodLeavesRoomForANewAddress: eight addresses that each
// hold all the setup connections one address may hold must not fill the
// server. A client with a valid key from another address still gets in.
func TestE2EPendingFloodLeavesRoomForANewAddress(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newLimitRig(t, cfg)
	_, port, _ := net.SplitHostPort(r.l.Addr().String())
	held, dialed := 0, 0
	for host := 2; host <= 9; host++ {
		for range transport.DefaultMaxPendingPerHost {
			d := net.Dialer{LocalAddr: &net.TCPAddr{IP: net.IPv4(127, 0, 0, byte(host))}, Timeout: 3 * time.Second}
			nc, err := d.Dial("tcp", net.JoinHostPort("127.0.0.1", port))
			if err != nil {
				continue
			}
			dialed++
			tc := tls.Client(nc, &tls.Config{InsecureSkipVerify: true, NextProtos: []string{transport.ALPN}, MinVersion: tls.VersionTLS13})
			if tc.Handshake() != nil {
				_ = nc.Close()
				continue
			}
			t.Cleanup(func() { _ = tc.Close() })
			held++
		}
	}
	if dialed < 8*transport.DefaultMaxPendingPerHost {
		t.Skipf("this system dialed only %d connections from 127.0.0.2 to 127.0.0.9", dialed)
	}
	time.Sleep(500 * time.Millisecond)
	t.Logf("held %d setup connections from 8 addresses, server pending %d", held, r.pending.Load())
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := r.dialer().Dial(ctx, r.l.Addr().String())
	if err == nil {
		_, err = Handshake(ctx, c, &ClientConfig{Signers: []ssh.Signer{alice}})
	}
	if err != nil {
		t.Fatalf("a client with a valid key could not connect while %d setup connections were held: %v", held, err)
	}
}
