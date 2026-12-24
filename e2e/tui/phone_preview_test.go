package tuie2e

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/dial"
)

// TestAPhoneOpensAPageAfterAYes: a phone on the SSH link that may only list
// asks for the page of a server in a pane. The machine refuses and names the
// right, the phone asks, the person here sees the question and chooses Yes,
// and the page answers over the link. The phone still cannot start a program,
// and a port outside the panes stays closed to it.
//
// NEGATIVE CONTROL: with needPreview of port-connect set to needList, the
// page answers before the Yes.
func TestAPhoneOpensAPageAfterAYes(t *testing.T) {
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("needs python3")
	}
	base := t.TempDir()
	killDaemon(t, base)
	dir := filepath.Join(xdgDir(base, "XDG_CONFIG_HOME"), "tuios")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "config.toml")
	if err := os.WriteFile(path, []byte("[hosts.phone]\nallow = [\"list\", \"mail\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	site := t.TempDir()
	if err := os.WriteFile(filepath.Join(site, "index.html"), []byte("<title>Harbor Coffee</title>"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = outside.Close() }()
	free, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := free.Addr().(*net.TCPAddr).Port
	_ = free.Close()
	mustCLI(t, base, "new", "shop", "--detach")
	mustCLI(t, base, "send-text", "-s", "shop", python+" -m http.server --bind 127.0.0.1 --directory "+site+" "+strconv.Itoa(port)+"\n")

	signer, _, err := dial.LoadKey(t.TempDir(), "e2e-phone")
	if err != nil {
		t.Fatal(err)
	}
	srv := startAppSSHServer(t, base, signer.PublicKey())
	link, err := dial.NewSSHLink(dial.SSHConfig{Addr: srv.addr, User: "phone", Device: "phone", Key: signer,
		KnownHostFile: filepath.Join(t.TempDir(), "known_host"), ClientVersion: "e2e", Log: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	remote := daemonclient.NewRemote(link, "e2e")
	defer remote.Close()
	waitUntil(t, "the phone lists the server", uiTimeout, func() (bool, string) {
		var out struct {
			Ports []portEntry `json:"ports"`
		}
		err := remote.Call("list-ports", nil, &out)
		return slices.ContainsFunc(out.Ports, func(p portEntry) bool { return p.Port == port && p.Session == "shop" }), fmt.Sprintf("%+v, %v", out.Ports, err)
	})
	get := func(port int) (string, error) {
		ctx, cancel := context.WithTimeout(t.Context(), uiTimeout)
		defer cancel()
		c, err := remote.DialPort(ctx, port)
		if err != nil {
			return "", err
		}
		defer func() { _ = c.Close() }()
		if _, err := io.WriteString(c, "GET / HTTP/1.0\r\n\r\n"); err != nil {
			return "", err
		}
		res, err := http.ReadResponse(bufio.NewReader(c), nil)
		if err != nil {
			return "", err
		}
		body, err := io.ReadAll(res.Body)
		return string(body), err
	}

	page, err := get(port)
	var refused *daemonclient.VerbCallError
	if !errors.As(err, &refused) || refused.Code != "forbidden" || refused.Hint == nil || !slices.Equal(refused.Hint.Missing, []string{"preview"}) {
		t.Fatalf("ASSERTION: a phone that may only list got %q, %v", page, err)
	}
	var said struct {
		Status string `json:"status"`
	}
	if err := remote.CallHuman("request-access", map[string]any{"access": "preview"}, &said); err != nil || said.Status != "open" {
		t.Fatalf("the phone could not ask: %+v, %v", said, err)
	}

	here := startIn(t, base, startOpts{args: []string{"attach", "shop"}, cols: 130, rows: 36})
	if err := here.WaitFor(func(s tuitest.Screen) bool {
		return containsAny(s.Text(), "open the web pages of panes here?", "asks for access. ctrl+b j opens it.")
	}, uiTimeout); err != nil {
		t.Fatalf("the machine shows no question: %v\n%s", err, here.Snapshot())
	}
	pause(t, "no sign on screen says a client that just booted is ready for keys", insertGuard)
	openAccess(t, here, "open the web pages of panes here?")
	savePNG(t, here.Screen(), hostPalette(t, ""), artifactDir(t), "dialog")
	sendKeys(t, here, keyDown, keyEnter)
	config := waitForFileText(t, path, func(s string) bool { return strings.Contains(s, "\"preview\"") }, "the Yes did not reach config.toml")
	if strings.Contains(config, "\"open\"") {
		t.Errorf("ASSERTION: the Yes gave open too:\n%s", config)
	}

	waitUntil(t, "the page opens after the Yes", uiTimeout, func() (bool, string) {
		page, err = get(port)
		return err == nil && strings.Contains(page, "Harbor Coffee"), fmt.Sprintf("%q, %v", page, err)
	})
	if page, err = get(outside.Addr().(*net.TCPAddr).Port); daemonclient.VerbErrCode(err) != "port_closed" {
		t.Errorf("ASSERTION: a port outside the panes gave %q, %v", page, err)
	}
	if err := remote.Call("new-window", map[string]any{"session": "shop"}, nil); daemonclient.VerbErrCode(err) != "forbidden" {
		t.Errorf("ASSERTION: the phone started a program: %v", err)
	}
}
