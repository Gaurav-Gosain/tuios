package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/signal"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/app"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const paneViewTMLLookup = 5 * time.Second

type paneViewTMLWindow struct {
	id, surface, session string
	popup                bool
}

func paneViewTMLTarget(o paneViewOptions) (paneViewTMLWindow, bool) {
	if o.host != "" || o.window == "" {
		return paneViewTMLWindow{}, false
	}
	client, err := dialVerb()
	if err != nil {
		return paneViewTMLWindow{}, false
	}
	defer func() { _ = client.Close() }()
	return lookupTMLWindow(o, client.CallWithTimeout)
}

func lookupTMLWindow(o paneViewOptions, call func(string, any, time.Duration) (json.RawMessage, error)) (paneViewTMLWindow, bool) {
	params := map[string]any{"window": o.window}
	if o.session != "" {
		params["session"] = o.session
	}
	raw, err := call("get-window", params, paneViewTMLLookup)
	if err != nil {
		return paneViewTMLWindow{}, false
	}
	var got struct {
		WindowID string `json:"window_id"`
	}
	if jsonx.Unmarshal(raw, &got) != nil || got.WindowID == "" {
		return paneViewTMLWindow{}, false
	}
	delete(params, "window")
	raw, err = call("list-windows", params, paneViewTMLLookup)
	if err != nil {
		return paneViewTMLWindow{}, false
	}
	var list struct {
		Windows []struct {
			WindowID string `json:"window_id"`
			Kind     string `json:"kind"`
			Surface  string `json:"surface"`
			Popup    bool   `json:"popup"`
		} `json:"windows"`
	}
	if jsonx.Unmarshal(raw, &list) != nil {
		return paneViewTMLWindow{}, false
	}
	for _, w := range list.Windows {
		if w.WindowID != got.WindowID {
			continue
		}
		if w.Kind != session.WindowKindTML || w.Surface == "" {
			return paneViewTMLWindow{}, false
		}
		win := paneViewTMLWindow{id: w.WindowID, surface: w.Surface, session: o.session, popup: w.Popup}
		if raw, err := call("session-info", params, paneViewTMLLookup); err == nil {
			var info struct {
				Name string `json:"session_name"`
			}
			if jsonx.Unmarshal(raw, &info) == nil && info.Name != "" {
				win.session = info.Name
			}
		}
		return win, true
	}
	return paneViewTMLWindow{}, false
}

type tmlPaneConn struct {
	session string
	window  string
	viewer  *session.ViewerReport
	mu      sync.Mutex
	client  *session.VerbClient
	nonce   string
	noInput string
}

func (c *tmlPaneConn) dialLocked() error {
	client, err := dialVerb()
	if err != nil {
		return err
	}
	c.client, c.nonce = client, ""
	if c.viewer != nil {
		_, _ = client.CallWithTimeout("report-viewer", map[string]any{"session": c.session, "window": c.window, "viewer": c.viewer}, paneViewTMLLookup)
	}
	if c.noInput != "" {
		return nil
	}
	raw, err := client.CallWithTimeout("attach-presence", map[string]any{"session": c.session}, paneViewTMLLookup)
	switch {
	case verbCode(err, session.ErrVerbForbidden):
		c.noInput = "Input is off: this pane-view runs inside a tuios pane, and only the person outside every pane can act on a surface."
	case err != nil:
		c.noInput = "Input is off: the daemon gave no presence (" + err.Error() + ")."
	default:
		var res struct {
			Nonce string `json:"human_nonce"`
		}
		if jsonx.Unmarshal(raw, &res) != nil || res.Nonce == "" {
			c.noInput = "Input is off: the daemon gave no presence nonce."
		}
		c.nonce = res.Nonce
	}
	return nil
}

func (c *tmlPaneConn) call(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var err error
	for range 2 {
		if c.client == nil {
			if err = c.dialLocked(); err != nil {
				return nil, err
			}
		}
		if _, signed := params["human_nonce"]; signed {
			params["human_nonce"] = c.nonce
		}
		var raw json.RawMessage
		raw, err = c.client.CallWithTimeout(verb, params, timeout)
		if _, refused := errors.AsType[*session.VerbCallError](err); err == nil || refused {
			return raw, err
		}
		_ = c.client.Close()
		c.client = nil
		if verb == "tml-input" && !session.VerbNotSent(err) {
			return nil, err
		}
	}
	return nil, err
}

func (c *tmlPaneConn) currentNonce() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.nonce
}

func (c *tmlPaneConn) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.client != nil {
		_ = c.client.Close()
		c.client = nil
	}
}

func subscribeTMLSurface(sessionName string) (*session.VerbClient, error) {
	client, err := dialVerb()
	if err != nil {
		return nil, err
	}
	params := map[string]any{"types": []string{session.EventTMLSurface, session.EventWindowClosed}}
	if sessionName != "" {
		params["session"] = sessionName
	}
	if _, err := client.CallWithTimeout("subscribe", params, paneViewTMLLookup); err != nil {
		_ = client.Close()
		return nil, err
	}
	return client, nil
}

