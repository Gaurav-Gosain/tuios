package browser

import (
	"context"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
)

// Page is the web page a browser pane shows. *mygo.WebView gives one
// through Native; tests give a fake.
type Page interface {
	// View is what ui.WebView shows, nil where there is none.
	View() ui.NativeWebView
	Load(url string) error
	Back()
	Forward()
	Reload()
	Stop()
	// Nav tells whether the page can go back and forward and whether it
	// loads.
	Nav() (back, forward, loading bool)
	URL() string
	Focus()
	Destroy()
	SetRules(rules []*mygo.ContentRules)
	Eval(ctx context.Context, code string) (any, error)
	Find(text string, next, backward bool) (mygo.FindResult, error)
	StopFind()
	// Listen has the page call the functions of ev, on any goroutine.
	Listen(ev Events)
}

// Events are what a page tells its view.
type Events struct {
	Navigated func(url string)
	Title     func(title string)
	Loaded    func()
	Failed    func(code int, why string)
	Gone      func()
}

// Native returns the Page of a web view.
func Native(v *mygo.WebView) Page { return native{v} }

type native struct{ v *mygo.WebView }

func (n native) View() ui.NativeWebView { return n.v }

func (n native) Load(url string) error { return n.v.Page().LoadURL(url) }

func (n native) Back() { n.v.Page().GoBack() }

func (n native) Forward() { n.v.Page().GoForward() }

func (n native) Reload() { n.v.Page().Reload() }

func (n native) Stop() { n.v.Page().Stop() }

func (n native) Nav() (bool, bool, bool) {
	if n.v.IsDestroyed() {
		return false, false, false
	}
	p := n.v.Page()
	return p.CanGoBack(), p.CanGoForward(), p.IsLoading()
}

func (n native) URL() string { return n.v.Page().URL() }

func (n native) Focus() { n.v.Focus() }

func (n native) Destroy() { n.v.Destroy() }

func (n native) SetRules(rules []*mygo.ContentRules) {
	if !n.v.IsDestroyed() {
		n.v.Page().SetContentRules(rules...)
	}
}

func (n native) Eval(ctx context.Context, code string) (any, error) {
	return n.v.Page().EvalContext(ctx, code)
}

func (n native) Find(text string, next, backward bool) (mygo.FindResult, error) {
	return n.v.Page().FindInPage(text, mygo.FindOptions{FindNext: next, Backward: backward})
}

func (n native) StopFind() { n.v.Page().StopFindInPage() }

func (n native) Listen(ev Events) {
	p := n.v.Page()
	p.OnDidNavigate(ev.Navigated)
	p.OnPageTitleUpdated(func(t *mygo.TitleEvent) { ev.Title(t.Title) })
	p.OnDidFinishLoad(ev.Loaded)
	p.OnDidFailLoad(func(err *mygo.LoadError) { ev.Failed(err.Code, err.Description) })
	p.OnRenderProcessGone(func(string) { ev.Gone() })
}
