package main

import (
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// previewShots are the web servers of a machine and the page of one.
func previewShots() []shot {
	var web *phonetest.Web
	hooks := func(h *phone.Hooks) {
		reach := func() phone.Hooks {
			var to phone.Hooks
			web.Hooks(&to)
			return to
		}
		h.AskWeb = func(m string, port int) (phone.WebAnswer, error) { return reach().AskWeb(m, port) }
		h.OpenPage = func(m string, port int) (phone.PreviewPage, error) { return reach().OpenPage(m, port) }
		h.AskAccess = func(m, access string) (string, error) { return reach().AskAccess(m, access) }
		h.Dictate = func() (string, error) { return "", nil }
	}
	with := func(change func(in *phonetest.WebState)) func(a *phone.App, b *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			web = b.AddWeb()
			if change != nil {
				web.Set(change)
			}
			a.OpenPreview("devbox", "api", "w6")
		}
	}
	steps := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			settle(tt)
			for _, name := range names {
				click(name)(tt)
				settle(tt)
			}
			settle(tt)
		}
	}
	const shop = "Harbor Coffee, Port 5173, vite"
	pick := func(tt *ui.Tester) {
		steps(shop, "Comment on the page")(tt)
		if i, ok := tt.AccessNamed("Tap the part that you mean"); ok {
			tt.ClickAt(ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H*0.55})
		}
		settle(tt)
	}
	refused := func(says string) func(in *phonetest.WebState) {
		return func(in *phonetest.WebState) {
			in.Says = says
			in.Refuse = &dc.VerbCallError{Code: "forbidden", Message: "port-connect is refused", Hint: &dc.VerbHint{Missing: []string{"preview"}, Table: "[hosts.my-phone]"}}
		}
	}
	shots := []shot{
		{name: "preview", prep: with(nil), act: steps()},
		{name: "preview-none", prep: with(func(in *phonetest.WebState) { in.Ports = nil }), act: steps()},
		{name: "preview-refused", prep: with(refused("open")), act: steps()},
		{name: "preview-asked", prep: with(refused("open")), act: steps("Ask devbox")},
		{name: "preview-no", prep: with(refused("refused")), act: steps("Ask devbox")},
		{name: "preview-page", prep: with(func(in *phonetest.WebState) { in.Page.CanBack = true }), act: steps(shop)},
		{name: "preview-site", prep: with(func(in *phonetest.WebState) {
			in.Sites = []phone.PageSite{{Host: "fonts.googleapis.com", Can: true}, {Host: "images.example.com", Can: true}}
		}), act: steps(shop)},
		{name: "preview-closed", prep: with(func(in *phonetest.WebState) { in.Sites = []phone.PageSite{{Host: "localhost:3000"}} }), act: steps(shop)},
		{name: "preview-file", prep: with(func(in *phonetest.WebState) { in.Page.WantsFile = true }), act: steps(shop)},
		{name: "preview-stopped", prep: with(nil), act: func(tt *ui.Tester) {
			steps(shop)(tt)
			web.Set(func(in *phonetest.WebState) { in.Ports = nil })
			tt.Advance(6 * time.Second)
			settle(tt)
		}},
		{name: "preview-pick", prep: with(nil), act: steps(shop, "Comment on the page")},
		{name: "preview-comment", prep: with(nil), act: func(tt *ui.Tester) {
			pick(tt)
			tt.Type("Make this button taller, at least 48 px.")
			settle(tt)
			keyboard()
		}},
		{name: "preview-away", prep: with(nil), act: func(tt *ui.Tester) { steps(shop)(tt); away() }},
	}
	for i := range shots {
		shots[i].hooks = hooks
	}
	return shots
}
