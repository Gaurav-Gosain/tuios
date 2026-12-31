package client

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"image/color"
	"io"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/memtrim"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"tuios.dev/vt"
)

// Stream is a pane's terminal stream: an io.ReadWriteCloser for the terminal
// plugin's Conn, with ResizePixels and UseColors. It is the daemon's
// stream-pane: a snapshot of the pane with up to 500 rows of history, then
// the pane's output as the program wrote it, resizes in band.
//
// A stream of a pane on a linked machine outlives its link: when the
// connection drops without the pane ending, Read waits and opens the stream
// again, and the new snapshot paints over the last frame in place. The
// terminal keeps showing that frame meanwhile, so a reconnect never blanks
// the pane. Lost reports the wait.
type Stream struct {
	c        *Client
	session  string
	sid      string
	window   string
	params   map[string]any
	shown    byte
	activity atomic.Bool
	Welcome  proto.Welcome

	psMu sync.RWMutex
	ps   *session.PaneStream

	buf    []byte
	frame  []byte
	sixel  sixelConv
	closed chan struct{}
	once   sync.Once
	// Gone is closed when the pane's program ended or its window closed.
	Gone     chan struct{}
	goneOnce sync.Once
	// OnResized, when set, gets the sizes the pane takes, within Read,
	// before the output after them: set it before the first Read.
	OnResized func(cols, rows int)
	// OnHistory, when set, hears with each snapshot, within Read, whether
	// the daemon numbers the pane's history rows: then FetchHistory can
	// bring back what the terminal's scrollback lets go of. Set it before
	// the first Read.
	OnHistory func(ids bool)
	// OnLink, when set, hears that a linked machine's stream lost its
	// connection (false) and has it again (true).
	OnLink func(up bool)
	lost   atomic.Bool

	renew    bool
	leaseMu  sync.Mutex
	lease    [4]int
	renewing bool
	theme    *session.ViewerReport

	hist history

	replies replyGuard
}

const leaseRenew = 10 * time.Second

var (
	currentMu sync.Mutex
	clients   = map[string]*Client{}
)

func setCurrent(c *Client) {
	currentMu.Lock()
	clients[c.host] = c
	currentMu.Unlock()
}

func currentOf(host string) *Client {
	currentMu.Lock()
	defer currentMu.Unlock()
	return clients[host]
}

// AttachVia opens a pane's stream on the daemon d names: Local or a Host.
// id is a pane (a tuios window), or a session, whose focused pane it then
// streams.
func AttachVia(d Dialer, id string) (*Stream, error) {
	host := ""
	if h, ok := d.(Host); ok {
		host = string(h)
	}
	c := currentOf(host)
	if c == nil {
		if host != "" {
			return nil, errfmt.Errorf("not connected to the tuios daemon on %s", host)
		}
		return nil, errors.New("not connected to the tuios daemon")
	}
	sid, name, ok := c.st.lookup(id)
	if !ok {
		return nil, errors.New("no such pane")
	}
	sid = proto.BoxOwner(sid)
	window := id
	if proto.BoxOwner(window) == sid {
		window = ""
	}
	c.viewMu.Lock()
	pending := c.opening[window]
	delete(c.opening, window)
	c.viewMu.Unlock()
	if pending != nil {
		if s := <-pending; s != nil {
			if s.sid == sid && s.window == window {
				c.addStream(s)
				return s, nil
			}
			_ = s.Close()
		}
	}
	vc, err := c.dial()
	if err != nil {
		return nil, err
	}
	s, err := c.attachPane(vc, sid, name, window)
	if err == nil {
		c.addStream(s)
	}
	return s, err
}

func (c *Client) preparePane(res createdSession, peer <-chan *session.VerbClient) {
	if res.ID == "" || res.Window == "" {
		go func() { _ = (<-peer).Close() }()
		return
	}
	ready := make(chan *Stream)
	c.viewMu.Lock()
	if c.opening == nil {
		c.opening = map[string]chan *Stream{}
	}
	c.opening[res.Window] = ready
	c.viewMu.Unlock()
	go func() {
		defer close(ready)
		defer func() {
			c.viewMu.Lock()
			if c.opening[res.Window] == ready {
				delete(c.opening, res.Window)
			}
			c.viewMu.Unlock()
		}()
		vc := <-peer
		if vc == nil {
			return
		}
		select {
		case <-c.closed:
			_ = vc.Close()
			return
		default:
		}
		s, err := c.attachPane(vc, res.ID, res.Name, res.Window)
		if err != nil {
			return
		}
		select {
		case ready <- s:
			return
		case <-c.closed:
		case <-time.After(5 * time.Second):
		}
		_ = s.Close()
	}()
}

