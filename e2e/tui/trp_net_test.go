package tuie2e

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

const (
	netNear  = "10.9.1.2"
	netFar   = "10.9.2.2"
	netRelay = "10.9.3.2"
)

type trpNet struct {
	t                    *testing.T
	hub, near, far, mid  trpNetns
	nearNAT, farNAT      trpNetns
	nearLeg, farLeg      string
	nearWhere, farWhere  trpNetns
	relayPort, serverTRP int
}

func holdNetns(t *testing.T, in *trpNetns) trpNetns {
	t.Helper()
	args := []string{"unshare", "--user", "--map-root-user", "--net", "sleep", "3600"}
	if in != nil {
		args = append(in.prefix(), "unshare", "--net", "sleep", "3600")
	}
	holder := exec.Command(args[0], args[1:]...)
	if err := holder.Start(); err != nil {
		t.Skipf("cannot make a network namespace without root: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = holder.Wait(); close(done) }()
	t.Cleanup(func() {
		_ = holder.Process.Kill()
		<-done
	})
	ns := trpNetns{holder: holder.Process.Pid}
	mine, _ := os.Readlink("/proc/self/ns/net")
	if in != nil {
		mine, _ = os.Readlink(fmt.Sprintf("/proc/%d/ns/net", in.holder))
	}
	waitUntil(t, "the network namespace never came up", bootTimeout, func() (bool, string) {
		comm, _ := os.ReadFile(fmt.Sprintf("/proc/%d/comm", ns.holder))
		now, err := os.Readlink(fmt.Sprintf("/proc/%d/ns/net", ns.holder))
		return err == nil && now != mine && strings.TrimSpace(string(comm)) == "sleep", now
	})
	return ns
}

func (ns trpNetns) prefix() []string {
	return []string{"nsenter", "-t", strconv.Itoa(ns.holder), "-U", "-n", "--preserve-credentials", "--"}
}

func (n *trpNet) sh(ns trpNetns, script string) {
	n.t.Helper()
	if out, err := ns.command("sh", "-euc", script).CombinedOutput(); err != nil {
		if strings.Contains(string(out), "netem") || strings.Contains(string(out), "nft") || strings.Contains(string(out), "not permitted") {
			n.t.Skipf("this machine cannot build the test network: %v: %s", err, out)
		}
		n.t.Fatalf("build the test network: %v: %s\n%s", err, out, script)
	}
}

func (n *trpNet) wire(router trpNetns, dev string, end trpNetns, net string) {
	n.t.Helper()
	n.sh(router, fmt.Sprintf("ip link add %[1]s type veth peer name eth0 netns %[2]d; ip addr add %[3]s.1/24 dev %[1]s; ip link set %[1]s up", dev, end.holder, net))
	n.sh(end, fmt.Sprintf("ip link set lo up; ip addr add %[1]s.2/24 dev eth0; ip link set eth0 up; ip route add default via %[1]s.1", net))
}

func newTRPNet(t *testing.T, nat bool) *trpNet {
	t.Helper()
	requireReal(t, "two networks with a relay in a third")
	needTool(t, "unshare")
	needTool(t, "nsenter")
	needTool(t, "ip")
	needTool(t, "tc")
	needTool(t, "nft")
	n := &trpNet{t: t, hub: holdNetns(t, nil), relayPort: 4433, serverTRP: 7878}
	n.near, n.far, n.mid = holdNetns(t, &n.hub), holdNetns(t, &n.hub), holdNetns(t, &n.hub)
	n.sh(n.hub, "ip link set lo up; echo 1 > /proc/sys/net/ipv4/ip_forward")
	n.wire(n.hub, "relay0", n.mid, "10.9.3")
	if !nat {
		n.wire(n.hub, "near0", n.near, "10.9.1")
		n.wire(n.hub, "far0", n.far, "10.9.2")
		n.nearWhere, n.farWhere, n.nearLeg, n.farLeg = n.hub, n.hub, "near0", "far0"
		return n
	}
	n.nearNAT, n.farNAT = holdNetns(t, &n.hub), holdNetns(t, &n.hub)
	n.wire(n.hub, "near0", n.nearNAT, "10.9.11")
	n.wire(n.hub, "far0", n.farNAT, "10.9.12")
	for _, side := range []struct {
		nat, end trpNetns
		net      string
	}{{n.nearNAT, n.near, "10.9.1"}, {n.farNAT, n.far, "10.9.2"}} {
		n.wire(side.nat, "in0", side.end, side.net)
		n.sh(side.nat, "echo 1 > /proc/sys/net/ipv4/ip_forward"+
			"; nft add table ip nat; nft 'add chain ip nat post { type nat hook postrouting priority 100 ; }'; nft add rule ip nat post oifname eth0 masquerade"+
			"; nft add table ip f; nft 'add chain ip f through { type filter hook forward priority 0 ; }'"+
			"; nft add rule ip f through iifname eth0 ct state established,related accept; nft add rule ip f through iifname eth0 drop"+
			"; nft 'add chain ip f in { type filter hook input priority 0 ; }'; nft add rule ip f in iifname eth0 ct state established,related accept; nft add rule ip f in iifname eth0 drop")
	}
	n.nearWhere, n.farWhere, n.nearLeg, n.farLeg = n.hub, n.hub, "near0", "far0"
	return n
}

func (n *trpNet) weather(spec string) {
	n.t.Helper()
	n.sh(n.nearWhere, "tc qdisc replace dev "+n.nearLeg+" root netem "+spec)
	n.sh(n.farWhere, "tc qdisc replace dev "+n.farLeg+" root netem "+spec)
}

func (n *trpNet) route(open bool) {
	n.t.Helper()
	verb := "add"
	if open {
		verb = "del"
	}
	if open {
		n.sh(n.hub, "nft add table ip fw; nft 'add chain ip fw through { type filter hook forward priority 0 ; }'"+
			"; nft add rule ip fw through ip saddr 10.9.1.0/24 ip daddr 10.9.2.0/24 udp dport != "+strconv.Itoa(n.serverTRP)+" drop"+
			"; nft add rule ip fw through ip saddr 10.9.2.0/24 ip daddr 10.9.1.0/24 udp sport != "+strconv.Itoa(n.serverTRP)+" drop")
	}
	n.sh(n.hub, "ip rule "+verb+" from 10.9.1.0/24 to 10.9.2.0/24 blackhole pref 10; ip rule "+verb+" from 10.9.2.0/24 to 10.9.1.0/24 blackhole pref 11")
}

type trpNetRig struct {
	*trpNet
	nearBase, farBase string
	relayBase, art    string
	env               []string
	srv               trpServer
	allow             string
	relayArgs         []string
	relay             *trpRelay
	serverLog         string
	step              func(format string, args ...any)
}

func (n *trpNet) startRelay(r *trpNetRig) {
	n.t.Helper()
	logPath := filepath.Join(r.art, "relay.log")
	before := len(trpReadLog(logPath))
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		n.t.Fatal(err)
	}
	args := append([]string{"relay", "--listen", netRelay + ":" + strconv.Itoa(n.relayPort), "--allow-nodes", r.allow, "--stats-every", "0"}, r.relayArgs...)
	cmd := n.mid.command(tuiosBin, args...)
	cmd.Dir = workDirIn(n.t, r.relayBase)
	cmd.Env = trpEnv(r.relayBase)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		n.t.Fatalf("start tuios relay: %v", err)
	}
	r.relay = &trpRelay{cmd: cmd, done: make(chan struct{}), log: logPath}
	rl := r.relay
	go func() { _ = cmd.Wait(); _ = logFile.Close(); close(rl.done) }()
	n.t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-rl.done
	})
	waitUntil(n.t, "tuios relay never said that it runs", bootTimeout, func() (bool, string) {
		log := trpReadLog(logPath)
		rec, ok := lastRelayLine(log[before:])
		rl.url, rl.pin = rec.URL, rec.Pin
		return ok, log
	})
}

