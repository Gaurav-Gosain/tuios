//go:build motionbench

package phone_test

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strconv"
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

const (
	hz120        = 120
	dt120        = time.Second / hz120
	iphoneW      = float32(393)
	iphoneH      = float32(852)
	iphoneScale  = float32(3)
	iphoneTop    = float32(59)
	iphoneBottom = float32(34)
	iphoneKB     = float32(336)
)

func heavyScreen() string {
	var b strings.Builder
	b.Grow(32 << 10)
	for i := range 180 {
		switch i % 6 {
		case 0:
			fmt.Fprintf(&b, "\x1b[1;34m~/dev/tuios\x1b[0m \x1b[35mneon-motion\x1b[0m \x1b[32m✓\x1b[0m line %03d │ \x1b[38;5;214mperf\x1b[0m bench=%d.%02dms\r\n", i, i%9, (i*17)%100)
		case 1:
			fmt.Fprintf(&b, "\x1b[31m-\x1b[0m\tfunc (v *paneView) paint(pt *ui.Painter, rect ui.Rect) { // row %03d old path\r\n", i)
		case 2:
			fmt.Fprintf(&b, "\x1b[32m+\x1b[0m\tfunc (v *paneView) paintFast(pt *ui.Painter, rect ui.Rect) { // row %03d new\r\n", i)
		case 3:
			fmt.Fprintf(&b, "  \x1b[90m│\x1b[0m \x1b[36mTestMotionFrameBudget_%03d\x1b[0m  \x1b[32mPASS\x1b[0m  (0.%03ds)  allocs=%d\r\n", i, (i*13)%999, 40+i%50)
		case 4:
			fmt.Fprintf(&b, "  \x1b[48;2;28;34;48m\x1b[38;2;180;210;255m ╭── worker-%02d ──╮ \x1b[0m status=\x1b[1;33mrunning\x1b[0m step=%d/40\r\n", i%30+1, i%40+1)
		default:
			fmt.Fprintf(&b, "    internal/appui/termview/frame.go:%d: shaped=%d reused=%d moved=%d\r\n", 100+i, 12+i%8, 90+i%10, i%5)
		}
	}
	b.WriteString("\x1b[1;34m~/dev/tuios\x1b[0m \x1b[32m$\x1b[0m ")
	return b.String()
}

func heavyTalkEntries(steps int) []appui.Entry {
	out := make([]appui.Entry, 0, steps*2+16)
	for i := range steps {
		id := strconv.Itoa(i)
		if i%25 == 0 {
			out = append(out, appui.Entry{
				ID:   "u" + id,
				Kind: transcriptview.KindText,
				Role: transcriptview.RoleUser,
				Text: fmt.Sprintf("Turn %d: check frame pacing at 120 Hz and inspect layout/paint cost across 30 agents.", i/25+1),
			})
		}
		status := transcriptview.StatusOK
		if i == steps-1 {
			status = transcriptview.StatusRunning
		}
		out = append(out,
			appui.Entry{
				ID:     "c" + id,
				ToolID: "t" + id,
				Kind:   transcriptview.KindToolCall,
				Tool:   "Bash",
				Target: fmt.Sprintf("go test ./phone -run TestMotion_%03d", i),
				Status: status,
			},
			appui.Entry{
				ID:     "r" + id,
				ToolID: "t" + id,
				Kind:   transcriptview.KindToolResult,
				Status: status,
				Text:   fmt.Sprintf("ok  github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone  0.%03ds\n", (i*7)%999),
			},
		)
		if i%25 == 24 {
			out = append(out, appui.Entry{
				ID:   "a" + id,
				Kind: transcriptview.KindText,
				Role: transcriptview.RoleAssistant,
				Text: fmt.Sprintf("Completed pass %d. Measured median frame time, p99 tail, and allocations for `paneView.paint` and `mobile.Sheet`.", i/25+1),
			})
		}
	}
	return out
}

