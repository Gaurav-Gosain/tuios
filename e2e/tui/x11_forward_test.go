package tuie2e

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

type xServer struct {
	display string
	auth    string
}

func startCookieXvfb(t *testing.T) xServer {
	t.Helper()
	for _, tool := range []string{"Xvfb", "xdpyinfo", "xauth"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	dir := t.TempDir()
	auth := filepath.Join(dir, "Xauthority")
	cookie := make([]byte, 16)
	_, _ = rand.Read(cookie)
	display := ""
	for n := 70; n < 90 && display == ""; n++ {
		_, sockErr := os.Stat("/tmp/.X11-unix/X" + strconv.Itoa(n))
		_, lockErr := os.Stat("/tmp/.X" + strconv.Itoa(n) + "-lock")
		if os.IsNotExist(sockErr) && os.IsNotExist(lockErr) {
			display = ":" + strconv.Itoa(n)
		}
	}
	if display == "" {
		t.Fatal("no free X display between :70 and :89")
	}
	if out, err := exec.Command("xauth", "-f", auth, "add", display, ".", hex.EncodeToString(cookie)).CombinedOutput(); err != nil {
		t.Fatalf("xauth add: %v %s", err, out)
	}
	cmd := exec.Command("Xvfb", display, "-nolisten", "tcp", "-auth", auth, "-screen", "0", "640x480x24")
	if err := cmd.Start(); err != nil {
		t.Fatalf("start Xvfb: %v", err)
	}
	exited := make(chan struct{})
	go func() { _, _ = cmd.Process.Wait(); close(exited) }()
	t.Cleanup(func() { _ = cmd.Process.Kill(); <-exited })
	waitUntil(t, "Xvfb answers on "+display, 10*time.Second, func() (bool, string) {
		select {
		case <-exited:
			t.Fatalf("Xvfb on %s exited before it answered", display)
		default:
		}
		probe := exec.Command("xdpyinfo", "-display", display)
		probe.Env = append(os.Environ(), "XAUTHORITY="+auth)
		out, err := probe.CombinedOutput()
		return err == nil, string(out)
	})
	return xServer{display: display, auth: auth}
}

// untrustedWorks checks that the X server takes an untrusted cookie it made
// itself, without tuios in the way. An X server without the SECURITY
// extension cannot, and the untrusted mode then has nothing to test.
func untrustedWorks(t *testing.T, x xServer) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "untrusted")
	gen := exec.Command("xauth", "-f", path, "generate", x.display, "MIT-MAGIC-COOKIE-1", "untrusted", "timeout", "1260")
	gen.Env = append(os.Environ(), "XAUTHORITY="+x.auth, "DISPLAY="+x.display)
	out, err := gen.CombinedOutput()
	list, _ := exec.Command("xauth", "-f", path, "list").CombinedOutput()
	probe := exec.Command("xdpyinfo", "-display", x.display)
	probe.Env = append(os.Environ(), "XAUTHORITY="+path)
	pout, perr := probe.CombinedOutput()
	t.Logf("xauth generate: %v %s; list: %s; xdpyinfo with it: %v %.200s", err, out, list, perr, pout)
	if err != nil || perr != nil {
		t.Skip("this X server does not take its own untrusted cookie")
	}
}

type x11Rig struct {
	base, remote string
	env          []string
}

