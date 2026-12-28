package main

import (
	"errors"
	"log"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// walkShots are the states in which a walk through the app found something out of
// reach: under the tabs, under the keyboard, or without its name.
func walkShots() []shot {
	const tabsHigh = 600
	steps := func(names ...string) func(*ui.Tester) {
		return func(tt *ui.Tester) {
			for _, name := range names {
				for _, i := range tt.AccessAll() {
					if strings.HasPrefix(i.Name, name) && i.Role == ui.RoleButton {
						name = i.Name
						if low := i.UnclippedBounds.Y + i.UnclippedBounds.H; low > tabsHigh {
							tt.Scroll(ui.Point{X: 180, Y: 400}, 0, low-tabsHigh)
							settle(tt)
						}
						break
					}
				}
				click(name)(tt)
				settle(tt)
			}
		}
	}
	more := func(prep ...func(*phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return func(a *phone.App, b *phonetest.Backend) {
			for _, fn := range prep {
				fn(b)
			}
			a.SetTab(phone.TabMore)
		}
	}
	nobody := func(b *phonetest.Backend) { b.Machines = nil }
	shells := func(b *phonetest.Backend) {
		st := &b.Machines[0].State
		st.Agents = append([]dc.Agent{{Window: "9b0f7dc1aa", Session: "web", Name: "Terminal 9b0f7dc1", State: dc.AgentIdle, StateAt: phonetest.Ago(0)}}, st.Agents...)
	}
	const home = "/private/var/folders/w6/hzb0jzqd647bzm2v_kg5k6k80000gn/T/home"
	deep := func(b *phonetest.Backend) {
		for i := range b.Machines {
			for j := range b.Machines[i].State.Sessions {
				ss := &b.Machines[i].State.Sessions[j]
				ss.Cwd = home + "/src/clients/north/services/" + ss.Name
			}
		}
	}
	named := func(a *phone.App, b *phonetest.Backend) {
		st := &b.Machines[0].State
		for i := range st.Agents {
			if st.Agents[i].State == dc.AgentNeedsInput {
				st.Agents[i].Name = "refactor-the-authentication-layer"
			}
		}
		for i := range st.Items {
			st.Items[i].Name = "refactor-the-authentication-layer"
		}
		a.OpenAlert(phone.BuildInbox(b.Machines, "").Working[0])
	}
	takesNone := func(f *phonetest.Files) {
		f.Access["devbox"] = files.Access{Files: true, Roots: []string{"~/Downloads/tuios"}}
	}
	return []shot{
		{name: "walk-messages", act: func(tt *ui.Tester) {
			steps("billing-split", "Conversation menu", "Messages")(tt)
		}},
		{name: "walk-messages-keys", act: func(tt *ui.Tester) {
			steps("billing-split", "Conversation menu", "Messages")(tt)
			for _, i := range tt.AccessAll() {
				if i.Role == ui.RoleTextField {
					tt.ClickAt(i.Bounds.Center())
				}
			}
			keyboard()
		}},
		{name: "walk-takes-none", prep: more(), files: takesNone, act: steps("Files", "web")},
		{name: "walk-takes", prep: more(), files: func(f *phonetest.Files) {
			takesNone(f)
			f.Tree["/home/me/Downloads/tuios"] = nil
			f.Received = &files.Access{Files: true, Write: true, Roots: []string{"~/Downloads/tuios"}}
		}, act: steps("Files", "web", "Open ~/Downloads/tuios")},
		{name: "walk-takes-refused", prep: more(), files: func(f *phonetest.Files) {
			takesNone(f)
			f.Refused = errors.New("devbox cannot make this folder. The disk is read only.")
		}, act: steps("Files", "web", "Open ~/Downloads/tuios")},
		{name: "walk-send", prep: more(shells), act: steps("Files", "web", "README.md", "Send to an agent")},
		{name: "walk-send-shared", prep: func(a *phone.App, b *phonetest.Backend) {
			shells(b)
			a.Incoming([]files.Taken{{Name: "drawing.png", Path: "/app/out/drawing.png", Size: 412_000}}, nil)
		}},
		{name: "walk-paths", prep: more(deep), files: func(f *phonetest.Files) { f.Home = home }, act: steps("Files")},
		{name: "walk-ask-name", prep: named, act: func(tt *ui.Tester) {
			for _, i := range tt.AccessAll() {
				if i.Role == ui.RoleButton && strings.HasPrefix(i.Name, "refactor-the-authentication-layer ") {
					click(i.Name)(tt)
					return
				}
			}
		}},
		{name: "walk-pill", prep: func(a *phone.App, b *phonetest.Backend) {
			st := &b.Machines[0].State
			st.Items = slices.DeleteFunc(st.Items, func(it dc.AttentionItem) bool { return it.Session == "web" })
			st.Inbox = appui.BuildInbox(st.Agents, st.Items)
			a.SetTab(phone.TabTerminal)
		}, act: steps("shell")},
		{name: "walk-home-look", act: steps("Change the look of Home", "By project")},
		{name: "walk-address-keys", prep: func(_ *phone.App, b *phonetest.Backend) {
			b.OnAdd = func(string, string) (string, error) {
				return "", errors.New("Not connected. Join the same Wi-Fi network as devbox.local. Check that devbox.local is on.")
			}
		}, act: func(tt *ui.Tester) {
			clicks("More", "Add a machine", "Type an address")(tt)
			if f, ok := tt.AccessByRole(ui.RoleTextField, "Address"); ok {
				tt.ClickAt(f.Bounds.Center())
			}
			tt.Type("qa\x40devbox.local")
			if err := tt.Click("Connect"); err != nil {
				log.Print(err)
			}
			settle(tt)
			keyboard()
		}},
		{name: "walk-board-empty", prep: more(nobody), act: steps("Board")},
		{name: "walk-files-empty", prep: more(nobody), act: steps("Files")},
	}
}
