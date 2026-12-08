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

func tsSDKDir(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("TUIOS_TRP_TS_SDK")
	if dir == "" {
		dir = "../../trp/sdk/typescript"
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		t.Fatal(err)
	}
	return abs
}

func trpNode(t *testing.T) string {
	t.Helper()
	node := os.Getenv("TUIOS_TRP_NODE")
	if node == "" {
		node = "node"
	}
	abs, err := exec.LookPath(node)
	if err != nil {
		t.Skip("no Node for the TypeScript SDK of TRP: set TUIOS_TRP_NODE or put node on the PATH")
	}
	out, err := exec.Command(abs, "-e", "process.stdout.write(process.versions.node)").Output()
	if err != nil {
		t.Skipf("node does not run: %v", err)
	}
	parts := strings.SplitN(string(out), ".", 3)
	major, _ := strconv.Atoi(parts[0])
	minor := 0
	if len(parts) > 1 {
		minor, _ = strconv.Atoi(parts[1])
	}
	if major < 22 || major == 22 && minor < 18 {
		t.Skipf("node %s cannot run TypeScript files: want 22.18 or later", out)
	}
	return abs
}

func runTSSDK(t *testing.T, node string, env []string, script string, args ...string) (string, error) {
	t.Helper()
	sdk := tsSDKDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, node, append([]string{"--disable-warning=ExperimentalWarning", filepath.Join(sdk, script)}, args...)...)
	cmd.Dir = sdk
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type tsRefPeer struct {
	pin  string
	addr string

	mu     sync.Mutex
	rings  map[string]*session.OutputRing
	inputs map[string]*session.InputState
	log    []string
}

func (p *tsRefPeer) ring(pane string) *session.OutputRing {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.rings[pane]
	if r == nil {
		r = session.NewOutputRing(1 << 16)
		p.rings[pane] = r
	}
	return r
}

func (p *tsRefPeer) input(pane string) *session.InputState {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.inputs[pane]
	if s == nil {
		s = &session.InputState{}
		p.inputs[pane] = s
	}
	return s
}

func (p *tsRefPeer) logf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log = append(p.log, time.Now().Format("15:04:05.000")+" "+fmt.Sprintf(format, args...))
}

func (p *tsRefPeer) logText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.log, "\n")
}

func startTSRefPeer(t *testing.T, authorizedKeys string, opts transport.ListenOptions, liar bool) *tsRefPeer {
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
	ln, err := transport.Listen("127.0.0.1:0", id, opts)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = ln.Close() })
	p := &tsRefPeer{pin: id.Pin().String(), addr: ln.Addr().String(), rings: map[string]*session.OutputRing{}, inputs: map[string]*session.InputState{}}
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

func (p *tsRefPeer) servePane(ctx context.Context, c transport.Conn, pane string, from uint64) {
	st, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: pane}, nil)
	if err != nil {
		p.logf("open pane-output %s: %v", pane, err)
		return
	}
	p.logf("pane-output %s from %d", pane, from)
	_ = session.ServePaneOutput(ctx, st, pane, p.ring(pane), from)
	_ = st.Close()
}

func (p *tsRefPeer) serve(ctx context.Context, c transport.Conn, cfg *session.ServerConfig) {
	ss, err := session.Accept(ctx, c, cfg)
	if err != nil {
		p.logf("refused: %v", err)
		return
	}
	p.logf("session %x resumed=%v key=%s carrier=%s", ss.ID[:4], ss.Resumed, ss.Principal.Fingerprint, c.Kind())
	ctl := session.ServerControl(ss, 500*time.Millisecond)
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

func tsSDKKeys(t *testing.T) (key, stranger, authorized string) {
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

func trpSDKEnv() []string {
	env := []string{"SSH_AUTH_SOCK="}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SSH_AUTH_SOCK=") {
			env = append(env, kv)
		}
	}
	return env
}

// TestTRPTypeScriptSDKConformance runs the conformance suite of
// trp/testdata/vectors against the adapter of the TypeScript SDK.
func TestTRPTypeScriptSDKConformance(t *testing.T) {
	node := trpNode(t)
	adapter := filepath.Join(tsSDKDir(t), "src", "conform.ts")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, "go", "run", "./cmd/trpconform", "--", node, adapter)
	cmd.Dir = "../../trp"
	out, err := cmd.CombinedOutput()
	t.Logf("trpconform:\n%s", out)
	if err != nil || !strings.Contains(string(out), " 0 failed, 0 skipped") {
		t.Fatalf("ASSERTION: the TypeScript SDK does not pass the conformance suite: %v", err)
	}
}

