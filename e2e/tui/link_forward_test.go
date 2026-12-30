package tuie2e

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const farDevBody = "far-dev-server"

func farDevServer(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{
		Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, farDevBody)
		}),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() { _ = srv.Serve(ln) }()
	t.Cleanup(func() { _ = srv.Close() })
	return ln.Addr().(*net.TCPAddr).Port
}

func setAppearance(t *testing.T, base, lines string) {
	t.Helper()
	path := filepath.Join(base, "XDG_CONFIG_HOME", "tuios", "config.toml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for line := range strings.SplitSeq(string(data), "\n") {
		key, _, _ := strings.Cut(line, " =")
		if !strings.Contains(lines, key+" =") || key == "" {
			kept = append(kept, line)
		}
	}
	body := strings.Replace(strings.Join(kept, "\n"), "[appearance]\n", "[appearance]\n"+lines, 1)
	writeConfigAtomically(t, path, []byte(body))
}

func farPortConnections(remote string, port int) int {
	data, _ := os.ReadFile(filepath.Join(xdgDir(remote, "XDG_STATE_HOME"), "tuios", "daemon.log"))
	return strings.Count(string(data), "connected to port "+strconv.Itoa(port)+" on this machine")
}

func waitFarPortConnections(t *testing.T, remote string, port, want int) {
	t.Helper()
	waitUntil(t, "build's daemon logs the probe and the page", uiTimeout, func() (bool, string) {
		n := farPortConnections(remote, port)
		return n >= want, fmt.Sprintf("%d connections to port %d in the log, want %d", n, port, want)
	})
}

func forwardAnswers(addr string) bool {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/hello")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return string(b) == farDevBody
}

func forwardRefuses(addr string) bool {
	c, err := net.DialTimeout("tcp", addr, time.Second)
	if err != nil {
		return true
	}
	_ = c.Close()
	return false
}

func printLink(t *testing.T, term *tuitest.Terminal, port int, marker string) {
	t.Helper()
	enterTerminalMode(t, term)
	runInShell(t, term, fmt.Sprintf("clear; printf 'L: http://local''host:%d/hello\\n'; echo %s", port, splitMarker(marker)), marker, uiTimeout)
	leaveTerminalMode(t, term)
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the screen never settled: %v\n%s", err, term.Snapshot())
	}
}

func forwardedAddr(link string) (string, bool) {
	for _, prefix := range []string{"http://localhost:", "http://127.0.0.1:"} {
		if rest, ok := strings.CutPrefix(link, prefix); ok {
			addr, _, _ := strings.Cut(rest, "/")
			return addr, true
		}
	}
	return "", false
}

func clickLink(t *testing.T, term *tuitest.Terminal, port int) {
	t.Helper()
	col, row := mustFind(t, term, "L: http://localhost:"+strconv.Itoa(port))
	mouseClick(t, term, col+6, row, tuitest.MouseLeft, tuitest.ModCtrl)
}

