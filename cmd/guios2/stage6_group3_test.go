//go:build linux || darwin

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func TestStage6Group3KeepAwakeLayoutsBuffersAndMacQuickTerminal(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "group3-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "group3-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	_ = newDaemonWindow(t, hubVC, "group3-demo", "shell-a", workDir, "sleep 60", 1)

	aOff := newApp(appOptions{
		Prefs:              testPrefs(),
		Config:             config.DefaultConfig(),
		LocalName:          "This Mac",
		Quit:               func() {},
		SendNotif:          func(mygo.NotificationOptions) error { return nil },
		KeepAwakeSupported: func() bool { return false },
	})
	t.Cleanup(func() {
		aOff.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
		slot.Register(slot.TML, nil)
	})
	if aOff.ch.reg.Runs(actions.Entry{ID: "machine.keepAwake"}) {
		t.Fatal("machine.keepAwake should be hidden when the system cannot inhibit sleep")
	}
	menuOff := desktop.BuildMenu(aOff.ch.reg)
	if _, ok := menuOff.FindItem("machine.keepAwake"); ok {
		t.Fatal("machine.keepAwake menu item should be hidden when unsupported")
	}
	for _, it := range aOff.ch.palette.Items() {
		if it.Key == "machine.keepAwake" {
			t.Fatal("machine.keepAwake should be hidden from the palette when unsupported")
		}
	}
	if runtime.GOOS != "darwin" {
		if aOff.ch.reg.Runs(actions.Entry{ID: "quickTerminal.toggle"}) {
			t.Fatal("quickTerminal.toggle should only be registered on darwin")
		}
		if _, ok := menuOff.FindItem("quickTerminal.toggle"); ok {
			t.Fatal("quickTerminal.toggle menu item should only appear on darwin")
		}
		for _, it := range aOff.ch.palette.Items() {
			if it.Key == "quickTerminal.toggle" {
				t.Fatal("quickTerminal.toggle should be hidden from palette on non-darwin")
			}
		}
	}

	registerStageFonts(t)
	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	a := newApp(appOptions{
		Prefs:              testPrefs(),
		Config:             config.DefaultConfig(),
		LocalName:          "This Mac",
		Quit:               func() {},
		SendNotif:          func(mygo.NotificationOptions) error { return nil },
		KeepAwakeSupported: func() bool { return true },
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
		slot.Register(slot.TML, nil)
	})

	if !a.ch.reg.Runs(actions.Entry{ID: "machine.keepAwake"}) {
		t.Fatal("machine.keepAwake should be registered when supported")
	}
	menuOn := desktop.BuildMenu(a.ch.reg)
	for _, id := range []string{"machine.keepAwake", "layout.save", "layout.load", "choose_buffer"} {
		if _, ok := menuOn.FindItem(id); !ok {
			t.Fatalf("expected menu item %q when supported", id)
		}
	}

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	cl.OnEvent(func(m proto.Message) {
		if a.uiCtx != nil {
			a.uiCtx.Post(func() { a.st.Event(m) })
		}
	})
	tt.Frame()
	a.Attach(a.uiCtx, cl, hubSock)
	cl.Go("subscribe", nil, nil)

	stageWaitUntil(t, tt, 6*time.Second, "connected with session", func() bool {
		return len(a.st.Sessions.Peek()) > 0
	})

	a.ch.reg.Run(actions.Entry{ID: "machine.keepAwake"})
	stageWaitUntil(t, tt, 5*time.Second, "keep-awake cycled to agents", func() bool {
		a.mu.Lock()
		m := a.keepAwakeMode
		a.mu.Unlock()
		return m == config.KeepAwakeAgents
	})

	a.ch.reg.Run(actions.Entry{ID: "layout.save"})
	stageWaitUntil(t, tt, 5*time.Second, "layouts palette opened with Save this layout entry", func() bool {
		return a.ch.palette.Open.Peek() && tt.HasText("Save this layout")
	})

	a.ch.palette.Open.Set(false)
	tt.Frame()

	doneSave := make(chan error, 1)
	a.saveLayoutNamed(a.st.Selected.Peek(), "coding", func(err error) { doneSave <- err })
	stageWaitUntil(t, tt, 5*time.Second, "layout saved on daemon", func() bool {
		select {
		case err := <-doneSave:
			if err != nil {
				t.Fatalf("saveLayoutNamed: %v", err)
			}
			return true
		default:
			return false
		}
	})

	a.ch.reg.Run(actions.Entry{ID: "layout.load"})
	stageWaitUntil(t, tt, 5*time.Second, "layouts palette lists saved coding layout and Save this layout", func() bool {
		return a.ch.palette.Open.Peek() && tt.HasText("coding") && tt.HasText("Save this layout")
	})

	if err := tt.Click("coding"); err != nil {
		t.Fatalf("click coding layout: %v", err)
	}
	stageWaitUntil(t, tt, 5*time.Second, "layout loaded and palette closed", func() bool {
		return !a.ch.palette.Open.Peek()
	})

	if err := cl.VerbInto("set-buffer", map[string]any{"data": "first copied snippet"}, false, nil); err != nil {
		t.Fatalf("set-buffer 1: %v", err)
	}
	if err := cl.VerbInto("set-buffer", map[string]any{"data": "second copied snippet"}, false, nil); err != nil {
		t.Fatalf("set-buffer 2: %v", err)
	}

	a.ch.reg.Run(actions.Entry{ID: "choose_buffer"})
	stageWaitUntil(t, tt, 5*time.Second, "buffers palette shows recent copies", func() bool {
		return a.ch.palette.Open.Peek() && tt.HasText("second copied snippet") && tt.HasText("first copied snippet")
	})

	if err := tt.Click("first copied snippet"); err != nil {
		t.Fatalf("click buffer item: %v", err)
	}
	stageWaitUntil(t, tt, 5*time.Second, "buffer pasted and palette closed", func() bool {
		return !a.ch.palette.Open.Peek()
	})
}
