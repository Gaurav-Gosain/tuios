package federation

import (
	"bufio"
	"errors"
	"io"
	"net"
)

// ServeProxyFor is the remote end of a link: what `tuios stdio-proxy` runs.
//
// It writes the preamble, then reads frames from in and writes frames to out.
// Every stream the hub opens gets its own connection to the local daemon
// socket, and bytes are copied both ways until either side ends.
//
// It never starts a daemon, because starting a daemon restores that machine's
// saved sessions: a side effect on remote state that nobody on that machine
// asked for. A host with no daemon running reports
// itself that way instead, which is a true and useful answer.
//
// It returns when in ends, which is what happens when the hub closes the link
// or ssh drops.
//
// dial is told what the hub said about each stream when it opened it. tuios
// stdio-proxy uses it to dial the link-human socket for a stream the hub
// vouched for. See StreamOpen.
func ServeProxyFor(in io.Reader, out io.Writer, dial func(StreamOpen) (net.Conn, error)) error {
	return ServeProxy(in, out, ProxyConfig{Dial: dial})
}

// ProxyConfig is what the remote end of a link does with each stream.
type ProxyConfig struct {
	// Dial connects a stream to the local daemon. See ServeProxyFor.
	Dial func(StreamOpen) (net.Conn, error)
	// X11, when set, answers the hub's X11 offer stream. openBack opens one
	// stream toward the hub for an X client connection. When it is nil the
	// proxy does not say it forwards X11, and an offer stream is closed.
	X11 func(offer *Stream, from StreamOpen, openBack func() (io.ReadWriteCloser, error))
}

// ServeProxy is ServeProxyFor with the options of cfg.
func ServeProxy(in io.Reader, out io.Writer, cfg ProxyConfig) error {
	head := LinkPreamble + "\n"
	if cfg.X11 != nil {
		head = linkCapPrefix + linkCapX11 + "\n" + head
	}
	if _, err := io.WriteString(out, head); err != nil {
		return err
	}
	if f, ok := out.(interface{ Sync() error }); ok {
		_ = f.Sync()
	}

	pipe := &rwc{r: in, w: out}
	m := newMux(pipe, nil, answererFirstID)
	openBack := func() (io.ReadWriteCloser, error) {
		return m.open(connectionStallLimit, StreamOpen{X11: true, Window: true})
	}
	m.accept = func(s *Stream) {
		switch {
		case s.open.X11:
			_ = s.Close()
		case s.open.X11Offer:
			if cfg.X11 == nil {
				_ = s.Close()
				return
			}
			cfg.X11(s, s.open, openBack)
		default:
			serveStream(s, cfg.Dial)
		}
	}

	err := m.run()
	m.stop(err)
	m.wg.Wait()
	if errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return nil
	}
	return err
}

// PurposeCloser is a daemon connection that can tell the daemon its stream was
// closed on purpose by the far side, before the connection ends.
type PurposeCloser interface {
	NoteClosedOnPurpose()
}

func serveStream(s *Stream, dial func(StreamOpen) (net.Conn, error)) {
	defer func() { _ = s.Close() }()

	conn, err := dial(s.open)
	if err != nil {
		return
	}
	defer func() { _ = conn.Close() }()

	if s.open.HalfClose {
		serveHalfClose(s, conn)
		return
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = io.Copy(conn, s)
		if s.ClosedByPeer() {
			if n, ok := conn.(PurposeCloser); ok {
				n.NoteClosedOnPurpose()
			}
		}
		if cw, ok := conn.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
	}()
	_, _ = io.Copy(s, conn)

	_ = s.Close()
	<-done
}

func serveHalfClose(s *Stream, conn net.Conn) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, err := io.Copy(conn, s)
		if err == nil && s.PeerWriteClosed() {
			if cw, ok := conn.(interface{ CloseWrite() error }); ok {
				_ = cw.CloseWrite()
				return
			}
		}
		_ = conn.Close()
	}()
	_, err := io.Copy(s, conn)
	if err == nil {
		_ = s.CloseWrite()
	} else {
		_ = s.Close()
	}
	<-done
	_ = s.Close()
}

type rwc struct {
	r io.Reader
	w io.Writer
}

func (p *rwc) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *rwc) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *rwc) Close() error                { return nil }

func readPreamble(br *bufio.Reader) (preambleNote, error) {
	var note preambleNote
	read := 0
	var line []byte
	for {
		chunk, err := br.ReadSlice('\n')
		read += len(chunk)
		if len(line)+len(chunk) <= preambleScanLimit {
			line = append(line, chunk...)
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			if read > preambleScanLimit {
				note.noteLine(trimCR(string(line)))
				return note, ErrNoPreamble
			}
			continue
		}
		text := trimCR(string(line))
		line = line[:0]
		if text == LinkPreamble {
			return note, nil
		}
		note.noteLine(text)
		if err != nil || read > preambleScanLimit {
			return note, ErrNoPreamble
		}
	}
}

// ErrNoPreamble reports a link whose remote end never identified itself. The
// usual causes are tuios missing on the remote machine and an ssh command that
// reached a shell instead of the proxy.
var ErrNoPreamble = errors.New("federation: the remote end did not answer as a tuios link")

func trimCR(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r') {
		s = s[:len(s)-1]
	}
	return s
}
