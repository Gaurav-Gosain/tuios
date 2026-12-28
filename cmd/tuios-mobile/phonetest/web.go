package phonetest

import (
	"errors"
	"slices"
	"strconv"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// Port is a port that a program in a pane listens on.
type Port struct {
	Session string `json:"session"`
	Window  string `json:"window"`
	Port    int    `json:"port"`
	Addr    string `json:"addr"`
	PID     int    `json:"pid"`
	Comm    string `json:"comm"`
}

// Web stands in for the web servers of a machine and for one page.
type Web struct {
	mu    sync.Mutex
	in    WebState
	calls []string
	// page and button are on the screen while the page is.
	page, button ui.Element
}

// WebState is what a Web answers, and what the page is.
type WebState struct {
	Ports  []Port
	Titles map[int]string
	// Refuse is the answer to a page, and Broken the one to OpenPage.
	Refuse, Broken error
	// Says is what the person at the machine answers: allowed, open or refused.
	Says  string
	Page  phone.PageState
	Sites []phone.PageSite
	// Part is what is at each place of the page.
	Part phone.PageElement
}

// AddWeb gives a machine web servers in the project api and in web, and ports
// that are no web servers.
func (b *Backend) AddWeb() *Web {
	w := &Web{in: WebState{
		Ports: []Port{
			{"web", "w2", 8080, "127.0.0.1", 5011, "air"},
			{"api", "w9", 5173, "127.0.0.1", 4120, "vite"},
			{"api", "w9", 6006, "0.0.0.0", 4188, "storybook"},
			{"api", "w9", 5432, "127.0.0.1", 4001, "postgres"},
			{"api", "w9", 9000, "192.168.1.5", 4002, "lan"},
		},
		Titles: map[int]string{5173: "Harbor Coffee", 6006: "Storybook", 8080: "API docs"},
		Says:   "open",
		Page:   phone.PageState{Path: "/checkout", Title: "Harbor Coffee"},
		Part:   phone.PageElement{Role: "button", Words: "Pay now", Selector: "#checkout > button.pay", Path: "/checkout", Width: 402, Height: 660, Box: [4]float64{0.06, 0.545, 0.94, 0.625}},
	}}
	if b.On == nil {
		b.On = map[string]func(string, map[string]any) (any, error){}
	}
	b.On["list-ports"] = func(string, map[string]any) (any, error) {
		return map[string]any{"supported": true, "ports": w.Now().Ports}, nil
	}
	return w
}

// Hooks makes the app reach w.
func (w *Web) Hooks(h *phone.Hooks) {
	h.AskWeb = func(_ string, port int) (phone.WebAnswer, error) {
		in := w.Now()
		return phone.WebAnswer{Web: in.Titles[port] != "", Title: in.Titles[port]}, in.Refuse
	}
	h.OpenPage = func(string, int) (phone.PreviewPage, error) {
		w.note("open")
		if err := w.Now().Broken; err != nil {
			return nil, err
		}
		return w, nil
	}
	h.AskAccess = func(_, access string) (string, error) {
		w.note("access " + access)
		return w.Now().Says, nil
	}
	h.Dictate = func() (string, error) { return "", errors.New("no speech") }
}

// Set changes what w answers from now on.
func (w *Web) Set(fn func(in *WebState)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	fn(&w.in)
}

// Now is what w answers.
func (w *Web) Now() WebState {
	w.mu.Lock()
	defer w.mu.Unlock()
	in := w.in
	in.Sites = slices.Clone(in.Sites)
	return in
}

// Calls are what the app asked of the page.
func (w *Web) Calls() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.calls)
}

func (w *Web) note(call string) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.calls = append(w.calls, call)
}

func (w *Web) State() phone.PageState { return w.Now().Page }

func (w *Web) Sites() []phone.PageSite { return w.Now().Sites }

func (w *Web) Reload() {
	w.note("reload")
	w.Set(func(in *WebState) { in.Page.Stopped, in.Page.Err = false, nil })
}

func (w *Web) Back() {
	w.note("back")
	w.Set(func(in *WebState) { in.Page.CanBack = false })
}

func (w *Web) Close() { w.note("close") }

func (w *Web) Allow(host string) {
	w.note("allow " + host)
	w.Set(func(in *WebState) {
		in.Sites = slices.DeleteFunc(slices.Clone(in.Sites), func(s phone.PageSite) bool { return s.Host == host })
	})
}

func (w *Web) AnswerFile(open bool) {
	if open {
		w.note("file")
	} else {
		w.note("no file")
	}
	w.Set(func(in *WebState) { in.Page.WantsFile = false })
}

func (w *Web) Pick(x, y float64, found func(phone.PageElement, bool)) {
	w.note("pick " + fraction(x) + " " + fraction(y))
	el := w.Now().Part
	if page, button := w.page.Bounds(), w.button.Bounds(); page.W > 0 && page.H > 0 && button.W > 0 {
		left, top := float64((button.X-page.X)/page.W), float64((button.Y-page.Y)/page.H)
		el.Box = [4]float64{left, top, left + float64(button.W/page.W), top + float64(button.H/page.H)}
	}
	go found(el, el.Role != "")
}

func (w *Web) View() ui.Element {
	ink, soft, paper := s.Hex("#2b2118"), s.Hex("#8a7664"), s.Hex("#fbf6ee")
	text := func(words string, size float32, weight s.Weight, c s.Color) {
		ui.Text(words).Style(s.FontSize(size), s.FontWeight(weight), s.TextColor(c))
	}
	w.page = ui.Column().Style(s.Background(paper), s.Padding(24), s.Gap(20)).Children(func() {
		ui.Row().Style(s.Justify(s.SpaceBetween), s.Align(s.Center)).Children(func() {
			text("Harbor Coffee", 17, 600, ink)
			text("Cart 2", 14, 500, soft)
		})
		text("Checkout", 30, 600, ink)
		for _, it := range [][3]string{{"Ethiopia Guji", "250 g, whole beans", "$18.00"}, {"House blend", "1 kg, filter", "$34.00"}} {
			ui.Row().Style(s.Gap(14), s.Align(s.Center)).Children(func() {
				ui.Box().Style(s.Size(s.Px(52)), s.Radius(12), s.Background(s.Hex("#d8b48c")))
				ui.Column().Style(s.Grow(1), s.Basis(0), s.Gap(3)).Children(func() {
					text(it[0], 16, 500, ink)
					text(it[1], 14, 400, soft)
				})
				text(it[2], 16, 500, ink)
			})
		}
		ui.Box().Style(s.Height(1), s.Background(s.Hex("#e8dccb")))
		ui.Row().Style(s.Justify(s.SpaceBetween)).Children(func() {
			text("Total", 18, 600, ink)
			text("$52.00", 18, 600, ink)
		})
		w.button = ui.Row().Style(s.Height(44), s.Radius(10), s.Background(s.Hex("#b4552d")), s.Align(s.Center), s.Justify(s.Center)).Children(func() { text("Pay now", 15, 600, paper) })
		text("You get an email when your order leaves the roastery.", 14, 400, soft)
	})
	return w.page
}

func fraction(f float64) string { return strconv.FormatFloat(f, 'f', 2, 64) }
