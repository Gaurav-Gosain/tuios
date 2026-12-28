package phone

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type homeStart struct {
	*alertTerminal
	gate    chan struct{}
	choices atomic.Bool
	request chan string
}

func (b *homeStart) Do(machine, verb string, params map[string]any) (map[string]any, error) {
	if machine != "laptop" || verb != "new-session" {
		return b.alertTerminal.Do(machine, verb, params)
	}
	name, _ := params["name"].(string)
	b.request <- name
	<-b.gate
	b.mu.Lock()
	b.ms[1].State.Sessions = []dc.SessionRow{{Name: "studio", ID: "studio", Dir: "/studio"}}
	b.mu.Unlock()
	return map[string]any{"session": "studio"}, nil
}

func (b *homeStart) Call(machine, verb string, params map[string]any, out any) error {
	if machine == "laptop" && verb == "agent-readiness" && b.choices.Swap(false) {
		b.request <- verb
		<-b.gate
		return errors.New("choices unavailable")
	}
	return b.alertTerminal.Call(machine, verb, params, out)
}

func TestHomeAlertOrder(t *testing.T) {
	for _, width := range []float32{390, 1280} {
		for _, source := range []string{"Home", "Create", "Board"} {
			for _, order := range []string{"queued", "pending", "reader", "editor", "only", "latest"} {
				t.Run(fmt.Sprintf("%g/%s/%s", width, source, order), func(t *testing.T) {
					checkHomeAlert(t, width, source, order)
				})
			}
		}
	}
}