func heavyBackend() *phonetest.Backend {
	b := phonetest.New()
	b.Screen = heavyScreen()
	b.Panes = []dc.WindowRow{
		{ID: "w1", DisplayName: "auth-refresh", Cwd: "/home/me/src/web"},
		{ID: "w2", DisplayName: "shell", Cwd: "/home/me/src/web"},
		{ID: "w10", DisplayName: "server-logs", Cwd: "/home/me/src/web"},
		{ID: "w11", DisplayName: "test-watch", Cwd: "/home/me/src/web"},
	}

	harnesses := []string{"claude-code", "codex", "gemini"}
	m0 := &b.Machines[0].State
	for i := range 10 {
		m0.Agents = append(m0.Agents, dc.Agent{
			Window:  fmt.Sprintf("wk%d", i),
			Session: []string{"web", "api"}[i%2],
			Name:    fmt.Sprintf("worker-%02d", i+1),
			Harness: harnesses[i%len(harnesses)],
			State:   dc.AgentWorking,
			Message: fmt.Sprintf("Profiling frame step %d in internal/ui/paint.go", i+1),
			StateAt: phonetest.Ago(time.Duration(20+i*15) * time.Second),
		})
	}
	for i := range 5 {
		m0.Agents = append(m0.Agents, dc.Agent{
			Window:         fmt.Sprintf("dn%d", i),
			Session:        "web",
			Name:           fmt.Sprintf("done-%02d", i+1),
			Harness:        harnesses[i%len(harnesses)],
			State:          "done",
			FinishedUnread: i < 2,
			StateAt:        phonetest.Ago(time.Duration(10+i*5) * time.Minute),
			Meta:           map[string]any{"prompt": fmt.Sprintf("Finished task %d on web frontend.", i+1)},
		})
	}
	m1 := &b.Machines[1].State
	for i := range 6 {
		m1.Agents = append(m1.Agents, dc.Agent{
			Window:  fmt.Sprintf("id%d", i),
			Session: "tuios",
			Name:    fmt.Sprintf("idle-%02d", i+1),
			Harness: harnesses[i%len(harnesses)],
			State:   dc.AgentIdle,
			StateAt: phonetest.Ago(time.Duration(1+i) * time.Hour),
			Meta:    map[string]any{"prompt": fmt.Sprintf("Standby agent %d on laptop.", i+1)},
		})
	}
	m2 := &b.Machines[2].State
	for i := range 2 {
		m2.Agents = append(m2.Agents, dc.Agent{
			Window:  fmt.Sprintf("er%d", i),
			Session: "infra",
			Name:    fmt.Sprintf("failed-%02d", i+1),
			Harness: "claude-code",
			State:   dc.AgentErrored,
			Reason:  fmt.Sprintf("build step %d exited with status 1", i+1),
			StateAt: phonetest.Ago(time.Duration(3+i*2) * time.Minute),
		})
	}
	for i := range b.Machines {
		st := &b.Machines[i].State
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	}
	b.Talks["w4"] = appui.Page{Entries: heavyTalkEntries(140)}
	b.Talks["w9"] = appui.Page{Entries: heavyTalkEntries(60)}
	return b
}

type motionRig struct {
	tt *ui.Tester
	a  *phone.App
	b  *phonetest.Backend
}

func newMotionRig(tb testing.TB, set phone.Settings) *motionRig {
	tb.Helper()
	b := heavyBackend()
	f := phonetest.NewFiles()
	h := phone.Hooks{Files: f}
	a := phone.New(b, h, set)
	f.Moved = a.FilesChanged
	a.Now = func() time.Time { return phonetest.Now }
	tt := ui.NewTesterWith(a.View, iphoneW, iphoneH, ui.TesterOptions{Dark: true})
	tb.Cleanup(tt.Close)
	tt.SetScale(iphoneScale)
	tt.SetRefreshRate(hz120)
	tt.SetInsets(iphoneTop, 0, iphoneBottom, 0)
	for range 30 {
		tt.ProfileStepNoMem(dt120)
	}
	return &motionRig{tt: tt, a: a, b: b}
}

func findNamed(tt *ui.Tester, prefix string) (ui.Point, bool) {
	for _, info := range tt.AccessAll() {
		if strings.HasPrefix(info.Name, prefix) && !info.Offscreen && info.Bounds.W > 0 {
			return ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2}, true
		}
	}
	return ui.Point{}, false
}

func scrollHomeToWorking(tb testing.TB, r *motionRig) {
	tb.Helper()
	for range 10 {
		if _, ok := findNamed(r.tt, "billing-split"); ok {
			break
		}
		r.tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 260)
		for range 8 {
			r.tt.ProfileStepNoMem(dt120)
		}
	}
	for range 6 {
		if p, ok := findSuffix(r.tt, " more"); ok {
			r.tt.ProfileBurst(dt120, false, func() {
				r.tt.FingerDown(p)
				r.tt.FingerUp(p)
			})
			for range 60 {
				r.tt.ProfileStepNoMem(dt120)
			}
			break
		}
		r.tt.Scroll(ui.Point{X: 200, Y: 400}, 0, 180)
		for range 8 {
			r.tt.ProfileStepNoMem(dt120)
		}
	}
	for range 10 {
		if _, ok := findNamed(r.tt, "billing-split"); ok {
			break
		}
		r.tt.Scroll(ui.Point{X: 200, Y: 400}, 0, -180)
		for range 8 {
			r.tt.ProfileStepNoMem(dt120)
		}
	}
}

func findSuffix(tt *ui.Tester, suffix string) (ui.Point, bool) {
	for _, info := range tt.AccessAll() {
		if strings.HasSuffix(info.Name, suffix) && !info.Offscreen && info.Bounds.W > 0 {
			return ui.Point{X: info.Bounds.X + info.Bounds.W/2, Y: info.Bounds.Y + info.Bounds.H/2}, true
		}
	}
	return ui.Point{}, false
}

