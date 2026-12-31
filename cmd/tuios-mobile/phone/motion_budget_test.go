package phone_test

import (
	"fmt"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func budgetTerminalScreen() string {
	var sb strings.Builder
	for i := range 160 {
		fmt.Fprintf(&sb, "\x1b[38;5;%dm[%03d]\x1b[0m \x1b[1;32mOK\x1b[0m \x1b[36mphone/termdraw.go:%d\x1b[0m frame work budget check\r\n", 32+(i%180), i, i*13)
	}
	return sb.String()
}

func newBudgetTerminalRig(t *testing.T, keyBar phone.KeyBarMode, redraws int) (*ui.Tester, *phone.App, *phonetest.Backend) {
	t.Helper()
	b := phonetest.New()
	b.Screen = budgetTerminalScreen()
	b.Panes = []dc.WindowRow{
		{ID: "w1", DisplayName: "auth-refresh", Cwd: "/home/me/src/web"},
		{ID: "w2", DisplayName: "shell", Cwd: "/home/me/src/web"},
	}
	f := phonetest.NewFiles()
	a := phone.New(b, phone.Hooks{Files: f}, phone.Settings{Notifications: true, FitPanes: true, KeyBar: keyBar})
	f.Moved = a.FilesChanged
	a.Now = func() time.Time { return phonetest.Now }
	tt := ui.NewTesterWith(a.View, 393, 852, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.SetScale(3)
	tt.SetInsets(59, 0, 34, 0)
	a.SetTab(phone.TabTerminal)
	a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	for i := range 30 {
		if i >= 30-redraws {
			a.Redraw()
		}
		tt.Frame()
	}
	if p := b.Pane("w1"); p != nil {
		p.Term().Resize(80, 36)
		_, _ = p.Term().Write([]byte("\x1b[H\x1b[2J" + budgetTerminalScreen()))
		a.Redraw()
	}
	for range 20 {
		tt.Frame()
	}
	return tt, a, b
}

func TestPaneScrollMotionBudget(t *testing.T) {
	for _, redraws := range []int{0, 16} {
		t.Run(fmt.Sprintf("%d startup updates", redraws), func(t *testing.T) {
			checkPaneCoast(t, redraws)
		})
	}
}

func checkPaneCoast(t *testing.T, redraws int) {
	tt, _, _ := newBudgetTerminalRig(t, phone.KeyBarAuto, redraws)

	tt.Touch(1, ui.TouchBegan, ui.Point{X: 196, Y: 280})
	for i := 1; i <= 8; i++ {
		y := float32(280 + i*24)
		tt.Touch(1, ui.TouchMoved, ui.Point{X: 196, Y: y})
		tt.Frame()
	}
	tt.Touch(1, ui.TouchEnded, ui.Point{X: 196, Y: 472})

	s0 := tt.Stats()
	r0 := len(tt.Remakes())
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)

	const coastFrames = 40
	requested := 0
	for range coastFrames {
		tt.Frame()
		if tt.FrameRequested() {
			requested++
		}
	}

	runtime.ReadMemStats(&m1)
	s1 := tt.Stats()
	r1 := len(tt.Remakes())

	frames := s1.Frames - s0.Frames
	if frames < coastFrames {
		t.Fatalf("pane scroll coast rendered %d/%d frames, expected continuous AnimationFrame pacing", frames, coastFrames)
	}
	if requested < coastFrames/2 {
		t.Fatalf("pane scroll coast requested next frame on only %d/%d frames", requested, coastFrames)
	}
	if shaped := s1.Shaped - s0.Shaped; shaped > coastFrames {
		t.Fatalf("pane scroll shaped %d text layouts over %d frames, want <= %d", shaped, coastFrames, coastFrames)
	}
	if meas := s1.Measured - s0.Measured; meas > 0 {
		t.Fatalf("pane scroll measured %d nodes, want 0", meas)
	}
	if arr := s1.Arranged - s0.Arranged; arr > 0 {
		t.Fatalf("pane scroll arranged %d nodes, want 0", arr)
	}
	if remakes := r1 - r0; remakes > 0 {
		t.Fatalf("pane scroll had %d remakes, want 0", remakes)
	}
	bytesPerFrame := (m1.TotalAlloc - m0.TotalAlloc) / uint64(frames)
	if bytesPerFrame > 48<<10 {
		t.Fatalf("pane scroll allocated %d B/frame, want <= %d B/frame", bytesPerFrame, 48<<10)
	}
}

func TestKeyboardMotionBudget(t *testing.T) {
	tt, _, _ := newBudgetTerminalRig(t, phone.KeyBarAlways, 0)

	s0 := tt.Stats()
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)

	const animFrames = 24
	for i := 1; i <= animFrames; i++ {
		frac := float64(i) / float64(animFrames)
		e := float32(1 - math.Pow(1-frac, 3))
		tt.SetInsets(59, 0, 34+(336-34)*e, 0)
	}
	for i := 1; i <= animFrames; i++ {
		frac := float64(i) / float64(animFrames)
		e := float32(1 - math.Pow(1-frac, 3))
		tt.SetInsets(59, 0, 336-(336-34)*e, 0)
	}

	runtime.ReadMemStats(&m1)
	s1 := tt.Stats()
	frames := max(s1.Frames-s0.Frames, 1)
	bytesPerFrame := (m1.TotalAlloc - m0.TotalAlloc) / uint64(frames)
	if bytesPerFrame > 128<<10 {
		t.Fatalf("keyboard animation allocated %d B/frame over %d frames, want <= %d B/frame", bytesPerFrame, frames, 128<<10)
	}
}

func TestChatRefreshWithAHelper(t *testing.T) {
	r := open(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].State.Agents[2].SubagentList = []dc.SubagentInfo{{ID: "one", State: "running", Description: "Check the tests"}}
		items := make([]appui.Entry, 3000)
		for i := range items {
			role := transcriptview.RoleUser
			if i%2 == 1 {
				role = transcriptview.RoleAssistant
			}
			items[i] = appui.Entry{ID: fmt.Sprint(i), Role: role, Kind: transcriptview.KindText, Text: fmt.Sprintf("Message %d", i)}
		}
		b.Talks["w4"] = appui.Page{Entries: items, Cursor: "end"}
	})
	ag := &r.b.Machines[0].State.Agents[2]
	r.a.OpenAlert(phone.Row{Machine: r.b.Machines[0].Name, Agent: ag, State: ag.State})
	r.until("the last reply", func() bool { return r.HasText("Message 2999") })
	r.settle()
	for range 2 {
		r.a.Redraw()
		r.Frame()
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range 10 {
		r.a.Redraw()
		r.Frame()
	}
	runtime.ReadMemStats(&after)
	if bytes := (after.TotalAlloc - before.TotalAlloc) / 10; bytes > 128<<10 {
		t.Fatalf("An unchanged chat allocated %d bytes per update.", bytes)
	}
}

func TestTypingInANonemptyMessage(t *testing.T) {
	r := openWith(t, aPhone, phone.Hooks{Dictate: func() (string, error) { return "", nil }})
	r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
	r.settle()
	if err := r.Focus("Add a message"); err != nil {
		t.Fatal(err)
	}
	r.Type("Check")
	r.settle()
	before := r.Stats()
	const more = " the tests"
	for _, ch := range more {
		r.Type(string(ch))
	}
	if ran := r.Stats().Bindings - before.Bindings; ran > 3*len(more) {
		t.Fatalf("%d bindings ran for %d characters.", ran, len(more))
	}
}
