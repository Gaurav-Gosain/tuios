package tuie2e

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	"tuios.dev/vt"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

// The app transport, end to end: internal/dial's SSH link with a Go SSH
// client, as the phone app runs it, against an SSH server in this test that
// runs the real "tuios stdio-proxy --as phone" on a real daemon, the command
// tuios pair forces for a phone's key. Above it, daemonclient.Remote lists
// sessions and windows, follows events, streams a pane into the apps' pane
// view (internal/appui/termview), types into it with the view's key
// encoding, scrolls and selects in it, and attaches the person's presence.
//
// The host key checks are a security boundary: a link pinned to another
// host key, by a pairing code or by the key file the first connect wrote,
// must not connect.
//
// The artifact is app-transport.txt under artifactDir: each step with what
// the daemon answered, the pane text the stream carried, and the status the
// refused links reported.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with fixedHostKey (internal/dial/sshlink.go) returning nil for any key,
//     the link pinned to another key connects and the test fails at "a link
//     pinned to another host key connected".
//   - with SSHLink.Open passing Human: false in the StreamOpen, the daemon
//     gives no presence and the test fails at "attach the person's presence".
func TestAppTransportOverSSH(t *testing.T) {
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatalf("mkdir config: %v", err)
	}
	cfg := "[hosts.phone]\nallow = [\"list\", \"mail\", \"open\", \"write\", \"respond\"]\n"
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(cfg), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	if out, err := tuiosCLI(t, base, "new", "apptr", "--detach"); err != nil {
		t.Fatalf("create the session: %v\n%s", err, out)
	}

	var log strings.Builder
	step := func(format string, args ...any) {
		fmt.Fprintf(&log, format+"\n", args...)
	}
	defer func() {
		path := filepath.Join(artifactDir(t), "app-transport.txt")
		if err := os.WriteFile(path, []byte(log.String()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()

	keyDir := t.TempDir()
	signer, pub, err := dial.LoadKey(keyDir, "e2e-phone")
	if err != nil {
		t.Fatalf("make the device key: %v", err)
	}
	srv := startAppSSHServer(t, base, signer.PublicKey())
	step("ssh server %s, host key %s, device key %s", srv.addr, ssh.FingerprintSHA256(srv.hostKey.PublicKey()), strings.Fields(pub)[1][:16])

	known := filepath.Join(keyDir, "known_host")
	link, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		KnownHostFile: known, ClientVersion: "e2e",
		Log: func(format string, args ...any) { step("link: "+format, args...) },
	})
	if err != nil {
		t.Fatalf("start the link: %v", err)
	}
	remote := daemonclient.NewRemote(link, "e2e")
	defer remote.Close()

	var sessions []daemonclient.SessionRow
	waitUntil(t, "the link lists the session", uiTimeout, func() (bool, string) {
		sessions, err = remote.Sessions()
		if err != nil {
			return false, err.Error() + " / " + link.Status().Text
		}
		for _, s := range sessions {
			if s.Name == "apptr" {
				return true, ""
			}
		}
		return false, fmt.Sprintf("%+v", sessions)
	})
	st := link.Status()
	step("status: %s (%s)", st.State, st.Text)
	if st.State != daemonclient.TransportUp {
		t.Fatalf("the link is %s after a listing: %s", st.State, st.Text)
	}
	pinned, err := os.ReadFile(known)
	if err != nil || !strings.Contains(string(pinned), strings.TrimSpace(string(ssh.MarshalAuthorizedKey(srv.hostKey.PublicKey())))) {
		t.Fatalf("the first connect did not pin the server's host key: %q %v", pinned, err)
	}
	step("pinned host key in the key file")

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	events := make(chan daemonclient.Event, 64)
	go remote.Watch(ctx, []string{daemonclient.EventWindowCreated}, func(ev daemonclient.Event) {
		select {
		case events <- ev:
		default:
		}
	})
	waitEvent := func(typ string) daemonclient.Event {
		t.Helper()
		timeout := time.After(uiTimeout)
		for {
			select {
			case ev := <-events:
				if ev.Type == typ {
					return ev
				}
			case <-timeout:
				t.Fatalf("no %s event within %s", typ, uiTimeout)
			}
		}
	}
	waitEvent(daemonclient.WatchUp)
	if err := remote.Call("new-window", map[string]any{"session": "apptr", "command": []string{"bash", "--norc", "--noprofile", "-i"}}, nil); err != nil {
		t.Fatalf("new-window: %v", err)
	}
	created := waitEvent(daemonclient.EventWindowCreated)
	step("event %s for window %s", created.Type, created.Window)

	wins, err := remote.Windows("apptr")
	if err != nil || len(wins) != 2 {
		t.Fatalf("list-windows: want 2 windows, got %d (%v)", len(wins), err)
	}
	win := created.Window
	step("windows: %d, streaming %s", len(wins), win)

	ps, reply, err := remote.OpenPane(ctx, map[string]any{"session": "apptr", "window": win})
	if err != nil {
		t.Fatalf("stream-pane: %v", err)
	}
	defer ps.Close()
	step("stream-pane: mode %s, %dx%d", reply.Mode, reply.Cols, reply.Rows)
	term := termview.New(reply.Cols, reply.Rows, termview.Palette{}, nil)
	go func() {
		for {
			typ, payload, err := ps.ReadFrame()
			if err != nil || !term.Apply(typ, payload) {
				return
			}
		}
	}()
	screen := func() string {
		f := term.Frame()
		var b strings.Builder
		for _, l := range f.Lines {
			var row strings.Builder
			for _, r := range l.Runs {
				row.WriteString(r.Text)
			}
			b.WriteString(strings.TrimRight(row.String(), " "))
			b.WriteByte('\n')
		}
		return b.String()
	}
	waitUntil(t, "the shell in the streamed pane printed a prompt", uiTimeout, func() (bool, string) {
		var out struct {
			Content string `json:"content"`
		}
		if err := remote.Call("capture-pane", map[string]any{"session": "apptr", "window": win}, &out); err != nil {
			return false, err.Error()
		}
		c := strings.TrimRight(out.Content, " \n")
		return strings.HasSuffix(c, "$") || strings.HasSuffix(c, "#"), c
	})
	if err := ps.Input([]byte("echo typed-over-the-$((20+22))-link\n")); err != nil {
		t.Fatalf("type into the pane: %v", err)
	}
	waitUntil(t, "the pane view shows the command's output", uiTimeout, func() (bool, string) {
		s := screen()
		return strings.Contains(s, "typed-over-the-42-link"), s
	})
	step("the pane view shows: typed-over-the-42-link")

	if err := ps.Input(term.Key(vt.KeyPressEvent{Code: vt.KeyUp})); err != nil {
		t.Fatalf("send up: %v", err)
	}
	if err := ps.Input(append(term.Text("x"), term.Key(vt.KeyPressEvent{Code: vt.KeyBackspace})...)); err != nil {
		t.Fatalf("type: %v", err)
	}
	if err := ps.Input(term.Key(vt.KeyPressEvent{Code: vt.KeyEnter})); err != nil {
		t.Fatalf("send enter: %v", err)
	}
	waitUntil(t, "the up key recalled the command and ran it again", uiTimeout, func() (bool, string) {
		s := screen()
		return strings.Count(s, "typed-over-the-42-link") == 2, s
	})
	step("up, x, backspace and enter ran the command again")

	if err := ps.Input([]byte("seq 1 120\n")); err != nil {
		t.Fatalf("type: %v", err)
	}
	waitUntil(t, "the pane view shows the end of seq", uiTimeout, func() (bool, string) {
		s := screen()
		return strings.Contains(s, "\n120\n"), s
	})
	term.ScrollBy(reply.Rows)
	scrolled := screen()
	if !strings.Contains(scrolled, "\n80\n") || strings.Contains(scrolled, "\n120\n") {
		t.Fatalf("one page up in the scrollback shows the wrong rows:\n%s", scrolled)
	}
	f := term.Frame()
	term.Select(term.PointAt(0, 0))
	term.Extend(term.PointAt(f.Cols-1, 2))
	copied := term.SelectedText()
	step("one page up shows %q at the top; the selection copied %q", strings.SplitN(scrolled, "\n", 2)[0], copied)
	if len(strings.Split(copied, "\n")) != 3 {
		t.Fatalf("a selection of three rows copied %q", copied)
	}
	term.ScrollToBottom()

	_, err = remote.Respond("apptr", win, "approve", "", "")
	if errors.Is(err, daemonclient.ErrNotPerson) {
		t.Fatalf("attach the person's presence: %v", err)
	}
	var ce *daemonclient.VerbCallError
	if !errors.As(err, &ce) {
		t.Fatalf("attach the person's presence: respond failed before the daemon answered: %v", err)
	}
	step("respond on a pane that asks nothing: %s", ce.Code)

	wrong := ed25519Signer(t)
	bad, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		HostKey:       string(ssh.MarshalAuthorizedKey(wrong.PublicKey())),
		ClientVersion: "e2e", Log: func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("start the pinned link: %v", err)
	}
	defer bad.Close()
	octx, ocancel := context.WithTimeout(ctx, 5*time.Second)
	conn, err := bad.Open(octx, daemonclient.OpenOptions{})
	ocancel()
	if err == nil {
		_ = conn.Close()
		t.Fatal("a link pinned to another host key connected")
	}
	waitHostKeyRefused(t, bad)
	step("pinned to another key: %s, %s", bad.Status().State, bad.Status().Text)

	if err := os.WriteFile(known, ssh.MarshalAuthorizedKey(wrong.PublicKey()), 0o600); err != nil {
		t.Fatal(err)
	}
	tofu, err := dial.NewSSHLink(dial.SSHConfig{
		Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		KnownHostFile: known, ClientVersion: "e2e", Log: func(string, ...any) {},
	})
	if err != nil {
		t.Fatalf("start the key file link: %v", err)
	}
	defer tofu.Close()
	octx, ocancel = context.WithTimeout(ctx, 5*time.Second)
	conn, err = tofu.Open(octx, daemonclient.OpenOptions{})
	ocancel()
	if err == nil {
		_ = conn.Close()
		t.Fatal("a link whose key file holds another host key connected")
	}
	waitHostKeyRefused(t, tofu)
	step("key file holds another key: %s, %s", tofu.Status().State, tofu.Status().Text)
}