func startX11Rig(t *testing.T, x xServer, extra, farConfig string) x11Rig {
	t.Helper()
	requireReal(t, "a real X server reached over a real link")
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	writeOneHostConfig(t, base, tuiosBin)
	cfg := filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml")
	f, err := os.OpenFile(cfg, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(extra)
	_ = f.Close()
	if farConfig != "" {
		dir := filepath.Join(remote, "XDG_CONFIG_HOME", "tuios")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "config.toml"), []byte(farConfig), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	noDisplay := []string{"DISPLAY=", "XAUTHORITY=", "WAYLAND_DISPLAY="}
	killDaemon(t, remote)
	if out, err := tuiosCLIEnv(t, remote, noDisplay, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	env := []string{"TUIOS_SSH=" + ssh, "DISPLAY=" + x.display, "XAUTHORITY=" + x.auth, "WAYLAND_DISPLAY="}
	killDaemon(t, base)
	if out, err := tuiosCLIEnv(t, base, env, "new", "home", "--detach"); err != nil {
		t.Fatalf("start this machine's daemon: %v\n%s", err, out)
	}
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	return x11Rig{base: base, remote: remote, env: env}
}

func (r x11Rig) runInFarPane(t *testing.T, name, script string) string {
	t.Helper()
	out := filepath.Join(r.remote, name+".out")
	done := filepath.Join(r.remote, name+".done")
	line := "{ " + script + " ; } > " + out + " 2>&1; echo $? > " + done
	if o, err := tuiosCLIEnv(t, r.base, r.env, "new-window", name, "-s", "home", "--host", "build", "--", "/bin/sh", "-c", line); err != nil {
		t.Fatalf("open a pane on build: %v\n%s", err, o)
	}
	waitFileExists(t, done, "the pane on build never finished", 30*time.Second)
	waitUntil(t, "the pane wrote its exit status", 5*time.Second, func() (bool, string) {
		b, _ := os.ReadFile(done)
		return strings.TrimSpace(string(b)) != "", string(b)
	})
	b, _ := os.ReadFile(out)
	code, _ := os.ReadFile(done)
	return strings.TrimSpace(string(code)) + "|" + string(b)
}

// TestX11ForwardingShowsAFarProgramOnThisDisplay is #3061: a pane on a
// linked host had no DISPLAY, so xclock failed there while ssh -Y worked.
// The hub runs an Xvfb with a cookie; build's daemon has no display at all.
//
// How this could fail, and what each subtest checks:
//   - untrusted: forward_x11 alone must give the pane a DISPLAY that reaches
//     this machine's X server through an untrusted cookie. xdpyinfo in the
//     pane prints this server's vendor.
//   - trusted: forward_x11_trusted does the same with the person's cookie.
//   - wrong cookie: a far client that does not hold the fake cookie must not
//     reach the X server.
//   - off: a host without forward_x11 gets no DISPLAY.
//   - refused: build allows no x11 for this machine; the hub reports the
//     refusal and the pane gets no DISPLAY.
//
// Negative control: on origin/main forward_x11 is an unknown key and the pane
// prints an empty DISPLAY, so untrusted and trusted fail.
func TestX11ForwardingShowsAFarProgramOnThisDisplay(t *testing.T) {
	x := startCookieXvfb(t)
	xdpy := `printf 'DISPLAY=%s\n' "$DISPLAY"; xdpyinfo | head -n 4`

	for _, mode := range []struct{ name, extra, state string }{
		{"untrusted", "forward_x11 = true\n", "On (untrusted)"},
		{"trusted", "forward_x11 = true\nforward_x11_trusted = true\n", "On (trusted)"},
	} {
		t.Run(mode.name, func(t *testing.T) {
			if mode.name == "untrusted" {
				untrustedWorks(t, x)
			}
			r := startX11Rig(t, x, mode.extra, "")
			waitForHostListing(t, r.base, func(s string) bool { return strings.Contains(s, "X11 forwarding: "+mode.state) },
				"the hub never reported X11 forwarding "+mode.state)
			got := r.runInFarPane(t, "xdpy-"+mode.name, xdpy)
			if !strings.HasPrefix(got, "0|DISPLAY=localhost:") || !strings.Contains(got, "vendor string") {
				dumpLinkLogs(t, r.base, r.remote)
				t.Fatalf("ASSERTION: xdpyinfo in a pane on build did not reach this display: %q", got)
			}
			if mode.name == "untrusted" {
				got := r.runInFarPane(t, "wrong-cookie", "XAUTHORITY=/dev/null xdpyinfo")
				if strings.HasPrefix(got, "0|") {
					t.Fatalf("ASSERTION: a far client with no cookie reached the X server: %q", got)
				}
			}
		})
	}

	t.Run("off", func(t *testing.T) {
		r := startX11Rig(t, x, "", "")
		got := r.runInFarPane(t, "no-x11", `printf 'DISPLAY=%s\n' "$DISPLAY"`)
		if got != "0|DISPLAY=\n" {
			t.Fatalf("ASSERTION: a host without forward_x11 gave the pane %q", got)
		}
		if out, _ := tuiosCLI(t, r.base, "hosts"); strings.Contains(out, "X11 forwarding") {
			t.Errorf("a host without forward_x11 reports X11 forwarding:\n%s", out)
		}
	})

	t.Run("refused", func(t *testing.T) {
		far := "[hosts.\"*\"]\nallow = [\"list\", \"mail\", \"open\", \"write\"]\n"
		r := startX11Rig(t, x, "forward_x11 = true\nforward_x11_trusted = true\n", far)
		waitForHostListing(t, r.base, func(s string) bool { return strings.Contains(s, "X11 forwarding: Off. The host refused") },
			"the hub never reported the refusal")
		got := r.runInFarPane(t, "refused", `printf 'DISPLAY=%s\n' "$DISPLAY"`)
		if got != "0|DISPLAY=\n" {
			t.Fatalf("ASSERTION: a host that refused x11 gave the pane %q", got)
		}
	})
}