func (c *Client) attachPane(vc *session.VerbClient, sid, name, window string) (*Stream, error) {
	params := map[string]any{"session_id": sid, "session": name, "fit": true, "yield": true, "repaint_on_resize": true, "row_ids": true}
	if window != "" {
		params["window"] = window
	}
	ps, reply, renew, err := openPaneOn(vc, params)
	debugf("attach %s %s: %v (%dx%d)", c.host, window, err, reply.Cols, reply.Rows)
	if err != nil {
		return nil, err
	}
	if window == "" {
		params["window"] = reply.Window
	}
	s := &Stream{ps: ps, c: c, session: name, sid: sid, window: reply.Window, params: params, closed: make(chan struct{}), Gone: make(chan struct{}), renew: renew}
	s.activity.Store(reply.Activity)
	s.Welcome = proto.Welcome{Version: proto.Version, Cols: reply.Cols, Rows: reply.Rows}
	return s, nil
}

func openPane(host string, params map[string]any) (*session.PaneStream, session.PaneStreamReply, bool, error) {
	vc, err := dialHost(host)
	if err != nil {
		return nil, session.PaneStreamReply{}, false, err
	}
	return openPaneOn(vc, params)
}

func openPaneOn(vc *session.VerbClient, params map[string]any) (*session.PaneStream, session.PaneStreamReply, bool, error) {
	ps, reply, err := vc.OpenPaneStream(params)
	renew := false
	for range len(optionalPaneParams) {
		name := refusedParam(err)
		if !slices.Contains(optionalPaneParams, name) {
			break
		}
		if _, sent := params[name]; !sent {
			break
		}
		delete(params, name)
		switch name {
		case "yield":
			renew = true
		case "repaint_on_resize":
		case "row_ids":
		}
		ps, reply, err = vc.OpenPaneStream(params)
	}
	if err != nil {
		_ = vc.Close()
		return nil, reply, false, err
	}
	return ps, reply, renew, nil
}

var optionalPaneParams = []string{"repaint_on_resize", "yield", "row_ids"}

func refusedParam(err error) string {
	if err == nil {
		return ""
	}
	var ve *session.VerbCallError
	if errors.As(err, &ve) && ve.Code == session.ErrVerbInvalidParams && ve.Hint != nil && ve.Hint.Param != "" {
		return ve.Hint.Param
	}
	_, rest, ok := strings.Cut(err.Error(), "has no parameter ")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, " ")
	return strings.Trim(name, `"`)
}

var (
	backMu sync.Mutex
	backs  = map[string]chan struct{}{}
)

func linkBack(host string) <-chan struct{} {
	backMu.Lock()
	defer backMu.Unlock()
	ch := backs[host]
	if ch == nil {
		ch = make(chan struct{})
		backs[host] = ch
	}
	return ch
}

// LinkBack tells the streams of a host that wait for its link that the link
// is up again: they try at once rather than at their next turn.
func LinkBack(host string) {
	backMu.Lock()
	if ch := backs[host]; ch != nil {
		close(ch)
		delete(backs, host)
	}
	backMu.Unlock()
}

// Lost reports whether a linked machine's stream lost its connection and
// waits to open it again.
func (s *Stream) Lost() bool { return s.lost.Load() }

func (s *Stream) pane() *session.PaneStream {
	s.psMu.RLock()
	defer s.psMu.RUnlock()
	return s.ps
}

// Read gives the pane's bytes: the snapshot first, which paints the pane on
// a reset terminal, then the output.
func (s *Stream) Read(p []byte) (int, error) {
	if len(s.buf) == 0 {
		s.hist.written()
	}
	for len(s.buf) == 0 {
		kind, payload, err := s.pane().ReadFrameInto(s.frame)
		if err != nil {
			if s.c.host != "" && s.reopen() {
				continue
			}
			s.goneOnce.Do(func() { close(s.Gone) })
			return 0, io.EOF
		}
		switch kind {
		case session.PaneFrameHistory:
			s.hist.idFrame(payload)
		case session.PaneFrameSnapshot:
			if len(payload) < 12 {
				continue
			}
			cols, rows := int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:]))
			ids := s.hist.snapshot()
			if s.OnHistory != nil {
				s.OnHistory(ids)
			}
			if s.OnResized != nil {
				s.OnResized(cols, rows)
			}
			s.sixel.reset()
			body := s.sixel.keep.replay(payload[12:])
			if bytes.Contains(body, []byte(vt.SixelMarkerLead)) {
				body = []byte(vt.StripSixelMarkers(string(body)))
			}
			s.buf = append([]byte("\x1bc"), body...)
		case session.PaneFrameOutput:
			if cap(payload) <= maxOutputBuffer && (cap(payload) <= 64<<10 || len(payload) >= 64<<10) {
				s.frame = payload[:0]
			} else {
				s.frame = nil
			}
			if len(payload) > 8 {
				outputRead(len(payload) - 8)
				s.replies.output(payload[8:])
				cw, ch := s.CellSize()
				s.buf = s.sixel.convert(payload[8:], cw, ch)
			}
		case session.PaneFrameResize:
			if len(payload) >= 12 && s.OnResized != nil {
				s.OnResized(int(binary.BigEndian.Uint16(payload[8:])), int(binary.BigEndian.Uint16(payload[10:])))
			}
		case session.PaneFrameEnd:
			s.goneOnce.Do(func() { close(s.Gone) })
			if paneEnded(string(payload)) {
				<-s.closed
			}
			return 0, io.EOF
		}
	}
	n := copy(p, s.buf)
	s.buf = s.buf[n:]
	if len(s.buf) == 0 {
		s.buf = nil
	}
	return n, nil
}