func (r *trpNetRig) stopRelay(sig syscall.Signal) {
	r.t.Helper()
	if err := r.relay.cmd.Process.Signal(sig); err != nil {
		r.t.Fatal(err)
	}
	select {
	case <-r.relay.done:
	case <-time.After(10 * time.Second):
		r.t.Fatalf("ASSERTION: the relay did not stop after %s", sig)
	}
}

func newTRPNetRig(t *testing.T, nat bool, relayArgs ...string) *trpNetRig {
	t.Helper()
	t.Setenv("SSH_AUTH_SOCK", "")
	art := filepath.Join(artifactDir(t), strings.ReplaceAll(t.Name(), "/", "-"))
	if err := os.MkdirAll(art, 0o755); err != nil {
		t.Fatal(err)
	}
	var transcript strings.Builder
	start := time.Now()
	r := &trpNetRig{
		trpNet: newTRPNet(t, nat), nearBase: t.TempDir(), farBase: remoteMachine(t), relayBase: t.TempDir(), art: art, relayArgs: relayArgs,
		allow: filepath.Join(t.TempDir(), "relay-nodes"), env: []string{"TUIOS_SSH=/bin/false"},
		step: func(format string, args ...any) {
			fmt.Fprintf(&transcript, "%6.1fs "+format+"\n", append([]any{time.Since(start).Seconds()}, args...)...)
		},
	}
	t.Cleanup(func() {
		_ = os.WriteFile(filepath.Join(art, "steps.txt"), []byte(transcript.String()), 0o600)
		if t.Failed() {
			t.Logf("steps:\n%s\nserver:\n%s\nrelay:\n%s\nnear daemon:\n%s", transcript.String(), trpReadLog(r.serverLog), trpReadLog(r.relay.log),
				trpReadLog(filepath.Join(xdgDir(r.nearBase, "XDG_STATE_HOME"), "tuios", "daemon.log")))
		}
	})
	killDaemon(t, r.nearBase)
	trpAuthorize(t, r.farBase, trpKey(t, r.nearBase))

	var nodes strings.Builder
	for _, base := range []string{r.nearBase, r.farBase} {
		out, err := trpCLI(t, base, nil, "relay", "id")
		if err != nil || strings.Count(out, "\n") != 2 {
			t.Fatalf("ASSERTION: tuios relay id: %v: %s", err, out)
		}
		nodes.WriteString(out)
	}
	if err := os.WriteFile(r.allow, []byte(nodes.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	r.startRelay(r)
	r.step("the relay runs at %s", r.relay.url)

	conf := "[trp.reach]\nrelays = [{ url = \"" + r.relay.url + "\", pin = \"" + r.relay.pin + "\" }]\n"
	r.config(r.farBase, conf+fmt.Sprintf("[hosts.\"*\"]\nfiles_roots = [%q]\nfiles_min_free = \"0\"\n", r.farBase))
	if out, err := tuiosCLI(t, r.farBase, "new", "work", "--detach"); err != nil {
		t.Fatalf("create the far session: %v: %s", err, out)
	}
	r.startServer()
	addr := netFar + ":" + strconv.Itoa(r.serverTRP)
	r.config(r.nearBase, conf+"[hosts.far]\naddr = \"nobody@"+netFar+"\"\ntransport = \"trp\"\ntrp_addr = \""+addr+"\"\nconnect_timeout = 5\n")
	state := filepath.Join(xdgDir(r.nearBase, "XDG_STATE_HOME"), "tuios", "trp")
	for name, line := range map[string]string{"known_pins": addr + " " + r.srv.pin, "known_nodes": r.srv.node + " - " + addr} {
		if err := os.WriteFile(filepath.Join(state, name), []byte(line+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return r
}

func (r *trpNetRig) config(base, body string) {
	r.t.Helper()
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *trpNetRig) startServer() {
	r.t.Helper()
	r.serverLog = filepath.Join(r.art, "server.log")
	logFile, err := os.Create(r.serverLog)
	if err != nil {
		r.t.Fatal(err)
	}
	cmd := r.far.command(tuiosBin, "server", "--listen", ":"+strconv.Itoa(r.serverTRP))
	cmd.Dir = workDirIn(r.t, r.farBase)
	cmd.Env = trpEnv(r.farBase)
	cmd.Stdout, cmd.Stderr = logFile, logFile
	if err := cmd.Start(); err != nil {
		r.t.Fatalf("start tuios server: %v", err)
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); _ = logFile.Close(); close(done) }()
	r.t.Cleanup(func() {
		_ = cmd.Process.Signal(os.Interrupt)
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-done
		}
	})
	info := filepath.Join(xdgDir(r.farBase, "XDG_STATE_HOME"), "tuios", "trp", "server.json")
	waitUntil(r.t, "tuios server never wrote its record", bootTimeout, func() (bool, string) {
		b, err := os.ReadFile(info)
		return err == nil && r.srv.UnmarshalJSON(b) == nil && r.srv.port != 0, trpReadLog(r.serverLog)
	})
	waitUntil(r.t, "the server never homed on the relay", uiTimeout, func() (bool, string) {
		log := trpReadLog(r.serverLog)
		return strings.Contains(log, "homed on the relay"), log + trpReadLog(r.relay.log)
	})
}

func (r *trpNetRig) startNear() {
	r.t.Helper()
	cmd := r.near.command(tuiosBin, "new", "here", "--detach")
	cmd.Dir = workDirIn(r.t, r.nearBase)
	cmd.Env = trpEnv(r.nearBase, r.env...)
	if out, err := cmd.CombinedOutput(); err != nil {
		r.t.Fatalf("start the near daemon: %v: %s", err, out)
	}
}

func (r *trpNetRig) waitHosts(what, line string, within time.Duration) time.Duration {
	r.t.Helper()
	start := time.Now()
	waitUntil(r.t, what, within, func() (bool, string) {
		out, _ := trpCLI(r.t, r.nearBase, r.env, "hosts")
		return strings.Contains(out, line), out
	})
	took := time.Since(start)
	r.step("tuios hosts says %q after %s", line, took.Round(10*time.Millisecond))
	return took
}

func (r *trpNetRig) attach() *tuitest.Terminal {
	r.t.Helper()
	term := startIn(r.t, r.nearBase, startOpts{args: []string{"attach", "--host", "far", "work"}, env: append([]string{"SSH_AUTH_SOCK="}, r.env...), cols: 120, rows: 40})
	if err := term.WaitFor(func(s tuitest.Screen) bool { return strings.Contains(s.Text(), "╰──") }, bootTimeout); err != nil {
		r.t.Fatalf("ASSERTION: the client never drew the far session: %v\n%s", err, term.Snapshot())
	}
	return term
}

func (r *trpNetRig) types(term *tuitest.Terminal, tag string) time.Duration {
	r.t.Helper()
	start := time.Now()
	if err := term.SendKeys("echo " + tag + "-$((6*7))\r"); err != nil {
		r.t.Fatalf("type into the far shell: %v", err)
	}
	if err := term.WaitForText(tag+"-42", scaled(30*time.Second)); err != nil {
		r.t.Fatalf("ASSERTION: %s: typed text never reached the far shell: %v\n%s", tag, err, term.Snapshot())
	}
	took := time.Since(start)
	r.step("%s: the far shell answered after %s", tag, took.Round(time.Millisecond))
	return took
}

var numberedLine = regexp.MustCompile("(?m)^[0-9]+$")

// TestTRPRelayBetweenTwoNetworks links two machines whose networks have no route
// to each other. A relay in a third network carries the link, over legs with 1%
// loss and 20 ms each way.
//
//   - tuios hosts names the relay, and the far shell answers.
//   - The relay restarts while a person types 60 numbered lines, more keys than
//     the client sends without an answer. Each line must run once and in order:
//     the far shell writes them to a file.
//   - The relay restarts while a file is copied. The hash of the copy matches.
//   - The route opens, for the port of tuios server only. The link moves to a
//     direct connection by itself, and tuios hosts says so.
//   - The relay is killed. The direct link does not drop, and the shell answers.
//   - The relay comes back and the route closes. The link goes through the relay
//     again within seconds, and the same client still types into the same shell.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "TRP"): see the table there.
func TestTRPRelayBetweenTwoNetworks(t *testing.T) {
	r := newTRPNetRig(t, false)
	r.route(false)
	r.weather("delay 20ms loss 1%")
	if out, err := r.near.command("ping", "-c1", "-W1", netFar).CombinedOutput(); err == nil {
		t.Fatalf("the networks reach each other, so the test proves nothing: %s", out)
	}
	r.step("no route between %s and %s", netNear, netFar)
	r.startNear()
	viaRelay := "far: the link goes through the relay " + netRelay + ":" + strconv.Itoa(r.relayPort)
	r.waitHosts("the link never came up through the relay", viaRelay, 60*time.Second)
	term := r.attach()
	r.types(term, "FIRST")
	saveArtifact(t, term, r.art, "attached")

	typed := filepath.Join(r.farBase, "typed")
	for i := range 60 {
		if i == 20 {
			r.stopRelay(syscall.SIGTERM)
			r.step("the relay stopped after line %d", i)
		}
		if i == 40 {
			r.startRelay(r)
			r.step("the relay runs again after line %d", i)
		}
		if err := term.SendKeys(fmt.Sprintf("echo %d %s>>%s\r", i, strings.Repeat(" ", 100), typed)); err != nil {
			t.Fatal(err)
		}
	}
	want := make([]string, 60)
	for i := range want {
		want[i] = strconv.Itoa(i)
	}
	waitUntil(t, "the lines typed over a relay restart did not all run once and in order", 60*time.Second, func() (bool, string) {
		got := numberedLine.FindAllString(trpReadLog(typed), -1)
		return strings.Join(got, " ") == strings.Join(want, " "), strings.Join(got, " ")
	})
	r.step("60 typed lines ran once and in order over a relay restart")
	r.waitHosts("the link never came back through the relay", viaRelay, 60*time.Second)

	src, dst := filepath.Join(r.nearBase, "big"), filepath.Join(r.farBase, "big")
	writeRandomFile(t, src, 12<<20)
	copied := make(chan string, 1)
	start := time.Now()
	go func() {
		out, err := trpCLI(t, r.nearBase, r.env, "cp", src, "far:"+dst)
		if err != nil {
			out = "failed: " + err.Error() + ": " + out
		}
		copied <- out
	}()
	waitUntil(t, "the copy never moved a byte", 60*time.Second, func() (bool, string) {
		parts, _ := filepath.Glob(filepath.Join(r.farBase, "*big*"))
		hidden, _ := filepath.Glob(filepath.Join(r.farBase, ".*big*"))
		for _, p := range append(parts, hidden...) {
			if st, err := os.Stat(p); err == nil && st.Size() > 0 {
				return true, p
			}
		}
		return false, ""
	})
	r.stopRelay(syscall.SIGTERM)
	r.startRelay(r)
	r.step("the relay restarted in the middle of the copy")
	select {
	case out := <-copied:
		if strings.HasPrefix(out, "failed") || fileHash(t, dst) != fileHash(t, src) {
			t.Fatalf("ASSERTION: the copy over a relay restart is not whole: %s", out)
		}
	case <-time.After(scaled(150 * time.Second)):
		t.Fatal("ASSERTION: the copy never ended after the relay restart")
	}
	r.step("12 MiB copied over a relay restart in %s, hash equal", time.Since(start).Round(100*time.Millisecond))

	drops := func() int { h, _ := farHost(t, r.nearBase, r.env); return h.Drops }
	before := drops()
	r.route(true)
	r.step("the route between the networks opens")
	r.waitHosts("the link never moved to a direct connection", "far: the link is direct.", 90*time.Second)
	r.types(term, "DIRECT")
	r.stopRelay(syscall.SIGKILL)
	r.step("the relay is killed")
	r.types(term, "NORELAY")
	r.waitHosts("the direct link broke with the relay", "far: the link is direct.", 5*time.Second)
	r.types(term, "STILL")
	if got := drops(); got != before {
		t.Fatalf("ASSERTION: the link dropped %d times during the move and the loss of the relay", got-before)
	}

	r.startRelay(r)
	r.route(false)
	r.step("the relay runs again, and the route closes")
	if took := r.types(term, "BACK"); took > scaled(12*time.Second) {
		t.Errorf("ASSERTION: the shell stood still for %s when the direct way died, want at most 12s", took)
	}
	r.waitHosts("the link never went back to the relay", viaRelay, 90*time.Second)
	saveArtifact(t, term, r.art, "after")
	alive(t, term, "after every change of path")
}

// TestTRPHolePunching puts each machine behind a NAT that lets nothing in. With
// STUN on the relay, the link finds a direct path through both NATs, and lives on
// when the relay is killed. Without STUN, the link works and stays on the relay.
func TestTRPHolePunching(t *testing.T) {
	t.Run("stun", func(t *testing.T) {
		r := newTRPNetRig(t, true, "--stun", netRelay+":3478")
		r.weather("delay 20ms")
		r.startNear()
		r.waitHosts("the link never found a direct path through the NATs", "far: the link is direct.", 60*time.Second)
		term := r.attach()
		r.types(term, "PUNCHED")
		r.stopRelay(syscall.SIGKILL)
		r.types(term, "NORELAY")
		r.waitHosts("the direct path broke with the relay", "far: the link is direct.", 5*time.Second)
		if h, _ := farHost(t, r.nearBase, r.env); h.Drops != 0 {
			t.Fatalf("ASSERTION: the link dropped: %+v", h)
		}
		alive(t, term, "on a direct path with no relay")
	})
	t.Run("no stun", func(t *testing.T) {
		r := newTRPNetRig(t, true)
		r.weather("delay 20ms")
		r.startNear()
		r.waitHosts("the link never came up", "far: the link goes through the relay", 60*time.Second)
		term := r.attach()
		r.types(term, "RELAYED")
		quiet := time.Now().Add(8 * time.Second)
		waitUntil(t, "the quiet time did not pass", 30*time.Second, func() (bool, string) { return time.Now().After(quiet), "" })
		r.waitHosts("the link left the relay with no way to do so", "far: the link goes through the relay", 5*time.Second)
	})
}