// TestTRPTypeScriptSDKAgainstTheGoSession drives the TypeScript SDK over the
// TCP carrier against a server made of the Go session layer: verbs, events,
// a pane-output stream, an input stream with acks, the heartbeat, a resume
// with the token and the pane offset, and the refusal of a wrong pin and of
// an unknown key.
func TestTRPTypeScriptSDKAgainstTheGoSession(t *testing.T) {
	node := trpNode(t)
	key, stranger, authorized := tsSDKKeys(t)
	peer := startTSRefPeer(t, authorized, transport.ListenOptions{NoQUIC: true}, false)
	liar := startTSRefPeer(t, authorized, transport.ListenOptions{NoQUIC: true}, true)
	art := filepath.Join(artifactDir(t), "typescript-sdk-reference.json")
	out, err := runTSSDK(t, node, trpSDKEnv(), "test/e2e.ts", "reference",
		"--target", "tuios://"+peer.addr, "--pin", peer.pin, "--key", key, "--stranger-key", stranger, "--out", art,
		"--liar-target", "tuios://"+liar.addr, "--liar-pin", liar.pin)
	t.Logf("SDK run:\n%s", out)
	if err != nil {
		t.Fatalf("ASSERTION: the TypeScript SDK failed against the Go session layer: %v\nserver log:\n%s", err, peer.logText())
	}
	for _, want := range []string{"PASS verbs", "PASS events", "PASS pane output and input", "PASS heartbeat", "PASS flow control", "PASS resume", "PASS input log full", "PASS wrong pin", "PASS unknown key", "PASS node id", "PASS node id that gives another pin"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: the SDK run has no %q line\nserver log:\n%s", want, peer.logText())
		}
	}
	log := peer.logText()
	if !strings.Contains(log, "resumed=true") || !strings.Contains(log, `input p1 "hello from typescript"`) || !strings.Contains(log, "carrier=tcp") {
		t.Fatalf("ASSERTION: the server did not see the resume, the input or the TCP carrier:\n%s", log)
	}
	t.Logf("artifact: %s", art)
}

// TestTRPTypeScriptSDKAgainstTuios drives the TypeScript SDK and its example
// against tuios server --listen and a real daemon: it lists the panes, reads
// one, types into it with stream-pane and gets the daemon's error codes.
func TestTRPTypeScriptSDKAgainstTuios(t *testing.T) {
	node := trpNode(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	key, stranger, _ := tsSDKKeys(t)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	trpAuthorize(t, remote, string(pub))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "call", "new-window", `{"session":"work","name":"ts"}`); err != nil {
		t.Fatalf("create the window: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)

	out, err := runTSSDK(t, node, trpSDKEnv(), "examples/list-and-read.ts", srv.uri("/work"), "--pin", srv.pin, "--key", key, "--window", "ts", "--type", "echo trp-example-$((6*7))")
	t.Logf("example:\n%s", out)
	if err != nil || !strings.Contains(out, "panes:") || !strings.Contains(out, "ts") || !strings.Contains(out, "trp-example-42") {
		t.Fatalf("ASSERTION: the example did not list the panes and read the pane it typed into: %v", err)
	}

	art := filepath.Join(artifactDir(t), "typescript-sdk-tuios.json")
	out, err = runTSSDK(t, node, trpSDKEnv(), "test/e2e.ts", "tuios",
		"--target", srv.uri("/work"), "--pin", srv.pin, "--key", key, "--stranger-key", stranger, "--out", art)
	t.Logf("SDK run:\n%s", out)
	if err != nil {
		t.Fatalf("ASSERTION: the TypeScript SDK failed against tuios: %v\nserver log:\n%s", err, trpReadLog(srv.log))
	}
	for _, want := range []string{"PASS node id", "PASS sessions", "PASS stream-pane", "PASS daemon error", "PASS events", "PASS wrong pin", "PASS unknown key"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: the SDK run has no %q line", want)
		}
	}
	if got, _ := tuiosCLI(t, remote, "call", "capture-pane", `{"session":"work","window":"ts"}`); !strings.Contains(got, "trp-ts-42") {
		t.Fatalf("ASSERTION: the input from the SDK did not reach the pane on the daemon: %s", got)
	}
	t.Logf("artifact: %s", art)
}