type motionCase struct {
	name string
	prep func(tb testing.TB) *motionRig
	run  func(tb testing.TB, r *motionRig, measureMem bool) []ui.FrameProfile
}

func motionCases() []motionCase {
	step := func(r *motionRig, n int, mem bool, out *[]ui.FrameProfile) {
		for range n {
			var fp ui.FrameProfile
			if mem {
				fp = r.tt.ProfileStep(dt120)
			} else {
				fp = r.tt.ProfileStepNoMem(dt120)
			}
			*out = append(*out, fp)
		}
	}
	burst := func(r *motionRig, mem bool, fn func(), out *[]ui.FrameProfile) {
		*out = append(*out, r.tt.ProfileBurst(dt120, mem, fn))
	}
	tapAt := func(p ui.Point) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			tt.FingerDown(p)
			tt.FingerUp(p)
		}
	}
	openTerminal := func(tb testing.TB, keyBar phone.KeyBarMode) *motionRig {
		r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true, KeyBar: keyBar})
		r.a.SetTab(phone.TabTerminal)
		r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
		for range 40 {
			r.tt.ProfileStepNoMem(dt120)
		}
		if p := r.b.Pane("w1"); p != nil {
			p.Term().Resize(80, 36)
			_, _ = p.Term().Write([]byte("\x1b[H\x1b[2J" + heavyScreen()))
			r.a.Redraw()
		}
		for range 30 {
			r.tt.ProfileStepNoMem(dt120)
		}
		return r
	}

	return []motionCase{
		{
			name: "menu",
			prep: func(tb testing.TB) *motionRig {
				return openTerminal(tb, phone.KeyBarAuto)
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				p, ok := findNamed(r.tt, "Project menu")
				if !ok {
					tb.Fatalf("Project menu button not found")
				}
				var out []ui.FrameProfile
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 48, mem, &out)
				burst(r, mem, func() { r.tt.Key(0, ui.KeyEscape) }, &out)
				step(r, 30, mem, &out)
				return out
			},
		},
		{
			name: "sheet",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				p, ok := findNamed(r.tt, "New")
				if !ok {
					tb.Fatalf("New button not found")
				}
				var out []ui.FrameProfile
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 60, mem, &out)
				burst(r, mem, func() { r.tt.Key(0, ui.KeyEscape) }, &out)
				step(r, 60, mem, &out)
				return out
			},
		},
		{
			name: "tab",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				for _, tab := range []string{"Projects", "More", "Home"} {
					p, ok := findNamed(r.tt, tab)
					if !ok {
						tb.Fatalf("tab %q not found", tab)
					}
					burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
					step(r, 36, mem, &out)
				}
				return out
			},
		},
		{
			name: "page",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				p, ok := findNamed(r.tt, "billing-split")
				if !ok {
					p, ok = findNamed(r.tt, "docs-sync")
				}
				if !ok {
					tb.Fatalf("agent row not found")
				}
				var out []ui.FrameProfile
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 66, mem, &out)
				back, ok := findNamed(r.tt, "Back")
				if !ok {
					tb.Fatalf("Back button not found")
				}
				burst(r, mem, func() { tapAt(back)(r.tt) }, &out)
				step(r, 66, mem, &out)
				return out
			},
		},
		{
			name: "row-move",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				swap := func() {
					st := &r.b.Machines[0].State
					if len(st.Inbox.Working) >= 4 {
						i0, i3 := st.Inbox.Working[0], st.Inbox.Working[3]
						st.Agents[i0].StateAt, st.Agents[i3].StateAt = st.Agents[i3].StateAt, st.Agents[i0].StateAt
						st.Inbox = appui.BuildInbox(st.Agents, st.Items)
					}
					r.a.Redraw()
				}
				burst(r, mem, swap, &out)
				step(r, 54, mem, &out)
				burst(r, mem, swap, &out)
				step(r, 54, mem, &out)
				return out
			},
		},
		{
			name: "tray",
			prep: func(tb testing.TB) *motionRig {
				r := openTerminal(tb, phone.KeyBarAlways)
				phonetest.Reach(r.tt, "Actions", func(d time.Duration) { r.tt.Advance(d) })
				for range 20 {
					r.tt.ProfileStepNoMem(dt120)
				}
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				p, ok := findNamed(r.tt, "Actions")
				if !ok {
					tb.Fatalf("Actions button not found")
				}
				var out []ui.FrameProfile
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 36, mem, &out)
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 30, mem, &out)
				return out
			},
		},
		{
			name: "term-tab",
			prep: func(tb testing.TB) *motionRig {
				r := openTerminal(tb, phone.KeyBarAuto)
				r.a.SetTab(phone.TabHome)
				for range 40 {
					r.tt.ProfileStepNoMem(dt120)
				}
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				p, ok := findNamed(r.tt, "Terminal")
				if !ok {
					tb.Fatalf("Terminal tab not found")
				}
				burst(r, mem, func() { tapAt(p)(r.tt) }, &out)
				step(r, 48, mem, &out)
				if back, ok := findNamed(r.tt, "Back"); ok {
					burst(r, mem, func() { tapAt(back)(r.tt) }, &out)
					step(r, 48, mem, &out)
				} else {
					burst(r, mem, func() { r.a.SetTab(phone.TabProjects) }, &out)
					step(r, 48, mem, &out)
					if proj, ok := findNamed(r.tt, "web"); ok {
						burst(r, mem, func() { tapAt(proj)(r.tt) }, &out)
						step(r, 60, mem, &out)
						if b2, ok := findNamed(r.tt, "Back"); ok {
							burst(r, mem, func() { tapAt(b2)(r.tt) }, &out)
							step(r, 60, mem, &out)
						}
					}
					burst(r, mem, func() { r.a.SetTab(phone.TabHome) }, &out)
					step(r, 36, mem, &out)
				}
				return out
			},
		},
		{
			name: "keyboard",
			prep: func(tb testing.TB) *motionRig {
				return openTerminal(tb, phone.KeyBarAlways)
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				const animFrames = 32
				for i := 1; i <= animFrames; i++ {
					t := float64(i) / float64(animFrames)
					e := float32(1 - math.Pow(1-t, 3))
					bot := iphoneBottom + (iphoneKB-iphoneBottom)*e
					burst(r, mem, func() { r.tt.SetInsets(iphoneTop, 0, bot, 0) }, &out)
				}
				step(r, 12, mem, &out)
				for i := 1; i <= animFrames; i++ {
					t := float64(i) / float64(animFrames)
					e := float32(1 - math.Pow(1-t, 3))
					bot := iphoneKB - (iphoneKB-iphoneBottom)*e
					burst(r, mem, func() { r.tt.SetInsets(iphoneTop, 0, bot, 0) }, &out)
				}
				step(r, 12, mem, &out)
				return out
			},
		},
		{
			name: "chat-scroll",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				p, ok := findNamed(r.tt, "billing-split")
				if !ok {
					tb.Fatalf("billing-split row not found")
				}
				r.tt.ProfileBurst(dt120, false, func() { tapAt(p)(r.tt) })
				for range 90 {
					r.tt.ProfileStepNoMem(dt120)
				}
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				from := ui.Point{X: 200, Y: 320}
				burst(r, mem, func() { r.tt.FingerDown(from) }, &out)
				for i := 1; i <= 14; i++ {
					y := from.Y + float32(i)*22
					burst(r, mem, func() { r.tt.FingerMove(ui.Point{X: 200, Y: y}) }, &out)
				}
				burst(r, mem, func() { r.tt.FingerUp(ui.Point{X: 200, Y: from.Y + 14*22}) }, &out)
				step(r, 48, mem, &out)
				from2 := ui.Point{X: 200, Y: 620}
				burst(r, mem, func() { r.tt.FingerDown(from2) }, &out)
				for i := 1; i <= 14; i++ {
					y := from2.Y - float32(i)*22
					burst(r, mem, func() { r.tt.FingerMove(ui.Point{X: 200, Y: y}) }, &out)
				}
				burst(r, mem, func() { r.tt.FingerUp(ui.Point{X: 200, Y: from2.Y - 14*22}) }, &out)
				step(r, 48, mem, &out)
				return out
			},
		},
		{
			name: "pane-scroll",
			prep: func(tb testing.TB) *motionRig {
				return openTerminal(tb, phone.KeyBarAlways)
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				from := ui.Point{X: 200, Y: 280}
				burst(r, mem, func() { r.tt.Touch(1, ui.TouchBegan, from) }, &out)
				for i := 1; i <= 14; i++ {
					pt := ui.Point{X: 200, Y: from.Y + float32(i)*22}
					burst(r, mem, func() { r.tt.Touch(1, ui.TouchMoved, pt) }, &out)
				}
				endPt := ui.Point{X: 200, Y: from.Y + 14*22}
				burst(r, mem, func() { r.tt.Touch(1, ui.TouchEnded, endPt) }, &out)
				step(r, 48, mem, &out)
				from2 := ui.Point{X: 200, Y: 580}
				burst(r, mem, func() { r.tt.Touch(2, ui.TouchBegan, from2) }, &out)
				for i := 1; i <= 14; i++ {
					pt := ui.Point{X: 200, Y: from2.Y - float32(i)*22}
					burst(r, mem, func() { r.tt.Touch(2, ui.TouchMoved, pt) }, &out)
				}
				endPt2 := ui.Point{X: 200, Y: from2.Y - 14*22}
				burst(r, mem, func() { r.tt.Touch(2, ui.TouchEnded, endPt2) }, &out)
				step(r, 48, mem, &out)
				return out
			},
		},
		{
			name: "pulse",
			prep: func(tb testing.TB) *motionRig {
				r := newMotionRig(tb, phone.Settings{Notifications: true, FitPanes: true})
				scrollHomeToWorking(tb, r)
				return r
			},
			run: func(tb testing.TB, r *motionRig, mem bool) []ui.FrameProfile {
				var out []ui.FrameProfile
				step(r, 120, mem, &out)
				return out
			},
		},
	}
}

