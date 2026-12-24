package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/webpreview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	portsFor = 3 * time.Second
	pickTime = 5 * time.Second
)

type previews struct {
	remote func(machine string) (*dc.Remote, error)
	dir    string
	win    func() *mygo.Window
	redraw func()
	asks   func(machine string) (done func(request string))

	mu    sync.Mutex
	key   []byte
	ports map[string]listed
}

type listed struct {
	at   time.Time
	open map[int]bool
}

func newPreviews(b *backend, dir string, win func() *mygo.Window, redraw func()) *previews {
	return &previews{dir: dir, win: win, redraw: redraw, ports: map[string]listed{}, remote: func(machine string) (*dc.Remote, error) {
		r, _, err := b.remote(machine)
		return r, err
	}}
}

func (p *previews) hooks(h *phone.Hooks) {
	h.AskWeb, h.OpenPage, h.AskAccess = p.ask, p.open, p.askAccess
}

func (p *previews) askAccess(machine, access string) (string, error) {
	r, err := p.remote(machine)
	if err != nil {
		return "", err
	}
	var out struct {
		Status  string `json:"status"`
		Request string `json:"request_id"`
	}
	if p.asks != nil {
		done := p.asks(machine)
		defer func() { done(out.Request) }()
	}
	err = r.CallHuman("request-access", map[string]any{"access": access}, &out)
	return out.Status, err
}

func (p *previews) dial(machine string, port int) func(ctx context.Context) (net.Conn, error) {
	return func(ctx context.Context) (net.Conn, error) {
		r, err := p.remote(machine)
		if err != nil {
			return nil, err
		}
		if err := p.listed(r, machine, port); err != nil {
			return nil, err
		}
		return r.DialPort(ctx, port)
	}
}

func (p *previews) listed(r *dc.Remote, machine string, port int) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	l := p.ports[machine]
	if !l.open[port] || time.Since(l.at) > portsFor {
		var out struct {
			Ports []struct {
				Port int `json:"port"`
			} `json:"ports"`
		}
		if err := r.Call("list-ports", nil, &out); err != nil {
			return err
		}
		l = listed{at: time.Now(), open: map[int]bool{}}
		for _, w := range out.Ports {
			l.open[w.Port] = true
		}
		p.ports[machine] = l
	}
	if !l.open[port] {
		return &dc.VerbCallError{Code: "port_closed", Message: fmt.Sprintf("No program in a pane listens on port %d.", port)}
	}
	return nil
}

func (p *previews) ask(machine string, port int) (phone.WebAnswer, error) {
	web, title, err := webpreview.Ask(context.Background(), port, p.dial(machine, port))
	return phone.WebAnswer{Web: web, Title: title}, err
}

func (p *previews) secret(machine string, port int) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.key == nil {
		path := filepath.Join(p.dir, "preview.key")
		key, err := os.ReadFile(path)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		if len(key) != sha256.Size {
			key = make([]byte, sha256.Size)
			_, _ = rand.Read(key)
			if err := os.WriteFile(path, key, 0o600); err != nil {
				return nil, err
			}
		}
		p.key = key
	}
	h := hmac.New(sha256.New, p.key)
	_, _ = fmt.Fprintf(h, "%q %d", machine, port)
	return h.Sum(nil), nil
}

func (p *previews) open(machine string, port int) (phone.PreviewPage, error) {
	key, err := p.secret(machine, port)
	if err != nil {
		return nil, err
	}
	w := &webPage{redraw: p.redraw, st: phone.PageState{Path: "/", Loading: true}}
	if w.g, err = webpreview.Start(webpreview.Options{Port: port, Key: key, Dial: p.dial(machine, port), Wanted: w.wanted, Answered: w.answered}); err != nil {
		return nil, err
	}
	w.v, err = p.win().NewWebView(mygo.WebViewOptions{URL: w.g.Open("/"), Page: mygo.PageOptions{Untrusted: true, OnlyOrigins: []string{w.g.Origin()}, OriginProxy: w.g.Proxy()}})
	if err != nil {
		w.g.Close()
		return nil, err
	}
	w.watch()
	return w, nil
}

type webPage struct {
	g      *webpreview.Gateway
	v      *mygo.WebView
	redraw func()

	mu     sync.Mutex
	st     phone.PageState
	shown  bool
	closed bool
	file   *mygo.FileRequest
}

func (w *webPage) wanted() {
	w.mu.Lock()
	closed := w.closed
	w.mu.Unlock()
	if !closed {
		w.redraw()
	}
}

func (w *webPage) wantsFile(r *mygo.FileRequest) {
	w.mu.Lock()
	was := w.file
	w.file = r
	w.mu.Unlock()
	if was != nil {
		was.Cancel()
	}
	w.set(func(st *phone.PageState) { st.WantsFile = r != nil })
}

func (w *webPage) set(fn func(st *phone.PageState)) {
	w.mu.Lock()
	was := w.st
	fn(&w.st)
	changed := w.st != was && !w.closed
	w.mu.Unlock()
	if changed {
		w.redraw()
	}
}

