package phone

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type alertTerminal struct {
	*askBack
	requested, reply chan struct{}
	refreshes        atomic.Int32
}

func (b *alertTerminal) Call(m, verb string, params map[string]any, out any) error {
	if m != "laptop" || verb != "new-session" {
		return b.askBack.Call(m, verb, params, out)
	}
	close(b.requested)
	<-b.reply
	b.mu.Lock()
	b.ms[1].State.Sessions = []dc.SessionRow{{Name: "studio", ID: "studio"}}
	b.mu.Unlock()
	return json.Unmarshal([]byte(`{"session":"studio","window_id":"w9"}`), out)
}

func (b *alertTerminal) Windows(m, s string) ([]dc.WindowRow, error) {
	if m == "laptop" {
		return []dc.WindowRow{{ID: "w9", Title: "Terminal"}}, nil
	}
	return b.askBack.Windows(m, s)
}

func (b *alertTerminal) Refresh() { b.refreshes.Add(1) }

func delayedLaptop(t *testing.T, width float32) (*askRig, func(), func()) {
	t.Helper()
	laptop := Machine{Name: "laptop", Status: dc.TransportStatus{State: dc.TransportUp}}
	laptop.State.Up = true
	laptop.State.Opened, laptop.State.Read = 1, 1
	r := &askRig{
		t: t, now: time.Date(2026, 12, 6, 9, 41, 0, 0, time.UTC),
		b: &askBack{
			term: termview.New(60, 20, TermPalette(true), func() {}),
			ms:   []Machine{{Name: "devbox"}, laptop},
		},
	}
	_, _ = r.b.term.Write([]byte("Studio ready\r\n$ "))
	reader, writer := question("1"), otherAgent(question("2"))
	reader.Since = r.now.Add(-2 * time.Minute).UnixNano()
	writer.Since = r.now.Add(-time.Minute).UnixNano()
	writer.RequestID = ""
	writer.Summary = "Which title should I use?"
	r.link(dc.TransportConnecting, 1)
	r.items(reader, writer)
	r.b.talk = appui.Page{Cursor: "1", Entries: []appui.Entry{
		{ID: "1", Role: "user", Kind: "text", Text: "Prepare a release note for Studio."},
		{ID: "2", Role: "assistant", Kind: "text", Text: "The draft is ready. Which title should I use?"},
	}}
	b := &alertTerminal{askBack: r.b, requested: make(chan struct{}), reply: make(chan struct{})}
	r.a = New(b, Hooks{}, Settings{})
	r.a.Now = func() time.Time { return r.now }
	r.Tester = ui.NewTesterWith(r.a.View, width, 844, ui.TesterOptions{Dark: true})
	t.Cleanup(r.Close)
	release := sync.OnceFunc(func() { close(b.reply) })
	t.Cleanup(release)
	r.settle()
	start := func() {
		t.Helper()
		r.a.openTerminal(place{Machine: "laptop", Folder: "/studio"}, nil)
		select {
		case <-b.requested:
		case <-time.After(5 * time.Second):
			t.Fatal("no terminal request to laptop")
		}
	}
	finish := func() {
		t.Helper()
		before := b.refreshes.Load()
		release()
		r.until("the terminal reply refreshes the machine", func() bool { return b.refreshes.Load() > before })
		r.settle()
	}
	return r, start, finish
}

func TestAlertAndTerminalOrder(t *testing.T) {
	for _, width := range []float32{390, 1280} {
		for _, action := range []string{
			"writer", "reader", "Back", "tab", "new alert", "Back while connecting",
			"already reconnected", "terminal only", "terminal last", "system Back", "close New", "terminal from New", "open New", "queued alert",
		} {
			t.Run(fmt.Sprintf("%g/%s", width, action), func(t *testing.T) {
				r, start, finish := delayedLaptop(t, width)
				reader := Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}
				reconnect := func() { r.link(dc.TransportUp, 1); r.settle() }
				want, tab := "w2", TabHome
				if action == "system Back" {
					r.a.Open(reader, false)
					r.settle()
				}
				if action == "close New" || action == "terminal from New" {
					r.a.newOpen.Set(true)
					r.settle()
				}
				if action == "terminal last" {
					r.openItem("b1")
				}
				start()
				switch action {
				case "terminal only", "terminal from New":
					want = "w9"
				case "terminal last":
					reconnect()
					if r.page().Window == "w2" {
						t.Error("an older alert opened while the terminal was starting")
					}
					want = "w9"
				case "close New":
					r.tap("Close")
					if r.a.newOpen.Peek() {
						t.Fatal("Close did not dismiss New")
					}
					want = ""
				case "system Back":
					r.Key(0, ui.KeyBack)
					r.settle()
					if _, ok := r.a.peekTop(); ok {
						t.Fatal("Back did not leave the reader")
					}
					want = ""
				case "queued alert":
					r.a.OpenAlert(Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "b1"}})
					r.a.Open(reader, false)
					r.settle()
					want = "w1"
				default:
					r.openItem("b1")
					r.sees("Connecting to devbox")
					switch action {
					case "reader", "Back":
						r.a.Open(reader, false)
						r.settle()
						want = "w1"
						if action == "Back" {
							if !r.a.back() {
								t.Fatal("Back did not leave the reader")
							}
							want = ""
						}
					case "tab":
						r.a.SetTab(TabMore)
						want, tab = "", TabMore
					case "Back while connecting":
						r.Key(0, ui.KeyBack)
						r.settle()
						want = ""
					case "open New":
						r.a.newOpen.Set(true)
						r.settle()
						want = ""
					case "new alert":
						r.openItem("1")
						want = "w1"
					case "already reconnected":
						reconnect()
					}
				}
				finish()
				if action == "writer" && r.a.wantAsk == nil {
					t.Error("the terminal reply canceled the pending alert")
				}
				if action == "new alert" && r.page().Machine == "laptop" {
					t.Error("the late reply displaced the newer alert before reconnect")
				}
				t.Logf("after terminal tab=%d machine=%q window=%q pending=%t", r.a.tab.Peek(), r.page().Machine, r.page().Window, r.a.wantAsk != nil)
				reconnect()
				before := r.page()
				r.pass(wantFor)
				if before.Window != r.page().Window {
					t.Error("the old notification timeout changed the page")
				}
				page, open := r.a.peekTop()
				t.Logf("after reconnect and timeout tab=%d machine=%q window=%q", r.a.tab.Peek(), page.Machine, page.Window)
				if dir := os.Getenv("ALERT_FRAMES"); dir != "" && action == "writer" {
					r.SetScale(2)
					r.settle()
					img := r.Image()
					if size := img.Bounds().Size(); size.X != 2*int(width) || size.Y != 1688 {
						t.Fatalf("unexpected image size %v", size)
					}
					keep(t, img, filepath.Join(dir, fmt.Sprintf("writer-%g.png", width)))
				}
				if r.a.newOpen.Peek() != (action == "open New") {
					t.Error("the reply changed the New sheet")
				}
				if r.a.tab.Peek() != tab || open != (want != "") || page.Window != want || r.a.wantAsk != nil {
					t.Fatalf("want tab %d window %q, got tab %d window %q", tab, want, r.a.tab.Peek(), page.Window)
				}
				if want == "w9" && (page.Kind != routePane || page.Machine != "laptop") || (want == "w1" || want == "w2") && (page.Kind != routeTalk || page.Machine != "devbox") {
					t.Fatalf("wrong page %+v", page)
				}
			})
		}
	}
}