func percentile(vals []int64, p float64) int64 {
	if len(vals) == 0 {
		return 0
	}
	s := slices.Clone(vals)
	slices.Sort(s)
	idx := int(math.Ceil(p/100*float64(len(s)))) - 1
	idx = max(0, min(idx, len(s)-1))
	return s[idx]
}

func summarizeFrames(name string, frames []ui.FrameProfile) string {
	var rendered []ui.FrameProfile
	for _, f := range frames {
		if f.Rendered {
			rendered = append(rendered, f)
		}
	}
	active := rendered
	if len(active) == 0 {
		active = frames
	}
	extract := func(fn func(ui.FrameProfile) int64) (p50, p99, worst int64) {
		vals := make([]int64, len(active))
		for i, f := range active {
			vals[i] = fn(f)
		}
		return percentile(vals, 50), percentile(vals, 99), percentile(vals, 100)
	}
	t50, t99, tMax := extract(func(f ui.FrameProfile) int64 { return f.Total.Microseconds() })
	b50, _, bMax := extract(func(f ui.FrameProfile) int64 { return f.Build.Microseconds() })
	l50, _, lMax := extract(func(f ui.FrameProfile) int64 { return f.Layout.Microseconds() })
	p50, _, pMax := extract(func(f ui.FrameProfile) int64 { return f.Paint.Microseconds() })
	po50, _, poMax := extract(func(f ui.FrameProfile) int64 { return f.Post.Microseconds() })
	sh50, _, shMax := extract(func(f ui.FrameProfile) int64 { return f.TextShape.Microseconds() })
	g50, _, gMax := extract(func(f ui.FrameProfile) int64 { return f.GPU.Microseconds() })
	m50, m99, mMax := extract(func(f ui.FrameProfile) int64 { return int64(f.Mallocs) })
	ab50, _, abMax := extract(func(f ui.FrameProfile) int64 { return int64(f.AllocBytes) })

	var sumGC uint32
	var sumGCPause time.Duration
	var sumPainted, sumReused, sumMoved, sumMeasured, sumArranged, sumShaped, sumBindings, sumHovers, sumRestyled, sumLayers, sumRemakes int
	var sumLayouts uint64
	var sumInst, sumBatch, sumReplay, sumCanv, sumMasks int
	for _, f := range active {
		sumGC += f.NumGC
		sumGCPause += f.GCPause
		sumPainted += f.Stats.Painted
		sumReused += f.Stats.Reused
		sumMoved += f.Stats.Moved
		sumMeasured += f.Stats.Measured
		sumArranged += f.Stats.Arranged
		sumShaped += f.Stats.Shaped
		sumBindings += f.Stats.Bindings
		sumHovers += f.Stats.Hovers
		sumRestyled += f.Stats.Restyled
		sumLayers += f.Stats.Layers
		sumRemakes += f.Remakes
		sumLayouts += f.LayoutsMade
		sumInst += f.GPUInstances
		sumBatch += f.GPUBatches
		sumReplay += f.GPUReplayed
		sumCanv += f.GPUCanvases
		sumMasks += f.GPUMasks
	}
	n := len(active)
	return fmt.Sprintf(
		"%-11s frames=%3d/%3d | total(us) p50=%5d p99=%5d max=%5d | build=%4d/%4d lay=%4d/%4d paint=%4d/%4d post=%4d/%4d shape=%4d/%4d gpu=%4d/%4d | allocs p50=%4d p99=%5d max=%5d B=%5d/%6d | gc=%d(%dus) | avg: paint=%d reuse=%d move=%d meas=%d arr=%d shp=%d layMade=%.1f bind=%d hov=%d resty=%d lyr=%d rmk=%d inst=%d bch=%d rpl=%d cnv=%d msk=%d",
		name, len(rendered), len(frames),
		t50, t99, tMax,
		b50, bMax, l50, lMax, p50, pMax, po50, poMax, sh50, shMax, g50, gMax,
		m50, m99, mMax, ab50, abMax,
		sumGC, sumGCPause.Microseconds(),
		sumPainted/n, sumReused/n, sumMoved/n, sumMeasured/n, sumArranged/n, sumShaped/n, float64(sumLayouts)/float64(n),
		sumBindings/n, sumHovers/n, sumRestyled/n, sumLayers/n, sumRemakes, sumInst/n, sumBatch/n, sumReplay/n, sumCanv, sumMasks,
	)
}

