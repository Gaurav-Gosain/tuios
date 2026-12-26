package tuie2e

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

type trpLimitRig struct {
	near   string
	srv    trpServer
	pin    transport.Pin
	signer ssh.Signer
}

func newTRPLimitRig(t *testing.T, limits string) *trpLimitRig {
	t.Helper()
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	trpAuthorize(t, remote, trpKey(t, base))
	cfg := filepath.Join(xdgDir(remote, "XDG_CONFIG_HOME"), "tuios", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cfg, []byte("[daemon]\n"+limits), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	pin, err := transport.ParsePin(srv.pin)
	if err != nil {
		t.Fatal(err)
	}
	key, err := os.ReadFile(filepath.Join(xdgDir(base, "HOME"), ".ssh", "id_ed25519"))
	if err != nil {
		t.Fatal(err)
	}
	signer, err := ssh.ParsePrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	return &trpLimitRig{near: base, srv: srv, pin: pin, signer: signer}
}

type trpLimitConn struct {
	c   transport.Conn
	ctl *session.Control
}

func (r *trpLimitRig) open(t *testing.T) *trpLimitConn {
	t.Helper()
	lc, err := r.tryOpen(t)
	if err != nil {
		t.Fatalf("open a session: %v", err)
	}
	return lc
}

func (r *trpLimitRig) tryOpen(t *testing.T) (*trpLimitConn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c, err := (&transport.Dialer{Pin: r.pin}).Dial(ctx, "127.0.0.1:"+strconv.Itoa(r.srv.port))
	if err != nil {
		t.Fatalf("dial the TRP server: %v", err)
	}
	t.Cleanup(func() { _ = c.CloseWithError(0, "") })
	cs, err := session.Handshake(ctx, c, &session.ClientConfig{Signers: []ssh.Signer{r.signer}})
	if err != nil {
		return nil, err
	}
	return &trpLimitConn{c: c, ctl: session.ClientControl(cs, time.Second)}, nil
}

func closedWithin(c transport.Conn, d time.Duration) error {
	select {
	case <-c.Context().Done():
		return transport.Cause(c)
	case <-time.After(d):
		return nil
	}
}

func (lc *trpLimitConn) call(t *testing.T, id uint64, name, params string) {
	t.Helper()
	v := msg.Verb{ID: id, Name: name, Params: []byte(params)}
	if err := lc.ctl.Send(frame.TypeVerb, v.AppendProto(nil)); err != nil {
		t.Fatalf("send verb %s: %v", name, err)
	}
}

func (lc *trpLimitConn) result(t *testing.T, wait time.Duration) (*msg.VerbResult, bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	for {
		f, err := lc.ctl.Recv(ctx)
		if err != nil {
			return nil, false
		}
		if f.Type != frame.TypeVerbResult {
			continue
		}
		var res msg.VerbResult
		if err := res.Unmarshal(f.Body); err != nil {
			t.Fatalf("decode a verb result: %v", err)
		}
		return &res, true
	}
}

func (lc *trpLimitConn) openRefused(t *testing.T, open session.StreamOpen) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	st, err := session.OpenStream(ctx, lc.c, open, nil)
	if err != nil {
		t.Fatalf("open a stream: %v", err)
	}
	_ = st.SetReadDeadline(time.Now().Add(1500 * time.Millisecond))
	f, err := frame.NewReader(st).Next()
	if err != nil || f.Type != frame.TypeError {
		return ""
	}
	var e session.ErrorMsg
	_ = e.Decode(f.Body)
	return e.Message
}

// TestTRPLimitsPerKey checks the limits that hold one SSH key on a TRP
// server: sessions, verbs at the same time, daemon connections and
// attaches. Each limit is set low in the [daemon] table of the server, and
// the test goes one over it.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"):
//   - with the four checks in internal/trpserver taken out, each subtest
//     fails at its ASSERTION.
func TestTRPLimitsPerKey(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	t.Run("sessions", func(t *testing.T) {
		r := newTRPLimitRig(t, "trp_max_sessions = 2\n")
		a, b := r.open(t), r.open(t)
		third, err := r.tryOpen(t)
		if err == nil {
			err = closedWithin(third.c, 5*time.Second)
		}
		if err == nil || !strings.Contains(err.Error(), "too many sessions") {
			t.Fatalf("ASSERTION: a third live session of one key was not refused: %v", err)
		}
		_ = a.c.CloseWithError(0, "")
		waitUntil(t, "a new session takes the place of the one that waits for a resume", 10*time.Second, func() (bool, string) {
			fourth, err := r.tryOpen(t)
			if err == nil {
				err = closedWithin(fourth.c, 500*time.Millisecond)
			}
			if err != nil {
				return false, err.Error()
			}
			return true, ""
		})
		if err := closedWithin(b.c, 100*time.Millisecond); err != nil {
			t.Fatalf("a live session ended: %v", err)
		}
	})
	t.Run("verbs", func(t *testing.T) {
		r := newTRPLimitRig(t, "trp_max_verbs = 3\n")
		lc := r.open(t)
		wait := `{"condition":"window-output","session":"work","pattern":"NEVER-PRINTED-MARK","timeout":4000}`
		for i := range 5 {
			lc.call(t, uint64(i+1), "wait-for", wait)
		}
		refused := 0
		for {
			res, ok := lc.result(t, time.Second)
			if !ok {
				break
			}
			if strings.Contains(res.Error, "too many verbs") {
				refused++
			}
		}
		if refused != 2 {
			t.Fatalf("ASSERTION: %d of 5 waiting verbs were refused at once, want 2 with a limit of 3", refused)
		}
	})
	t.Run("daemon connections", func(t *testing.T) {
		r := newTRPLimitRig(t, "trp_max_daemon_conns = 4\n")
		lc := r.open(t)
		for i := range 4 {
			if why := lc.openRefused(t, session.StreamOpen{Family: uint32(frame.FamilyDaemon)}); why != "" {
				t.Fatalf("daemon stream %d was refused under the limit: %s", i+1, why)
			}
		}
		why := lc.openRefused(t, session.StreamOpen{Family: uint32(frame.FamilyDaemon)})
		if !strings.Contains(why, "too many connections") {
			t.Fatalf("ASSERTION: a fifth daemon stream of one key was not refused: %q", why)
		}
	})
	t.Run("attaches", func(t *testing.T) {
		r := newTRPLimitRig(t, "trp_max_attaches = 2\n")
		a, b := r.open(t), r.open(t)
		for i, lc := range []*trpLimitConn{a, b} {
			if why := lc.openRefused(t, session.StreamOpen{Family: uint32(frame.FamilyAttach), Transfer: uint64(i + 1)}); why != "" {
				t.Fatalf("attach %d was refused under the limit: %s", i+1, why)
			}
		}
		why := b.openRefused(t, session.StreamOpen{Family: uint32(frame.FamilyAttach), Transfer: 3})
		if !strings.Contains(why, "too many attaches") {
			t.Fatalf("ASSERTION: a third attach of one key over two sessions was not refused: %q", why)
		}
	})
}
