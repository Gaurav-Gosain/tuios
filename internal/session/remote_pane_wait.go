package session

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

const remotePaneLinkWaiting = "waiting"

const (
	remoteWaitMin = time.Second
	remoteWaitMax = 30 * time.Second
)

type remoteWait struct {
	windowID string
	spec     hostedPaneSpec
	ready    chan struct{}
	wake     chan struct{}
	notes    chan []byte
	session  *Session
}

var errPaneWaiting = errors.New("the window waits for the link to its machine")

type noLinks struct{}

func (noLinks) OpenConnection(context.Context, string) (io.ReadWriteCloser, error) {
	return nil, federation.ErrUnknownHost
}

func (noLinks) Call(context.Context, string, string, any) (json.RawMessage, error) {
	return nil, federation.ErrUnknownHost
}

func (s *Session) hostedSpec(windowID string, width, height int, cwd string, command []string) hostedPaneSpec {
	spec := hostedPaneSpec{
		Width:      width,
		Height:     height,
		Cwd:        cwd,
		Command:    command,
		Session:    s.Name(),
		Resumable:  true,
		KittyMedia: true,
	}
	if s.onRemotePane != nil {
		spec.Window = windowID
	}
	if s.config != nil {
		spec.Term, spec.ColorTerm = s.config.Term, s.config.ColorTerm
	}
	return spec
}

func (s *Session) waitingRemotePaneFor(windowID, host string, width, height int, cwd string) *remotePane {
	fed := s.fed
	if fed == nil {
		fed = noLinks{}
	}
	p := &remotePane{
		host: host, fed: fed, done: make(chan struct{}),
		width: width, height: height, cwd: cwd,
		link: remotePaneLinkWaiting,
		wait: &remoteWait{
			windowID: windowID,
			spec:     s.hostedSpec(windowID, width, height, cwd, nil),
			ready:    make(chan struct{}),
			wake:     make(chan struct{}, 1),
			notes:    make(chan []byte, 8),
			session:  s,
		},
	}
	p.kitty = &kittyLinkNear{fetch: func(id string) (io.ReadCloser, int64, error) {
		p.mu.Lock()
		token := p.kittyToken
		p.mu.Unlock()
		if token == "" {
			return nil, 0, errPaneWaiting
		}
		return p.fetchKittyMedium(token, id)
	}}
	p.onCwdChange = s.PublishLiveFacts
	p.onLinkChange = s.PublishLiveFacts
	go p.dialWhenUp()
	return p
}

func (p *remotePane) waiting() bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.wait != nil && p.br == nil
}

func (p *remotePane) wakeWait() {
	if p.wait == nil {
		return
	}
	select {
	case p.wait.wake <- struct{}{}:
	default:
	}
}

func (p *remotePane) note(text string) {
	select {
	case p.wait.notes <- []byte("\x1b[2m" + text + "\x1b[22m\r\n"):
	default:
	}
}

func (p *remotePane) readWaiting(b []byte) (int, error) {
	select {
	case text := <-p.wait.notes:
		return copy(b, text), nil
	case <-p.wait.ready:
		select {
		case text := <-p.wait.notes:
			return copy(b, text), nil
		default:
			return 0, nil
		}
	case <-p.done:
		return 0, io.ErrClosedPipe
	}
}

func (p *remotePane) dialWhenUp() {
	w := p.wait
	p.note("This window ran on " + p.host + ". It opens a shell there again when the link to " + p.host + " is up.")
	LogBasic("Restored window %s waits for the link to %s", shortID(w.windowID), p.host)
	delay := remoteWaitMin
	last := ""
	for attempt := 0; ; attempt++ {
		p.mu.Lock()
		w.spec.Width, w.spec.Height = p.width, p.height
		spec := w.spec
		fed := p.fed
		p.mu.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), remotePaneOpenBudget)
		opened, err := openRemotePane(ctx, fed, p.host, spec)
		cancel()
		if err == nil {
			if p.adopt(opened, "The link to "+p.host+" is up. This is a new shell on "+p.host+".") {
				LogBasic("Restored window %s is open on %s again", shortID(w.windowID), p.host)
				w.session.remotePaneUp(w.windowID, p)
			}
			return
		}
		if errors.Is(err, federation.ErrUnknownHost) {
			p.waitEnded(p.host + " is not in the [hosts] table of the config")
			p.note(p.host + " is not in the [hosts] table of the config. Add it there and open a new window, or close this window.")
			return
		}
		if why := err.Error(); attempt > 0 && why != last {
			last = why
			p.note("Still waiting for " + p.host + ": " + why)
		}
		select {
		case <-p.done:
			return
		case <-w.wake:
			delay = remoteWaitMin
		case <-time.After(delay):
			delay = min(delay*2, remoteWaitMax)
		}
	}
}

func (p *remotePane) waitEnded(why string) {
	p.mu.Lock()
	p.ended = why
	p.mu.Unlock()
	LogBasic("Restored window on %s cannot open: %s", p.host, why)
	p.setLink(remotePaneLinkEnded, time.Time{})
}

func (p *remotePane) adopt(opened *remotePane, text string) bool {
	p.mu.Lock()
	if p.closed {
		p.mu.Unlock()
		_ = opened.stream.Close()
		return false
	}
	p.id, p.stream, p.br = opened.id, opened.stream, opened.br
	p.callsToken, p.pixels = opened.callsToken, opened.pixels
	p.resumeToken, p.grace = opened.resumeToken, opened.grace
	p.kittyToken = opened.kittyToken
	p.link = ""
	if p.width != opened.width || p.height != opened.height {
		p.queueSizeLocked(paneOut{width: p.width, height: p.height, xpixel: p.xpixel, ypixel: p.ypixel})
	}
	p.note(text)
	close(p.wait.ready)
	notify := p.onLinkChange
	p.mu.Unlock()
	if notify != nil {
		notify()
	}
	return true
}

func (s *Session) remotePaneUp(windowID string, p *remotePane) {
	s.ptysMu.RLock()
	hook := s.onRemotePane
	s.ptysMu.RUnlock()
	if hook != nil {
		hook(windowID, p)
	}
}

// WakeWaitingPanes tells each restored window that waits for host to try now,
// and each pane on host that lost its link to attach again now.
// The daemon calls it when the link to host comes up.
func (s *Session) WakeWaitingPanes(host string) {
	s.ptysMu.RLock()
	defer s.ptysMu.RUnlock()
	for _, pty := range s.ptys {
		rp, ok := pty.pty.(*remotePane)
		if !ok || rp.host != host {
			continue
		}
		rp.noteLinkUp()
		if rp.waiting() {
			rp.wakeWait()
		}
	}
}

func (s *Session) restoreRemotePTY(windowID, host string, width, height int, cwd string, workspace int, onExit func(ptyID string)) (*PTY, error) {
	return s.createPTY(width, height, ptySpawn{windowID: windowID, host: host, cwd: cwd, waitHost: true, onExit: onExit, workspace: workspace})
}