const maxOutputBuffer = (512 << 10) + 8

const trimEvery = 1 << 20

var outputSince atomic.Int64

func outputRead(n int) {
	if outputSince.Add(int64(n)) >= trimEvery {
		outputSince.Store(0)
		memtrim.Request()
	}
}

func paneEnded(reason string) bool {
	return reason == "closed" || strings.HasPrefix(reason, "exited ") || strings.HasPrefix(reason, "killed ")
}

const reopenGiveUp = 30 * time.Minute

func (s *Stream) reopen() bool {
	select {
	case <-s.closed:
		return false
	default:
	}
	s.lost.Store(true)
	if s.OnLink != nil {
		s.OnLink(false)
	}
	_ = s.pane().Close()
	until := time.Now().Add(reopenGiveUp)
	wait := 250 * time.Millisecond
	for time.Now().Before(until) {
		select {
		case <-s.closed:
			return false
		case <-time.After(wait):
		case <-linkBack(s.c.host):
		}
		wait = min(wait*2, 5*time.Second)
		params := maps.Clone(s.params)
		if s.renew {
			delete(params, "yield")
		}
		ps, reply, _, err := openPane(s.c.host, params)
		debugf("reopen %s %s: %v (%dx%d) lease %v", s.c.host, s.window, err, reply.Cols, reply.Rows, s.lease)
		if err != nil {
			var ve *session.VerbCallError
			if errors.As(err, &ve) && (ve.Code == session.ErrVerbSessionNotFound || ve.Code == session.ErrVerbWindowNotFound) {
				return false
			}
			continue
		}
		s.psMu.Lock()
		s.ps = ps
		s.psMu.Unlock()
		s.activity.Store(reply.Activity)
		s.leaseMu.Lock()
		if s.lease[0] > 0 {
			_ = s.sendLease()
		}
		th := s.theme
		s.leaseMu.Unlock()
		if th != nil && !s.renew {
			_ = ps.Viewer(*th)
		}
		if c := currentOf(s.c.host); c != nil && c != s.c {
			s.c.removeStream(s)
			s.c = c
		}
		s.c.viewMu.Lock()
		s.shown = 0
		s.c.viewMu.Unlock()
		s.c.addStream(s)
		s.lost.Store(false)
		if s.OnLink != nil {
			s.OnLink(true)
		}
		return true
	}
	return false
}

// Write sends what the terminal encoded from keys, paste and the mouse.
func (s *Stream) Write(p []byte) (int, error) {
	if s.replies.daemonAnswered(p) {
		return len(p), nil
	}
	for off := 0; off < len(p); off += session.PaneStreamMaxInput {
		end := min(off+session.PaneStreamMaxInput, len(p))
		if s.lost.Load() {
			return len(p), nil
		}
		if err := s.pane().Input(p[off:end]); err != nil {
			if s.c.host != "" {
				return len(p), nil
			}
			return off, err
		}
	}
	return len(p), nil
}

var debugStreams = os.Getenv("GUIOS_DEBUG_STREAMS") != ""

func debugf(f string, args ...any) {
	if debugStreams {
		fmt.Fprintf(os.Stderr, "guios: "+f+"\n", args...)
	}
}

// ResizePixels asks for the pane at this view's size, as the stream's
// lease. The daemon applies it only while no TUI client shows the session,
// and answers with a resize frame when the pane's size changes.
func (s *Stream) ResizePixels(cols, rows, cellW, cellH int) error {
	debugf("lease %s %s %dx%d", s.c.host, s.window, cols, rows)
	if cols <= 0 || rows <= 0 {
		return nil
	}
	s.leaseMu.Lock()
	defer s.leaseMu.Unlock()
	s.lease = [4]int{cols, rows, cellW, cellH}
	if (s.renew || s.c.host != "") && !s.renewing {
		s.renewing = true
		renewAdd(s)
	}
	return s.sendLease()
}