func followTMLSurface(p *tea.Program, sub *session.VerbClient, win paneViewTMLWindow) {
	for {
		line, err := sub.ReadEventLine(0)
		if err != nil {
			_ = sub.Close()
			if sub, err = resubscribeTMLSurface(win.session); err != nil {
				p.Send(app.TMLPaneLost{Err: errors.New("lost the surface's events: " + err.Error())})
				return
			}
			p.Send(app.TMLPaneReread{})
			continue
		}
		var ev struct {
			Type       string `json:"type"`
			Window     string `json:"window"`
			TMLSurface *struct {
				Surface    string          `json:"surface"`
				Version    uint64          `json:"version"`
				DocVersion uint64          `json:"doc_version"`
				Ops        json.RawMessage `json:"ops"`
				Closed     bool            `json:"closed"`
			} `json:"tml_surface"`
		}
		if jsonx.Unmarshal(line, &ev) != nil {
			continue
		}
		switch {
		case ev.Type == session.EventWindowClosed && ev.Window == win.id:
			p.Send(app.TMLPanePush{Closed: true})
			return
		case ev.Type == session.EventTMLSurface && ev.TMLSurface != nil && ev.TMLSurface.Surface == win.surface:
			s := ev.TMLSurface
			p.Send(app.TMLPanePush{Version: s.Version, DocVersion: s.DocVersion, Ops: s.Ops, Closed: s.Closed})
			if s.Closed {
				return
			}
		}
	}
}

func resubscribeTMLSurface(sessionName string) (*session.VerbClient, error) {
	var err error
	for attempt := range 20 {
		time.Sleep(time.Duration(min(200*(attempt+1), 2000)) * time.Millisecond)
		var sub *session.VerbClient
		if sub, err = subscribeTMLSurface(sessionName); err == nil {
			return sub, nil
		}
		if verbCode(err, session.ErrVerbSessionNotFound) {
			return nil, err
		}
	}
	return nil, err
}

func runTMLPaneView(o paneViewOptions, win paneViewTMLWindow) error {
	v := &paneView{session: win.session, window: win.id, own: o.own, rex: o.rex, rexBin: o.rexBin, out: os.Stdout}
	v.rexView = v.rexViewPath()
	defer v.dropRexView()

	sub, err := subscribeTMLSurface(win.session)
	if err != nil {
		return err
	}
	conn := &tmlPaneConn{session: win.session, window: win.id, viewer: &session.ViewerReport{RexBlock: v.rex.block}}
	defer conn.close()
	conn.mu.Lock()
	err = conn.dialLocked()
	conn.mu.Unlock()
	if err != nil {
		_ = sub.Close()
		return err
	}

	userConfig, settings := loadAndApplyConfig()
	m := app.NewOS(app.OSOptions{Client: app.ClientLocal, UserConfig: userConfig, Settings: settings, SessionName: win.session})
	model := app.NewTMLPaneView(m, app.TMLPaneOptions{
		Surface: win.surface, Session: win.session, Popup: win.popup,
		Call: conn.call, Nonce: conn.currentNonce, NoInput: conn.noInput,
	})
	p := tea.NewProgram(model, app.ProgramOptions()...)

	var leaveMu sync.Mutex
	leaveCode, leaveClosed := 0, false
	leave := func(closed bool, code int) {
		if !v.leaving.CompareAndSwap(false, true) {
			return
		}
		leaveMu.Lock()
		leaveCode, leaveClosed = code, closed
		leaveMu.Unlock()
		p.Quit()
	}
	v.sigs = make(chan os.Signal, 4)
	signal.Notify(v.sigs, paneViewSignals...)
	defer signal.Stop(v.sigs)
	go func() {
		for sig := range v.sigs {
			if isDetachSignal(sig) {
				v.detached.Store(true)
				continue
			}
			if v.ending.Load() {
				continue
			}
			closed := isHangupSignal(sig) && v.blockClosedOnPurpose()
			if isHangupSignal(sig) && !closed && !v.detached.Load() {
				v.keepPane.Store(true)
			}
			leave(closed, 128+signalNumber(sig))
		}
	}()

	v.reportResume()
	v.watchRexClose(func() { leave(true, 0) })
	go followTMLSurface(p, sub, win)

	_, runErr := p.Run()
	if v.leaving.Load() {
		leaveMu.Lock()
		code, closed := leaveCode, leaveClosed
		leaveMu.Unlock()
		if closed {
			if c := v.clearResume(); c != "" {
				v.writeOut([]byte(c))
			}
			v.closePane()
		}
		if code == 0 {
			return nil
		}
		return &statusError{code: code}
	}
	if runErr != nil {
		return runErr
	}
	if model.Closed() {
		if v.own {
			v.ending.Store(true)
		}
		if c := v.clearResume(); c != "" {
			v.writeOut([]byte(c))
		}
		if v.own {
			v.closeRexBlock()
		}
		return paneViewExit("closed")
	}
	return model.Err()
}
