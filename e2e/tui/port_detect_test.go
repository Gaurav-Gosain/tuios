package tuie2e

import (
	"fmt"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

const portDetectCols, portDetectRows = 200, 40

const portDetectWait = 40 * time.Second

func userPort(t *testing.T) int {
	t.Helper()
	for range 200 {
		p := 20000 + rand.IntN(12000)
		ln, err := net.Listen("tcp", ":"+strconv.Itoa(p))
		if err != nil {
			continue
		}
		_ = ln.Close()
		if ln, err = net.Listen("tcp", ":"+strconv.Itoa(p+1)); err != nil {
			continue
		}
		_ = ln.Close()
		return p
	}
	t.Fatal("no free port below 32768")
	return 0
}

func pythonAnswers(addr string) bool {
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode == http.StatusOK && strings.Contains(string(b), "Directory listing")
}

type portRig struct {
	base, remote, record string
	env                  []string
	term                 *tuitest.Terminal
}

func startPortRig(t *testing.T, appearance string) *portRig {
	t.Helper()
	needPython(t)
	r := &portRig{base: t.TempDir(), remote: remoteMachine(t)}
	ssh := writeFakeSSHTo(t, r.base, r.remote)
	r.record = filepath.Join(r.base, "opened.txt")
	opener := filepath.Join(r.base, "opener.sh")
	if err := os.WriteFile(opener, []byte("#!/bin/sh\nprintf '%s\\n' \"$1\" >> '"+r.record+"'\n"), 0o755); err != nil { //nolint:gosec // the opener stand-in this test runs
		t.Fatal(err)
	}
	hosts := "[hosts.build]\naddr = \"someone@buildbox\"\ncommand = \"" + tuiosBin + "\"\nconnect_timeout = 5\n"
	writeConfig(t, r.base, fmt.Sprintf("[appearance]\nlink_opener = %q\n%s\n[notifications]\nduration = 60\nwarning_duration = 60\n\n%s", opener, appearance, hosts))
	r.env = []string{"TUIOS_SSH=" + ssh, "SSH_CONNECTION=", "SSH_CLIENT=", "SSH_TTY="}
	if out, err := tuiosCLI(t, r.remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	r.term = startIn(t, r.base, startOpts{args: []string{"new", "home"}, env: r.env, cols: portDetectCols, rows: portDetectRows})
	waitBoot(t, r.term)
	waitForHostListing(t, r.base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")
	return r
}

func (r *portRig) farWindow(t *testing.T, name string, count int) {
	t.Helper()
	if out, err := tuiosCLIEnv(t, r.base, r.env, "new-window", name, "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a window on build: %v\n%s", err, out)
	}
	waitWindowCount(t, r.term, count, "opening a shell on build")
}

func (r *portRig) serve(t *testing.T, port int) {
	t.Helper()
	enterTerminalMode(t, r.term)
	runInShell(t, r.term, "clear; python3 -m http.server "+strconv.Itoa(port)+" --bind 0.0.0.0", "Serving HTTP on 0.0.0.0 port "+strconv.Itoa(port), uiTimeout)
	leaveTerminalMode(t, r.term)
}

func (r *portRig) stopServe(t *testing.T, marker string) {
	t.Helper()
	enterTerminalMode(t, r.term)
	sendKeys(t, r.term, tuitest.Ctrl('c'))
	runInShell(t, r.term, "clear; echo "+splitMarker(marker), marker, uiTimeout)
	leaveTerminalMode(t, r.term)
}

func (r *portRig) waitText(t *testing.T, text, what string, timeout time.Duration) {
	t.Helper()
	if err := r.term.WaitForText(text, timeout); err != nil {
		dumpLinkLogs(t, r.base, r.remote)
		t.Fatalf("ASSERTION: %s: no %q on screen: %v\n%s", what, text, err, r.term.Snapshot())
	}
}

func (r *portRig) never(t *testing.T, text, why string, d time.Duration) {
	t.Helper()
	stayTrue(t, why+": "+text+" stays off the screen", d, func() (bool, string) {
		s := r.term.Screen().Text()
		return !strings.Contains(s, text), s
	})
}

func (r *portRig) clickChoice(t *testing.T, choices, choice string) {
	t.Helper()
	row, col := findText(t, r.term, choices)
	col += strings.Index(choices, choice)
	mouseClick(t, r.term, col+1, row, tuitest.MouseLeft, 0)
}

var localPortRE = regexp.MustCompile(`localhost:(\d+)`)

func (r *portRig) forwardedLocal(t *testing.T, lead string) int {
	t.Helper()
	var local int
	if err := r.term.WaitFor(func(s tuitest.Screen) bool {
		row := findRow(s, lead)
		if row < 0 {
			return false
		}
		m := localPortRE.FindStringSubmatch(s.Line(row))
		if m == nil {
			return false
		}
		local, _ = strconv.Atoi(m[1])
		return true
	}, portDetectWait); err != nil {
		dumpLinkLogs(t, r.base, r.remote)
		t.Fatalf("ASSERTION: no message %q with a local port: %v\n%s", lead, err, r.term.Snapshot())
	}
	return local
}

func (r *portRig) waitIgnoredOnDisk(t *testing.T, key string) {
	t.Helper()
	waitUntil(t, "sidebar.json holds the ignored port", uiTimeout, func() (bool, string) {
		data, _ := os.ReadFile(sidebarStatePath(r.base))
		return strings.Contains(string(data), `"ports_ignored":[`+strconv.Quote(key)+`]`), string(data)
	})
}

// TestPortDetectOffersAFarPort is the owner's case: python's web server
// starts in a pane on another machine, and tuios must notice the port and
// offer it in the dock.
//
// How this could fail, and what each step checks:
//   - detect: nothing watches for new ports. The dock must show "Port N is
//     open in faraway." with Forward, Open in browser and Ignore. The frame
//     is saved as port-detect-offer.png.
//   - forward: Forward does nothing, or forwards to the port of this
//     machine. Both machines share one network here, so port N is in use
//     on this machine: the message must name another local port, and that
//     port must serve the far page.
//   - ports list: the forward is not in the Ports list. Its row must show
//     build:N.
//   - stop: the forward stays after the server stops. The local port must
//     refuse connections after Ctrl+C.
//   - once: a restart of the server in the same pane shows the notice again.
//     It must not.
//   - ignore: Ignore is not kept. sidebar.json must hold build:M, and the
//     same port in a new pane must not bring up a notice.
//
// Negative control: on main nothing watches for ports, so the detect step
// fails at its first wait.
func TestPortDetectOffersAFarPort(t *testing.T) {
	r := startPortRig(t, "")
	port := userPort(t)
	p := strconv.Itoa(port)

	r.farWindow(t, "faraway", 1)
	r.serve(t, port)
	offer := "Port " + p + " is open in faraway."
	r.waitText(t, offer, "the far server brings up the offer", portDetectWait)
	r.waitText(t, "Forward  Open in browser  Ignore", "the offer has its choices", uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-offer")
	if n := strings.Count(r.term.Screen().Text(), offer); n != 1 {
		t.Fatalf("ASSERTION: the offer shows %d times\n%s", n, r.term.Snapshot())
	}

	r.clickChoice(t, "Forward  Open in browser  Ignore", "Forward")
	local := r.forwardedLocal(t, "Forwarded port "+p+" on build")
	if local == port {
		t.Fatalf("ASSERTION: the forward took port %d, which the far server holds on this machine", port)
	}
	r.waitText(t, "Open in browser  Stop", "the forward message has its choices", uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-forwarded")
	frow, fcol := findText(t, r.term, "Forwarded port "+p)
	mouseHover(t, r.term, fcol+2, frow)
	mouseHover(t, r.term, fcol+4, frow)
	r.waitText(t, "Port "+p+" is in use", "the full message says the port is in use here", uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-in-use")
	mouseHover(t, r.term, 2, 2)
	addr := "127.0.0.1:" + strconv.Itoa(local)
	if !pythonAnswers(addr) {
		dumpLinkLogs(t, r.base, r.remote)
		t.Fatalf("ASSERTION: %s does not serve the far page", addr)
	}
	if n := farPortConnections(r.remote, port); n < 2 {
		t.Fatalf("ASSERTION: build's daemon logged %d connections to port %d, want the probe and the page", n, port)
	}

	openPorts(t, r.term)
	waitPortsLine(t, r.term, "the Ports list shows the forward", "build:"+p, "faraway")
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-ports-list")
	closePorts(t, r.term)

	r.stopServe(t, "SERVER-STOPPED")
	waitUntil(t, "the forward stops with the server", portDetectWait, func() (bool, string) {
		return forwardRefuses(addr), addr + " still takes connections"
	})

	r.serve(t, port)
	r.never(t, offer, "a restart in the same pane", 8*time.Second)
	r.stopServe(t, "SERVER-STOPPED-AGAIN")

	other := userPort(t)
	o := strconv.Itoa(other)
	r.farWindow(t, "faraway2", 2)
	r.serve(t, other)
	r.waitText(t, "Port "+o+" is open in faraway2.", "a second port brings up its offer", portDetectWait)
	r.clickChoice(t, "Forward  Open in browser  Ignore", "Ignore")
	r.waitText(t, "tuios does not offer port "+o+" again.", "Ignore says what it did", uiTimeout)
	r.waitIgnoredOnDisk(t, "build:"+o)
	r.stopServe(t, "SECOND-STOPPED")

	r.farWindow(t, "faraway3", 3)
	r.serve(t, other)
	r.never(t, "Port "+o+" is open", "an ignored port in a new pane", 10*time.Second)
}

// TestPortDetectLocalPaneOffersOpen starts a server in a pane of this
// machine.
//
// How this could fail, and what each step checks:
//   - offer: a local port gets no notice, or gets Forward. The notice must
//     show Open in browser and Ignore, and no Forward.
//   - keys: the leader key and j do not reach the notice. They must take
//     Open in browser, and the opener must get http://localhost:N/.
//
// Negative control: on main nothing watches for ports, so the offer step
// fails at its first wait.
func TestPortDetectLocalPaneOffersOpen(t *testing.T) {
	r := startPortRig(t, "")
	port := userPort(t)
	p := strconv.Itoa(port)
	newWindow(t, r.term)
	waitWindowCount(t, r.term, 1, "opening a local shell")
	r.serve(t, port)
	r.waitText(t, "Port "+p+" is open in", "the local server brings up the offer", portDetectWait)
	r.waitText(t, "Open in browser  Ignore", "the offer has its choices", uiTimeout)
	if strings.Contains(r.term.Screen().Text(), "Forward  Open in browser") {
		t.Fatalf("ASSERTION: a local port offers Forward\n%s", r.term.Snapshot())
	}
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-local-offer")
	prefix(t, r.term, "j")
	waitOpened(t, r.record, []string{"http://localhost:" + p + "/"}, "leader j on the offer of a local port")
}

// TestPortDetectAutoForward sets port_detect = "forward".
//
// How this could fail, and what each step checks:
//   - forward: the port waits for a click. A message must say it forwarded
//     the port, with Open in browser and Stop, and the local port must
//     serve the far page with no click. The frame is saved as
//     port-detect-auto.png.
//   - open: Open in browser opens another port. The opener must get the
//     local port of the forward.
//   - stop: Stop leaves the forward. The local port must refuse
//     connections.
//
// Negative control: on main nothing watches for ports, so the forward step
// fails at its first wait.
func TestPortDetectAutoForward(t *testing.T) {
	r := startPortRig(t, "port_detect = \"forward\"\n")
	port := userPort(t)
	p := strconv.Itoa(port)
	r.farWindow(t, "faraway", 1)
	r.serve(t, port)
	local := r.forwardedLocal(t, "Forwarded port "+p+" on build")
	r.waitText(t, "Open in browser  Stop", "the message has its choices", uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "port-detect-auto")
	addr := "127.0.0.1:" + strconv.Itoa(local)
	if !pythonAnswers(addr) {
		dumpLinkLogs(t, r.base, r.remote)
		t.Fatalf("ASSERTION: %s does not serve the far page", addr)
	}
	r.clickChoice(t, "Open in browser  Stop", "Open in browser")
	waitUntil(t, "Open in browser opens the forward", uiTimeout, func() (bool, string) {
		got := openedLinks(r.record)
		l := strconv.Itoa(local)
		return slices.Contains(got, "http://127.0.0.1:"+l+"/") || slices.Contains(got, "http://localhost:"+l+"/"), fmt.Sprintf("opened %q", got)
	})

	r.stopServe(t, "AUTO-STOPPED")
	waitUntil(t, "the forward stops with the server", portDetectWait, func() (bool, string) {
		return forwardRefuses(addr), addr + " still takes connections"
	})
	r.serve(t, port)
	waitUntil(t, "a restart forwards again", portDetectWait, func() (bool, string) {
		return pythonAnswers(addr), addr + " does not answer"
	})
	r.never(t, "Open in browser  Stop", "a second forward of the same port and pane", 4*time.Second)
}

// TestPortDetectStopChoice checks the Stop choice of an automatic forward.
//
// How this could fail: Stop leaves the forward open. The local port must
// refuse connections after the click.
//
// Negative control: on main nothing watches for ports, so the first wait
// fails.
func TestPortDetectStopChoice(t *testing.T) {
	r := startPortRig(t, "port_detect = \"forward\"\n")
	port := userPort(t)
	r.farWindow(t, "faraway", 1)
	r.serve(t, port)
	local := r.forwardedLocal(t, "Forwarded port "+strconv.Itoa(port)+" on build")
	addr := "127.0.0.1:" + strconv.Itoa(local)
	r.clickChoice(t, "Open in browser  Stop", "Stop")
	r.waitText(t, "Stopped the forward of port "+strconv.Itoa(port)+" on build.", "Stop says what it did", uiTimeout)
	waitUntil(t, "Stop closes the forward", uiTimeout, func() (bool, string) {
		return forwardRefuses(addr), addr + " still takes connections"
	})
}

// TestURLMenuOnAFarLink is the link the server prints, http://0.0.0.0:N/,
// in a pane on another machine, with port_detect = "off".
//
// How this could fail, and what each step checks:
//   - off: port_detect = off still shows the notice. No notice may show.
//   - hover: the wildcard URL is not a link. The hover frame is saved as
//     url-hover.png.
//   - menu: a right click on the link opens the pane menu. The menu must
//     show Open in browser, Forward port and Copy URL. The frame is saved as
//     url-menu.png.
//   - open: Open in browser opens 0.0.0.0 on this machine. The opener must
//     get http://127.0.0.1:L/ with L another port than N, and L must serve
//     the far page.
//   - ctrl click: ctrl+click opens the wildcard address. It must open the
//     same forward.
//
// Negative control: on main the right click opens the pane menu, and the
// wildcard link opens as it is.
func TestURLMenuOnAFarLink(t *testing.T) {
	r := startPortRig(t, "port_detect = \"off\"\n")
	port := userPort(t)
	p := strconv.Itoa(port)
	r.farWindow(t, "faraway", 1)
	r.serve(t, port)
	r.never(t, "is open in faraway", "port_detect = off", 6*time.Second)

	link := "http://0.0.0.0:" + p + "/"
	row, col := findText(t, r.term, link)
	mouseHover(t, r.term, col+1, row)
	mouseHover(t, r.term, col+3, row)
	_ = r.term.WaitStable(uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "url-hover")

	enterTerminalMode(t, r.term)
	mouseClick(t, r.term, col+3, row, tuitest.MouseRight, 0)
	r.waitText(t, "Forward port", "the link menu has Forward port", uiTimeout)
	r.waitText(t, "Copy URL", "the link menu has Copy URL", uiTimeout)
	r.waitText(t, "Open in browser", "the link menu has Open in browser", uiTimeout)
	savePNG(t, r.term.Screen(), shot.XTermPalette(), artifactDir(t), "url-menu")
	orow, ocol := findText(t, r.term, "Open in browser")
	mouseClick(t, r.term, ocol+2, orow, tuitest.MouseLeft, 0)
	var opened string
	waitUntil(t, "the opener gets the link through a forward", portDetectWait, func() (bool, string) {
		got := openedLinks(r.record)
		if len(got) == 0 {
			return false, "nothing opened"
		}
		opened = got[0]
		return true, ""
	})
	addr, ok := strings.CutPrefix(strings.TrimSuffix(opened, "/"), "http://127.0.0.1:")
	if !ok || addr == p {
		t.Fatalf("ASSERTION: Open in browser opened %q; want http://127.0.0.1:L/ with L another port than %s", opened, p)
	}
	if !pythonAnswers("127.0.0.1:" + addr) {
		t.Fatalf("ASSERTION: 127.0.0.1:%s does not serve the far page", addr)
	}

	row, col = findText(t, r.term, link)
	mouseClick(t, r.term, col+3, row, tuitest.MouseLeft, tuitest.ModCtrl)
	waitOpened(t, r.record, []string{opened, opened}, "ctrl+click on the wildcard link")
}
