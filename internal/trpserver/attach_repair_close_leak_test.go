package trpserver

import (
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"encoding/gob"
	"errors"
	"fmt"
	"io"
	"net"
	"testing"

	"tuios.dev/trp/session"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"

	tuiosession "github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/trplink"
)

type wireBatch struct {
	Screens  [][]byte
	Deflated []byte
}

type closeOnEOFReader struct {
	data   []byte
	pos    int
	onDone func()
	fired  bool
}

func (r *closeOnEOFReader) Read(p []byte) (int, error) {
	if r.pos >= len(r.data) {
		return 0, io.EOF
	}
	n := copy(p, r.data[r.pos:])
	r.pos += n
	if r.pos >= len(r.data) && !r.fired {
		r.fired = true
		r.onDone()
	}
	return n, nil
}

func TestCloseDuringVisibleScreensBatchDoesNotLeakQuota(t *testing.T) {
	const numPanes = 26

	em := vt.NewEmulator(80, 24)
	defer func() { _ = em.Close() }()
	_, _ = em.WriteString("hello\r\n")
	st, finish := snapshot.CapturePacked(em, 80, 24, -1, 0)
	finish()

	var screens []tuiosession.TerminalStatePayload
	for i := range numPanes {
		screens = append(screens, tuiosession.TerminalStatePayload{PTYID: fmt.Sprintf("pane-%02d", i), State: st})
	}
	var rawBuf bytes.Buffer
	if err := gob.NewEncoder(&rawBuf).Encode(screens); err != nil {
		t.Fatal(err)
	}
	var flateBuf bytes.Buffer
	fw, err := flate.NewWriter(&flateBuf, flate.BestSpeed)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := fw.Write(rawBuf.Bytes()); err != nil {
		t.Fatal(err)
	}
	if err := fw.Close(); err != nil {
		t.Fatal(err)
	}
	batchMsg, err := tuiosession.NewMessage(tuiosession.MsgTerminalState, &wireBatch{Deflated: flateBuf.Bytes()})
	if err != nil {
		t.Fatal(err)
	}
	if got := len(batchMsg.VisibleScreens(true)); got != numPanes {
		t.Fatalf("decoded %d panes", got)
	}
	var wire bytes.Buffer
	if err := tuiosession.WriteMessage(&wire, batchMsg); err != nil {
		t.Fatal(err)
	}

	q := newQuota(Limits{}.withDefaults())
	if !q.takeAttach() {
		t.Fatal("takeAttach failed")
	}
	srv := &Server{cfg: Config{Logf: func(string, ...any) {}}}
	cs := &clientSession{
		s:        srv,
		q:        q,
		attaches: map[uint64]*attachment{},
	}
	clientEnd, daemonEnd := net.Pipe()
	t.Cleanup(func() {
		_ = clientEnd.Close()
		_ = daemonEnd.Close()
	})
	ctx, end := context.WithCancel(context.Background())

	var a *attachment
	reader := &closeOnEOFReader{
		data: wire.Bytes(),
		onDone: func() {
			a.close(errors.New("client closed mid-attach"))
		},
	}
	a = &attachment{
		cs:        cs,
		id:        1,
		daemon:    &daemonConn{conn: clientEnd, br: bufio.NewReader(reader)},
		out:       trplink.NewSharedOutbox(AttachBacklog, q.memory),
		rings:     map[string]*session.OutputRing{},
		views:     map[string]*paneView{},
		cuts:      map[string]*imageCut{},
		stateSync: true,
		ctx:       ctx,
		end:       end,
	}
	a.images.memory = q.memory
	cs.attaches[1] = a

	a.readDaemon()
	if a.ring("late") != nil {
		t.Error("allocated a ring after close")
	}

	if used := q.memory.Used(); used != 0 {
		t.Fatalf("quota memory leaked after close during visibleScreenBatch: used=%d bytes (%.1f MiB), want 0",
			used, float64(used)/(1<<20))
	}
}