func imageHash(tt *ui.Tester) string {
	img := tt.Image()
	sum := sha256.Sum256(img.Pix)
	return hex.EncodeToString(sum[:8])
}

func TestMotionProfile120Hz(t *testing.T) {
	for _, mc := range motionCases() {
		t.Run(mc.name, func(t *testing.T) {
			r := mc.prep(t)
			frames := mc.run(t, r, true)
			for range 60 {
				r.tt.ProfileStepNoMem(dt120)
			}
			hash := imageHash(r.tt)
			t.Logf("%s | end_sha=%s", summarizeFrames(mc.name, frames), hash)
		})
	}
}

func BenchmarkMotion120Hz(b *testing.B) {
	for _, mc := range motionCases() {
		b.Run(mc.name, func(b *testing.B) {
			r := mc.prep(b)
			b.ReportAllocs()
			b.ResetTimer()
			var totalInst, totalPainted, totalShaped, totalMasks, rendered int
			for b.Loop() {
				frames := mc.run(b, r, false)
				for _, f := range frames {
					if f.Rendered {
						rendered++
						totalInst += f.GPUInstances
						totalPainted += f.Stats.Painted
						totalShaped += f.Stats.Shaped
						totalMasks += f.GPUMasks
					}
				}
			}
			b.StopTimer()
			if rendered > 0 {
				b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(rendered), "ns/frame")
				b.ReportMetric(float64(totalPainted)/float64(rendered), "painted/frame")
				b.ReportMetric(float64(totalShaped)/float64(rendered), "shaped/frame")
				b.ReportMetric(float64(totalInst)/float64(rendered), "gpu_inst/frame")
				b.ReportMetric(float64(totalMasks)/float64(rendered), "masks/frame")
			}
		})
	}
}

