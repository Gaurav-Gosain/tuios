package tuie2e

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"tuios.dev/trp/frame"
	"tuios.dev/trp/msg"
	"tuios.dev/trp/session"
	"tuios.dev/trp/transport"
)

const rustSDKDir = "../../trp/sdk/rust"

func rustSDK(t *testing.T) string {
	t.Helper()
	if os.Getenv("TUIOS_TRP_RUST") != "1" {
		t.Skip("the Rust TRP SDK tests run with TUIOS_TRP_RUST=1: run just trp-rust")
	}
	cargo, err := exec.LookPath("cargo")
	if err != nil {
		t.Skip("no cargo for the Rust TRP SDK")
	}
	sdk, err := filepath.Abs(rustSDKDir)
	if err != nil {
		t.Fatal(err)
	}
	target := os.Getenv("TUIOS_TRP_CARGO_TARGET")
	if target == "" {
		target = filepath.Join(sdk, "target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, cargo, "build", "--locked", "--examples")
	cmd.Dir = sdk
	cmd.Env = append(os.Environ(), "CARGO_TARGET_DIR="+target)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("cargo build of the Rust SDK: %v\n%s", err, out)
	}
	return filepath.Join(target, "debug", "examples")
}

func runRustSDK(t *testing.T, bin string, args ...string) (string, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = noAgentEnv()
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type trpRefPeer struct {
	pin  string
	addr string

	mu     sync.Mutex
	rings  map[string]*session.OutputRing
	inputs map[string]*session.InputState
	log    []string
}

func (p *trpRefPeer) ring(pane string) *session.OutputRing {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.rings[pane]
	if r == nil {
		r = session.NewOutputRing(1 << 16)
		p.rings[pane] = r
	}
	return r
}

func (p *trpRefPeer) input(pane string) *session.InputState {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.inputs[pane]
	if s == nil {
		s = &session.InputState{}
		p.inputs[pane] = s
	}
	return s
}

func (p *trpRefPeer) logf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log = append(p.log, time.Now().Format("15:04:05.000")+" "+fmt.Sprintf(format, args...))
}

func (p *trpRefPeer) logText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.log, "\n")
}

func startTRPRefPeer(t *testing.T, authorizedKeys string, liar bool) *trpRefPeer {
	t.Helper()
	id, err := transport.GenerateIdentity()
	if err != nil {
		t.Fatal(err)
	}
	node := id.Node()
	if liar {
		other, err := transport.GenerateIdentity()
		if err != nil {
			t.Fatal(err)
		}
		node = other.Node()
	}
	ln, err := transport.Listen("127.0.0.1:0", id, transport.ListenOptions{})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = ln.Close() })
	p := &trpRefPeer{pin: id.Pin().String(), addr: ln.Addr().String(), rings: map[string]*session.OutputRing{}, inputs: map[string]*session.InputState{}}
	cfg := &session.ServerConfig{Authorizer: &session.AuthorizedKeys{Path: authorizedKeys}, TokenKey: session.NewTokenKey(), Node: node}
	go func() {
		for {
			c, err := ln.Accept(ctx)
			if err != nil {
				return
			}
			go p.serve(ctx, c, cfg)
		}
	}()
	return p
}

func (p *trpRefPeer) servePane(ctx context.Context, c transport.Conn, pane string, from uint64) {
	st, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: pane}, nil)
	if err != nil {
		p.logf("open pane-output %s: %v", pane, err)
		return
	}
	p.logf("pane-output %s from %d", pane, from)
	_ = session.ServePaneOutput(ctx, st, pane, p.ring(pane), from)
	_ = st.Close()
}