// TestLinkFromAFarPaneOpensThroughAForward is a dev server link in a pane on
// another machine. A click must open it through a forward to that machine,
// not on a port of this machine.
//
// How this could fail, and what each step checks:
//   - local pane: a link from a pane of this machine gets a forward. The
//     opener must get the link as it is, and the far daemon must log no
//     connection to the port. This is the negative control of the rule that
//     only a far pane opens a forward.
//   - far pane: the link opens on this machine's port, where another program
//     can listen. The opener must get a link to another port here, the far
//     daemon must log the connection, and the page must come from the far
//     server through that port.
//   - toast: the forward is silent. The message must name the host and both
//     ports. The frame is saved as link-forward-toast.png.
//   - reuse: a second click starts a second forward. It must get the same
//     local port.
//   - palette: the forward cannot be seen or closed. The palette must list
//     it, and its row must close it. The frame is saved as
//     link-forward-palette.png.
//   - pane close: the forward stays after its pane closes. The port must
//     refuse connections after close-window.
//   - off: link_forward = false still forwards. The opener must get the link
//     as it is.
//   - ask: link_forward_ask = true forwards at once. The click must show an
//     ask and open nothing, and a click on the ask must open the link
//     through a forward. The frame is saved as link-forward-ask.png.
//
// Negative control: on main the far link opens as it is, on the port of this
// machine, so the far pane step fails at its first wait.
func TestLinkFromAFarPaneOpensThroughAForward(t *testing.T) {
	base := t.TempDir()
	remote := remoteMachine(t)
	ssh := writeFakeSSHTo(t, base, remote)
	record := filepath.Join(base, "opened.txt")
	opener := filepath.Join(base, "opener.sh")
	if err := os.WriteFile(opener, []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> '"+record+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	hosts := "[hosts.build]\naddr = \"someone@buildbox\"\ncommand = \"" + tuiosBin + "\"\nconnect_timeout = 5\n"
	writeConfig(t, base, fmt.Sprintf("[appearance]\nlink_opener = %q\n\n%s", opener, hosts))
	env := []string{"TUIOS_SSH=" + ssh, "SSH_CONNECTION=", "SSH_CLIENT=", "SSH_TTY="}
	port := farDevServer(t)
	want := "http://localhost:" + strconv.Itoa(port) + "/hello"

	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env})
	waitBoot(t, term)
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")

	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a local shell")
	printLink(t, term, port, "LOCAL-READY")
	clickLink(t, term, port)
	waitOpened(t, record, []string{want}, "ctrl+click on a localhost link in a local pane")
	if n := farPortConnections(remote, port); n != 0 {
		t.Fatalf("ASSERTION: a link from a local pane made %d connections to port %d on build", n, port)
	}
	enterTerminalMode(t, term)
	runInShell(t, term, "clear; echo "+splitMarker("LOCAL-CLEARED"), "LOCAL-CLEARED", uiTimeout)
	leaveTerminalMode(t, term)

	if out, err := tuiosCLIEnv(t, base, env, "new-window", "faraway", "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a window on build: %v\n%s", err, out)
	}
	waitWindowCount(t, term, 2, "opening a shell on build")
	printLink(t, term, port, "FAR-READY")
	clickLink(t, term, port)
	var local string
	waitUntil(t, "the opener gets the far link through a forward", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		if len(got) < 2 {
			return false, fmt.Sprintf("opened %q", got)
		}
		local = got[1]
		return true, ""
	})
	addr, ok := forwardedAddr(local)
	if !ok || !strings.HasSuffix(local, "/hello") || addr == strconv.Itoa(port) {
		t.Fatalf("ASSERTION: the far link opened as %q; want http://localhost:PORT/hello or http://127.0.0.1:PORT/hello on another port than %d, which a program here holds", local, port)
	}
	addr = "127.0.0.1:" + addr
	toast := "Forwarded port " + strconv.Itoa(port) + " on build to localhost:" + strings.TrimPrefix(addr, "127.0.0.1:")
	if err := term.WaitForText(toast, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: no message %q: %v\n%s", toast, err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "link-forward-toast")
	if !forwardAnswers(addr) {
		dumpLinkLogs(t, base, remote)
		t.Fatalf("ASSERTION: %s does not answer with the page of the far server", addr)
	}
	waitFarPortConnections(t, remote, port, 2)

	clickLink(t, term, port)
	waitOpened(t, record, []string{want, local, local}, "a second click on the far link")

	row := "Stop forwarding build:" + strconv.Itoa(port)
	sendKeys(t, term, tuitest.Ctrl('p'))
	waitPaletteOpen(t, term, "for "+row)
	sendKeys(t, term, "stop forw")
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		return strings.Contains(s.Text(), "stop forw") && strings.Contains(s.Text(), row)
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the palette does not list the forward as %q: %v\n%s", row, err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "link-forward-palette")
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitForText("Closed the forward of port "+strconv.Itoa(port)+" on build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the palette row did not say it closed the forward: %v\n%s", err, term.Snapshot())
	}
	waitUntil(t, "the palette row closes the forward", uiTimeout, func() (bool, string) {
		return forwardRefuses(addr), addr + " still takes connections"
	})

	clickLink(t, term, port)
	waitUntil(t, "a click after the close opens a new forward", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		return len(got) == 4, fmt.Sprintf("opened %q", got)
	})
	again := openedLinks(record)[3]
	addr2, _ := forwardedAddr(again)
	addr2 = "127.0.0.1:" + addr2
	if !forwardAnswers(addr2) {
		t.Fatalf("ASSERTION: the new forward %s does not answer", addr2)
	}
	if out, err := tuiosCLIEnv(t, base, env, "close-window", "-s", "home", "faraway"); err != nil {
		t.Fatalf("close the far window: %v\n%s", err, out)
	}
	waitUntil(t, "closing the pane closes its forward", uiTimeout, func() (bool, string) {
		return forwardRefuses(addr2), addr2 + " still takes connections"
	})

	setAppearance(t, base, "link_forward = false\n")
	if out, err := tuiosCLIEnv(t, base, env, "new-window", "faraway2", "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a second window on build: %v\n%s", err, out)
	}
	waitWindowCount(t, term, 2, "opening a second shell on build")
	printLink(t, term, port, "OFF-READY")
	opened := len(openedLinks(record))
	waitUntil(t, "with link_forward = false the far link opens as it is", uiTimeout, func() (bool, string) {
		clickLink(t, term, port)
		waitUntil(t, "the click opens a link", uiTimeout, func() (bool, string) {
			return len(openedLinks(record)) > opened, "nothing opened"
		})
		got := openedLinks(record)
		opened = len(got)
		return got[len(got)-1] == want, fmt.Sprintf("opened %q", got)
	})
	before := farPortConnections(remote, port)
	clickLink(t, term, port)
	waitUntil(t, "a second click with link_forward = false opens the link as it is", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		return len(got) == opened+1 && got[opened] == want, fmt.Sprintf("opened %q", got)
	})
	if n := farPortConnections(remote, port); n != before {
		t.Fatalf("ASSERTION: with link_forward = false a click made %d connections to port %d on build", n-before, port)
	}

	setAppearance(t, base, "link_forward = true\nlink_forward_ask = true\n")
	ask := "Click to forward port " + strconv.Itoa(port) + " on build here."
	opened = len(openedLinks(record))
	waitUntil(t, "with link_forward_ask = true a click asks first", uiTimeout, func() (bool, string) {
		clickLink(t, term, port)
		return term.WaitForText(ask, time.Second) == nil, "no ask on screen"
	})
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "link-forward-ask")
	got := openedLinks(record)
	for _, u := range got[opened:] {
		if u != want {
			t.Fatalf("ASSERTION: with link_forward_ask a click opened %q before the ask was answered: %q", u, got)
		}
	}
	opened = len(got)
	col, row2 := mustFind(t, term, ask)
	mouseClick(t, term, col+2, row2, tuitest.MouseLeft, 0)
	waitUntil(t, "a click on the ask opens the link through a forward", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		return len(got) == opened+1 && got[opened] != want && func() bool { _, ok := forwardedAddr(got[opened]); return ok }(), fmt.Sprintf("opened %q", got)
	})
	alive(t, term, "after the forwards")
}
