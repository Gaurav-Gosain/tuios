package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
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
			r.up(b, "SSH", 90*time.Second)
			say("over ssh again")
		})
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
