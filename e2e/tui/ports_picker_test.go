package tuie2e

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

func freeLocalPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func openPorts(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	prefix(t, term, "t")
	if err := term.WaitForText("Ports", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the window menu has no Ports row: %v\n%s", err, term.Snapshot())
	}
	sendKeys(t, term, "P")
	if err := term.WaitForText("Type HOST:PORT to add a forward", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: leader t P did not open the Ports list: %v\n%s", err, term.Snapshot())
	}
}

func closePorts(t *testing.T, term *tuitest.Terminal) {
	t.Helper()
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the Ports list after esc", "Type HOST:PORT to add a forward")
}

func portsLine(s tuitest.Screen, parts ...string) string {
	_, rows := s.Size()
	for r := range rows {
		line := s.Line(r)
		ok := true
		for _, p := range parts {
			if !strings.Contains(line, p) {
				ok = false
				break
			}
		}
		if ok {
			return line
		}
	}
	return ""
}

func waitPortsLine(t *testing.T, term *tuitest.Terminal, what string, parts ...string) string {
	t.Helper()
	var line string
	if err := term.WaitFor(func(s tuitest.Screen) bool {
		line = portsLine(s, parts...)
		return line != ""
	}, uiTimeout); err != nil {
		t.Fatalf("ASSERTION: %s: no line with %q: %v\n%s", what, parts, err, term.Snapshot())
	}
	return line
}

func readAddrFile(t *testing.T, path string) string {
	t.Helper()
	var addr string
	waitUntil(t, "tuios forward writes its address", uiTimeout, func() (bool, string) {
		b, err := os.ReadFile(path)
		addr = strings.TrimSpace(string(b))
		return err == nil && addr != "", fmt.Sprintf("read %q: %v", addr, err)
	})
	return addr
}

