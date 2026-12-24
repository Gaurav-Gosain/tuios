//go:build mygo0

package main

import (
	"encoding/json"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type webFixture struct {
	list    []map[string]any
	titles  map[int]string
	refuse  error
	stopped bool
	asked   string
	sites   []phone.PageSite
	file    bool
}

func webServers() *webFixture {
	return &webFixture{
		list: []map[string]any{
			{"session": "web", "window": "w2", "port": 5173, "addr": "127.0.0.1", "pid": 4120, "comm": "vite"},
			{"session": "web", "window": "w2", "port": 6006, "addr": "0.0.0.0", "pid": 4188, "comm": "storybook"},
			{"session": "api", "window": "w8", "port": 8080, "addr": "127.0.0.1", "pid": 5011, "comm": "air"},
		},
		titles: map[int]string{5173: "Harbor Coffee", 6006: "Storybook", 8080: "API docs"},
	}
}

func (w *webFixture) ports(out any) error {
	data, err := json.Marshal(map[string]any{"supported": true, "ports": w.list})
	if err != nil {
		return err
	}
	return json.Unmarshal(data, out)
}

func (w *webFixture) ask(_ string, port int) (phone.WebAnswer, error) {
	return phone.WebAnswer{Web: true, Title: w.titles[port]}, w.refuse
}

func (w *webFixture) access(string, string) (string, error) { return w.asked, nil }

func (w *webFixture) dictate() (string, error) { return "", nil }

func (w *webFixture) open(string, int) (phone.PreviewPage, error) { return w, nil }

func (w *webFixture) State() phone.PageState {
	return phone.PageState{Path: "/checkout", Title: "Harbor Coffee", CanBack: true, Stopped: w.stopped, WantsFile: w.file}
}
func (w *webFixture) Sites() []phone.PageSite { return w.sites }
func (w *webFixture) Allow(string)            {}
func (w *webFixture) AnswerFile(bool)         {}
func (w *webFixture) Reload()                 {}
func (w *webFixture) Back()                   {}
func (w *webFixture) Pick(_, _ float64, found func(phone.PageElement, bool)) {
	found(phone.PageElement{Role: "button", Words: "Pay now", Selector: "#checkout > button.pay", Path: "/checkout", Width: 393, Height: 660, Box: [4]float64{0.06, 0.578, 0.94, 0.641}}, true)
}
func (w *webFixture) Close() {}

func (w *webFixture) View(c *ui.Context) ui.Element {
	ink, soft, paper := ui.Hex("#2b2118"), ui.Hex("#8a7664"), ui.Hex("#fbf6ee")
	text := func(s string, size float32, weight int, clr ui.Color) ui.Element {
		return ui.Text(c, s).Font(phone.UIFont).FontSize(size).FontWeight(weight).TextColor(clr)
	}
	return ui.Column(c).Background(paper).Padding(24).Gap(20).Children(func() {
		ui.Row(c).Justify(ui.SpaceBetween).AlignItems(ui.Center).Children(func() {
			text("Harbor Coffee", 17, 600, ink)
			text("Cart 2", 14, 500, soft)
		})
		text("Checkout", 30, 600, ink)
		for _, it := range [][3]string{{"Ethiopia Guji", "250 g, whole beans", "$18.00"}, {"House blend", "1 kg, filter", "$34.00"}} {
			ui.Row(c).Gap(14).AlignItems(ui.Center).Children(func() {
				ui.Box(c).Size(52, 52).Radius(12).Background(ui.Hex("#d8b48c"))
				ui.Column(c).Grow(1).Basis(0).Gap(3).Children(func() {
					text(it[0], 16, 500, ink)
					text(it[1], 14, 400, soft)
				})
				text(it[2], 16, 500, ink)
			})
		}
		ui.Box(c).Height(1).Background(ui.Hex("#e8dccb"))
		ui.Row(c).Justify(ui.SpaceBetween).Children(func() {
			text("Total", 18, 600, ink)
			text("$52.00", 18, 600, ink)
		})
		ui.Box(c).Height(40).Radius(10).Background(ui.Hex("#b4552d")).Center().Children(func() { text("Pay now", 15, 600, paper) })
		text("You get an email when your order leaves the roastery.", 14, 400, soft).Wrap()
	})
}

func noOpen() error {
	return &dc.VerbCallError{Code: "forbidden", Message: "port-connect is refused", Hint: &dc.VerbHint{Missing: []string{"preview"}, Table: "[hosts.phone]"}}
}

func previewShots(click func(tt *ui.Tester, name string)) []shot {
	list := func(a *phone.App, f *fixture) {
		a.OpenAgent("devbox", "web", "w1")
		a.OpenPreview("devbox", "web", "w1")
	}
	page := func(tt *ui.Tester) { click(tt, "Open Harbor Coffee, port 5173") }
	comment := func(f **fixture) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			page(tt)
			click(tt, "Comment on the page")
			tt.ClickAt(196, 480)
			for range 40 {
				tt.Frame()
				time.Sleep(2 * time.Millisecond)
			}
			tt.SetInsets(24, 0, 300, 0)
			tt.Frame()
			tt.Type("Make this button taller, at least 48 px.")
		}
	}
	var cur *fixture
	keep := func(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) { cur = f; prep(a, f) }
	}
	return []shot{
		{name: "phone-preview-list", w: 393, h: 852, prep: list},
		{name: "phone-preview-none", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.list = nil; list(a, f) }},
		{name: "phone-preview-refused", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.refuse = noOpen(); list(a, f) }},
		{name: "phone-preview-asked", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.refuse, f.web.asked = noOpen(), "open"; list(a, f) }, act: func(tt *ui.Tester) { click(tt, "Ask devbox") }},
		{name: "phone-preview-no", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.refuse, f.web.asked = noOpen(), "refused"; list(a, f) }, act: func(tt *ui.Tester) { click(tt, "Ask devbox") }},
		{name: "phone-preview-page", w: 393, h: 852, prep: list, act: page},
		{name: "phone-preview-site", w: 393, h: 852, prep: func(a *phone.App, f *fixture) {
			f.web.sites = []phone.PageSite{{Host: "fonts.googleapis.com", Can: true}, {Host: "images.example.com", Can: true}}
			list(a, f)
		}, act: page},
		{name: "phone-preview-closed", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.sites = []phone.PageSite{{Host: "localhost:3000"}}; list(a, f) }, act: page},
		{name: "phone-preview-file", w: 393, h: 852, prep: func(a *phone.App, f *fixture) { f.web.file = true; list(a, f) }, act: page},
		{name: "phone-preview-stopped", w: 393, h: 852, prep: keep(list), act: func(tt *ui.Tester) { page(tt); cur.web.stopped = true }},
		{name: "phone-preview-pick", w: 393, h: 852, prep: list, act: func(tt *ui.Tester) { page(tt); click(tt, "Comment on the page") }},
		{name: "phone-preview-comment", w: 393, h: 852, prep: keep(list), act: comment(&cur)},
		{name: "tablet-preview-list", w: 1280, h: 800, prep: list},
		{name: "tablet-preview-page", w: 1280, h: 800, prep: list, act: page},
	}
}