func walkBackend() *phonetest.Backend {
	b := heavyBackend()
	m0 := &b.Machines[0].State
	for i := range m0.Agents {
		if m0.Agents[i].Window == "w4" {
			subs := make([]dc.SubagentInfo, 15)
			for j := range 15 {
				subs[j] = dc.SubagentInfo{
					ID:          fmt.Sprintf("sub-%02d", j+1),
					Type:        "Explore",
					Description: fmt.Sprintf("Explore helper %02d", j+1),
					State:       "running",
					StartedAt:   phonetest.Ago(time.Duration(30+j*10) * time.Second),
					Now:         fmt.Sprintf("Inspecting module %d", j+1),
				}
			}
			m0.Agents[i].Subagents = 15
			m0.Agents[i].SubagentList = subs
		}
	}
	if len(m0.Items) < 3 {
		m0.Items = append(m0.Items, dc.AttentionItem{
			Session: "api",
			Window:  "wk0",
			Kind:    "needs_input",
			Summary: "Approve retry-policy backoff cap?",
			Since:   phonetest.Ago(2 * time.Minute),
		})
	}
	m0.Inbox = appui.BuildInbox(m0.Agents, m0.Items)
	return b
}

func newWalkRig(tb testing.TB, set phone.Settings) *motionRig {
	tb.Helper()
	b := walkBackend()
	f := phonetest.NewFiles()
	h := phone.Hooks{Files: f}
	a := phone.New(b, h, set)
	f.Moved = a.FilesChanged
	a.Now = func() time.Time { return phonetest.Now }
	tt := ui.NewTesterWith(a.View, iphoneW, iphoneH, ui.TesterOptions{Dark: true})
	tb.Cleanup(tt.Close)
	tt.SetScale(iphoneScale)
	tt.SetRefreshRate(hz120)
	tt.SetInsets(iphoneTop, 0, iphoneBottom, 0)
	for range 30 {
		tt.ProfileStepNoMem(dt120)
	}
	return &motionRig{tt: tt, a: a, b: b}
}

