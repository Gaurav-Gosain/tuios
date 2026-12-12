package browser

import (
	"errors"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// SlotOptions are what the browser panes of a window share.
type SlotOptions struct {
	// Window returns the window the panes are in, nil before it opens.
	Window func() *mygo.Window
	// Settings turn ad blocking on and pick its lists.
	Settings ui.Reader[settings.Settings]
}

// Slot returns the slot function of browser panes, for
// slot.Register(slot.Browser, ...).
func Slot(o SlotOptions) slot.Func {
	icons, ads := NewIcons(""), NewAds("")
	return func(p slot.Pane) {
		if o.Settings != nil {
			ui.Watch(func() string {
				st := o.Settings.Get()
				return strconv.FormatBool(st.BlockAds) + "\n" + strings.Join(st.AdLists, "\n")
			}, func(_, _ string) {
				st := o.Settings.Peek()
				ads.Set(st.BlockAds, st.AdLists)
			})
		}
		data, id, st := p.Data.Peek(), p.ID, p.Store
		v := New(Options{
			URL:   data.URL,
			Title: data.Title,
			New: func(rules []*mygo.ContentRules) (Page, error) {
				var w *mygo.Window
				if o.Window != nil {
					w = o.Window()
				}
				if w == nil {
					return nil, errors.New("the window is not open")
				}
				wv, err := w.NewWebView(mygo.WebViewOptions{Page: mygo.PageOptions{DevTools: mygo.DevToolsEnabled, UserAgentSuffix: userAgent(), ContentRules: rules}})
				if err != nil {
					return nil, err
				}
				return Native(wv), nil
			},
			Tell:  func(url, title string) { st.SetPage(id, url, title) },
			Icons: icons,
			Ads:   ads,
		})
		v.View()
	}
}
