package federation

import (
	"bufio"
	"context"
	"os"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/x11fwd"
)

func (l *link) acceptFromHost(s *Stream) {
	if !s.open.X11 {
		_ = s.Close()
		return
	}
	l.mu.Lock()
	hub := l.x11
	l.mu.Unlock()
	if hub == nil {
		l.x11Stray.Do(func() {
			l.logf("host %s: refused an X11 connection, because X11 forwarding is off for this host. Later refusals are not logged.", l.host.Name)
		})
		_ = s.Close()
		return
	}
	hub.Serve(s)
}

func (l *link) setX11(hub *x11fwd.Hub, state string) {
	l.mu.Lock()
	l.x11, l.x11State = hub, state
	l.mu.Unlock()
}

func (l *link) x11Display() (string, string) {
	if l.host.X11Display != "" {
		return l.host.X11Display, os.Getenv("XAUTHORITY")
	}
	if l.opts.X11Display != nil {
		return l.opts.X11Display()
	}
	return os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY")
}

func (l *link) offerX11(ctx context.Context, m linkStreams, off string) {
	if off != "" {
		l.setX11(nil, off)
		return
	}
	display, xauth := l.x11Display()
	hub, err := x11fwd.NewHub(display, xauth, l.host.ForwardX11Trusted)
	if err != nil {
		l.setX11(nil, "Off. "+err.Error())
		l.logf("host %s: X11 forwarding is off: %v", l.host.Name, err)
		return
	}
	hub.Logf = func(format string, args ...any) {
		l.logf("host %s: "+format, append([]any{l.host.Name}, args...)...)
	}
	s, err := m.openStream(l.opts.connStallLimit, StreamOpen{X11Offer: true})
	if err != nil {
		l.setX11(nil, "Off. The link could not carry the X11 offer.")
		return
	}
	l.setX11(hub, "Waiting for the host to open a display.")
	if err := x11fwd.WriteOffer(s, hub.Offer()); err != nil {
		_ = s.Close()
		l.setX11(nil, "Off. The link could not carry the X11 offer.")
		return
	}
	type result struct {
		a   x11fwd.Answer
		err error
	}
	got := make(chan result, 1)
	go func() {
		a, err := x11fwd.ReadAnswer(bufio.NewReaderSize(s, 256))
		got <- result{a, err}
	}()
	wait := l.opts.CallTimeout
	if wait <= 0 {
		wait = 10 * time.Second
	}
	timer := time.NewTimer(wait)
	defer timer.Stop()
	var r result
	select {
	case r = <-got:
	case <-timer.C:
		_ = s.Close()
		l.setX11(nil, "Off. The host did not answer the X11 offer in time.")
		return
	case <-ctx.Done():
		_ = s.Close()
		l.setX11(nil, "")
		return
	}
	switch {
	case r.err != nil:
		_ = s.Close()
		l.setX11(nil, "Off. The host did not answer the X11 offer.")
	case r.a.Error != "":
		_ = s.Close()
		l.setX11(nil, "Off. The host refused: "+trimDetail(r.a.Error))
		l.logf("host %s: X11 forwarding refused by the host: %s", l.host.Name, trimDetail(r.a.Error))
	default:
		mode := "untrusted"
		if hub.Trusted() {
			mode = "trusted"
		}
		l.setX11(hub, "On ("+mode+"). Panes there use DISPLAY="+trimDetail(r.a.Display)+".")
		l.logf("host %s: X11 forwarding is on, %s, to %s", l.host.Name, mode, hub.Display())
	}
}