func TestWalkSlowFramesAndMemory(t *testing.T) {
	type slowFrame struct {
		motion string
		idx    int
		fp     ui.FrameProfile
	}
	var slow []slowFrame
	record := func(name string, frames []ui.FrameProfile) {
		for i, f := range frames {
			if f.Rendered && f.Total > 8333*time.Microsecond {
				slow = append(slow, slowFrame{motion: name, idx: i, fp: f})
			}
		}
		t.Logf("%s", summarizeFrames(name, frames))
	}
	step := func(r *motionRig, n int, out *[]ui.FrameProfile) {
		for range n {
			*out = append(*out, r.tt.ProfileStep(dt120))
		}
	}
	burst := func(r *motionRig, fn func(), out *[]ui.FrameProfile) {
		*out = append(*out, r.tt.ProfileBurst(dt120, true, fn))
	}
	tapAt := func(p ui.Point) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			tt.FingerDown(p)
			tt.FingerUp(p)
		}
	}

	{
		r := newWalkRig(t, phone.Settings{Notifications: true, FitPanes: true})
		scrollHomeToWorking(t, r)
		p, ok := findNamed(r.tt, "billing-split")
		if !ok {
			t.Fatal("billing-split not found")
		}
		var out []ui.FrameProfile
		burst(r, func() { tapAt(p)(r.tt) }, &out)
		step(r, 66, &out)
		record("open-chat(15-helpers)", out)

		var scOut []ui.FrameProfile
		burst(r, func() { r.tt.FingerDown(ui.Point{X: 196, Y: 320}) }, &scOut)
		for i := 1; i <= 14; i++ {
			y := float32(320 + i*26)
			burst(r, func() { r.tt.FingerMove(ui.Point{X: 196, Y: y}) }, &scOut)
		}
		burst(r, func() { r.tt.FingerUp(ui.Point{X: 196, Y: 684}) }, &scOut)
		step(r, 96, &scOut)
		record("chat-scroll(15-helpers)", scOut)
	}

	{
		r := newWalkRig(t, phone.Settings{Notifications: true, FitPanes: true, KeyBar: phone.KeyBarAlways})
		r.a.SetTab(phone.TabTerminal)
		r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w2", Title: "shell"}, false)
		for range 40 {
			r.tt.ProfileStepNoMem(dt120)
		}
		if p := r.b.Pane("w2"); p != nil {
			p.Term().Resize(80, 36)
			_, _ = p.Term().Write([]byte("\x1b[H\x1b[2J" + heavyScreen()))
			r.a.Redraw()
		}
		for range 30 {
			r.tt.ProfileStepNoMem(dt120)
		}

		var kbOut []ui.FrameProfile
		for i := 1; i <= 32; i++ {
			frac := float64(i) / 32.0
			e := float32(1 - math.Pow(1-frac, 3))
			bot := iphoneBottom + (iphoneKB-iphoneBottom)*e
			burst(r, func() { r.tt.SetInsets(iphoneTop, 0, bot, 0) }, &kbOut)
		}
		step(r, 12, &kbOut)
		for i := 1; i <= 32; i++ {
			frac := float64(i) / 32.0
			e := float32(1 - math.Pow(1-frac, 3))
			bot := iphoneKB - (iphoneKB-iphoneBottom)*e
			burst(r, func() { r.tt.SetInsets(iphoneTop, 0, bot, 0) }, &kbOut)
		}
		step(r, 12, &kbOut)
		record("keyboard(walk)", kbOut)

		var clOut []ui.FrameProfile
		if mp, ok := findNamed(r.tt, "Project menu"); ok {
			burst(r, func() { tapAt(mp)(r.tt) }, &clOut)
			step(r, 24, &clOut)
		}
		if cp, ok := findNamed(r.tt, "Close the pane"); ok {
			burst(r, func() { tapAt(cp)(r.tt) }, &clOut)
			step(r, 48, &clOut)
		} else {
			phonetest.Reach(r.tt, "Actions", func(d time.Duration) { r.tt.Advance(d) })
			if ap, ok := findNamed(r.tt, "Actions"); ok {
				burst(r, func() { tapAt(ap)(r.tt) }, &clOut)
				step(r, 24, &clOut)
			}
			if cp, ok := findNamed(r.tt, "Close pane"); ok {
				burst(r, func() { tapAt(cp)(r.tt) }, &clOut)
				step(r, 48, &clOut)
			}
		}
		record("close-pane", clOut)
	}

	for _, mc := range motionCases() {
		switch mc.name {
		case "sheet", "menu", "tray", "tab", "term-tab", "pane-scroll":
			r := mc.prep(t)
			record(mc.name, mc.run(t, r, true))
		}
	}

	slices.SortFunc(slow, func(a, b slowFrame) int {
		if a.fp.Total > b.fp.Total {
			return -1
		}
		if a.fp.Total < b.fp.Total {
			return 1
		}
		return 0
	})
	t.Logf("=== FRAMES OVER 8.33 ms (%d total, worst first) ===", len(slow))
	for _, s := range slow {
		f := s.fp
		t.Logf("SLOW %-23s f#%03d total=%6.2fms (build=%.2f lay=%.2f shape=%.2f paint=%.2f gpu=%.2f post=%.2f) allocs=%d B=%.1fKB meas=%d arr=%d shp=%d pnt=%d layM=%d rmk=%d bind=%d cnv=%d msk=%d",
			s.motion, s.idx,
			float64(f.Total.Microseconds())/1000,
			float64(f.Build.Microseconds())/1000,
			float64(f.Layout.Microseconds())/1000,
			float64(f.TextShape.Microseconds())/1000,
			float64(f.Paint.Microseconds())/1000,
			float64(f.GPU.Microseconds())/1000,
			float64(f.Post.Microseconds())/1000,
			f.Mallocs, float64(f.AllocBytes)/1024,
			f.Stats.Measured, f.Stats.Arranged, f.Stats.Shaped, f.Stats.Painted,
			f.LayoutsMade, f.Remakes, f.Stats.Bindings, f.GPUCanvases, f.GPUMasks)
	}

	measureMem := func(label string) runtime.MemStats {
		runtime.GC()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		t.Logf("MEM %-28s HeapAlloc=%.2f MiB  HeapInuse=%.2f MiB  HeapObjects=%d",
			label, float64(ms.HeapAlloc)/(1<<20), float64(ms.HeapInuse)/(1<<20), ms.HeapObjects)
		return ms
	}

	rMem := newWalkRig(t, phone.Settings{Notifications: true, FitPanes: true, KeyBar: phone.KeyBarAuto})
	for range 30 {
		rMem.tt.ProfileStepNoMem(dt120)
	}
	mRest := measureMem("at-rest (30 agents, 0 panes)")

	rMem.b.Panes = rMem.b.Panes[:0]
	for i := range 10 {
		id := fmt.Sprintf("p%d", i+1)
		rMem.b.Panes = append(rMem.b.Panes, dc.WindowRow{ID: id, DisplayName: fmt.Sprintf("pane-%02d", i+1), Cwd: "/home/me/src/web"})
	}
	rMem.a.SetTab(phone.TabTerminal)
	for i := range 10 {
		id := fmt.Sprintf("p%d", i+1)
		rMem.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: id, Title: fmt.Sprintf("pane-%02d", i+1)}, false)
		for range 15 {
			rMem.tt.ProfileStepNoMem(dt120)
		}
		if p := rMem.b.Pane(id); p != nil {
			p.Term().Resize(80, 36)
			_, _ = p.Term().Write([]byte("\x1b[H\x1b[2J" + heavyScreen()))
			rMem.a.Redraw()
		}
		for range 10 {
			rMem.tt.ProfileStepNoMem(dt120)
		}
	}
	m10 := measureMem("with-10-open-panes (80x36)")
	deltaMB := float64(int64(m10.HeapAlloc)-int64(mRest.HeapAlloc)) / (1 << 20)
	t.Logf("MEM delta (10 panes - rest) = %.2f MiB (%.2f MiB/pane)", deltaMB, deltaMB/10)
	runtime.KeepAlive(rMem)
}

