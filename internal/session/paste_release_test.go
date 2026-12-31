package session

import (
	"net"
	"runtime"
	"testing"
	"testing/synctest"
	"weak"
)

func TestPasteAckReleasesDataBeforeTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewTUIClient()
		local, remote := net.Pipe()
		c.conn = local
		defer c.Close()
		defer remote.Close()
		go func() {
			if err := c.WritePTY("pane", make([]byte, 1<<20)); err != nil {
				t.Error(err)
			}
		}()
		input, err := ReadMessage(remote)
		if err != nil {
			t.Fatal(err)
		}
		ping, err := ReadMessage(remote)
		if err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		ref := weak.Make(&c.pastes[input.ReqID].data[0])
		if !c.takePasteReply(&Message{Type: MsgPong, ReqID: ping.ReqID}) {
			t.Fatal("The client did not accept the reply.")
		}
		synctest.Wait()
		runtime.GC()
		if ref.Value() != nil {
			t.Error("The client still holds the completed paste until the timeout.")
		}
	})
}

func TestQueuedPasteReleasesDataWhileNextPasteWaits(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := NewTUIClient()
		local, remote := net.Pipe()
		c.conn = local
		defer c.Close()
		defer remote.Close()
		c.inputHolds = map[string]*inputHold{"pane": {queue: [][]byte{make([]byte, 1<<20), make([]byte, 1<<20), {'x'}}}}
		ref := weak.Make(&c.inputHolds["pane"].queue[0][0])
		go c.settlePaste(&pasteRecord{ptyID: "pane"})
		for i := range 2 {
			if _, err := ReadMessage(remote); err != nil {
				t.Fatal(err)
			}
			ping, err := ReadMessage(remote)
			if err != nil {
				t.Fatal(err)
			}
			synctest.Wait()
			if i == 0 && !c.takePasteReply(&Message{Type: MsgPong, ReqID: ping.ReqID}) {
				t.Fatal("The client did not accept the reply.")
			}
		}
		runtime.GC()
		if ref.Value() != nil {
			t.Error("The queue still holds the first paste.")
		}
		runtime.KeepAlive(c)
	})
}
