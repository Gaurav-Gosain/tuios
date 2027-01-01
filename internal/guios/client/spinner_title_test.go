package client

import (
	"bufio"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// TestSpinnerFramesReadNoState: the app reads the state for a new title, and not
// for each frame of a spinner, also from a daemon that sends every frame.
func TestSpinnerFramesReadNoState(t *testing.T) {
	sock, err := session.GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(sock), 0o700); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	send := make(chan string)
	defer close(send)
	var mu sync.Mutex
	lists := 0
	go func() {
		for {
			conn, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer conn.Close()
				enc := json.NewEncoder(conn)
				for r := bufio.NewReader(conn); ; {
					line, err := r.ReadBytes('\n')
					if err != nil {
						return
					}
					var req struct {
						ID   int
						Verb string
					}
					_ = json.Unmarshal(line, &req)
					res := map[string]any{}
					switch req.Verb {
					case "hello":
						res["protocol"] = 1
					case "list-sessions":
						res["sessions"] = []sessionRow{{ID: "s", Name: "work"}}
						mu.Lock()
						lists++
						mu.Unlock()
					case "list-windows":
						res["current_workspace"] = 1
						res["windows"] = []windowRow{{ID: "w", Workspace: 1}}
					}
					_ = enc.Encode(map[string]any{"id": req.ID, "result": res})
					if req.Verb == "subscribe" {
						for title := range send {
							_ = enc.Encode(map[string]any{"type": "window-retitled", "session": "work", "window": "w", "title": title})
						}
						return
					}
				}
			}()
		}
	}()
	c, err := Connect(true)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	states := make(chan struct{}, 16)
	titles := 0
	c.OnEvent(func(m proto.Message) {
		if m.Daemon != nil && m.Daemon.Type == "window-retitled" {
			mu.Lock()
			titles++
			mu.Unlock()
		}
		if m.State != nil {
			states <- struct{}{}
		}
	})
	c.Go("subscribe", nil, nil)
	wait := func(what string) {
		t.Helper()
		select {
		case <-states:
		case <-time.After(10 * time.Second):
			t.Fatalf("no state after %s", what)
		}
	}
	wait("the subscription")
	for _, title := range []string{"⠂ Fix it", "✳ Fix it"} {
		send <- title
		wait(title)
	}
	mu.Lock()
	before := lists
	mu.Unlock()
	send <- "⠂ Fix it"
	wait("the next turn")
	for range 20 {
		send <- "⠐ Fix it"
		send <- "⠂ Fix it"
	}
	send <- "✳ Fix it"
	wait("the end of the turn")
	mu.Lock()
	defer mu.Unlock()
	if lists-before != 2 || titles != 4 {
		t.Errorf("two titles and 40 frames read the state %d times, want 2, and the app heard %d titles, want 4", lists-before, titles)
	}
}
