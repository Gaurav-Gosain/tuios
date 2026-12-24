package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const fakeTailnetIP = "100.64.0.9"

const fakeNetCheckGood = `{"UDP": true, "MappingVariesByDestIP": false, "UPnP": true, "PMP": false, "PCP": false}`

type fakeTailscale struct {
	dir string
}

func newFakeTailscale(t *testing.T, base string) fakeTailscale {
	t.Helper()
	f := fakeTailscale{dir: filepath.Join(base, "fake-tailscale")}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	script := `#!/bin/sh
state='` + f.dir + `'
for a in "$@"; do
  case "$a" in
    status) echo x >> "$state/asked"; cat "$state/status.json"; exit 0 ;;
    netcheck) cat "$state/netcheck.json"; exit 0 ;;
    ping) echo "$*" >> "$state/pinged"; exit 1 ;;
  esac
done
exit 1
`
	if err := os.WriteFile(filepath.Join(f.dir, "tailscale"), []byte(script), 0o700); err != nil { //nolint:gosec // a tailscale stand-in this test runs
		t.Fatal(err)
	}
	f.netCheck(t, fakeNetCheckGood)
	return f
}

func (f fakeTailscale) put(t *testing.T, name, body string) {
	t.Helper()
	tmp := filepath.Join(f.dir, name+".new")
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(tmp, filepath.Join(f.dir, name)); err != nil {
		t.Fatal(err)
	}
}

func (f fakeTailscale) path(t *testing.T, curAddr string) {
	t.Helper()
	f.put(t, "status.json", `{"Self": {"HostName": "here", "TailscaleIPs": ["100.64.0.1"]}, "Peer": {"nodekey:aa": {"HostName": "buildbox",
"TailscaleIPs": ["`+fakeTailnetIP+`"], "Online": true, "Active": true, "Relay": "fra", "CurAddr": "`+curAddr+`"}}}`)
}

func (f fakeTailscale) netCheck(t *testing.T, body string) {
	t.Helper()
	f.put(t, "netcheck.json", body)
}

func (f fakeTailscale) asked() int {
	b, _ := os.ReadFile(filepath.Join(f.dir, "asked"))
	return strings.Count(string(b), "x")
}

func (f fakeTailscale) env() string {
	return "PATH=" + f.dir + string(os.PathListSeparator) + os.Getenv("PATH")
}

type relayRig struct {
	base, remote string
	tail         fakeTailscale
	term         *tuitest.Terminal
	env          []string
}