func checkHomeAlert(t *testing.T, width float32, source, order string) {
	r, _, _ := delayedLaptop(t, width)
	a := r.a
	b := &homeStart{alertTerminal: a.B.(*alertTerminal), gate: make(chan struct{}), request: make(chan string, 1)}
	a.B = b
	release := sync.OnceFunc(func() { close(b.gate) })
	defer release()
	card := appui.Card{Machine: "laptop", Task: dc.Task{ID: "c1", Session: "studio", Title: "Draft release notes"}}
	writer := Row{Machine: "devbox", Item: &dc.AttentionItem{ID: "b1"}}
	reader := Route{Kind: routeTalk, Machine: "devbox", Session: "web", Window: "w1", Title: "reader"}
	if source == "Board" {
		b.mu.Lock()
		b.ms[1].State.Sessions = []dc.SessionRow{{Name: "studio", ID: "studio", Dir: "/studio"}}
		b.mu.Unlock()
		a.form.kept.By["laptop"] = lastStart{Harness: "codex", Folder: "/studio"}
		a.Redraw()
		r.settle()
	}
	if order == "latest" {
		r.openItem("b1")
		r.sees("Connecting to devbox")
	}
	wantRequest := ""
	switch source {
	case "Home":
		a.openPlace(workplace{machine: "laptop"})
	case "Create":
		a.newSession("laptop")
		r.settle()
		r.Type("studio")
		r.settle()
		r.tap("Create")
		wantRequest = "studio"
	case "Board":
		b.choices.Store(true)
		a.startCard(card)
		wantRequest = "agent-readiness"
	}
	select {
	case got := <-b.request:
		if got != wantRequest {
			t.Fatalf("got %q, want %q", got, wantRequest)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the request did not start")
	}
	if order == "pending" || order == "reader" || order == "editor" {
		r.openItem("b1")
		r.sees("Connecting to devbox")
		if a.wantAsk == nil {
			t.Fatal("the alert did not wait for devbox")
		}
	}
	switch order {
	case "reader":
		a.Open(reader, false)
		r.settle()
	case "editor":
		a.NewIn("laptop", "/draft")
		r.settle()
		a.form.text.Set("Keep my draft")
		r.settle()
	}
	if n := len(a.pending); n != 0 {
		t.Fatalf("got %d unrelated callbacks before the response", n)
	}
	before := b.refreshes.Load()
	release()
	for end := time.Now().Add(5 * time.Second); len(a.pending) == 0; {
		if time.Now().After(end) {
			t.Fatal("the completion was not queued")
		}
		time.Sleep(time.Millisecond)
	}
	if n := len(a.pending); n != 1 {
		t.Fatalf("got %d callbacks after the response, want one", n)
	}
	if source != "Board" && b.refreshes.Load() != before+1 {
		t.Error("the session did not refresh the machine exactly once")
	}
	if order == "queued" {
		a.OpenAlert(writer)
		if len(a.pending) != 2 {
			t.Fatal("both callbacks must wait for one frame")
		}
	}
	t.Logf("before frame queued=%d refreshes=%d pending=%t", len(a.pending), b.refreshes.Load()-before, a.wantAsk != nil)
	r.Frame()
	if order == "queued" && len(a.pending) != 0 {
		t.Error("the frame did not drain both callbacks")
	}
	r.settle()
	if _, busy := a.tasks.moved[card.Key()]; busy {
		t.Error("the Board card still shows a start in progress")
	}
	writing := order == "pending" || order == "queued"
	if writing && (a.wantAsk == nil || a.wantAsk.r.Item.ID != "b1" || a.newOpen.Peek() || r.page().Machine == "laptop") {
		t.Error("the completion displaced writer before reconnect")
	}
	if order == "latest" && a.wantAsk != nil {
		t.Error("the older alert is still pending")
	}
	check := func(stage string) {
		t.Helper()
		page, open := a.peekTop()
		t.Logf("%s machine=%q session=%q window=%q new=%t pending=%t", stage, page.Machine, page.Session, page.Window, a.newOpen.Peek(), a.wantAsk != nil)
		switch {
		case writing || order == "reader":
			window := "w2"
			if order == "reader" {
				window = "w1"
			}
			if !open || page.Kind != routeTalk || page.Machine != "devbox" || page.Window != window || a.newOpen.Peek() {
				t.Errorf("%s expected devbox %s", stage, window)
			}
		case order == "editor":
			if open || !a.newOpen.Peek() || a.form.card != nil || a.form.at.Folder != "/draft" || a.form.text.Peek() != "Keep my draft" {
				t.Errorf("%s the completion changed the editor", stage)
			}
		case source == "Board":
			if !a.newOpen.Peek() || a.form.card == nil || a.form.card.Key() != card.Key() || open {
				t.Errorf("%s the current card did not open in New", stage)
			}
		default:
			if !open || page.Kind != routeSession || page.Machine != "laptop" || page.Session != "studio" || a.newOpen.Peek() {
				t.Errorf("%s the current session did not open", stage)
			}
		}
		if a.wantAsk != nil {
			t.Errorf("%s an alert is still pending", stage)
		}
	}
	r.link(dc.TransportUp, 1)
	r.settle()
	check("reconnect")
	r.pass(wantFor)
	check("timeout")
	if dir := os.Getenv("ALERT_FRAMES"); dir != "" && writing {
		r.SetScale(2)
		r.settle()
		img := r.Image()
		if s := img.Bounds().Size(); s.X != int(width)*2 || s.Y != 1688 {
			t.Fatalf("unexpected capture size %v", s)
		}
		keep(t, img, filepath.Join(dir, fmt.Sprintf("%s-%s-%g.png", source, order, width)))
	}
}

func TestProjectDialogOrder(t *testing.T) {
	for _, width := range []float32{390, 1280} {
		for _, button := range []string{"Create", "Cancel"} {
			t.Run(fmt.Sprintf("%g/%s", width, button), func(t *testing.T) {
				r, _, _ := delayedLaptop(t, width)
				a := r.a
				b := &homeStart{alertTerminal: a.B.(*alertTerminal), gate: make(chan struct{}), request: make(chan string, 1)}
				a.B = b
				release := sync.OnceFunc(func() { close(b.gate) })
				defer release()
				a.newSession("laptop")
				r.settle()
				r.Type("studio")
				r.settle()
				r.openItem("b1")
				if a.wantAsk == nil || a.dialog.Peek() == nil {
					t.Fatal("the alert must be waiting while the dialog is open")
				}
				r.tap(button)
				if button == "Create" {
					select {
					case <-b.request:
					case <-time.After(5 * time.Second):
						t.Fatal("Create did not start the request")
					}
					if a.wantAsk != nil {
						t.Error("Create left an older alert pending")
					}
				}
				r.link(dc.TransportUp, 1)
				r.settle()
				if button == "Cancel" {
					if r.page().Window != "w2" || len(b.request) != 0 {
						t.Error("Cancel must preserve writer and start no session")
					}
					return
				}
				if _, open := a.peekTop(); open {
					t.Error("the old alert opened while Create was waiting")
				}
				release()
				r.until("the new project opens", func() bool { return r.page().Session == "studio" })
				r.pass(wantFor)
				if page := r.page(); page.Kind != routeSession || page.Machine != "laptop" || page.Session != "studio" {
					t.Errorf("the new project lost its page: %+v", page)
				}
			})
		}
	}
}
