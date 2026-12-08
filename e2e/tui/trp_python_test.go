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

func pySDKDir() string {
	if dir := os.Getenv("TUIOS_TRP_SDK"); dir != "" {
		return dir
	}
	return "../../trp/sdk/python"
}

func trpPython(t *testing.T) string {
	t.Helper()
	py := os.Getenv("TUIOS_TRP_PYTHON")
	if py == "" {
		py = filepath.Join("../../trp/sdk/python", ".venv", "bin", "python")
	}
	abs, err := exec.LookPath(py)
	if err == nil {
		abs, err = filepath.Abs(abs)
	}
	if err != nil {
		t.Skip("no Python for the TRP SDK: set TUIOS_TRP_PYTHON or make trp/sdk/python/.venv")
	}
	if out, err := exec.Command(abs, "-c", "import aioquic, cryptography").CombinedOutput(); err != nil {
		t.Skipf("the Python for the TRP SDK has no aioquic or cryptography: %v: %s", err, out)
	}
	return abs
}

func runPySDK(t *testing.T, py string, env []string, script string, args ...string) (string, error) {
	t.Helper()
	sdk, err := filepath.Abs(pySDKDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, py, append([]string{filepath.Join(sdk, script)}, args...)...)
	cmd.Dir = sdk
	cmd.Env = append(env, "PYTHONDONTWRITEBYTECODE=1", "PYTHONUNBUFFERED=1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

type refPeer struct {
	pin  string
	addr string

	mu     sync.Mutex
	rings  map[string]*session.OutputRing
	inputs map[string]*session.InputState
	log    []string
}

func (p *refPeer) ring(pane string) *session.OutputRing {
	p.mu.Lock()
	defer p.mu.Unlock()
	r := p.rings[pane]
	if r == nil {
		r = session.NewOutputRing(1 << 16)
		p.rings[pane] = r
	}
	return r
}

func (p *refPeer) input(pane string) *session.InputState {
	p.mu.Lock()
	defer p.mu.Unlock()
	s := p.inputs[pane]
	if s == nil {
		s = &session.InputState{}
		p.inputs[pane] = s
	}
	return s
}

func (p *refPeer) logf(format string, args ...any) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log = append(p.log, time.Now().Format("15:04:05.000")+" "+fmt.Sprintf(format, args...))
}

func (p *refPeer) logText() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.log, "\n")
}

func startRefPeer(t *testing.T, authorizedKeys string, liar bool) *refPeer {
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
	p := &refPeer{pin: id.Pin().String(), addr: ln.Addr().String(), rings: map[string]*session.OutputRing{}, inputs: map[string]*session.InputState{}}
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

func (p *refPeer) servePane(ctx context.Context, c transport.Conn, pane string, from uint64) {
	st, err := session.OpenStream(ctx, c, session.StreamOpen{Family: uint32(frame.FamilyPaneOutput), Pane: pane}, nil)
	if err != nil {
		p.logf("open pane-output %s: %v", pane, err)
		return
	}
	p.logf("pane-output %s from %d", pane, from)
	_ = session.ServePaneOutput(ctx, st, pane, p.ring(pane), from)
	_ = st.Close()
}

func (p *refPeer) serve(ctx context.Context, c transport.Conn, cfg *session.ServerConfig) {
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

func pySDKKeys(t *testing.T) (key, stranger, authorized string) {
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

func pyEnv() []string {
	env := []string{"SSH_AUTH_SOCK="}
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, "SSH_AUTH_SOCK=") {
			env = append(env, kv)
		}
	}
	return env
}

// TestTRPPythonSDKAgainstTheGoSession drives the Python SDK against a server
// made of the Go session layer: verbs, events, a pane-output stream, an input
// stream with acks, the heartbeat, a resume with the token and the pane
// offset, and the refusal of a wrong pin and of an unknown key.
func TestTRPPythonSDKAgainstTheGoSession(t *testing.T) {
	py := trpPython(t)
	key, stranger, authorized := pySDKKeys(t)
	peer := startRefPeer(t, authorized, false)
	liar := startRefPeer(t, authorized, true)
	art := filepath.Join(artifactDir(t), "python-sdk-reference.json")
	out, err := runPySDK(t, py, pyEnv(), "tests/e2e.py", "reference",
		"--target", "tuios://"+peer.addr, "--pin", peer.pin, "--key", key, "--stranger-key", stranger, "--out", art,
		"--liar-target", "tuios://"+liar.addr, "--liar-pin", liar.pin)
	t.Logf("SDK run:\n%s", out)
	if err != nil {
		t.Fatalf("ASSERTION: the Python SDK failed against the Go session layer: %v\nserver log:\n%s", err, peer.logText())
	}
	for _, want := range []string{"PASS verbs", "PASS events", "PASS pane output and input", "PASS heartbeat", "PASS resume", "PASS input log full", "PASS wrong pin", "PASS unknown key", "PASS node id", "PASS node id that gives another pin"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: the SDK run has no %q line\nserver log:\n%s", want, peer.logText())
		}
	}
	log := peer.logText()
	if !strings.Contains(log, "resumed=true") || !strings.Contains(log, `input p1 "hello from python"`) {
		t.Fatalf("ASSERTION: the server did not see the resume or the input:\n%s", log)
	}
	t.Logf("artifact: %s", art)
}

// TestTRPPythonSDKAgainstTuios drives the Python SDK and its example against
// tuios server --listen and a real daemon: it lists the panes, reads one,
// types into it with stream-pane and gets the daemon's error codes.
func TestTRPPythonSDKAgainstTuios(t *testing.T) {
	py := trpPython(t)
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	killDaemon(t, base)
	key, stranger, _ := pySDKKeys(t)
	pub, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	trpAuthorize(t, remote, string(pub))
	if out, err := tuiosCLI(t, remote, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the session: %v: %s", err, out)
	}
	if out, err := tuiosCLI(t, remote, "call", "new-window", `{"session":"work","name":"py"}`); err != nil {
		t.Fatalf("create the window: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)

	out, err := runPySDK(t, py, pyEnv(), "examples/list_and_read.py", srv.uri("/work"), "--pin", srv.pin, "--key", key, "--window", "py", "--type", "echo trp-example-$((6*7))")
	t.Logf("example:\n%s", out)
	if err != nil || !strings.Contains(out, "panes:") || !strings.Contains(out, "py") || !strings.Contains(out, "trp-example-42") {
		t.Fatalf("ASSERTION: the example did not list the panes and read the pane it typed into: %v", err)
	}

	art := filepath.Join(artifactDir(t), "python-sdk-tuios.json")
	out, err = runPySDK(t, py, pyEnv(), "tests/e2e.py", "tuios",
		"--target", srv.uri("/work"), "--pin", srv.pin, "--key", key, "--stranger-key", stranger, "--out", art)
	t.Logf("SDK run:\n%s", out)
	if err != nil {
		t.Fatalf("ASSERTION: the Python SDK failed against tuios: %v\nserver log:\n%s", err, trpReadLog(srv.log))
	}
	for _, want := range []string{"PASS node id", "PASS sessions", "PASS stream-pane", "PASS daemon error", "PASS events", "PASS wrong pin", "PASS unknown key"} {
		if !strings.Contains(out, want) {
			t.Fatalf("ASSERTION: the SDK run has no %q line", want)
		}
	}
	if got, _ := tuiosCLI(t, remote, "call", "capture-pane", `{"session":"work","window":"py"}`); !strings.Contains(got, "trp-sdk-42") {
		t.Fatalf("ASSERTION: the input from the SDK did not reach the pane on the daemon: %s", got)
	}
	t.Logf("artifact: %s", art)
}