func waitHostKeyRefused(t *testing.T, link *dial.SSHLink) {
	t.Helper()
	waitUntil(t, "the link says the host key changed", uiTimeout, func() (bool, string) {
		st := link.Status()
		return st.State == daemonclient.TransportDown && strings.Contains(st.Text, "host key"), fmt.Sprintf("%s: %s (%s)", st.State, st.Text, st.Detail)
	})
}

type appSSHServer struct {
	addr    string
	hostKey ssh.Signer
}

func ed25519Signer(t *testing.T) ssh.Signer {
	t.Helper()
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

func startAppSSHServer(t *testing.T, base string, device ssh.PublicKey) *appSSHServer {
	t.Helper()
	hostKey := ed25519Signer(t)
	conf := &ssh.ServerConfig{
		PublicKeyCallback: func(_ ssh.ConnMetadata, key ssh.PublicKey) (*ssh.Permissions, error) {
			if string(key.Marshal()) == string(device.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("unknown key")
		},
	}
	conf.AddHostKey(hostKey)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	t.Cleanup(func() {
		_ = ln.Close()
		wg.Wait()
	})
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				serveAppSSH(t, base, nc, conf)
			}()
		}
	}()
	return &appSSHServer{addr: ln.Addr().String(), hostKey: hostKey}
}