func TestMemoryFootprint(t *testing.T) {
	measure := func(label string) runtime.MemStats {
		runtime.GC()
		runtime.GC()
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		t.Logf("ISO_MEM %-30s HeapAlloc=%.2f MiB  HeapInuse=%.2f MiB  Sys=%.2f MiB  HeapObjects=%d",
			label, float64(ms.HeapAlloc)/(1<<20), float64(ms.HeapInuse)/(1<<20), float64(ms.Sys)/(1<<20), ms.HeapObjects)
		return ms
	}
	r := newWalkRig(t, phone.Settings{Notifications: true, FitPanes: true, KeyBar: phone.KeyBarAuto})
	for range 30 {
		r.tt.ProfileStepNoMem(dt120)
	}
	mRest := measure("at-rest (30 agents, 15 helpers)")

	r.b.Panes = r.b.Panes[:0]
	for i := range 10 {
		id := fmt.Sprintf("p%d", i+1)
		r.b.Panes = append(r.b.Panes, dc.WindowRow{ID: id, DisplayName: fmt.Sprintf("pane-%02d", i+1), Cwd: "/home/me/src/web"})
	}
	r.a.SetTab(phone.TabTerminal)
	for i := range 10 {
		id := fmt.Sprintf("p%d", i+1)
		r.a.Open(phone.Route{Machine: "devbox", Session: "web", Window: id, Title: fmt.Sprintf("pane-%02d", i+1)}, false)
		for range 15 {
			r.tt.ProfileStepNoMem(dt120)
		}
		if p := r.b.Pane(id); p != nil {
			p.Term().Resize(80, 36)
			_, _ = p.Term().Write([]byte("\x1b[H\x1b[2J" + heavyScreen()))
			r.a.Redraw()
		}
		for range 10 {
			r.tt.ProfileStepNoMem(dt120)
		}
	}
	m10 := measure("with-10-open-panes (80x36)")
	deltaMB := float64(int64(m10.HeapAlloc)-int64(mRest.HeapAlloc)) / (1 << 20)
	t.Logf("ISO_MEM delta (10 panes - rest) = %.2f MiB (%.2f MiB/pane)", deltaMB, deltaMB/10)
	runtime.KeepAlive(r)
}
