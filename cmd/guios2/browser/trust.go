package browser

import (
	"net/url"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2"
)

// NewPage makes the web view of a browser pane in w. The pane shows other
// people's pages, so the page is untrusted: it gets no permission, calls no
// Go method and downloads nothing. It goes to web pages only, never to a
// local file, and it has no script access to the clipboard.
func NewPage(w *mygo.Window, rules []*mygo.ContentRules) (Page, error) {
	wv, err := w.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{
		DevTools:        mygo.DevToolsEnabled,
		UserAgentSuffix: userAgent(),
		ContentRules:    rules,
		Untrusted:       true,
	}})
	if err != nil {
		return nil, err
	}
	p := wv.Page()
	p.OnWillNavigate(func(e *mygo.NavigateEvent) {
		if !webURL(e.URL) {
			e.PreventDefault()
		}
	})
	p.SetWindowOpenHandler(func(r mygo.WindowOpenRequest) *mygo.WindowOptions {
		if httpURL(r.URL) {
			go func() { _ = mygo.Shell.OpenExternal(r.URL) }()
		}
		return nil
	})
	lockWebView(p.NativeHandle())
	return Native(wv), nil
}

func webURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "about", "blob", "data":
		return true
	}
	return false
}

func httpURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	s := strings.ToLower(u.Scheme)
	return s == "http" || s == "https"
}
