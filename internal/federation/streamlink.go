package federation

import (
	"context"
	"errors"
	"io"
	"sync"
	"time"
)

// StreamLink is an open link that opens each of its streams on its own
// carrier, as a TRP connection does, in place of a mux over one pipe.
type StreamLink interface {
	// OpenStream opens one stream to the daemon of the host.
	OpenStream(ctx context.Context, info StreamOpen) (io.ReadWriteCloser, error)
	// Done is closed when the link has ended for good.
	Done() <-chan struct{}
	// Err says why the link ended.
	Err() error
	Close() error
}

// StreamDialer opens the StreamLink of one host.
type StreamDialer func(ctx context.Context, h Host) (StreamLink, error)

const streamOpenWait = 10 * time.Second

const x11OverTRP = "Off. X11 forwarding needs an ssh link. This host links over TRP."

type streamLinks struct {
	StreamLink
	self string
}

func (s streamLinks) openStream(_ time.Duration, info StreamOpen) (io.ReadWriteCloser, error) {
	ctx, cancel := context.WithTimeout(context.Background(), streamOpenWait)
	defer cancel()
	if info.From == "" {
		info.From = s.self
	}
	return s.OpenStream(ctx, info)
}

func (s streamLinks) alive(time.Duration) bool {
	select {
	case <-s.Done():
		return false
	default:
		return true
	}
}

func streamActivity(m linkStreams) uint64 {
	if s, ok := m.(streamLinks); ok {
		if a, ok := s.StreamLink.(interface{ LinkActivity() uint64 }); ok {
			return a.LinkActivity()
		}
	}
	return 0
}

func (streamLinks) readSince(int64) bool { return false }

func (streamLinks) quietCheckIn(time.Duration) time.Duration { return 0 }

func (l *link) attemptStreams(ctx context.Context) bool {
	h := l.host
	l.mu.Lock()
	l.lastTry = l.opts.now()
	l.lossNote = ""
	l.command = ""
	l.mu.Unlock()
	if l.opts.DialStreams == nil {
		l.set(StatusUnreachable, "This build of tuios cannot reach a host over TRP.", "")
		return false
	}
	holdDialForTest()
	dialCtx, cancel := context.WithTimeout(ctx, h.connectTimeout())
	defer cancel()
	sl, err := l.opts.DialStreams(dialCtx, h)
	if err != nil {
		if refusal, ok := errors.AsType[*LinkRefusal](err); ok {
			l.setFailure(StatusUnreachable, refusal.Error(), "", "", refusal)
		} else {
			l.set(StatusUnreachable, "The host did not answer over TRP.", trimDetail(err.Error()))
		}
		return false
	}
	closed := make(chan struct{})
	var once sync.Once
	closeAll := func() { once.Do(func() { _ = sl.Close(); close(closed) }) }
	defer closeAll()
	return l.serve(ctx, streamLinks{sl, l.opts.Self}, x11OverTRP, closed, closeAll, func() string { return "" }, func(err error) (string, string) {
		if err != nil {
			return "The TRP connection to the host ended. tuios is connecting again.", trimDetail(err.Error())
		}
		return "The link to the host closed. tuios is connecting again.", ""
	})
}
