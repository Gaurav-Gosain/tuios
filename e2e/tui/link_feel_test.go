package tuie2e

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

func TestLinkFeel(t *testing.T) {
	if os.Getenv("TUIOS_E2E_LINK_FEEL") == "" {
		t.Skip("Set TUIOS_E2E_LINK_FEEL to measure the link.")
	}
	requireReal(t, "two private daemons with a delayed link")
	for _, transport := range []string{"pipe", "trp"} {
		for _, ms := range []int{40, 120, 250} {
			t.Run(fmt.Sprintf("%s/%d", transport, ms), func(t *testing.T) {
				l := &delayLink{
					rtt:    time.Duration(ms) * time.Millisecond,
					noLoss: os.Getenv("TUIOS_E2E_LINK_NO_LOSS") == "1",
				}
				defer func() { t.Logf("link %s frames=%d loss=%d", t.Name(), l.sent.Load(), l.lost.Load()) }()
				l.measure(t, transport)
			})
		}
	}
}

func (l *delayLink) measure(t *testing.T, transport string) {
	near, far := t.TempDir(), remoteMachine(t)
	killDaemon(t, near)
	cli := func(args ...string) {
		t.Helper()
		if out, err := tuiosCLI(t, far, args...); err != nil {
			t.Fatalf("%v: %v: %s", args, err, out)
		}
	}
	for _, session := range []string{"latone", "lattwo", "latwork"} {
		cli("new", session, "--detach")
		cli("send-text", "-s", session, "-w", "0", "PS1='LINK'"+session+"'>'\n")
	}

	cli("send-text", "-s", "latwork", "-w", "0", "printf 'LINE%04d.\\n' $(seq 1 3000)\n")
	waitForCaptureOn(t, far, "latwork", "0", "LINE3000.")
	newHiddenPane(t, far, "latwork", "back", "/bin/sh", "-c", "echo BACKPANE; exec cat")
	var env []string
	if transport == "trp" {
		trpAuthorize(t, far, trpKey(t, near))
		srv := startTRPServerEnv(t, far, nil)
		srv.port = l.udp(t, srv.port)
		var mark string
		env, mark = startTRPHub(t, near, srv, srv.pin, "")
		defer noSSH(t, mark)
	} else {
		writeOneHostConfig(t, near, tuiosBin)
		env = []string{"TUIOS_SSH=" + l.pipe(t, near, far)}
		if out, err := tuiosCLIEnv(t, near, env, "new", "here", "--detach"); err != nil {
			t.Fatalf("start near: %v: %s", err, out)
		}
	}
	term := startIn(t, near, startOpts{args: []string{"new", "localbox"}, cols: 140, rows: 40, env: env})
	waitBoot(t, term)
	toggleSidebarViaPalette(t, term)
	samples := make(map[string][]float64)
	defer func() {
		for name, times := range samples {
			raw := slices.Clone(times)
			slices.Sort(times)
			ms := times[len(times)/2]
			t.Logf("result %s %s %.1fms %.2fRTT raw=%.1f", t.Name(), name, ms, ms/float64(l.rtt.Milliseconds()), raw)
		}
	}()
	measure := func(name string, action func(), changed func(tuitest.Screen) bool) {
		t.Helper()
		if changed(term.Screen()) {
			t.Fatalf("%s already visible\n%s", name, term.Snapshot())
		}
		start := time.Now()
		action()
		if err := term.WaitFor(changed, 15*time.Second); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		samples[name] = append(samples[name], float64(time.Since(start))/1e6)
	}
	has := func(want string) func(tuitest.Screen) bool {
		return func(s tuitest.Screen) bool { return strings.Contains(s.Text(), want) }
	}
	for _, session := range []string{"latone", "lattwo", "latwork"} {
		railShows(t, term, session)
		measure("session", func() { clickRailSession(t, term, session) }, has("LINK"+session+">"))
		waitRailCurrent(t, term, session)
		pause(t, "the replies of the switch cross the link", l.rtt+100*time.Millisecond)
	}
	if l.sent.Load() == 0 {
		t.Fatal("No traffic crossed the proxy.")
	}
	cli("set-layout", "-s", "latwork", "--tiling", "true")
	pause(t, "the new layout crosses the link", 2*l.rtt+100*time.Millisecond)
	for range 3 {
		measure("pane", func() { sendKeys(t, term, tuitest.Ctrl('b'), "w", "2") }, has("BACKPANE"))
		waitDockWorkspace(t, term, 2)
		pause(t, "the replies of the workspace switch cross the link", l.rtt+50*time.Millisecond)
		sendKeys(t, term, tuitest.Ctrl('b'), "w", "1")
		waitDockWorkspace(t, term, 1)
		railShows(t, term, "LINKlatwork>")
		pause(t, "the replies of the workspace switch cross the link", l.rtt+50*time.Millisecond)
	}
	mouseClick(t, term, 75, 15, tuitest.MouseLeft, 0)
	pause(t, "the click takes the focus", 200*time.Millisecond)
	typeKeys := func(name, prefix string) string {
		for _, key := range strings.Split("xkdmfpuqs", "") {
			prefix += key
			measure(name, func() { sendKeys(t, term, key) }, has(prefix))
		}
		return prefix
	}
	sendKeys(t, term, "x")
	railShows(t, term, "LINKlatwork>x")
	sendKeys(t, term, "k")
	if err := term.WaitForText("LINKlatwork>xk", 2*time.Second); err != nil {
		out, _ := tuiosCLI(t, far, "capture-pane", "-s", "latwork", "-w", "0")
		t.Errorf("Wrong echo after growing the pane. Far prompt has both keys = %t\n%s", strings.Contains(out, "LINKlatwork>xk"), term.Snapshot())
	}
	sendKeys(t, term, tuitest.Ctrl('u'))
	pause(t, "the cleared line comes back over the link", l.rtt+100*time.Millisecond)
	sendKeys(t, term, tuitest.Ctrl('b'), "[")
	railShows(t, term, "LINE3000.")
	pause(t, "copy mode has its history before the scroll is timed", 150*time.Millisecond)
	measure("scroll", func() { sendKeys(t, term, "g", "g") }, has("LINE0001."))
	sendKeys(t, term, "q")
	railShows(t, term, "LINKlatwork>")
	runInShell(t, term, `printf '\033[2J\033[H'; PS1='KEY'probe`, "KEYprobe", 10*time.Second)
	typeKeys("shell", "KEYprobe")
	sendKeys(t, term, tuitest.Ctrl('u'))
	runInShell(t, term, `vim -Nu NONE -i NONE -n -N -c 'call setline(1,"vim"."key")' -c 'startinsert!'`, "vimkey", 10*time.Second)
	typeKeys("vim", "vimkey")
	sendKeys(t, term, tuitest.Esc, ":q!", tuitest.Enter)
	railShows(t, term, "KEYprobe")
	box := filepath.Join(far, "box.py")
	if err := os.WriteFile(box, []byte(linkBox), 0600); err != nil {
		t.Fatal(err)
	}
	runInShell(t, term, "exec python3 -u "+posixQuote(box), "Agent size ", 10*time.Second)
	prefix := typeKeys("agent", "Box> ")
	railShows(t, term, "Received 9.")
	_, size, ok := strings.Cut(term.Screen().Text(), "Agent size ")
	var rows, cols int
	if n, err := fmt.Sscanf(size, "%d %d", &rows, &cols); !ok || err != nil || n != 2 || cols <= 0 || rows <= 0 {
		t.Fatalf("The agent did not report its PTY size.\n%s", term.Snapshot())
	}
	for _, width := range []int{150, 160, 170} {
		want := fmt.Sprintf("Agent size %d %d ", rows, cols+width-140)
		measure("resize", func() {
			if err := term.Resize(width, 40); err != nil {
				t.Fatal(err)
			}
		}, has(want))
	}
	end := time.Now().Add(3 * time.Second)
	l.resume.Store(&end)
	sendKeys(t, term, "z", "a", "b")
	pause(t, "the link stays stalled", 2500*time.Millisecond)
	screen := term.Screen().Text()
	t.Logf("stall %s previous=%t echoed=%t reconnect=%t", t.Name(), strings.Contains(screen, prefix), strings.Contains(screen, prefix+"z"), strings.Contains(screen, "Reconnecting"))
	if err := term.WaitFor(func(s tuitest.Screen) bool { return screenHas(s, prefix+"zab", "Received 12.") }, 10*time.Second); err != nil {
		t.Fatal(err)
	}
	samples["resume"] = []float64{float64(time.Since(end)) / 1e6}
	sendKeys(t, term, "j")
	railShows(t, term, prefix+"zabj")
	railShows(t, term, "Received 13.")
}

const linkBox = `
import os, signal, tty

tty.setcbreak(0)
line = ""

def draw(*_):
    w, h = os.get_terminal_size()
    print(f"\033[2J\033[HAgent size {h} {w}  Received {len(line)}.\nBox> {line}", end="")

signal.signal(signal.SIGWINCH, draw)
draw()
while True:
    key = os.read(0, 1)
    if not key:
        break
    line += key.decode("ascii")
    draw()
`
