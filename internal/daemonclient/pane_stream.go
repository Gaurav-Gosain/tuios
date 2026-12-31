package daemonclient

import (
	"bufio"
	"encoding/binary"
	"encoding/json"
	"io"
	"net"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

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
	// PaneFrameGraphics is a PaneGraphics as JSON: the pictures of the
	// snapshot before it, for a stream opened with images.
	PaneFrameGraphics = 'G'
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

// PaneGraphics is one part of the pictures of a pane. A picture longer than a
// frame comes in several parts, and each but the last has More.
type PaneGraphics struct {
	// CellWidth and CellHeight are the size in pixels of a cell that the
	// pane's programs and its images are laid out with.
	CellWidth  int `json:"cell_width,omitempty"`
	CellHeight int `json:"cell_height,omitempty"`
	// Kitty is part of a Kitty graphics command, from the G to the byte
	// before ESC \. Row counts from the top of the screen, so a row in the
	// history is negative.
	Kitty []byte `json:"kitty,omitempty"`
	Row   int    `json:"row,omitempty"`
	Col   int    `json:"col,omitempty"`
	// Sixel is part of a sixel picture: the parameters, the q and the data.
	// ID is the id that the picture's cells in the snapshot carry.
	Sixel []byte `json:"sixel,omitempty"`
	ID    uint32 `json:"id,omitempty"`
	More  bool   `json:"more,omitempty"`
	// Numbers is a vt.KittyGuestImagesState: the ids that Kitty image
	// numbers stand for.
	Numbers json.RawMessage `json:"numbers,omitempty"`
	// Refused says why the daemon does not send this picture, as one of the
	// Picture constants. Kitty is then the keys of the command, with no data.
	Refused string `json:"refused,omitempty"`
	// AtCursor says that the command came in the output of the pane, at the
	// cursor. Row and Col are then not set.
	AtCursor bool `json:"at_cursor,omitempty"`
}

// The reasons in PaneGraphics.Refused.
const (
	// PictureNoRight: the viewer may not read the file.
	PictureNoRight = "no_right"
	// PictureGone: the daemon could not read the file.
	PictureGone = "gone"
	// PictureNotOne: the file does not hold the picture the command names.
	PictureNotOne = "not_a_picture"
	// PictureTooMuch: more pictures came at once than the daemon sends.
	PictureTooMuch = "too_much"
)

// PaneStream is one open stream-pane connection.
type PaneStream struct {
	conn net.Conn
	r    *bufio.Reader
	wmu  sync.Mutex
	head [5]byte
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
	return s.ReadFrameInto(nil)
}

// ReadFrameInto reads one frame, reusing buf for the payload if it fits.
// The caller can reuse buf once it has finished with the returned payload.
func (s *PaneStream) ReadFrameInto(buf []byte) (byte, []byte, error) {
	head := &s.head
	if _, err := io.ReadFull(s.r, head[:]); err != nil {
		return 0, nil, err
	}
	n := binary.BigEndian.Uint32(head[1:])
	if n > paneFrameMax {
		return 0, nil, errfmt.Errorf("a %c frame of %d bytes is larger than any the daemon sends", head[0], n)
	}
	if cap(buf) < int(n) || buf == nil {
		buf = make([]byte, n)
	}
	payload := buf[:n]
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