func (s *Stream) sendLease() error {
	l := s.lease
	ps := s.pane()
	if s.renew {
		return ps.Lease(l[0], l[1])
	}
	return ps.LeaseCell(l[0], l[1], l[2], l[3])
}

var (
	renewMu  sync.Mutex
	renewSet = map[*Stream]struct{}{}
	renewOn  bool
)

func renewAdd(s *Stream) {
	renewMu.Lock()
	defer renewMu.Unlock()
	renewSet[s] = struct{}{}
	if !renewOn {
		renewOn = true
		go renewLoop()
	}
}

func renewLoop() {
	t := time.NewTicker(leaseRenew)
	defer t.Stop()
	for range t.C {
		renewMu.Lock()
		if len(renewSet) == 0 {
			renewOn = false
			renewMu.Unlock()
			return
		}
		list := slices.Collect(maps.Keys(renewSet))
		renewMu.Unlock()
		for _, s := range list {
			drop := false
			select {
			case <-s.closed:
				drop = true
			default:
				if s.lost.Load() {
					continue
				}
				s.leaseMu.Lock()
				err := s.sendLease()
				s.leaseMu.Unlock()
				drop = err != nil && s.c.host == ""
			}
			if drop {
				renewMu.Lock()
				delete(renewSet, s)
				renewMu.Unlock()
			}
		}
	}
}

// CellSize is the size of a cell in pixels, as the view last gave it:
// 0, 0 before it did.
func (s *Stream) CellSize() (w, h int) {
	s.leaseMu.Lock()
	defer s.leaseMu.Unlock()
	return s.lease[2], s.lease[3]
}

// Colors are the colours a view shows a terminal in.
type Colors struct {
	Background, Foreground color.RGBA
	Palette                []color.RGBA
}

// UseColors tells the daemon the colours the view shows, so a program that
// asks the terminal for them (OSC 10, 11 and 4) gets this view's while no
// TUI client shows the session.
func (s *Stream) UseColors(c Colors) error {
	if s.renew {
		return nil
	}
	hex := func(c color.RGBA) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	pal := make([]string, len(c.Palette))
	for i, p := range c.Palette {
		pal[i] = hex(p)
	}
	r := session.ViewerReport{Bg: hex(c.Background), Fg: hex(c.Foreground), Palette: strings.Join(pal, ",")}
	s.leaseMu.Lock()
	s.theme = &r
	s.leaseMu.Unlock()
	return s.pane().Viewer(r)
}

// Clear clears the pane's history, and its screen above the prompt with
// proto.ClearScreen, for every client.
func (s *Stream) Clear(what byte) error {
	_, err := s.c.verb("clear-history", map[string]any{"session": s.session, "window": s.window, "screen": what == proto.ClearScreen})
	return err
}

// Close ends the stream.
func (s *Stream) Close() error {
	var err error
	s.once.Do(func() {
		s.c.removeStream(s)
		close(s.closed)
		err = s.pane().Close()
	})
	return err
}

func (c *Client) addStream(s *Stream) {
	c.viewMu.Lock()
	if c.streams == nil {
		c.streams = map[*Stream]struct{}{}
	}
	c.streams[s] = struct{}{}
	c.viewMu.Unlock()
	c.applyView()
}

func (c *Client) removeStream(s *Stream) {
	c.viewMu.Lock()
	delete(c.streams, s)
	c.viewMu.Unlock()
}

func (c *Client) setView(sid string) {
	c.viewMu.Lock()
	c.viewing = sid
	c.viewMu.Unlock()
	c.applyView()
}

func (c *Client) setFocus(sid, pane string) {
	c.viewMu.Lock()
	if c.focused == nil {
		c.focused = map[string]string{}
	}
	c.focused[sid] = pane
	c.viewMu.Unlock()
	c.applyView()
}

// FocusIn tells the daemon the app's window gained focus while it shows the
// session sid: an A frame on one of the session's streams. Under window_size
// latest that makes the app the session's latest, so the panes take the
// sizes it shows them at rather than an attached TUI client's. A daemon
// that takes no A frame is sent none: it refuses a frame it does not know.
func (c *Client) FocusIn(sid string) {
	c.viewMu.Lock()
	defer c.viewMu.Unlock()
	for s := range c.streams {
		if s.sid == sid && s.activity.Load() {
			_ = s.pane().Activity()
			return
		}
	}
}

func (c *Client) applyView() {
	c.viewMu.Lock()
	defer c.viewMu.Unlock()
	for s := range c.streams {
		var want byte = session.PaneHidden
		if s.sid != "" && s.sid == c.viewing {
			want = session.PaneVisible
			if f := c.focused[s.sid]; f == "" || f == s.window {
				want = session.PaneFocused
			}
		}
		if want != s.shown && !s.renew {
			s.shown = want
			_ = s.pane().Shown(want)
		}
	}
}
