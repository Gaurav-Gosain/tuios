package session

import (
	"net"
	"testing"
	"time"
)

// TestASwitchTakesTheFirstMessagesOfTheNewSession: the daemon sends a resize
// and a state right after its answer to an attach. The client must apply both,
// also when the session it left had higher layout, state and push numbers.
func TestASwitchTakesTheFirstMessagesOfTheNewSession(t *testing.T) {
	clientConn, daemonConn := net.Pipe()
	t.Cleanup(func() { _ = clientConn.Close(); _ = daemonConn.Close() })
	c := NewTUIClient()
	c.conn = clientConn
	widths, states := make(chan int, 1), make(chan bool, 1)
	c.OnSessionResize(func(w, _, _ int, _ LayoutReserve) { widths <- w })
	c.OnStateSync(func(state *SessionState, _, _ string) { states <- c.AcceptState(state) })
	c.StartReadLoop()
	go func() {
		send := func(typ MessageType, payload any, id uint64) {
			msg, err := NewMessage(typ, payload)
			if err != nil {
				t.Error(err)
				return
			}
			msg.ReqID = id
			_ = WriteMessage(daemonConn, msg)
		}
		for {
			msg, err := ReadMessage(daemonConn)
			if err != nil {
				return
			}
			switch msg.Type {
			case MsgDetach:
				send(MsgDetached, nil, 0)
			case MsgAttach:
				send(MsgAttached, &AttachedPayload{SessionName: "B", SessionID: "id-b", Width: 100, Height: 30, Generation: 1,
					State: &SessionState{Name: "B", SnapshotSeq: 1, Width: 100, Height: 30}}, msg.ReqID)
				send(MsgSessionResize, &SessionResizePayload{Width: 120, Height: 40, Generation: 2}, 0)
				send(MsgStateSync, &StateSyncPayload{State: &SessionState{Name: "B", SnapshotSeq: 2, PushTable: true, Width: 120, Height: 40}}, 0)
			}
		}
	}()
	resizesLost, statesLost := 0, 0
	const rounds = 50
	for range rounds {
		c.multiClientMu.Lock()
		c.sessionLayoutGen = 5
		c.multiClientMu.Unlock()
		c.appliedSeq.Store(9)
		c.pushes().seq.Store(9)
		if _, err := c.SwitchSession("B", 100, 30); err != nil {
			t.Fatal(err)
		}
		select {
		case <-widths:
		case <-time.After(200 * time.Millisecond):
			resizesLost++
		}
		select {
		case took := <-states:
			if !took {
				statesLost++
			}
		case <-time.After(200 * time.Millisecond):
			statesLost++
		}
	}
	if resizesLost > 0 || statesLost > 0 {
		t.Fatalf("of %d switches, %d dropped the first resize and %d the first state", rounds, resizesLost, statesLost)
	}
}
