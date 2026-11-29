package session

import (
	"bufio"
	"encoding/binary"
	"io"
	"net"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

// The client end of stream-pane, for a viewer that is not a tuios client.
//
// After the verb's one reply line the connection stops speaking JSON and
// carries frames both ways: a type byte, a big-endian u32 length, the payload
// (docs/protocol.md, "stream-pane"). A VerbClient that opened a stream hands
// its connection to the PaneStream and takes no more calls.

// Frame types of a pane stream.
const (
	PaneFrameSnapshot = 'S'
	PaneFrameOutput   = 'O'
	PaneFrameResize   = 'R'
	PaneFrameError    = 'E'
	PaneFrameEnd      = 'X'
	PaneFrameInput    = 'I'
	PaneFrameLease    = 'L'
	PaneFrameViewer   = 'V'
	PaneFrameShown    = 'F'
	PaneFrameHistory  = 'H'
	// PaneFrameInputAt is input that names the stream offset it starts at:
	// the daemon types it only there. Send it when the reply has
	// InputOffsets.
	PaneFrameInputAt = 'J'
	// PaneFrameActivity says the viewer's window gained focus, which makes
	// the viewer the session's latest under window_size latest. Send it
	// when the reply has Activity.
	PaneFrameActivity = 'A'
)

// The values of an F frame.
const (
	PaneHidden  = 0
	PaneVisible = 1
	PaneFocused = 2
)

// paneFrameMax bounds a frame this client reads. The daemon's largest is a
// snapshot: 160 bytes a cell at most, for a 4096-square screen and history.
// Anything larger is a broken stream, not a frame to allocate for.
const paneFrameMax = 256 << 20

// PaneStreamMaxInput is the most input one frame may carry. The daemon ends
// a stream on a client frame over 64 KiB.
const PaneStreamMaxInput = 32 << 10

// PaneStreamReply is the verb's reply line.
type PaneStreamReply struct {
	Mode      string `json:"mode"`
	Seq       uint64 `json:"seq"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	BootID    string `json:"boot_id"`
	Session   string `json:"session"`
	SessionID string `json:"session_id"`
	Window    string `json:"window"`
	Title     string `json:"title"`
	// InputOffsets says the daemon takes J frames (PaneFrameInputAt).
	InputOffsets bool `json:"input_offsets"`
	// Activity says the daemon takes A frames (Activity).
	Activity bool `json:"activity"`
}

// PaneStream is one open stream-pane connection.
type PaneStream struct {
	conn net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex
}

// OpenPaneStream calls stream-pane with params and, on success, turns this
// client's connection into the stream. The client takes no more calls.
func (c *VerbClient) OpenPaneStream(params map[string]any) (*PaneStream, PaneStreamReply, error) {
	var reply PaneStreamReply
	raw, err := c.CallWithTimeout("stream-pane", params, 10*time.Second)
	if err != nil {
		return nil, reply, err
	}
	if err := jsonx.Unmarshal(raw, &reply); err != nil {
		return nil, reply, errfmt.Errorf("failed to read the stream-pane reply: %w", err)
	}
	c.callMu.Lock()
	c.broken = errfmt.Errorf("the connection carries a pane stream")
	c.callMu.Unlock()
	_ = c.conn.SetReadDeadline(time.Time{})
	_ = c.conn.SetWriteDeadline(time.Time{})
	return &PaneStream{conn: c.conn, r: c.r}, reply, nil
}

// ReadFrame reads the next frame from the daemon.
func (s *PaneStream) ReadFrame() (byte, []byte, error) {
	var head [5]byte
	if _, err := io.ReadFull(s.r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > paneFrameMax {
		return 0, nil, errfmt.Errorf("a %c frame of %d bytes is larger than any the daemon sends", head[0], n)
	}
	payload := make([]byte, n)
	if _, err := io.ReadFull(s.r, payload); err != nil {
		return 0, nil, err
	}
	return head[0], payload, nil
}

// WriteFrame sends one frame to the daemon. It is safe from several
// goroutines.
func (s *PaneStream) WriteFrame(kind byte, payload []byte) error {
	buf := make([]byte, 5+len(payload))
	buf[0] = kind
	binary.BigEndian.PutUint32(buf[1:5], uint32(len(payload)))
	copy(buf[5:], payload)
	s.wmu.Lock()
	defer s.wmu.Unlock()
	_ = s.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	_, err := s.conn.Write(buf)
	return err
}

// Input types bytes into the pane, split into frames the daemon takes.
func (s *PaneStream) Input(b []byte) error {
	for len(b) > 0 {
		n := min(len(b), PaneStreamMaxInput)
		if err := s.WriteFrame(PaneFrameInput, b[:n]); err != nil {
			return err
		}
		b = b[n:]
	}
	return nil
}

// InputAt sends b as one J frame that starts at stream offset off. b is at
// most PaneStreamMaxInput long. The daemon types it only when off is the
// number of input bytes the stream took, and otherwise refuses it as busy with
// that number in accepted.
func (s *PaneStream) InputAt(off int64, b []byte) error {
	return s.WriteFrame(PaneFrameInputAt, append(binary.BigEndian.AppendUint64(make([]byte, 0, 8+len(b)), uint64(off)), b...))
}

// Activity sends an A frame: the viewer's window gained focus.
func (s *PaneStream) Activity() error {
	return s.WriteFrame(PaneFrameActivity, nil)
}

// Lease holds the pane at most at cols by rows. Zero releases the lease.
func (s *PaneStream) Lease(cols, rows int) error {
	var p [4]byte
	binary.BigEndian.PutUint16(p[0:2], uint16(max(0, min(cols, 4096))))
	binary.BigEndian.PutUint16(p[2:4], uint16(max(0, min(rows, 4096))))
	return s.WriteFrame(PaneFrameLease, p[:])
}

// LeaseCell is Lease with the viewer's cell in pixels, which the pane takes
// while a fit lease sizes it.
func (s *PaneStream) LeaseCell(cols, rows, cellW, cellH int) error {
	var p [8]byte
	for i, v := range [4]int{cols, rows, cellW, cellH} {
		binary.BigEndian.PutUint16(p[2*i:], uint16(max(0, min(v, 4096))))
	}
	return s.WriteFrame(PaneFrameLease, p[:])
}

// Viewer replaces the stream's viewer report, as after a theme change.
func (s *PaneStream) Viewer(r ViewerReport) error {
	b, err := jsonx.Marshal(r)
	if err != nil {
		return err
	}
	return s.WriteFrame(PaneFrameViewer, b)
}

// Shown says how the client shows the pane: PaneHidden, PaneVisible or
// PaneFocused.
func (s *PaneStream) Shown(v byte) error {
	return s.WriteFrame(PaneFrameShown, []byte{v})
}

// Close ends the stream.
func (s *PaneStream) Close() error {
	return s.conn.Close()
}

// PaneFrameSeq reads the seq that S, O and R frames start with.
func PaneFrameSeq(payload []byte) (uint64, bool) {
	if len(payload) < 8 {
		return 0, false
	}
	return binary.BigEndian.Uint64(payload[:8]), true
}
