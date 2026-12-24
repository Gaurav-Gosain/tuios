//go:build mygo0

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/trpserver"
)

func (r *touchRig) forced() string {
	return "command=\"tuios stdio-proxy --as phone --pair " + rigPair + "\",restrict "
}

func (r *touchRig) serveTRP(env ...string) (stop func()) {
	r.t.Helper()
	_, pub, err := dial.LoadKey(r.dir, "tuios-mobile")
	if err != nil {
		r.t.Fatal(err)
	}
	keys := filepath.Join(r.dir, "trp_keys")
	line := r.forced() + strings.TrimSpace(pub) + "\n"
	if err := os.WriteFile(keys, []byte(line), 0o600); err != nil {
		r.t.Fatal(err)
	}
	log, err := os.Create(filepath.Join(r.dir, "trp.log"))
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := r.command("server", "--listen", "127.0.0.1:0", "--authorized-keys", keys)
	cmd.Env = append(append([]string{}, r.env...), env...)
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		r.t.Fatal(err)
	}
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
			_ = log.Close()
		}
	}
	r.t.Cleanup(stop)
	if !waitFor(20*time.Second, func() bool {
		data, _ := os.ReadFile(filepath.Join(r.dir, "sta", "tuios", "trp", "server.json"))
		return strings.Contains(string(data), "SHA256:")
	}) {
		b, _ := os.ReadFile(log.Name())
		r.t.Fatalf("the TRP server does not run:\n%s", b)
	}
	return stop
}

func (r *touchRig) app() *backend {
	r.t.Helper()
	b, err := newBackend(r.dir, func() {})
	if err != nil {
		r.t.Fatal(err)
	}
	r.t.Cleanup(func() { stopAll(b) })
	return b
}

func stopAll(b *backend) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, c := range b.conns {
		c.stop()
	}
}

func (r *touchRig) up(b *backend, via string, within time.Duration) phone.Machine {
	r.t.Helper()
	var m phone.Machine
	if !waitFor(within, func() bool { m = b.Snapshot().Machines[0]; return m.Up() && m.Via == via }) {
		log, _ := os.ReadFile(filepath.Join(r.dir, "trp.log"))
		r.t.Fatalf("the app is not up over %s: status %+v, advice %q, via %q\n%s", via, m.Status, m.Advice, m.Via, log)
	}
	return m
}

func (r *touchRig) learn() {
	r.t.Helper()
	b := r.app()
	r.up(b, "SSH", 20*time.Second)
	if !waitFor(10*time.Second, func() bool {
		var list []saved
		data, _ := os.ReadFile(filepath.Join(r.dir, "machines.json"))
		return json.Unmarshal(data, &list) == nil && len(list) == 1 && list[0].TRPPin != ""
	}) {
		r.t.Fatal("the app did not learn the TRP server over SSH")
	}
	stopAll(b)
}

func shows(p phone.Pane, want string) bool {
	var text strings.Builder
	for _, l := range p.Term().Frame().Lines {
		for _, run := range l.Runs {
			text.WriteString(run.Text)
		}
		text.WriteByte('\n')
	}
	return strings.Contains(text.String(), want)
}

// TestPairedDeviceOverTRP: a device whose key is a paired key, a forced
// command in authorized_keys, connects over SSH, learns the TRP server, and
// from then on works over tuios:// as it did over SSH. A lost connection
// keeps the pane, and a server that stops leaves the machine up over SSH.
func TestPairedDeviceOverTRP(t *testing.T) {
	for _, carrier := range []string{"quic", "tcp"} {
		t.Run(carrier, func(t *testing.T) {
			r := newTouchRig(t)
			var env []string
			if carrier == "tcp" {
				env = append(env, testknob.Env+"=trp_no_quic=1")
			}
			stop := r.serveTRP(env...)
			r.learn()

			b := r.app()
			m := r.up(b, "tuios://", 20*time.Second)
			if !strings.Contains(m.Status.Text, "over "+carrier) {
				t.Fatalf("the status is %q, want %s", m.Status.Text, carrier)
			}
			id := r.pane("cat", "", "cat")
			var rows []dc.WindowRow
			if !waitFor(10*time.Second, func() bool {
				var err error
				rows, err = b.Windows("devbox", "qa")
				return err == nil && len(rows) > 1
			}) {
				t.Fatalf("the app lists %+v", rows)
			}
			p := b.OpenPane("devbox", "qa", id, func() {})
			t.Cleanup(p.Close)
			say := func(text string) {
				t.Helper()
				if !waitFor(20*time.Second, func() bool { return b.SendNow("devbox", "qa", id, text) == nil }) {
					t.Fatalf("the app cannot type %q", text)
				}
				if !waitFor(20*time.Second, func() bool { return shows(p, text) }) {
					t.Fatalf("the pane does not show %q", text)
				}
			}
			say("over the link")
			r.asPerson(b)

			for range 3 {
				b.networkChanged()
			}
			say("after the network changed")
			r.up(b, "tuios://", 20*time.Second)

			stop()
			lost := time.Now()
			if !waitFor(8*time.Second, func() bool { return b.Snapshot().Machines[0].Status.Text == "Reconnecting" }) {
				t.Fatalf("the app shows %+v after the server stopped", b.Snapshot().Machines[0].Status)
			}
			t.Logf("Reconnecting after %s", time.Since(lost))
			if p.Err() != "Reconnecting." {
				t.Fatalf("the pane says %q", p.Err())
			}
			p.Send([]byte("typed while away\r"))
			r.up(b, "SSH", 15*time.Second)
			t.Logf("up over ssh after %s", time.Since(lost))
			if !waitFor(10*time.Second, func() bool { return shows(p, "typed while away") }) {
				t.Fatal("the keys typed while the link was away did not go to the pane")
			}
			say("over ssh again")
		})
	}
}

