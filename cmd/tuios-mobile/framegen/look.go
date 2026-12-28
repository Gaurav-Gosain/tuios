//go:build mygo0

package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

var lookSizes = []struct {
	name string
	w, h int
}{{"tablet", 1280, 800}, {"tablet-tall", 800, 1280}, {"split", 640, 800}, {"phone", 393, 852}}

func crowd(f *fixture) {
	names := []string{"customer-dashboard-redesign-2026", "api", "infra-terraform-production-eu-west", "docs", "payments-reconciliation-service"}
	st := &f.machines[0].State
	st.Sessions = nil
	for i := range 40 {
		n := names[i%len(names)]
		if i >= len(names) {
			n = fmt.Sprintf("%s-%d", n, i)
		}
		st.Sessions = append(st.Sessions, dc.SessionRow{Name: n, Dir: "/home/me/work/clients/northwind/" + n})
	}
	states := []string{dc.AgentWorking, dc.AgentIdle, "done"}
	for i := range 24 {
		st.Agents = append(st.Agents, dc.Agent{Window: fmt.Sprintf("c%d", i), Session: names[i%len(names)], Name: names[i%len(names)] + "-migration", Harness: []string{"claude-code", "codex", "gemini", "opencode"}[i%4],
			State: states[i%3], StateAt: ago(time.Duration(i+1) * time.Hour), Message: "Move the invoice totals to the new ledger and keep the old report working for a month"})
	}
	st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	f.machines[1].Name = "gauge-workstation-basement-office"
}

var wideScreen = strings.Join([]string{
	esc + "[32m●" + esc + "[0m The check in Stale used < and not <=, so a token at exactly 29 seconds",
	"  never refreshed. I changed the check and added a test for that age.",
	"",
	esc + "[32m●" + esc + "[0m " + esc + "[1mBash" + esc + "[0m(go test ./internal/auth/... -run Refresh -count=1)",
	"  ⎿  ok   github.com/northwind/web/internal/auth          0.412s",
	"     ok   github.com/northwind/web/internal/auth/session  0.087s",
	"",
	esc + "[32m●" + esc + "[0m All tests pass. The token now refreshes 30 seconds before it expires.",
	"",
	esc + "[2m" + strings.Repeat("─", 80) + esc + "[0m",
	"> ",
	esc + "[2m" + strings.Repeat("─", 80) + esc + "[0m",
	esc + "[2m  main  internal/auth/token.go                              42% context left" + esc + "[0m" + esc + "[11;3H",
}, "\r\n")

func hold(tt *ui.Tester, x, y float32) {
	tt.FingerDown(x, y)
	tt.Frame()
	tt.Advance(900 * time.Millisecond)
	tt.Frame()
	tt.FingerUp(x, y)
	tt.Frame()
}

