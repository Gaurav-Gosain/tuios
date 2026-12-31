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