// TestPaneWithoutWrite: a device that may only list and mail sees the pane.
// Its typing is refused with the missing right and the table that grants it,
// the pane stays open, and typing works after the right is given.
func TestPaneWithoutWrite(t *testing.T) {
	r := newTouchRig(t, "list", "mail")
	r.serveTRP()
	r.learn()
	b := r.app()
	r.up(b, "tuios://", 20*time.Second)
	id := r.pane("ready", "ready", "sh", "-c", "echo ready; cat")
	p := b.OpenPane("devbox", "qa", id, func() {})
	t.Cleanup(p.Close)
	p.Fit(50, 20)
	if !waitFor(20*time.Second, func() bool { return shows(p, "ready") && p.Err() == "" }) {
		t.Fatalf("the pane does not show: %q", p.Err())
	}
	if err := p.Refusal(); err != nil {
		t.Fatalf("a refusal before typing: %v", err)
	}
	p.Send([]byte("not allowed\r"))
	if !waitFor(10*time.Second, func() bool { return p.Refusal() != nil }) {
		t.Fatal("the pane does not say that the typing was refused")
	}
	g := appui.MissingGrant(p.Refusal())
	if !slices.Equal(g.Missing, []string{"write"}) || g.Table != "[hosts.phone]" {
		t.Fatalf("the refusal names %+v: %v", g, p.Refusal())
	}
	_, err := b.Do("devbox", "new-window", map[string]any{"session": "qa"})
	if g := appui.MissingGrant(err); !slices.Equal(g.Missing, []string{"open"}) {
		t.Fatalf("a new pane is refused with %+v: %v", g, err)
	}
	if p.Err() != "" || shows(p, "not allowed") {
		t.Fatalf("the pane says %q, or it took the keys", p.Err())
	}

	r.allow("list", "mail", "write")
	r.run("config", "apply")
	if !waitFor(20*time.Second, func() bool {
		p.Send([]byte("allowed\r"))
		return shows(p, "allowed")
	}) {
		t.Fatal("the pane takes no typing after the right was given")
	}
	if !waitFor(10*time.Second, func() bool { return p.Refusal() == nil }) {
		t.Fatalf("the refusal stays: %v", p.Refusal())
	}
	if !waitFor(10*time.Second, func() bool { cols, _ := p.Term().Size(); return cols == 50 }) {
		cols, rows := p.Term().Size()
		t.Fatalf("the pane did not take the size of the device: %dx%d", cols, rows)
	}
}

func (r *touchRig) asPerson(b *backend) {
	r.t.Helper()
	rm, _, err := b.remote("devbox")
	if err != nil {
		r.t.Fatal(err)
	}
	err = rm.CallHuman("respond", map[string]any{"session": "qa", "window": "none", "action": "approve"}, nil)
	if code := dc.VerbErrCode(err); code != "window_not_found" {
		r.t.Fatalf("an answer of the person to no window gives %v, code %q", err, code)
	}
}

// TestRefusedTRPGoesToSSH: a TRP server that takes the key and refuses the
// stream to the daemon leaves the machine up over SSH at once, and the app does
// not try it again at the next connection.
func TestRefusedTRPGoesToSSH(t *testing.T) {
	r := newTouchRig(t)
	_, pub, err := dial.LoadKey(r.dir, "tuios-mobile")
	if err != nil {
		t.Fatal(err)
	}
	for name, options := range map[string]string{"plain": "", "paired": r.forced()} {
		t.Run(name, func(t *testing.T) {
			r.t = t
			keys := filepath.Join(t.TempDir(), "keys")
			if err := os.WriteFile(keys, []byte(options+strings.TrimSpace(pub)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			srv, err := trpserver.New(trpserver.Config{Listen: "127.0.0.1:0", AuthorizedKeys: keys, SocketPath: filepath.Join(r.dir, "none.sock")})
			if err != nil {
				t.Fatal(err)
			}
			go func() { _ = srv.Serve(t.Context()) }()
			file := filepath.Join(r.dir, "machines.json")
			var list []saved
			data, _ := os.ReadFile(file)
			if err := json.Unmarshal(data, &list); err != nil {
				t.Fatal(err)
			}
			list[0].TRPAddr, list[0].TRPPin = srv.Addr().String(), srv.Pin().String()
			data, _ = json.Marshal(list)
			if err := os.WriteFile(file, data, 0o600); err != nil {
				t.Fatal(err)
			}
			b := r.app()
			m := b.conns[0].saved()
			r.up(b, "SSH", 8*time.Second)
			if !b.trpRests(m) {
				t.Fatal("the app tries the refused tuios:// again at once")
			}
		})
	}
}
