package session

import (
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestQueuedStateStaysWithItsAttach(t *testing.T) {
	testQueuedStateStaysWithItsAttach(t, false)
}

func TestReturnStateStaysWithItsAttach(t *testing.T) {
	testQueuedStateStaysWithItsAttach(t, true)
}

func testQueuedStateStaysWithItsAttach(t *testing.T, away bool) {
	t.Helper()
	for _, dest := range []string{"other", "start"} {
		t.Run(dest, func(t *testing.T) {
			d, path := startTestDaemon(t)
			c, _ := dialTreeOpsClient(t, path, "start")
			pingClient(t, c)
			waiting, release := make(chan struct{}), make(chan struct{})
			resume := sync.OnceFunc(func() {
				broadcastSendHeld.Store(nil)
				close(release)
			})
			defer resume()
			hold := func() {
				close(waiting)
				<-release
			}
			broadcastSendHeld.Store(&hold)
			send := func(session, trigger string) {
				t.Helper()
				s := d.manager.GetSession(session)
				if s == nil {
					t.Fatalf("missing session %q", session)
				}
				d.broadcastToSession(s.ID, MsgStateSync, &StateSyncPayload{State: s.GetState(), TriggerType: trigger}, "")
			}
			if away {
				c.send(t, MsgClientAway, &ClientAwayPayload{Away: true})
				pingClient(t, c)
			}
			send("start", "before-switch")
			if away {
				c.send(t, MsgClientAway, &ClientAwayPayload{Away: false})
			}
			select {
			case <-waiting:
			case <-time.After(5 * time.Second * testDeadlineScale):
				t.Fatal("the broadcast did not reach the send queue")
			}
			c.send(t, MsgDetach, nil)
			c.await(t, MsgDetached)
			c.send(t, MsgAttach, &AttachPayload{SessionName: dest, CreateNew: true, Width: 120, Height: 40})
			c.await(t, MsgAttached)
			send(dest, "after-switch")
			resume()
			for {
				var p StateSyncPayload
				if err := c.await(t, MsgStateSync).ParsePayload(&p); err != nil {
					t.Fatal(err)
				}
				switch p.TriggerType {
				case "before-switch", "away_return":
					t.Error("a queued snapshot reached a later attachment")
				case "after-switch":
					return
				}
			}
		})
	}
}

func TestStateTakenBeforeReattach(t *testing.T) {
	d, path := startTestDaemon(t)
	s, q, p := twoWindowSession(t, d, "start")
	c, _ := dialTreeOpsClient(t, path, "start")
	pingClient(t, c)
	old, err := s.mutateStateLocked(func(st *SessionState) error {
		st.DisplayName = "older"
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	next, err := s.mutateStateLocked(func(st *SessionState) error {
		i, err := findWindowStateIndex(st.Windows, q)
		if err != nil {
			return err
		}
		s.removeWindowLocked(st, i)
		s.dropPaneStatesLocked(q)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	c.send(t, MsgDetach, nil)
	c.await(t, MsgDetached)
	c.send(t, MsgAttach, &AttachPayload{SessionName: "start", Width: 120, Height: 40})
	var a AttachedPayload
	if err := c.await(t, MsgAttached).ParsePayload(&a); err != nil || a.State == nil {
		t.Fatalf("attach failed: %v", err)
	}
	if len(a.State.Windows) != 1 || a.State.Windows[0].ID != p {
		t.Fatal("the reply must show P alone")
	}
	s.publishState(old)
	s.publishState(next)
	publishMarker(t, s)
	for {
		var v StateSyncPayload
		if err := c.await(t, MsgStateSync).ParsePayload(&v); err != nil || v.State == nil {
			t.Fatalf("state sync failed: %v", err)
		}
		if _, ok := findWindowState(v.State, q); ok {
			t.Fatal("an older snapshot restored Q after reattach")
		}
		if v.State.Options["order-marker"] == "1" {
			return
		}
	}
}

func TestReattachDoesNotSuppressFreshPeerState(t *testing.T) {
	d, path := startTestDaemon(t)
	a, _ := dialTreeOpsClient(t, path, "room")
	b, _ := dialTreeOpsClient(t, path, "room")
	c, _ := dialTreeOpsClient(t, path, "room")
	for _, client := range []*boundsClient{a, b, c} {
		pingClient(t, client)
	}
	s := d.manager.GetSession("room")
	var calls atomic.Int32
	paused := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	release := [2]chan struct{}{make(chan struct{}), make(chan struct{})}
	first := sync.OnceFunc(func() { close(release[0]) })
	second := sync.OnceFunc(func() { close(release[1]) })
	defer first()
	defer second()
	hook := func() {
		i := calls.Add(1) - 1
		if i >= 2 {
			return
		}
		close(paused[i])
		select {
		case <-release[i]:
		case <-time.After(20 * time.Second * testDeadlineScale):
		}
	}
	statePushSnapshotTaken.Store(&hook)
	defer statePushSnapshotTaken.Store(nil)
	for i, client := range []*boundsClient{a, b} {
		pushWorkspace(t, client, s, i+2)
		select {
		case <-paused[i]:
		case <-time.After(5 * time.Second * testDeadlineScale):
			t.Fatalf("push %d never reached the gate", i)
		}
	}
	c.send(t, MsgDetach, nil)
	c.await(t, MsgDetached)
	c.send(t, MsgAttach, &AttachPayload{SessionName: "room", Width: 120, Height: 40})
	var attached AttachedPayload
	if err := c.await(t, MsgAttached).ParsePayload(&attached); err != nil || attached.State == nil || attached.State.CurrentWorkspace != 3 {
		t.Fatalf("expected workspace 3 on reattach: %v", err)
	}
	pingClient(t, c)
	first()
	pingClient(t, a)
	pushWorkspace(t, a, s, 2)
	pingClient(t, a)
	second()
	pingClient(t, b)
	publishMarker(t, s)
	seen := false
	for {
		var p StateSyncPayload
		if err := c.await(t, MsgStateSync).ParsePayload(&p); err != nil || p.State == nil {
			t.Fatalf("invalid state: %v", err)
		}
		if p.State.Options["order-marker"] == "1" {
			if !seen {
				t.Fatal("the reattached client missed the new workspace")
			}
			return
		}
		if p.State.SnapshotSeq < attached.State.SnapshotSeq {
			t.Fatal("the peer sent a stale state")
		}
		if p.State.CurrentWorkspace == 2 && p.State.SnapshotSeq > attached.State.SnapshotSeq {
			seen = true
		}
	}
}