func newRelayRig(t *testing.T, curAddr, theme string, cols, rows int) relayRig {
	t.Helper()
	requireReal(t, "a slow link between two daemons and a tailscale stand-in")
	r := relayRig{base: t.TempDir(), remote: remoteMachine(t)}
	writeRemoteConfig(t, r.remote, "[hosts.\"*\"]\nfiles_roots = [\"~\", \""+r.remote+"\"]\n")
	if out, err := tuiosCLI(t, r.remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	slow := writeThrottledFakeSSH(t, r.base, r.remote, 2<<20, 1<<20, 0, true)
	ssh := filepath.Join(r.base, "fake-ssh-named")
	script := "#!/bin/sh\nif [ \"$1\" = -G ]; then printf 'hostname " + fakeTailnetIP + "\\nuser someone\\nport 22\\n'; exit 0; fi\nexec '" + slow + "' \"$@\"\n"
	if err := os.WriteFile(ssh, []byte(script), 0o700); err != nil { //nolint:gosec // an ssh stand-in this test runs
		t.Fatal(err)
	}
	r.tail = newFakeTailscale(t, r.base)
	r.tail.path(t, curAddr)
	writeOneHostConfig(t, r.base, tuiosBin)
	if theme != "" {
		path := filepath.Join(r.base, "XDG_CONFIG_HOME", "tuios", "config.toml")
		body, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, append(body, []byte("\n[appearance]\ntheme = \""+theme+"\"\n")...), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	r.env = []string{"TUIOS_SSH=" + ssh, r.tail.env()}
	r.term = startIn(t, r.base, startOpts{args: []string{"new", "home"}, env: r.env, cols: cols, rows: rows})
	waitBoot(t, r.term)
	waitUntil(t, "the daemon never reported build up", 30*time.Second, func() (bool, string) {
		var out struct {
			Hosts []struct {
				Status string `json:"status"`
			} `json:"hosts"`
		}
		c := dialFileVerbs(t, r.base)
		defer func() { _ = c.conn.Close() }()
		c.must("list-hosts", nil, &out)
		return len(out.Hosts) == 1 && out.Hosts[0].Status == "up", ""
	})
	return r
}

func (r relayRig) copyUp(t *testing.T, size int) string {
	t.Helper()
	src := filepath.Join(r.base, "photos.tar")
	randomFile(t, src, size)
	return startHubCopy(t, r.base, map[string]any{
		"src": map[string]any{"path": src}, "dst": map[string]any{"host": "build", "path": filepath.Join(r.remote, "photos.tar")},
	})
}

func (r relayRig) relayOf(t *testing.T, id string) string {
	t.Helper()
	var out struct {
		Transfers []struct {
			State string `json:"state"`
			Relay *struct {
				Host string `json:"host"`
				Via  string `json:"via"`
			} `json:"relay"`
		} `json:"transfers"`
	}
	c := dialFileVerbs(t, r.base)
	defer func() { _ = c.conn.Close() }()
	c.must("transfer-list", map[string]any{"id": id}, &out)
	if len(out.Transfers) != 1 || out.Transfers[0].Relay == nil {
		return ""
	}
	return out.Transfers[0].Relay.Host + " " + out.Transfers[0].Relay.Via
}

func relayFrame(t *testing.T, term *tuitest.Terminal, name, theme string) {
	t.Helper()
	dir := os.Getenv("TUIOS_E2E_FRAMES")
	if dir == "" {
		return
	}
	p := shot.XTermPalette()
	if theme == "catppuccin_latte" {
		p.FG, p.BG = p.BG, p.FG
	}
	saveFrame(t, term, name)
	savePNG(t, term.Screen(), p, dir, name)
}

// TestASlowCopyThroughARelaySaysSo copies over a 2 MiB a second link whose
// path Tailscale calls a relay. The Copies panel, the settings row of the
// host, tuios hosts and tuios cp must say so and name the command to run.
// Tailscale must not be asked before the copy is slow, and only a few times
// in all. TUIOS_E2E_FRAMES adds the other sizes and themes.
func TestASlowCopyThroughARelaySaysSo(t *testing.T) {
	type look struct {
		name, theme string
		cols, rows  int
	}
	looks := []look{{"80x24-dark", "", 80, 24}}
	if os.Getenv("TUIOS_E2E_FRAMES") != "" {
		looks = append(looks, look{"80x24-light", "catppuccin_latte", 80, 24}, look{"160x45-dark", "", 160, 45}, look{"160x45-light", "catppuccin_latte", 160, 45})
	}
	for _, l := range looks {
		t.Run(l.name, func(t *testing.T) {
			r := newRelayRig(t, "", l.theme, l.cols, l.rows)
			if n := r.tail.asked(); n != 0 {
				t.Fatalf("ASSERTION: tuios asked Tailscale %d times with no copy and no listing", n)
			}
			id := r.copyUp(t, 60<<20)
			openCopies(t, r.term)
			flat := func(s tuitest.Screen) string {
				return strings.Join(strings.Fields(strings.ReplaceAll(s.Text(), "│", " ")), " ")
			}
			if err := r.term.WaitFor(func(s tuitest.Screen) bool {
				return containsAll(flat(s), "The link to build uses a Tailscale relay. A direct path is faster.", "Run 'tuios hosts test build' to find out why.")
			}, 30*time.Second); err != nil {
				t.Fatalf("ASSERTION: the panel does not say why the copy is slow: %v\n%s", err, r.term.Snapshot())
			}
			relayFrame(t, r.term, "relay-panel-"+l.name, l.theme)
			if n := r.tail.asked(); n != 1 {
				t.Errorf("ASSERTION: the copy asked Tailscale %d times, want 1", n)
			}
			if err := r.term.SendKeys(tuitest.Esc); err != nil {
				t.Fatal(err)
			}
			openSettings(t, r.term)
			if err := r.term.SendKeys("/", "build"); err != nil {
				t.Fatal(err)
			}
			if err := r.term.WaitFor(func(s tuitest.Screen) bool {
				return containsAll(flat(s), "The link to build uses a Tailscale relay. A direct path is faster.", "2 matches")
			}, uiTimeout); err != nil {
				t.Errorf("ASSERTION: the found row of the host does not name the relay: %v\n%s", err, r.term.Snapshot())
			}
			if err := r.term.SendKeys(tuitest.Tab); err != nil {
				t.Fatal(err)
			}
			if err := r.term.WaitFor(func(s tuitest.Screen) bool {
				text := flat(s)
				return !strings.Contains(text, "matches") && containsAll(text, "The link to build uses a Tailscale relay. A direct path is faster.", "Run 'tuios hosts test build' to find out why.")
			}, uiTimeout); err != nil {
				t.Errorf("ASSERTION: the settings row of the host does not name the relay: %v\n%s", err, r.term.Snapshot())
			}
			relayFrame(t, r.term, "relay-settings-"+l.name, l.theme)
			if err := r.term.SendKeys(tuitest.Esc); err != nil {
				t.Fatal(err)
			}
			sendKeys(t, r.term, tuitest.Ctrl('b'), "f")
			if err := r.term.WaitFor(func(s tuitest.Screen) bool {
				return containsAll(flat(s), "Copies 1 running", "The link to build uses a Tailscale relay. A direct path is faster.")
			}, uiTimeout); err != nil {
				t.Errorf("ASSERTION: the Files view does not name the relay under the copy: %v\n%s", err, r.term.Snapshot())
			}
			relayFrame(t, r.term, "relay-files-"+l.name, l.theme)
			dialFileVerbs(t, r.base).must("transfer-cancel", map[string]any{"id": id}, nil)

			out, err := tuiosCLIEnv(t, r.base, r.env, "hosts")
			if err != nil || !containsAll(out, "The link to build uses a Tailscale relay", "Run 'tuios hosts test build'") {
				t.Errorf("ASSERTION: tuios hosts does not say that the path goes through a relay: %v\n%s", err, out)
			}
			small := filepath.Join(r.base, "notes.tar")
			randomFile(t, small, 14<<20)
			out, err = tuiosCLIEnv(t, r.base, r.env, "cp", small, "build:"+r.remote+"/notes.tar")
			if err != nil || strings.Count(out, "The link to build uses a Tailscale relay") != 1 {
				t.Errorf("ASSERTION: tuios cp must say once that the path goes through a relay: %v\n%s", err, out)
			}
			t.Logf("tuios cp:\n%s", out)
			if n := r.tail.asked(); n > 3 {
				t.Errorf("ASSERTION: tuios asked Tailscale %d times with one daemon, want 3 at most", n)
			}
			live := startIn(t, r.base, startOpts{args: []string{"cp", small, "build:" + r.remote + "/live.tar"}, env: r.env, cols: l.cols, rows: l.rows, animations: true})
			if err := live.WaitFor(func(s tuitest.Screen) bool {
				return containsAll(flat(s), "The link to build uses a Tailscale relay. A direct path is faster.", "Run 'tuios hosts test build' to find out why.")
			}, 30*time.Second); err != nil {
				t.Errorf("ASSERTION: tuios cp on a terminal does not name the relay while it copies: %v\n%s", err, live.Snapshot())
			}
			relayFrame(t, live, "relay-cp-"+l.name, l.theme)
			if os.Getenv("TUIOS_E2E_FRAMES") != "" {
				for name, args := range map[string][]string{"relay-hosts-": {"hosts"}, "relay-test-": {"hosts", "test", "build"}} {
					term := startIn(t, r.base, startOpts{args: args, env: r.env, cols: l.cols, rows: l.rows, animations: true})
					_, _ = term.WaitExit(30 * time.Second)
					relayFrame(t, term, name+l.name, l.theme)
				}
			}
		})
	}
}

// TestASlowCopyOnADirectPathNamesNoRelay is the same slow copy when Tailscale
// says that the path is direct: tuios asked, and it must not name a relay.
func TestASlowCopyOnADirectPathNamesNoRelay(t *testing.T) {
	r := newRelayRig(t, "198.51.100.7:41641", "", 80, 24)
	id := r.copyUp(t, 60<<20)
	waitUntil(t, "tuios never asked Tailscale about the slow copy", 30*time.Second, func() (bool, string) {
		return r.tail.asked() > 0, strconv.Itoa(r.tail.asked())
	})
	quiet := time.Now().Add(2 * time.Second)
	waitUntil(t, "the quiet time did not pass", 10*time.Second, func() (bool, string) {
		if got := r.relayOf(t, id); got != "" {
			t.Fatalf("ASSERTION: a copy on a direct path names a relay: %s", got)
		}
		return time.Now().After(quiet), ""
	})
	dialFileVerbs(t, r.base).must("transfer-cancel", map[string]any{"id": id}, nil)
	out, err := tuiosCLIEnv(t, r.base, r.env, "hosts")
	if err != nil || strings.Contains(out, "relay") {
		t.Errorf("ASSERTION: tuios hosts names a relay for a direct path: %v\n%s", err, out)
	}
}

// TestHostsTestSaysWhyThereIsNoDirectPath runs tuios hosts test over a relay
// with each result that the network check of this machine can have, and over a
// direct path.
func TestHostsTestSaysWhyThereIsNoDirectPath(t *testing.T) {
	r := newRelayRig(t, "", "", 80, 24)
	for _, c := range []struct{ name, net, want string }{
		{"udp", `{"UDP": false, "MappingVariesByDestIP": null}`, "UDP does not work on the network of this machine."},
		{"nat", `{"UDP": true, "MappingVariesByDestIP": true, "UPnP": false}`, "Turn on UPnP or NAT-PMP on the router."},
		{"good", fakeNetCheckGood, "Run 'tailscale netcheck' on build."},
		{"none", "", "The check of this machine's network did not finish."},
	} {
		r.tail.netCheck(t, c.net)
		out, err := tuiosCLIEnv(t, r.base, r.env, "hosts", "test", "build")
		if err != nil || !containsAll(out, "The link to build uses a Tailscale relay", c.want) {
			t.Errorf("ASSERTION: %s: hosts test does not say %q: %v\n%s", c.name, c.want, err, out)
		}
		t.Logf("%s:\n%s", c.name, out)
	}
	r.tail.path(t, "198.51.100.7:41641")
	out, err := tuiosCLIEnv(t, r.base, r.env, "hosts", "test", "build", "--json")
	var rep struct {
		Check struct {
			Via string `json:"via"`
		} `json:"route_check"`
	}
	if err != nil || json.Unmarshal([]byte(out), &rep) != nil || rep.Check.Via != "direct" {
		t.Errorf("ASSERTION: hosts test --json does not give the direct path: %v\n%s", err, out)
	}
}
