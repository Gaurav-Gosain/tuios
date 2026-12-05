package tuie2e

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/crypto/ssh"
	"tuios.dev/trp/transport"

	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/trpclient"
)

// The app transport over tuios://: internal/trpclient's Client is the
// daemonclient.Transport, as guios and the phone app would hold it, against
// the real "tuios server --listen" of another isolated machine. Above it,
// daemonclient.Remote lists sessions, follows events, streams a pane into
// the apps' pane view, types into it, and attaches the person's presence.
// stream-pane and attach-presence hold their connection after the reply, so
// they pass only on a daemon stream, not on the Verb frames of the control
// stream.
//
// The artifact is app-transport-trp.txt under artifactDir.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md):
//   - with the FamilyDaemon case taken out of acceptStreams
//     (internal/trpserver/server.go), the server refuses every daemon stream
//     and the test fails at "the transport lists the session".
func TestAppTransportOverTRP(t *testing.T) {
	t.Setenv("SSH_AUTH_SOCK", "")
	base := t.TempDir()
	remote := remoteMachine(t)
	trpAuthorize(t, remote, trpKey(t, base))
	keyPEM, err := os.ReadFile(filepath.Join(xdgDir(base, "HOME"), ".ssh", "id_ed25519"))
	if err != nil {
		t.Fatalf("read the client key: %v", err)
	}
	signer, err := ssh.ParsePrivateKey(keyPEM)
	if err != nil {
		t.Fatalf("parse the client key: %v", err)
	}
	if out, err := tuiosCLI(t, remote, "new", "apptrp", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	srv := startTRPServer(t, remote)
	pin, err := transport.ParsePin(srv.pin)
	if err != nil {
		t.Fatalf("parse the pin %q: %v", srv.pin, err)
	}

	var log strings.Builder
	step := func(format string, args ...any) {
		fmt.Fprintf(&log, format+"\n", args...)
	}
	defer func() {
		path := filepath.Join(artifactDir(t), "app-transport-trp.txt")
		if err := os.WriteFile(path, []byte(log.String()), 0o644); err != nil {
			t.Errorf("write the artifact: %v", err)
		}
		t.Logf("artifact: %s", path)
	}()

	ctx := t.Context()
	client, err := trpclient.Dial(ctx, trpclient.Options{
		Addr: srv.uri("")[len("tuios://"):], Pin: pin, Signers: []ssh.Signer{signer}, Build: "e2e",
		Logf: func(format string, args ...any) { step(format, args...) },
	})
	if err != nil {
		t.Fatalf("dial the TRP server: %v", err)
	}
	var tr daemonclient.Transport = client
	r := daemonclient.NewRemote(tr, "e2e")
	defer r.Close()

	var sessions []daemonclient.SessionRow
	waitUntil(t, "the transport lists the session", uiTimeout, func() (bool, string) {
		sessions, err = r.Sessions()
		if err != nil {
			return false, err.Error()
		}
		for _, s := range sessions {
			if s.Name == "apptrp" {
				return true, ""
			}
		}
		return false, fmt.Sprintf("%+v", sessions)
	})
	st := tr.Status()
	step("status: %s (%s), caps human %v remote %v", st.State, st.Text, tr.Caps().Has(daemonclient.CapHuman), tr.Caps().Has(daemonclient.CapRemote))
	if st.State != daemonclient.TransportUp {
		t.Fatalf("the transport is %s after a listing: %s", st.State, st.Text)
	}

	events := make(chan daemonclient.Event, 64)
	go r.Watch(ctx, []string{daemonclient.EventWindowCreated}, func(ev daemonclient.Event) {
		select {
		case events <- ev:
		default:
		}
	})
	waitEvent := func(typ string) daemonclient.Event {
		t.Helper()
		var got daemonclient.Event
		waitUntil(t, "a "+typ+" event", uiTimeout, func() (bool, string) {
			select {
			case ev := <-events:
				got = ev
				return ev.Type == typ, ev.Type + " " + ev.State
			default:
				return false, "no event"
			}
		})
		return got
	}
	waitEvent(daemonclient.WatchUp)
	if err := r.Call("new-window", map[string]any{"session": "apptrp", "command": []string{"bash", "--norc", "--noprofile", "-i"}}, nil); err != nil {
		t.Fatalf("new-window: %v", err)
	}
	win := waitEvent(daemonclient.EventWindowCreated).Window
	step("event window-created for window %s", win)

	ps, reply, err := r.OpenPane(ctx, map[string]any{"session": "apptrp", "window": win})
	if err != nil {
		t.Fatalf("stream-pane over a daemon stream: %v", err)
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
		var b strings.Builder
		for _, l := range term.Frame().Lines {
			for _, run := range l.Runs {
				b.WriteString(run.Text)
			}
			b.WriteByte('\n')
		}
		return b.String()
	}
	waitUntil(t, "the shell in the streamed pane printed a prompt", uiTimeout, func() (bool, string) {
		var out struct {
			Content string `json:"content"`
		}
		if err := r.Call("capture-pane", map[string]any{"session": "apptrp", "window": win}, &out); err != nil {
			return false, err.Error()
		}
		c := strings.TrimRight(out.Content, " \n")
		return strings.HasSuffix(c, "$") || strings.HasSuffix(c, "#"), c
	})
	if err := ps.Input([]byte("echo typed-over-$((6*7))-trp\n")); err != nil {
		t.Fatalf("type into the pane: %v", err)
	}
	waitUntil(t, "the pane view shows the command's output", uiTimeout, func() (bool, string) {
		s := screen()
		return strings.Contains(s, "typed-over-42-trp"), s
	})
	step("the pane view shows: typed-over-42-trp")

	_, err = r.Respond("apptrp", win, "approve", "", "")
	if errors.Is(err, daemonclient.ErrNotPerson) {
		t.Fatalf("attach the person's presence: %v", err)
	}
	var ce *daemonclient.VerbCallError
	if !errors.As(err, &ce) {
		t.Fatalf("attach the person's presence: respond failed before the daemon answered: %v", err)
	}
	step("respond on a pane that asks nothing: %s", ce.Code)

	_ = r.Close()
	if st := tr.Status(); st.State != daemonclient.TransportClosed {
		t.Fatalf("the transport is %s after Close", st.State)
	}
	step("after Close: %s", tr.Status().State)
}