func serveAppSSH(t *testing.T, base string, nc net.Conn, conf *ssh.ServerConfig) {
	sc, chans, reqs, err := ssh.NewServerConn(nc, conf)
	if err != nil {
		return
	}
	defer sc.Close()
	go ssh.DiscardRequests(reqs)
	for nch := range chans {
		if nch.ChannelType() != "session" {
			_ = nch.Reject(ssh.UnknownChannelType, "only sessions")
			continue
		}
		ch, creqs, err := nch.Accept()
		if err != nil {
			continue
		}
		go runAppProxy(t, base, ch, creqs)
	}
}

func runAppProxy(t *testing.T, base string, ch ssh.Channel, reqs <-chan *ssh.Request) {
	defer ch.Close()
	for req := range reqs {
		if req.Type != "exec" {
			_ = req.Reply(false, nil)
			continue
		}
		_ = req.Reply(true, nil)
		cmd := exec.Command(tuiosBin, "stdio-proxy", "--as", "phone")
		cmd.Dir = workDirIn(t, base)
		cmd.Env = append(os.Environ(), "SHELL=/bin/sh")
		for _, key := range xdgKeys {
			cmd.Env = append(cmd.Env, key+"="+xdgDir(base, key))
		}
		cmd.Stdin = ch
		cmd.Stdout = ch
		cmd.Stderr = ch.Stderr()
		status := uint32(0)
		if err := cmd.Run(); err != nil {
			status = 1
		}
		_, _ = ch.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{status}))
		_, _ = io.Copy(io.Discard, ch)
		return
	}
}
