package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/webpreview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"tuios.dev/vt"
)

type fakeDaemon struct {
	mu                       sync.Mutex
	ports                    []int
	asked                    []int
	captures, sent, received int
}

func (d *fakeDaemon) Open(context.Context, dc.OpenOptions) (net.Conn, error) {
	near, far := net.Pipe()
	go d.serve(far)
	return near, nil
}
func (d *fakeDaemon) Status() dc.TransportStatus { return dc.TransportStatus{State: dc.TransportUp} }
func (d *fakeDaemon) Caps() dc.Caps              { return dc.CapHuman | dc.CapRemote }
func (d *fakeDaemon) Close() error               { return nil }

func (d *fakeDaemon) serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			return
		}
		var req struct {
			ID     int    `json:"id"`
			Verb   string `json:"verb"`
			Params struct {
				Port    int    `json:"port"`
				Lines   int    `json:"lines"`
				Styled  bool   `json:"styled"`
				Session string `json:"session"`
			} `json:"params"`
		}
		_ = json.Unmarshal(line, &req)
		result := map[string]any{"type": req.Verb, "protocol": 1}
		var tcp net.Conn
		d.mu.Lock()
		switch req.Verb {
		case "capture-pane":
			result["type"] = "pane_content"
			const row = "10:21:15  GET  /v1/projects/42  \x1b[32m200\x1b[0m   6 ms\r\n"
			term := vt.NewEmulator(80, req.Params.Lines)
			_, _ = term.Write([]byte(strings.Repeat(row, req.Params.Lines-1) + previewMarker(d.captures+1) + req.Params.Session))
			if req.Params.Styled {
				result["content"] = term.Render() + "\n"
			} else {
				result["content"] = term.String() + "\n"
			}
			_ = term.Close()
			result["styled"] = req.Params.Styled
			result["resolved"], result["history_rows"], result["lines_omitted"] = false, 0, 0
			result["source"], result["trimmed"], result["revision"] = "visible", true, d.captures+1
		case "list-ports":
			rows := []map[string]any{}
			for _, p := range d.ports {
				rows = append(rows, map[string]any{"port": p})
			}
			result["ports"] = rows
		case "attach-presence":
			result["human_nonce"] = "n"
		case "request-access":
			result["status"], result["request_id"] = "open", "r7"
		case "port-connect":
			d.asked = append(d.asked, req.Params.Port)
			tcp, err = net.Dial("tcp", "127.0.0.1:"+strconv.Itoa(req.Params.Port))
		}
		d.mu.Unlock()
		if err != nil {
			return
		}
		out, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
		if req.Verb == "capture-pane" {
			time.Sleep(2 * liveDelay)
			d.mu.Lock()
			d.captures++
			d.sent += len(line)
			d.received += len(out) + 1
			d.mu.Unlock()
		}
		if _, err := c.Write(append(out, '\n')); err != nil {
			return
		}
		if tcp != nil {
			go func() { _, _ = io.Copy(tcp, r) }()
			_, _ = io.Copy(c, tcp)
			return
		}
	}
}

// TestThePhoneOpensOnlyListedPorts: a port in the list answers over the link.
// The app does not even ask the machine for a port that is not in it.
func TestThePhoneOpensOnlyListedPorts(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, "<title>Shop</title>")
	}))
	defer site.Close()
	port := site.Listener.Addr().(*net.TCPAddr).Port
	d := &fakeDaemon{ports: []int{port}}
	remote := dc.NewRemote(d, "test")
	defer remote.Close()
	p := &previews{dir: t.TempDir(), ports: map[string]listed{}, remote: func(string) (*dc.Remote, error) { return remote, nil }}
	if got, err := p.ask("devbox", port); err != nil || got != (phone.WebAnswer{Web: true, Title: "Shop"}) {
		t.Fatalf("the listed port gave %+v, %v", got, err)
	}
	if _, err := p.ask("devbox", port+1); dc.VerbErrCode(err) != "port_closed" {
		t.Errorf("a port that is not in the list gave %v", err)
	}
	if len(d.asked) != 1 || d.asked[0] != port {
		t.Errorf("the app asked the machine for %v", d.asked)
	}
}

// TestTheAskNamesItsRequest: the notifier knows of the call before the machine
// does, and gets the name of the request from the answer.
func TestTheAskNamesItsRequest(t *testing.T) {
	remote := dc.NewRemote(&fakeDaemon{}, "test")
	defer remote.Close()
	p := &previews{remote: func(string) (*dc.Remote, error) { return remote, nil }}
	var got []string
	p.asks = func(machine string) func(string) {
		got = append(got, machine)
		return func(request string) { got = append(got, request) }
	}
	if status, err := p.askAccess("devbox", "write"); err != nil || status != "open" || !slices.Equal(got, []string{"devbox", "r7"}) {
		t.Fatalf("the call gave %q, %v and named %q", status, err, got)
	}
}

// TestAPageCannotLeaveItsServer: a link to the server's own address stays in
// the preview, and every other one opens nothing, a link of tuios too.
func TestAPageCannotLeaveItsServer(t *testing.T) {
	g, err := webpreview.Start(webpreview.Options{Port: 3000, Key: make([]byte, 32), Dial: func(context.Context) (net.Conn, error) { return nil, io.EOF }})
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	w := &webPage{g: g}
	for address, want := range map[string][2]string{
		g.Origin() + "/a":            {"", ""},
		"http://localhost:3000/cart": {g.Origin() + "/cart", ""},
		"http://localhost:3001/":     {"", "localhost:3001"},
		"https://evil.example/x":     {"", "evil.example"},
		"tuios://pair?code=x":        {"", "a link of the kind tuios:"},
		"intent://x#Intent;end":      {"", "a link of the kind intent:"},
		"about:blank":                {"", "a link of the kind about:"},
		"%zz":                        {"", "another site"},
	} {
		if to, away := w.decide(address); to != want[0] || away != want[1] {
			t.Errorf("%s: %q, %q, want %q", address, to, away, want)
		}
	}
}

// TestThePageNameStaysTheSame: the app keeps its secret, so a page finds its
// storage after a restart, and two servers never share a name.
func TestThePageNameStaysTheSame(t *testing.T) {
	dir := t.TempDir()
	secret := func(machine string, port int) string {
		k, err := (&previews{dir: dir}).secret(machine, port)
		if err != nil || len(k) != 32 {
			t.Fatal(k, err)
		}
		return string(k)
	}
	first, again := secret("a", 1), secret("a", 1)
	if first != again || first == secret("a", 2) || secret("a", 11) == secret("a1", 1) {
		t.Error("the secrets of the servers are not their own")
	}
}

// TestAPickedElementIsOnlyText: a page can answer with anything.
func TestAPickedElementIsOnlyText(t *testing.T) {
	for _, bad := range []any{nil, "x", 3.0, []any{}, map[string]any{}, map[string]any{"role": []any{1}}, map[string]any{"width": strings.Repeat("9", 40)}} {
		if el, ok := pickedElement(bad); ok || el != (phone.PageElement{}) {
			t.Errorf("%v gave %+v", bad, el)
		}
	}
	if el, ok := pickedElement(map[string]any{"role": "button", "width": 393.0, "box": []any{0.1, nil}}); !ok || el.Role != "button" || el.Width != 393 {
		t.Errorf("a good answer gave %+v, %v", el, ok)
	}
}