func (w *webPage) answered(err error) {
	w.set(func(st *phone.PageState) {
		st.Stopped, st.Err = false, nil
		switch dc.VerbErrCode(err) {
		case "port_closed", "port_unreachable":
			st.Stopped = true
		default:
			st.Err = err
		}
	})
}

func (w *webPage) watch() {
	page := w.v.Page()
	page.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if to, away := w.decide(e.URL); to != "" || away != "" {
			e.PreventDefault()
			w.follow(to, away)
		}
	})
	page.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		to, away := w.decide(r.URL)
		if path, ok := w.g.Path(r.URL); ok {
			to = w.g.Origin() + path
		}
		if r.UserInitiated {
			w.follow(to, away)
		}
		return nil
	})
	page.SetFileRequestHandler(w.wantsFile)
	page.OnDidNavigate(func(address string) {
		w.wantsFile(nil)
		if path, ok := w.g.Path(address); ok {
			w.mu.Lock()
			w.shown = true
			w.mu.Unlock()
			w.set(func(st *phone.PageState) { st.Path, st.Title, st.Away, st.Loading = path, "", "", true })
		}
	})
	page.OnPageTitleUpdated(func(e *mygo.TitleEvent) {
		w.set(func(st *phone.PageState) { st.Title = e.Title })
	})
	page.OnDidFinishLoad(func() { w.set(func(st *phone.PageState) { st.Loading = false }) })
	page.OnDidFailLoad(func(err *mygo.LoadError) {
		w.set(func(st *phone.PageState) {
			st.Loading = false
			if !st.Stopped && st.Err == nil {
				st.Err = errors.New("the web view reports: " + err.Description)
			}
		})
	})
	page.OnRenderProcessGone(func(string) {
		w.set(func(st *phone.PageState) {
			st.Loading, st.Err = false, errors.New("the page used too much memory or crashed")
		})
	})
}

func (w *webPage) decide(address string) (to, away string) {
	if _, ok := w.g.Path(address); ok {
		return "", ""
	}
	if path, ok := w.g.ServerPath(address); ok {
		return w.g.Origin() + path, ""
	}
	u, err := url.Parse(address)
	switch {
	case err != nil:
		return "", "another site"
	case (u.Scheme == "http" || u.Scheme == "https") && u.Host != "":
		return "", u.Host
	case u.Scheme != "":
		return "", "a link of the kind " + strings.ToLower(u.Scheme) + ":"
	}
	return "", "another site"
}

func (w *webPage) follow(to, away string) {
	if to != "" {
		go func() { _ = w.v.Page().LoadURL(to) }()
		return
	}
	if away != "" {
		w.set(func(st *phone.PageState) { st.Away = away })
	}
}

func (w *webPage) View(c *ui.Context) ui.Element { return ui.WebView(c, w.v) }

func (w *webPage) State() phone.PageState {
	w.mu.Lock()
	st := w.st
	w.mu.Unlock()
	st.CanBack = w.v.Page().CanGoBack()
	if path, ok := w.g.Path(w.v.Page().URL()); ok {
		st.Path = path
	}
	return st
}

func (w *webPage) Reload() {
	w.mu.Lock()
	shown, path := w.shown, w.st.Path
	w.mu.Unlock()
	w.set(func(st *phone.PageState) { st.Loading, st.Away, st.Stopped, st.Err = true, "", false, nil })
	if shown {
		w.v.Page().Reload()
		return
	}
	_ = w.v.Page().LoadURL(w.g.Open(path))
}

func (w *webPage) Back() { w.v.Page().GoBack() }

func (w *webPage) Pick(x, y float64, found func(phone.PageElement, bool)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), pickTime)
		defer cancel()
		got, err := w.v.Page().EvalContext(ctx, webpreview.PickCode(x, y))
		el, ok := pickedElement(got)
		found(el, ok && err == nil)
	}()
}

func (w *webPage) Sites() []phone.PageSite {
	var out []phone.PageSite
	for _, s := range w.g.Sites() {
		out = append(out, phone.PageSite(s))
	}
	return out
}

func (w *webPage) Allow(host string) {
	w.g.Allow(host)
	w.Reload()
}

func (w *webPage) AnswerFile(open bool) {
	w.mu.Lock()
	r := w.file
	w.file = nil
	w.mu.Unlock()
	w.set(func(st *phone.PageState) { st.WantsFile = false })
	switch {
	case r == nil:
	case open:
		r.Open()
	default:
		r.Cancel()
	}
}

func pickedElement(got any) (phone.PageElement, bool) {
	var el phone.PageElement
	if m, ok := got.(map[string]any); !ok || len(m) == 0 {
		return el, false
	}
	data, err := json.Marshal(got)
	if err != nil || json.Unmarshal(data, &el) != nil {
		return phone.PageElement{}, false
	}
	return el, true
}

func (w *webPage) Close() {
	w.mu.Lock()
	w.closed = true
	w.mu.Unlock()
	w.v.Destroy()
	w.g.Close()
}
