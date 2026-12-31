package shell

import (
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
)

func TestCompactPageUsesWindowWidth(t *testing.T) {
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	sh := New(st, Options{ModeActive: func() bool { return true }, ModeTopBar: func() { ui.Text("Return") }, ModeView: func() { ui.Text("Detail") }})
	tt := ui.NewTester(sh.View, 480, 320)
	defer tt.Close()
	tt.SetTitleBar(ui.TitleBar{Left: 76, Height: 48})
	tt.Frame()
	check := func(wide bool) {
		tt.Advance(time.Second)
		b, ok := tt.Find("Detail")
		if !ok || (b.X >= 180) != wide {
			t.Errorf("wide %v detail %v", wide, b)
		}
		r, ok := tt.Find("Return")
		if !ok || r.X < 76 {
			t.Errorf("return button under title controls %v", r)
		}
	}
	check(false)
	tt.Resize(640, 400)
	tt.Frame()
	check(true)
	sh.SidebarShown.Set(false)
	tt.Frame()
	check(false)
}

func TestReconnectWithOpenPage(t *testing.T) {
	st := store.New(nil)
	st.Conn.Set(store.Conn{Phase: store.Connected})
	sh := New(st, Options{
		ModeActive:   func() bool { return true },
		ModeView:     func() { ui.Text("Open page") },
		RetryConnect: func() { st.Conn.Set(store.Conn{Phase: store.Connecting}) },
	})
	tt := ui.NewTesterWith(sh.View, 1100, 720, ui.TesterOptions{ReduceMotion: true})
	defer tt.Close()
	tt.Frame()
	st.Conn.Set(store.Conn{Phase: store.Lost})
	tt.Frame()
	if tt.HasText("Open page") {
		t.Fatal("the page hides the connection error")
	}
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if st.Conn.Peek().Phase != store.Connecting || !tt.HasText("Connecting to the tuios daemon.") {
		t.Fatal("retry did not start")
	}
	st.Conn.Set(store.Conn{Phase: store.Connected})
	tt.Frame()
	if !tt.HasText("Open page") || tt.HasText("Try again") {
		t.Fatal("the page did not return")
	}
}