// TestPortsListShowsOpensStopsAndAddsForwards is the Ports list: leader t P
// shows every port forward of this machine, with its machine, its local port
// and its pane, and opens, stops and adds forwards.
//
// How this could fail, and what each step checks:
//   - key: leader t P does nothing, or the window menu has no Ports row. The
//     list must open and show its add hint. The frame is ports-menu.png.
//   - command forward: a forward of tuios forward is not listed. Its row must
//     name the machine, the far port, its local port and the pane that ran it.
//   - link forward: a forward for a far localhost link is not listed. Its row
//     must name the far pane.
//   - open: enter on a row opens nothing, or opens the far port number here.
//     The opener must get the local port, and the page must come from the far
//     server. The frame is ports-list.png.
//   - stop a command forward: ctrl+d must end tuios forward. Its port must
//     refuse connections and its row must go.
//   - add: HOST:PORT LOCAL must add a forward on that local port. The page
//     must come from the far server there. The frame is ports-add.png.
//   - add from the focused pane: a bare PORT must take the machine of the far
//     pane that has focus.
//   - add on this machine: localhost:PORT must not add a forward. This is the
//     negative control of the add row: the row must say why, and enter must
//     add nothing.
//   - stop an added forward: ctrl+d must close it.
//
// Negative control: before the Ports list, leader t P does nothing and the
// window menu has no Ports row, so the key step fails at its first wait.
func TestPortsListShowsOpensStopsAndAddsForwards(t *testing.T) {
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
	linkPort := farDevServer(t)
	cmdPort := farDevServer(t)
	addPort := farDevServer(t)

	if out, err := tuiosCLI(t, remote, "new", "far", "--detach"); err != nil {
		t.Fatalf("start build's daemon: %v\n%s", err, out)
	}
	term := startIn(t, base, startOpts{args: []string{"new", "home"}, env: env, cols: 120, rows: 36})
	waitBoot(t, term)
	waitForHostListing(t, base, func(s string) bool { return containsAll(s, "build", "up") }, "the daemon never reported build up")

	newWindow(t, term)
	waitWindowCount(t, term, 1, "opening a local shell")
	renameWindow(t, term, "devbox")

	openPorts(t, term)
	if err := term.WaitForText("No forwards", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: the empty list does not say so: %v\n%s", err, term.Snapshot())
	}
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "ports-menu")
	closePorts(t, term)

	addrFile := filepath.Join(base, "fwd.addr")
	enterTerminalMode(t, term)
	runInShell(t, term, fmt.Sprintf("clear; %q forward build:%d --local 0 --addr-file %q >/dev/null 2>&1 & echo %s",
		tuiosBin, cmdPort, addrFile, splitMarker("FWD-STARTED")), "FWD-STARTED", uiTimeout)
	leaveTerminalMode(t, term)
	cmdAddr := readAddrFile(t, addrFile)
	if !forwardAnswers(cmdAddr) {
		t.Fatalf("tuios forward on %s does not answer with the far page", cmdAddr)
	}
	_, cmdLocal, _ := net.SplitHostPort(cmdAddr)

	if out, err := tuiosCLIEnv(t, base, env, "new-window", "faraway", "-s", "home", "--host", "build"); err != nil {
		t.Fatalf("create a window on build: %v\n%s", err, out)
	}
	waitWindowCount(t, term, 2, "opening a shell on build")
	printLink(t, term, linkPort, "FAR-READY")
	clickLink(t, term, linkPort)
	waitUntil(t, "the far link opens through a forward", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		return len(got) == 1, fmt.Sprintf("opened %q", got)
	})
	linkAddr, ok := forwardedAddr(openedLinks(record)[0])
	if !ok {
		t.Fatalf("the far link opened as %q", openedLinks(record)[0])
	}

	openPorts(t, term)
	waitPortsLine(t, term, "the forward of tuios forward",
		"build:"+strconv.Itoa(cmdPort), "localhost:"+cmdLocal, "tuios forward in devbox")
	waitPortsLine(t, term, "the forward of the far link",
		"build:"+strconv.Itoa(linkPort), "localhost:"+linkAddr, "faraway")
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "ports-list")

	sendKeys(t, term, "faraway")
	waitGone(t, term, "the command row under the filter faraway", "tuios forward in devbox")
	sendKeys(t, term, tuitest.Enter)
	waitUntil(t, "enter opens the forward", uiTimeout, func() (bool, string) {
		got := openedLinks(record)
		return len(got) == 2, fmt.Sprintf("opened %q", got)
	})
	opened := openedLinks(record)[1]
	if got, ok := forwardedAddr(opened); !ok || got != linkAddr {
		t.Fatalf("ASSERTION: enter opened %q, want http://127.0.0.1:%s/ or http://localhost:%s/", opened, linkAddr, linkAddr)
	}
	if !forwardAnswers("127.0.0.1:" + linkAddr) {
		t.Fatalf("ASSERTION: localhost:%s does not answer with the far page", linkAddr)
	}

	openPorts(t, term)
	sendKeys(t, term, "devbox")
	waitGone(t, term, "the link row under the filter devbox", "faraway")
	sendKeys(t, term, tuitest.Ctrl('d'))
	if err := term.WaitForText("Stopped the forward of port "+strconv.Itoa(cmdPort)+" on build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: ctrl+d did not say it stopped tuios forward: %v\n%s", err, term.Snapshot())
	}
	waitUntil(t, "ctrl+d ends tuios forward", uiTimeout, func() (bool, string) {
		return forwardRefuses(cmdAddr), cmdAddr + " still takes connections"
	})
	waitGone(t, term, "the row of the stopped command forward", "tuios forward in devbox")
	closePorts(t, term)

	addLocal := freeLocalPort(t)
	openPorts(t, term)
	sendKeys(t, term, fmt.Sprintf("build:%d %d", addPort, addLocal))
	waitPortsLine(t, term, "the add row", fmt.Sprintf("Forward build:%d to localhost:%d", addPort, addLocal))
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "ports-add")
	sendKeys(t, term, tuitest.Enter)
	if err := term.WaitForText(fmt.Sprintf("Forwarded port %d on build to localhost:%d.", addPort, addLocal), uiTimeout); err != nil {
		t.Fatalf("ASSERTION: enter on the add row did not forward: %v\n%s", err, term.Snapshot())
	}
	addAddr := "127.0.0.1:" + strconv.Itoa(addLocal)
	if !forwardAnswers(addAddr) {
		t.Fatalf("ASSERTION: the added forward on %s does not answer with the far page", addAddr)
	}
	waitPortsLine(t, term, "the added forward", "build:"+strconv.Itoa(addPort), "localhost:"+strconv.Itoa(addLocal), "added in this list")
	closePorts(t, term)

	openPorts(t, term)
	sendKeys(t, term, strconv.Itoa(addPort+1))
	waitPortsLine(t, term, "a bare port takes the machine of the far pane", fmt.Sprintf("Forward build:%d here", addPort+1))
	closePorts(t, term)

	openPorts(t, term)
	sendKeys(t, term, "localhost:"+strconv.Itoa(addPort))
	waitPortsLine(t, term, "an add row for this machine", "Forward localhost:"+strconv.Itoa(addPort)+" here", "can not add")
	waitPortsLine(t, term, "the reason under the list", "localhost is this machine. Write another machine.")
	savePNG(t, term.Screen(), shot.XTermPalette(), artifactDir(t), "ports-add-refused")
	sendKeys(t, term, tuitest.Enter)
	time.Sleep(500 * time.Millisecond)
	if line := portsLine(term.Screen(), "localhost:"+strconv.Itoa(addPort), "added in this list"); line != "" {
		t.Fatalf("ASSERTION: enter on an add row for this machine added a forward: %q", line)
	}
	closePorts(t, term)

	openPorts(t, term)
	sendKeys(t, term, "added")
	waitPortsLine(t, term, "the added row under the filter added", "build:"+strconv.Itoa(addPort), "added in this list")
	sendKeys(t, term, tuitest.Ctrl('d'))
	if err := term.WaitForText("Stopped the forward of port "+strconv.Itoa(addPort)+" on build", uiTimeout); err != nil {
		t.Fatalf("ASSERTION: ctrl+d did not stop the added forward: %v\n%s", err, term.Snapshot())
	}
	waitUntil(t, "ctrl+d closes the added forward", uiTimeout, func() (bool, string) {
		return forwardRefuses(addAddr), addAddr + " still takes connections"
	})
	closePorts(t, term)
	alive(t, term, "after the Ports list")
}
