package session

import (
	"bytes"
	"net"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/ring"
	"tuios.dev/vt"
)

func TestStreamFramesExitsWhileWaitingForDrawn(t *testing.T) {
	oldInterval := frameInterval
	oldQuiet := frameQuietTurns
	oldDrawnWait := frameDrawnWait
	oldExit := frameExitBytes
	frameInterval = 5 * time.Millisecond
	frameQuietTurns = 3
	frameDrawnWait = 250 * time.Millisecond
	frameExitBytes = 16 << 10
	t.Cleanup(func() {
		frameInterval = oldInterval
		frameQuietTurns = oldQuiet
		frameDrawnWait = oldDrawnWait
		frameExitBytes = oldExit
	})

	d := NewDaemon(&DaemonConfig{})
	server, client := net.Pipe()
	cs := &connState{
		conn:             server,
		clientID:         "frame-exit-client",
		done:             make(chan struct{}),
		ptySubscriptions: make(map[string]*ptySubscriber),
	}
	emu := vt.NewEmulator(40, 10)
	_, _ = emu.Write([]byte("initial\r\n"))
	pty := &PTY{
		ID:          "ptytest-00000011",
		subscribers: make(map[string]*ptySubscriber),
		output:      ring.NewBytes(256 * 1024),
		terminal:    emu,
		vtSeq:       100,
		outputSeq:   100,
	}
	sub := pty.subscribeSub(cs.clientID, 0, false)
	sub.frames.Store(true)
	sub.acks.Store(true)
	cs.ptySubscriptions[pty.ID] = sub

	frames := make(chan MessageType, 16)
	go func() {
		for {
			msg, err := ReadMessage(client)
			if err != nil {
				return
			}
			frames <- msg.Type
		}
	}()

	done := make(chan *ptySubscriber, 1)
	start := time.Now()
	go func() {
		done <- d.streamFrames(cs, pty, sub)
	}()

	t.Cleanup(func() {
		cs.drop()
		_ = client.Close()
		d.cancel()
	})

	select {
	case typ := <-frames:
		if typ != MsgPTYFrame {
			t.Fatalf("first message type = %v, want MsgPTYFrame", typ)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial frame")
	}

	select {
	case next := <-done:
		if next == nil {
			t.Fatal("streamFrames returned nil subscriber")
		}
		if elapsed := time.Since(start); elapsed > 120*time.Millisecond {
			t.Fatalf("streamFrames waited %v to exit quiet flood while drawn ack pending, want < 120ms", elapsed)
		}
	case <-time.After(150 * time.Millisecond):
		t.Fatalf("streamFrames stalled > 150ms waiting for drawn ack on quiet stream")
	}
}

func TestStreamFramesExitsBelowRateThresholdWithSlowClient(t *testing.T) {
	oldInterval := frameInterval
	oldQuiet := frameQuietTurns
	oldDrawnWait := frameDrawnWait
	oldExit := frameExitBytes
	frameInterval = 5 * time.Millisecond
	frameQuietTurns = 3
	frameDrawnWait = 40 * time.Millisecond
	frameExitBytes = 1000
	t.Cleanup(func() {
		frameInterval = oldInterval
		frameQuietTurns = oldQuiet
		frameDrawnWait = oldDrawnWait
		frameExitBytes = oldExit
	})

	d := NewDaemon(&DaemonConfig{})
	server, client := net.Pipe()
	cs := &connState{
		conn:             server,
		clientID:         "frame-rate-client",
		done:             make(chan struct{}),
		ptySubscriptions: make(map[string]*ptySubscriber),
	}
	emu := vt.NewEmulator(40, 10)
	pty := &PTY{
		ID:          "ptytest-00000012",
		subscribers: make(map[string]*ptySubscriber),
		output:      ring.NewBytes(256 * 1024),
		terminal:    emu,
	}
	sub := pty.subscribeSub(cs.clientID, 0, false)
	sub.frames.Store(true)
	sub.acks.Store(true)
	cs.ptySubscriptions[pty.ID] = sub

	go func() {
		for {
			if _, err := ReadMessage(client); err != nil {
				return
			}
		}
	}()

	stopFeed := make(chan struct{})
	go func() {
		chunk := bytes.Repeat([]byte("a"), 300)
		tick := time.NewTicker(5 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-stopFeed:
				return
			case <-tick.C:
				pty.terminalMu.Lock()
				_, _ = pty.terminal.Write(chunk)
				pty.vtSeq += int64(len(chunk))
				pty.terminalMu.Unlock()
				pty.outputMu.Lock()
				pty.output.Write(chunk)
				pty.outputSeq += int64(len(chunk))
				pty.outputMu.Unlock()
			}
		}
	}()

	done := make(chan *ptySubscriber, 1)
	go func() {
		done <- d.streamFrames(cs, pty, sub)
	}()

	t.Cleanup(func() {
		close(stopFeed)
		cs.drop()
		_ = client.Close()
		d.cancel()
	})

	select {
	case next := <-done:
		if next == nil {
			t.Fatal("streamFrames returned nil subscriber")
		}
	case <-time.After(300 * time.Millisecond):
		t.Fatal("streamFrames stayed trapped in frame mode despite rate below frameExitBytes per tick")
	}
}
