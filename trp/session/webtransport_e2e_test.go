package session

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/transport"
)

func TestBindingValueVectors(t *testing.T) {
	data, err := os.ReadFile("../testdata/binding.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Name     string `json:"name"`
			Nonce    string `json:"nonce"`
			CertHash string `json:"cert_hash"`
			Value    string `json:"value"`
		} `json:"vectors"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	if len(file.Vectors) == 0 {
		t.Fatal("testdata/binding.json has no vectors")
	}
	for _, v := range file.Vectors {
		nonce, err1 := hex.DecodeString(v.Nonce)
		h, err2 := hex.DecodeString(v.CertHash)
		if err1 != nil || err2 != nil || len(h) != sha256.Size {
			t.Fatalf("%s: bad hex", v.Name)
		}
		if got := hex.EncodeToString(BindingValue(nonce, [sha256.Size]byte(h))); got != v.Value {
			t.Errorf("%s: BindingValue = %s, want %s", v.Name, got, v.Value)
		}
	}
}

type wtRig struct {
	*rig
	url  string
	hash [sha256.Size]byte
}

func newWTRig(t *testing.T, cfg *ServerConfig) *wtRig {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	l, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{WebTransport: true})
	if err != nil {
		t.Fatal(err)
	}
	r := &rig{l: l, id: id, cfg: cfg, results: make(chan acceptResult, 16), addr: l.Addr().String(), conns: make(chan transport.Conn, 16)}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() {
		cancel()
		_ = l.Shutdown()
	})
	go func() {
		for {
			c, err := l.Accept(ctx)
			if err != nil {
				return
			}
			r.conns <- c
			go func() {
				s, err := Accept(ctx, c, cfg)
				r.results <- acceptResult{s, err}
			}()
		}
	}()
	hashes := l.WebTransportCertHashes()
	if len(hashes) != 1 {
		t.Fatalf("the listener has %d WebTransport certificates, want 1", len(hashes))
	}
	return &wtRig{rig: r, url: "https://" + r.addr + transport.WebTransportPath, hash: hashes[0]}
}

func (r *wtRig) dialWT(t *testing.T, hash [sha256.Size]byte) (transport.Conn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := transport.DialWebTransport(ctx, r.url, hash)
	if err == nil {
		t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	}
	return c, err
}

func TestE2EWebTransportKeyProof(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newWTRig(t, cfg)
	c, err := r.dialWT(t, r.hash)
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind() != transport.KindWebTransport {
		t.Fatalf("kind %v", c.Kind())
	}
	cs, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{alice}})
	if err != nil {
		t.Fatal(err)
	}
	res := r.next(t)
	if res.err != nil {
		t.Fatal(res.err)
	}
	if res.s.Conn.Kind() != transport.KindWebTransport || cs.ID != res.s.ID {
		t.Fatalf("server session on %v, id %x, client id %x", res.s.Conn.Kind(), res.s.ID, cs.ID)
	}
	if _, err := res.s.Conn.ExportKeyingMaterial(ExporterLabel, nil, ExporterLen); !errors.Is(err, transport.ErrNoExporter) {
		t.Fatalf("the WebTransport carrier gave an exporter value: %v", err)
	}
}

func TestE2EWebTransportRefusesAnotherCertificate(t *testing.T) {
	r := newWTRig(t, &ServerConfig{Authorizer: authorizedFile(t), TokenKey: NewTokenKey()})
	other := r.hash
	other[0] ^= 1
	if _, err := r.dialWT(t, other); err == nil {
		t.Fatal("the dialer accepted a certificate with another hash")
	}
}

// The negative controls of section 5.6: a proof over another nonce or another
// certificate hash, and the exporter value a non-browser client signs, are
// all refused. Only the binding value of this connection is accepted.
func TestE2EWebTransportProofIsBoundToNonceAndCertificate(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newWTRig(t, cfg)
	c, err := r.dialWT(t, r.hash)
	if err != nil {
		t.Fatal(err)
	}
	ctx := ctx10(t)
	st, err := c.OpenStream(ctx)
	if err != nil {
		t.Fatal(err)
	}
	open := StreamOpen{Family: uint32(frame.FamilyControl)}
	hello := Hello{Version: Version}
	buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
	buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
	if _, err := st.Write(buf); err != nil {
		t.Fatal(err)
	}
	_ = st.SetReadDeadline(time.Now().Add(10 * time.Second))
	rd := frame.NewReader(st)
	f, err := rd.Next()
	if err != nil {
		t.Fatal(err)
	}
	var ch AuthChallenge
	if f.Type != frame.TypeAuthChallenge || ch.Decode(f.Body) != nil || len(ch.Nonce) != NonceLen {
		t.Fatalf("first frame is %v with %d bytes, want an AuthChallenge with a %d-byte nonce", f.Type, len(f.Body), NonceLen)
	}
	otherNonce := bytes.Clone(ch.Nonce)
	otherNonce[0] ^= 1
	otherHash := r.hash
	otherHash[31] ^= 1
	exporterLike := make([]byte, ExporterLen)
	for _, tc := range []struct {
		name string
		msg  []byte
		want frame.Type
	}{
		{"another nonce", BindingValue(otherNonce, r.hash), frame.TypeAuthResult},
		{"another certificate hash", BindingValue(ch.Nonce, otherHash), frame.TypeAuthResult},
		{"the nonce alone", ch.Nonce, frame.TypeAuthResult},
		{"an exporter-sized value", exporterLike, frame.TypeAuthResult},
		{"the binding value of this connection", BindingValue(ch.Nonce, r.hash), frame.TypeWelcome},
	} {
		sig, err := SignProof(alice, tc.msg)
		if err != nil {
			t.Fatal(err)
		}
		a := Auth{Sig: sig}
		if err := frame.NewWriter(st).WriteFrame(frame.TypeAuth, a.Append(nil)); err != nil {
			t.Fatal(err)
		}
		f, err := rd.Next()
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if f.Type != tc.want {
			t.Fatalf("a proof over %s got %v, want %v", tc.name, f.Type, tc.want)
		}
	}
	if res := r.next(t); res.err != nil {
		t.Fatal(res.err)
	}
}

func TestE2EWebTransportNonceIsNewOnEachConnection(t *testing.T) {
	r := newWTRig(t, &ServerConfig{Authorizer: authorizedFile(t), TokenKey: NewTokenKey()})
	seen := map[string]bool{}
	for range 3 {
		c, err := r.dialWT(t, r.hash)
		if err != nil {
			t.Fatal(err)
		}
		st, err := c.OpenStream(ctx10(t))
		if err != nil {
			t.Fatal(err)
		}
		open := StreamOpen{Family: uint32(frame.FamilyControl)}
		hello := Hello{Version: Version}
		buf, _ := frame.Append(nil, frame.TypeStreamOpen, open.Append(nil))
		buf, _ = frame.Append(buf, frame.TypeHello, hello.Append(nil))
		if _, err := st.Write(buf); err != nil {
			t.Fatal(err)
		}
		_ = st.SetReadDeadline(time.Now().Add(10 * time.Second))
		f, err := frame.NewReader(st).Next()
		if err != nil {
			t.Fatal(err)
		}
		var ch AuthChallenge
		if f.Type != frame.TypeAuthChallenge || ch.Decode(f.Body) != nil {
			t.Fatalf("first frame is %v", f.Type)
		}
		if seen[string(ch.Nonce)] {
			t.Fatal("two connections got the same nonce")
		}
		seen[string(ch.Nonce)] = true
	}
}

func TestE2ETRPOverQUICStillWorksWithWebTransportOn(t *testing.T) {
	alice := newSigner(t)
	cfg := &ServerConfig{Authorizer: authorizedFile(t, keyLine(alice, "alice")), TokenKey: NewTokenKey()}
	r := newWTRig(t, cfg)
	for _, quic := range []bool{true, false} {
		c := r.dial(t, quic)
		if _, err := Handshake(ctx10(t), c, &ClientConfig{Signers: []ssh.Signer{alice}}); err != nil {
			t.Fatalf("quic=%v: %v", quic, err)
		}
		if res := r.next(t); res.err != nil {
			t.Fatal(res.err)
		}
	}
}
