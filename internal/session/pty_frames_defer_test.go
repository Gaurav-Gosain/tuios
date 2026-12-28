package session

import (
	"net"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
	"tuios.dev/vt"
)

type deferProbeTerm struct {
	*vt.Emulator
	deferOn atomic.Bool
}

func (d *deferProbeTerm) SetScrollbackDeferCompress(on bool) {
	d.deferOn.Store(on)
	if s, ok := any(d.Emulator).(interface{ SetScrollbackDeferCompress(bool) }); ok {
		s.SetScrollbackDeferCompress(on)
	}
}

func TestStreamFramesDeferCompressBalanced(t *testing.T) {
	oldInterval := frameInterval
	oldQuiet := frameQuietTurns
	frameInterval = 2 * time.Millisecond
	frameQuietTurns = 100
	t.Cleanup(func() {
		frameInterval = oldInterval
		frameQuietTurns = oldQuiet
	})

	d := NewDaemon(&DaemonConfig{})
	t.Cleanup(d.cancel)

	probe := &deferProbeTerm{Emulator: vt.NewEmulator(40, 10)}
	pty := &PTY{
		ID:          "ptytest-00000022",
		subscribers: make(map[string]*ptySubscriber),
		output:      ring.NewBytes(256 * 1024),
		terminal:    probe,
		vtSeq:       100,
		outputSeq:   100,
	}

	prep := func(id string) (*connState, net.Conn, *ptySubscriber) {
		server, client := net.Pipe()
		cs := &connState{
			conn:             server,
			clientID:         id,
			done:             make(chan struct{}),
			ptySubscriptions: make(map[string]*ptySubscriber),
		}
		sub := pty.subscribeSub(cs.clientID, 0, false)
		sub.frames.Store(true)
		cs.ptySubscriptions[pty.ID] = sub
		go func() {
			for {
				if _, err := ReadMessage(client); err != nil {
					return
				}
			}
		}()
		return cs, client, sub
	}

	start := func(cs *connState, sub *ptySubscriber) chan struct{} {
		exited := make(chan struct{})
		go func() {
			defer close(exited)
			_ = d.streamFrames(cs, pty, sub)
		}()
		return exited
	}

	_, hasDefer := any(probe.Emulator).(interface{ SetScrollbackDeferCompress(bool) })
	for round := range 200 {
		cs1, cl1, sub1 := prep("c1")
		cs2, cl2, sub2 := prep("c2")
		ex1 := start(cs1, sub1)
		if hasDefer {
			for !probe.deferOn.Load() {
				time.Sleep(100 * time.Microsecond)
			}
		}

		goC2 := make(chan struct{})
		ex2 := make(chan struct{})
		go func() {
			defer close(ex2)
			<-goC2
			_ = d.streamFrames(cs2, pty, sub2)
		}()
		pty.terminalMu.Lock()
		cs1.drop()
		_ = cl1.Close()
		time.Sleep(time.Millisecond)
		close(goC2)
		pty.terminalMu.Unlock()

		<-ex1
		if hasDefer {
			time.Sleep(time.Millisecond)
			gotDuring := probe.deferOn.Load()
			cs2.drop()
			_ = cl2.Close()
			<-ex2
			if !gotDuring {
				t.Fatalf("round %d: deferCompress turned false while c2 was still streaming frames", round)
			}
		} else {
			cs2.drop()
			_ = cl2.Close()
			<-ex2
		}

		if probe.deferOn.Load() {
			t.Fatalf("round %d: deferCompress left true after all streamFrames exited", round)
		}
	}
}
