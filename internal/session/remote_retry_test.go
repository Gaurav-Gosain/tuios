package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

type dropLinkedReply struct {
	net.Conn
	first []byte
}

func (c *dropLinkedReply) Read(_ []byte) (int, error) {
	line, err := bufio.NewReader(c.Conn).ReadBytes('\n')
	c.first = line
	if err != nil {
		return 0, err
	}
	return 0, io.EOF
}

func TestLinkedSendDropsReply(t *testing.T) {
	d, sp, _, local, _, pane := queueFixture(t)
	d.queue.rest = time.Hour
	setAgentState(t, local, "work", pane, "idle", "", "")
	for _, verb := range []string{"queue-prompt", "send-agent-message"} {
		t.Run(verb, func(t *testing.T) {
			params := map[string]any{"session": "work", "text": "same"}
			key := "id"
			if verb == "queue-prompt" {
				params["window"] = pane
			} else {
				params["to"] = pane
				key = "message_id"
			}
			lost := &dropLinkedReply{Conn: dialLink(t, sp).conn}
			c := daemonclient.New(lost, bufio.NewReader(lost))
			c.SetHost("build")
			c.SetRedial(func() (*VerbClient, error) {
				link := dialLink(t, sp)
				return daemonclient.New(link.conn, link.r), nil
			})
			defer c.Close()
			raw, err := c.Call(verb, params)
			if err != nil {
				t.Fatalf("First reply %s, retry failed: %v", lost.first, err)
			}
			var first struct {
				Result map[string]any `json:"result"`
			}
			var got map[string]any
			if json.Unmarshal(lost.first, &first) != nil || json.Unmarshal(raw, &got) != nil || got[key] == nil || first.Result[key] != got[key] {
				t.Fatalf("First %s, retry %s", lost.first, raw)
			}
			if verb == "queue-prompt" {
				if got["duplicate"] != true {
					t.Fatal("No duplicate marker")
				}
				delete(got, "duplicate")
			}
			if !reflect.DeepEqual(first.Result, got) {
				t.Fatalf("First reply %v changed to %v", first.Result, got)
			}
			next, err := c.Call(verb, params)
			var fresh map[string]any
			if err != nil || json.Unmarshal(next, &fresh) != nil || fresh[key] == nil || fresh[key] == got[key] {
				t.Fatalf("A separate send reused the ID: %s %v", next, err)
			}
		})
	}
	if d.queue.total.Load() != 2 || len(readAll(t, local, "work")) != 2 {
		t.Fatal("Expected exactly two separate sends of each kind")
	}
}

func TestLinkedQueueForwardDropsReply(t *testing.T) {
	d, sp, _, local, _, pane := queueFixture(t)
	d.queue.rest = time.Hour
	setAgentState(t, local, "work", pane, "idle", "", "")
	table, _ := federation.NewTable([]federation.Host{{Name: "build", Addr: "build"}})
	hub := &Daemon{ctx: t.Context(), federation: federation.New(table, federation.Options{})}
	var lost *dropLinkedReply
	hub.dialFiles = func(context.Context, string, bool) (*hostFiles, error) {
		var rw net.Conn = dialLink(t, sp).conn
		if lost == nil {
			lost = &dropLinkedReply{Conn: rw}
			rw = lost
		}
		return &hostFiles{rw: rw, br: bufio.NewReader(rw)}, nil
	}
	got, e := hub.verbQueuePrompt(nil, mustJSON(map[string]any{"session": "work", "window": pane, "host": "build", "text": "next", "client_id": "retry"}))
	if e != nil {
		t.Fatal(e)
	}
	if got.(map[string]any)["duplicate"] != true || d.queue.total.Load() != 1 {
		t.Fatalf("First %s, retry %v", lost.first, got)
	}
}

func TestLinkedQueueHandoffLimit(t *testing.T) {
	now := time.Now()
	d := &Daemon{}
	want := queuedResult{ID: "q1", Position: 2, Queued: 2, Delivering: true, Parts: 3}
	var key queueDedupKey
	for i := range queueDedupMost {
		key = queueDedupKey{kind: "link", peer: "build" + strconv.Itoa(i/queueDedupKeep), target: strings.Repeat("w", 36), id: strings.Repeat("x", queueClientIDMax-5) + strconv.Itoa(i)}
		d.queueDedup.keepLocked(key, queueDedupEntry{res: want, at: now})
	}
	var buf bytes.Buffer
	mw, err := newManifestWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if err = mw.json(handoffRecHeader, handoffHeader{Version: HandoffVersion}); err != nil {
		t.Fatal(err)
	}
	var record handoffDaemon
	d.captureQueues(&record)
	if err = mw.json(handoffRecDaemon, record); err != nil {
		t.Fatal(err)
	}
	if _, err = mw.finish(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d bytes for %d queue receipts", buf.Len(), queueDedupMost)
	m, err := readHandoffManifest(&buf)
	if err != nil {
		t.Fatal(err)
	}
	next := &Daemon{}
	next.restoreQueues(&m.Daemon)
	back := &next.queueDedup
	if len(back.order) != queueDedupMost {
		t.Fatal(len(back.order))
	}
	got, repeat, e := back.once(key, "", now, func() (queuedResult, *verbError) { t.Fatal("Queued twice after handoff"); return queuedResult{}, nil })
	if !repeat || e != nil || got != want {
		t.Fatalf("Reply %v repeat %v error %v", got, repeat, e)
	}
}

func TestLinkedQueueRestart(t *testing.T) {
	dir := t.TempDir()
	d, sp := startTestDaemonInDir(t, dir)
	sess, _, pane := twoWindowSession(t, d, "work")
	d.queue.rest = time.Hour
	setAgentState(t, dialVerb(t, sp), "work", pane, "working", "", "")
	sess.persistNow()
	params := map[string]any{"session": "work", "window": pane, "text": "check", "client_id": "send-42"}
	first := result(t, callP(dialLink(t, sp), t, "queue-prompt", params))
	d.Stop()
	next, path := startTestDaemonInDir(t, dir)
	if len(queuedStates(next, pane)) != 1 {
		t.Fatal("The queue did not survive restart")
	}
	setAgentState(t, dialVerb(t, path), "work", pane, "working", "", "")
	got := result(t, callP(dialLink(t, path), t, "queue-prompt", params))
	if got["duplicate"] != true || got["id"] != first["id"] || got["position"] != first["position"] || next.queue.total.Load() != 1 {
		t.Fatalf("First %v, replay %v, queue size %d", first, got, next.queue.total.Load())
	}
}

func TestLinkedMailForwardReplaysFirstReply(t *testing.T) {
	hub, far, _ := startHubAndGatedFar(t)
	_, pane, _ := twoWindowSession(t, far.daemon, "far")
	waitForHostUp(t, hub, "build")
	sp, err := GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	p := map[string]any{"host": "build", "session": "far", "to": pane, "from": "planner", "text": "next", "delivery_id": "planner-42"}
	send := func() map[string]any { return result(t, callVerb(t, dialVerb(t, sp), "send-agent-message", p)) }
	first := send()
	got := send()
	if first["message_id"] == nil || !reflect.DeepEqual(first, got) || len(farMessages(t, far, "far")) != 1 {
		t.Fatalf("First %v, replay %v", first, got)
	}
}
