package client

import (
	"bytes"
	"encoding/json"
	"net"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type tripConn struct {
	net.Conn
	release  chan struct{}
	unplaced bool
	replies  bytes.Buffer
	trips    [][]string
	name     string
	ws       int
}

func (c *tripConn) SetWriteDeadline(time.Time) error { return nil }
func (c *tripConn) SetReadDeadline(time.Time) error  { return nil }
func (c *tripConn) Close() error                     { return nil }
func (c *tripConn) Read(p []byte) (int, error) {
	if c.release != nil {
		<-c.release
	}
	return c.replies.Read(p)
}
func (c *tripConn) Write(p []byte) (int, error) {
	var verbs []string
	for line := range bytes.Lines(p) {
		var req struct {
			ID     int
			Verb   string
			Params struct {
				Session   string
				Workspace int
			}
		}
		if err := json.Unmarshal(line, &req); err != nil {
			return 0, err
		}
		verbs = append(verbs, req.Verb)
		result := map[string]any{}
		switch req.Verb {
		case "new-session":
			result["session"], result["session_id"], result["window_id"] = "Workbench", "s", "p"
		case "stream-pane":
			result["session_id"], result["window"] = "s", "p"
		case "list-sessions":
			result["sessions"] = []sessionRow{{ID: "s", Name: c.name}, {ID: "t", Name: "Quiet"}}
		case "list-windows":
			result["current_workspace"] = c.ws
			result["windows"] = []windowRow{{ID: "p", Workspace: c.ws}}
		case "session-info":
			result["tui_attached"] = !c.unplaced
		case "layout-tree":
			result["workspace"] = c.ws
		}
		if err := json.NewEncoder(&c.replies).Encode(map[string]any{"id": req.ID, "result": result}); err != nil {
			return 0, err
		}
	}
	c.trips = append(c.trips, verbs)
	return len(p), nil
}

func TestChangeRoundTrips(t *testing.T) {
	for _, tc := range []struct {
		name, method, verb string
		params             any
	}{
		{"divider", "arrange", "arrange", proto.ArrangeParams{Session: "s", Op: "split.ratio", Pane: "p", Target: "q", Ratio: .65}},
		{"equalize", "arrange", "arrange", proto.ArrangeParams{Session: "s", Op: "equalize"}},
		{"workspace", "workspace", "select-workspace", proto.WorkspaceParams{Session: "s", Workspace: 2}},
		{"close", "pane.close", "close-window", proto.IDParams{ID: "q"}},
		{"rename", "rename", "rename-session", proto.RenameParams{ID: "s", Name: "Map"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			conn := &tripConn{name: "Atlas", ws: 1}
			if tc.name == "rename" {
				conn.name = "Map"
			}
			if tc.name == "workspace" {
				conn.ws = 2
			}
			c := newClient(daemonclient.New(conn, nil), "")
			defer c.Close()
			k := c.st
			k.sessionName = map[string]string{"s": "Atlas", "t": "Quiet"}
			k.paneSession = map[string]string{"p": "s", "q": "s", "other": "t"}
			k.trees["s"] = treeInfo{WS: 1}
			k.state = &proto.State{Sessions: []proto.Session{{ID: "s", Name: "Atlas", Workspace: 1}, {ID: "t", Name: "Quiet", Focus: "other"}}}
			var published *proto.State
			c.OnEvent(func(m proto.Message) { published = m.State })
			go k.emitter()
			done := make(chan error, 1)
			c.GoSynced(tc.method, tc.params, func(err error) { done <- err })
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			want := []string{"list-sessions", "list-windows", "session-info", "layout-tree"}
			if tc.name == "rename" {
				want = want[:1]
			}
			if len(conn.trips) != 2 || !slices.Equal(conn.trips[0], []string{tc.verb}) || !slices.Equal(conn.trips[1], want) {
				t.Fatalf("expected one write and one refresh, got %v", conn.trips)
			}
			if published == nil || len(published.Sessions) != 2 || published.Sessions[0].Name != conn.name || published.Sessions[0].Workspace != conn.ws || published.Sessions[1].Focus != "other" || k.paneSession["other"] != "t" {
				t.Fatal("the change lost session data")
			}
			if tc.name == "close" && k.paneSession["q"] != "" {
				t.Fatal("the closed pane remains")
			}
		})
	}
}

func TestWorkspacePublishesBeforePlacement(t *testing.T) {
	conn := &tripConn{name: "Atlas", ws: 2, unplaced: true}
	c := newClient(daemonclient.New(conn, nil), "")
	defer c.Close()
	k := c.st
	k.sessionName = map[string]string{"s": "Atlas", "t": "Quiet"}
	k.state = &proto.State{Sessions: []proto.Session{{ID: "s", Name: "Atlas", Workspace: 1}, {ID: "t", Name: "Quiet"}}}
	trips := 0
	c.OnEvent(func(m proto.Message) { trips = len(conn.trips) })
	exited := make(chan struct{})
	go func() { k.emitter(); close(exited) }()
	done := make(chan error, 1)
	c.GoSynced("workspace", proto.WorkspaceParams{Session: "s", Workspace: 2}, func(err error) { done <- err })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	c.end()
	<-exited
	if trips != 2 || len(conn.trips) != 3 || !slices.Equal(conn.trips[2], []string{"arrange"}) {
		t.Fatalf("published after %d trips, expected two before placement: %v", trips, conn.trips)
	}
}

func TestCreateRoundTrips(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		release := make(chan struct{})
		control := &tripConn{release: release}
		pane := &tripConn{release: release}
		vc := daemonclient.New(control, nil)
		vc.SetRedial(func() (*daemonclient.VerbClient, error) {
			peer := daemonclient.New(pane, nil)
			return peer, peer.Hello("test")
		})
		c := newClient(vc, "")
		defer c.Close()
		done := make(chan error, 1)
		go func() { _, err := c.CreateID(proto.CreateParams{Name: "Workbench"}); done <- err }()
		synctest.Wait()
		parallel := len(control.trips) == 1 && control.trips[0][0] == "new-session" && len(pane.trips) == 1 && pane.trips[0][0] == "hello"
		close(release)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		if !parallel || len(pane.trips) != 2 || pane.trips[1][0] != "stream-pane" || len(control.trips) != 1 {
			t.Fatalf("expected creation and hello together, then the pane before any refresh, got %v and %v", control.trips, pane.trips)
		}
	})
}