func lookShots(click func(tt *ui.Tester, name string)) []shot {
	tab := func(t phone.Tab) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) { a.SetTab(t) }
	}
	session := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabSessions)
		a.Open(phone.Route{Kind: 1, Machine: "devbox", Session: "web", Title: "web"}, false)
	}
	pane := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabSessions)
		a.Open(phone.Route{Kind: 0, Machine: "devbox", Session: "web", Window: "w1", Title: "auth-refresh", Harness: "claude-code"}, false)
	}
	calm := func(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			f.machines[0].State.Items = nil
			f.machines[0].State.Agents[0].State = dc.AgentIdle
			prep(a, f)
		}
	}
	busy := func(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) { crowd(f); prep(a, f) }
	}
	talk := func(a *phone.App, f *fixture) { a.OpenAgent("devbox", "web", "w1") }
	machine := func(a *phone.App, f *fixture) {
		a.SetTab(phone.TabMachines)
		a.Open(phone.Route{Kind: 5, Machine: "laptop", Title: "laptop"}, false)
	}
	tap := func(names ...string) func(tt *ui.Tester) {
		return func(tt *ui.Tester) {
			for _, n := range names {
				click(tt, n)
				tt.Advance(400 * time.Millisecond)
				tt.Frame()
			}
		}
	}
	var out []shot
	each := func(name string, prep func(a *phone.App, f *fixture), act func(tt *ui.Tester)) {
		for _, z := range lookSizes {
			out = append(out, shot{name: "look-" + name + "-" + z.name, w: z.w, h: z.h, prep: prep, act: act})
		}
	}
	each("inbox", tab(phone.TabInbox), nil)
	each("inbox-busy", busy(tab(phone.TabInbox)), nil)
	each("inbox-new", func(a *phone.App, f *fixture) { f.machines = nil }, nil)
	each("inbox-clear", func(a *phone.App, f *fixture) {
		for i := range f.machines {
			f.machines[i].State = appui.State{Up: true}
		}
	}, nil)
	each("inbox-failed", tab(phone.TabInbox), func(tt *ui.Tester) {
		tt.Scroll(200, 500, 0, 2000)
		tt.Advance(time.Second)
		tt.Frame()
		tap("relation users_v2 already exists")(tt)
	})
	each("talk-latest", talk, func(tt *ui.Tester) {
		list, _ := tt.AccessByRole(ui.RoleList, "")
		tt.Scroll(list.Bounds.X+list.Bounds.W/2, 300, 0, -500)
		tt.Frame()
	})
	each("inbox-filter", tab(phone.TabInbox), tap("Machine: All machines"))
	each("inbox-one-filter", func(a *phone.App, f *fixture) { f.machines = f.machines[:1] }, tap("Machine: devbox"))
	each("agents", tab(phone.TabAgents), nil)
	each("agents-busy", busy(tab(phone.TabAgents)), nil)
	each("agents-filter", busy(tab(phone.TabAgents)), tap("Machine: All machines"))
	each("agents-search", tab(phone.TabAgents), tap("Search"))
	each("sessions", tab(phone.TabSessions), nil)
	each("sessions-busy", busy(tab(phone.TabSessions)), nil)
	each("sessions-new", tab(phone.TabSessions), tap("New session"))
	each("session", session, nil)
	settle := func(tt *ui.Tester) {
		for range 6 {
			time.Sleep(20 * time.Millisecond)
			tt.Frame()
			tt.Advance(300 * time.Millisecond)
		}
		tt.Frame()
	}
	each("bare", bare(session), settle)
	each("bare-folder", bare(session), func(tt *ui.Tester) {
		settle(tt)
		tap("Open in /home/me/work/billing")(tt)
	})
	each("bare-looks", onlyLooks(bare(session)), settle)
	each("bare-offline", bare(func(a *phone.App, f *fixture) {
		f.machines[0] = offline(f.machines[0])
		session(a, f)
	}), settle)
	each("session-menu", session, tap("Session menu"))
	each("session-rename", session, func(tt *ui.Tester) {
		tap("Session menu", "Rename the session")(tt)
		low := float32(300)
		if w, _ := tt.Access("Sessions"); w.Bounds.Y < 400 {
			low = 340
		}
		tt.SetInsets(24, 0, low, 0)
		tt.Frame()
	})
	each("session-end", session, func(tt *ui.Tester) {
		tap("Session menu", "End the session")(tt)
		time.Sleep(20 * time.Millisecond)
		tt.Frame()
	})
	each("session-split", session, tap("Split"))
	each("pane", calm(pane), nil)
	each("pane-wide", func(a *phone.App, f *fixture) { f.wide = true; calm(pane)(a, f) }, nil)
	each("pane-ask", pane, nil)
	each("pane-menu", calm(pane), tap("Pane menu"))
	for _, k := range []struct {
		name string
		h    int
		low  float32
	}{{"bars", 752, 0}, {"keyboard", 752, 330}} {
		out = append(out, shot{name: "look-room-menu-" + k.name, w: 1280, h: k.h, prep: calm(pane), act: func(tt *ui.Tester) {
			tt.SetInsets(24, 0, k.low, 0)
			tt.Frame()
			tap("Pane menu")(tt)
		}}, shot{name: "look-room-end-" + k.name, w: 1280, h: k.h, prep: calm(pane), act: func(tt *ui.Tester) {
			tt.SetInsets(24, 0, k.low, 0)
			tt.Frame()
			tap("Pane menu", "Larger text", "Larger text")(tt)
			tt.Scroll(1100, 300, 0, 2000)
			tt.Frame()
			tt.Advance(time.Second)
			tt.Frame()
		}})
	}
	each("pane-split", calm(pane), tap("Split"))
	each("pane-close", calm(pane), tap("Pane menu", "Close the pane"))
	each("pane-find", calm(pane), tap("Pane menu", "Find in pane"))
	each("pane-hold", calm(pane), func(tt *ui.Tester) {
		if n, ok := tt.Access("Pane menu"); ok {
			hold(tt, n.Bounds.X-60, n.Bounds.Y+260)
		}
	})
	keys := func(name string, prep func(a *phone.App, f *fixture), act func(tt *ui.Tester)) {
		for _, z := range []struct {
			name string
			w, h int
			low  float32
		}{{"tablet", 1280, 752, 330}, {"tablet-tall", 800, 1232, 340}, {"phone", 393, 852, 300}} {
			out = append(out, shot{name: "look-keys-" + name + "-" + z.name, w: z.w, h: z.h, prep: prep, act: func(tt *ui.Tester) {
				tt.SetInsets(24, 0, z.low, 0)
				tt.Frame()
				tt.Advance(time.Second)
				tt.Frame()
				if act != nil {
					act(tt)
				}
				tt.Advance(time.Second)
				tt.Frame()
			}})
		}
	}
	works := func(prep func(a *phone.App, f *fixture)) func(a *phone.App, f *fixture) {
		return func(a *phone.App, f *fixture) {
			calm(prep)(a, f)
			f.wide = true
			f.machines[0].State.Agents[0].State = dc.AgentWorking
		}
	}
	keys("agent", works(pane), nil)
	keys("actions", works(pane), tap("Actions"))
	keys("prefix", works(pane), tap("Actions", "Prefix"))
	var asked *fixture
	keys("asks", func(a *phone.App, f *fixture) { asked = f; pane(a, f) }, func(tt *ui.Tester) {
		asked.later = 2 * time.Second
		tt.Advance(2 * time.Second)
		tt.Frame()
	})
	keys("ctrl", works(pane), func(tt *ui.Tester) {
		click(tt, "ctrl")
		tt.Frame()
		click(tt, "ctrl")
	})
	keys("session", works(session), func(tt *ui.Tester) {
		if _, ok := tt.Access("Actions"); ok {
			tap("Actions")(tt)
		}
	})
	keys("session-right", works(session), func(tt *ui.Tester) {
		if _, ok := tt.Access("Actions"); ok {
			tt.FingerDown(1150, 250)
			tt.FingerUp(1150, 250)
			tt.Frame()
			tap("Actions")(tt)
		}
	})
	keys("arrows", works(pane), func(tt *ui.Tester) {
		if _, ok := tt.Access("Arrows"); ok {
			tap("Arrows")(tt)
		}
	})
	each("talk", talk, nil)
	each("talk-menu", calm(talk), tap("Conversation menu"))
	each("talk-mail", calm(talk), tap("Conversation menu", "Messages"))
	each("talk-checkpoints", calm(talk), tap("Conversation menu", "Checkpoints"))
	each("machines", tab(phone.TabMachines), nil)
	each("machine", machine, nil)
	each("machine-forget", machine, tap("Forget this machine"))
	each("settings", tab(phone.TabSettings), nil)
	each("settings-keys", tab(phone.TabSettings), tap("Hardware shortcuts"))
	each("inbox-hold", tab(phone.TabInbox), func(tt *ui.Tester) {
		if n, ok := tt.Find("migrations"); ok {
			hold(tt, n.X+20, n.Y+10)
		}
	})
	return out
}