func (p *trpRefPeer) serve(ctx context.Context, c transport.Conn, cfg *session.ServerConfig) {
	ss, err := session.Accept(ctx, c, cfg)
	if err != nil {
		p.logf("refused: %v", err)
		return
	}
	p.logf("session %x resumed=%v key=%s", ss.ID[:4], ss.Resumed, ss.Principal.Fingerprint)
	ctl := session.ServerControl(ss, 200*time.Millisecond)
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		select {
		case <-ctl.Done():
			p.logf("control ended: %v", ctl.Err())
		case <-c.Context().Done():
		case <-cctx.Done():
		}
		cancel()
		_ = c.CloseWithError(session.CodeOK, "")
	}()
	if ss.Resumed {
		for _, ps := range ss.Panes {
			go p.servePane(cctx, c, ps.Pane, ps.Seq)
			_, _ = p.ring(ps.Pane).Write([]byte("after resume\n"))
		}
	}
	go func() {
		for {
			open, st, err := session.AcceptStream(cctx, c)
			if err != nil {
				return
			}
			if frame.Family(open.Family) != frame.FamilyInput {
				_ = st.Close()
				continue
			}
			pane := open.Pane
			go func() {
				err := session.ServeInput(cctx, st, p.input(pane), func(b []byte) error {
					p.logf("input %s %q", pane, b)
					_, err := p.ring(pane).Write([]byte("you typed: " + string(b) + "\n"))
					return err
				})
				p.logf("input %s ended: %v", pane, err)
				_ = st.Close()
			}()
		}
	}()
	for {
		f, err := ctl.Recv(cctx)
		if err != nil {
			return
		}
		if f.Type != frame.TypeVerb {
			continue
		}
		var v session.Verb
		if v.Decode(f.Body) != nil {
			_ = c.CloseWithError(session.CodeProtocol, "malformed verb")
			return
		}
		p.logf("verb %s %s", v.Name, v.Params)
		res := session.VerbResult{ID: v.ID}
		switch v.Name {
		case "echo":
			res.Result = v.Params
			if len(res.Result) == 0 {
				res.Result = []byte("{}")
			}
		case "fail":
			res.Error = "this verb fails on purpose"
			res.Result = []byte(`{"code":"on_purpose","message":"this verb fails on purpose"}`)
		case "subscribe":
			res.Result = []byte(`{"subscribed":true}`)
			id := v.ID
			go func() {
				st, err := session.OpenStream(cctx, c, session.StreamOpen{Family: uint32(frame.FamilyEvents), Transfer: id}, nil)
				if err != nil {
					return
				}
				w := frame.NewWriter(st)
				for i := 1; i <= 3; i++ {
					ev := msg.Event{Seq: uint64(i), Type: "tick", JSON: []byte(`{"type":"tick","n":` + strconv.Itoa(i) + `}`)}
					if w.WriteFrame(frame.TypeEvent, ev.AppendProto(nil)) != nil {
						return
					}
				}
				_ = st.Close()
			}()
		case "open-pane":
			var q struct{ Pane string }
			_ = json.Unmarshal(v.Params, &q)
			res.Result = []byte(`{}`)
			go p.servePane(cctx, c, q.Pane, p.ring(q.Pane).End())
		default:
			res.Error = "unknown verb " + v.Name
		}
		_ = ctl.Send(frame.TypeVerbResult, res.Append(nil))
	}
}

func trpSDKKeys(t *testing.T) (key, stranger, authorized string) {
	t.Helper()
	dir := t.TempDir()
	gen := func(name string) string {
		path := filepath.Join(dir, name)
		if out, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", name, "-f", path).CombinedOutput(); err != nil {
			t.Fatalf("ssh-keygen: %v: %s", err, out)
		}
		return path
	}
	key, stranger = gen("client"), gen("stranger")
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	authorized = filepath.Join(dir, "authorized_keys")
	if err := os.WriteFile(authorized, pub, 0o600); err != nil {
		t.Fatal(err)
	}
	return key, stranger, authorized
}

func noAgentEnv() []string {
	env := []string{"SSH_AUTH_SOCK="}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SSH_AUTH_SOCK=") {
			env = append(env, kv)
		}
	}
	return env
}

func wantPassLines(t *testing.T, out string, lines []string, log func() string) {
	t.Helper()
	for _, want := range lines {
		if !strings.Contains(out, "PASS "+want+"\n") {
			t.Fatalf("ASSERTION: the SDK run has no %q line\nserver log:\n%s", "PASS "+want, log())
		}
	}
}

