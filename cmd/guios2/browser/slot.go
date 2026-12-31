package browser

import (
	"errors"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// SlotOptions are what the browser panes of a window share.
type SlotOptions struct {
	// Views holds the mounted browser views by pane ID.
	Views map[string]*View
	// Window returns the window the panes are in, nil before it opens.
	Window func() *mygo.Window
	// Settings holds the app settings reader.
	Settings ui.Reader[settings.Settings]
}

// Slot returns the slot function of browser panes, for
// slot.Register(slot.Browser, ...).
func Slot(o SlotOptions) slot.Func {
	return func(p slot.Pane) {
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
				return NewPage(w, rules)
			},
			Tell: func(url, title string) { st.SetPage(id, url, title) },
		})
		if o.Views != nil {
			o.Views[id] = v
			ui.OnCleanup(func() {
				if o.Views[id] == v {
					delete(o.Views, id)
				}
			})
		}
		v.View()
	}
}