// TestTRPRustSDKAgainstTheGoSession drives the Rust SDK against a server made
// of the Go session layer: verbs, events, a pane-output stream, an input
// stream with acks, the heartbeat, a cut of the link and a resume with the
// token, the pane offset and the input that has no ack, and the refusal of a
// wrong pin and of an unknown key.
func TestTRPRustSDKAgainstTheGoSession(t *testing.T) {
	bins := rustSDK(t)
	key, stranger, authorized := trpSDKKeys(t)
	peer := startTRPRefPeer(t, authorized, false)
	liar := startTRPRefPeer(t, authorized, true)
	art := filepath.Join(artifactDir(t), "rust-sdk-reference.json")
	out, err := runRustSDK(t, filepath.Join(bins, "e2e"), "reference",
		"--target", "tuios://"+peer.addr, "--pin", peer.pin, "--key", key, "--stranger-key", stranger, "--out", art,
		"--liar-target", "tuios://"+liar.addr, "--liar-pin", liar.pin)
	t.Logf("SDK run:\n%s", out)
	if err != nil {
		t.Fatalf("ASSERTION: the Rust SDK failed against the Go session layer: %v\nserver log:\n%s", err, peer.logText())
	}
	wantPassLines(t, out, []string{"verbs", "events", "pane output and input", "heartbeat", "resume after a cut", "input log full", "wrong pin", "unknown key", "node id", "node id that gives another pin"}, peer.logText)
	log := peer.logText()
	if !strings.Contains(log, "resumed=true") || !strings.Contains(log, `input p1 "hello from rust"`) {
		t.Fatalf("ASSERTION: the server did not see the resume or the input:\n%s", log)
	}
	if n := strings.Count(log, `input p1 "typed in the cut"`); n != 1 {
		t.Fatalf("ASSERTION: the server wrote the input of the cut %d times, want 1:\n%s", n, log)
	}
	t.Logf("artifact: %s", art)
}

// TestTRPRustSDKAgainstTuios drives the Rust SDK and its example against
// tuios server --listen and a real daemon: it lists the panes, attaches to one
// with stream-pane, types into it and reads the output, gets the daemon's
// error codes and events, then cuts the link and resumes the session and the
// stream from its offset, with the output the pane printed in the cut.
func TestTRPRustSDKAgainstTuios(t *testing.T) {
	bins := rustSDK(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	key, stranger, _ := trpSDKKeys(t)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	trpAuthorize(t, remote, string(pub))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "call", "new-window", `{"session":"work","name":"rs"}`); err != nil {
		t.Fatalf("create the window: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)

	out, err := runRustSDK(t, filepath.Join(bins, "list_and_read"), srv.uri("/work"), "--pin", srv.pin, "--key", key, "--window", "rs", "--type", "echo trp-example-$((6*7))")
	t.Logf("example:\n%s", out)
	if err != nil || !strings.Contains(out, "panes:") || !strings.Contains(out, "rs") || !strings.Contains(out, "trp-example-42") {
		t.Fatalf("ASSERTION: the example did not list the panes and read the pane it typed into: %v", err)
	}

	art := filepath.Join(artifactDir(t), "rust-sdk-tuios.json")
	out, err = runRustSDK(t, filepath.Join(bins, "e2e"), "tuios",
		"--target", srv.uri("/work"), "--pin", srv.pin, "--key", key, "--stranger-key", stranger, "--out", art)
	t.Logf("SDK run:\n%s", out)
	logOf := func() string { return trpReadLog(srv.log) }
	if err != nil {
		t.Fatalf("ASSERTION: the Rust SDK failed against tuios: %v\nserver log:\n%s", err, logOf())
	}
	wantPassLines(t, out, []string{"node id", "sessions", "attach and type", "daemon error", "events", "resume after a cut", "wrong pin", "unknown key"}, logOf)
	if log := logOf(); !strings.Contains(log, "resumed session") {
		t.Fatalf("ASSERTION: the server log has no resumed session:\n%s", log)
	}
	got, _ := tuiosCLI(t, remote, "call", "capture-pane", `{"session":"work","window":"rs"}`)
	for _, want := range []string{"trp-rust-42", "trp-cut-42", "trp-resumed-25"} {
		if !strings.Contains(got, want) {
			t.Fatalf("ASSERTION: the pane on the daemon has no %q: %s", want, got)
		}
	}
	t.Logf("artifact: %s", art)
}
