package phone_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestHomeOutboxLayouts(t *testing.T) {
	for _, d := range devices {
		for _, view := range []string{"needs-you", "projects", "ask", "offline", "cached", "idle", "none"} {
			t.Run(d.name+"/"+view, func(t *testing.T) {
				h := kept()
				copied := ""
				h.Copy = func(s string) { copied = s }
				r := openSet(t, d, h, phone.Settings{HomeView: view}, func(b *phonetest.Backend) {
					switch view {
					case "ask":
						b.AnswerStarts()
					case "cached":
						b.Machines = b.Machines[:1]
						b.Machines[0] = phonetest.Down(b.Machines[0])
					case "offline", "idle":
						b.Machines = b.Machines[:1]
						b.Machines[0].State = appui.State{Up: true}
						if view == "offline" {
							b.Machines[0] = phonetest.Down(b.Machines[0])
						}
					case "none":
						b.Machines = nil
					}
				})
				r.hides("Outbox")
				target := func(name string) {
					t.Helper()
					b := r.box(name)
					if b.H < 44 || b.W < 44 || b.X < 0 || b.X+b.W > d.w || b.Y < d.top || b.Y+b.H > d.h-d.bottom {
						t.Fatalf("%q at %v", name, b)
					}
					for _, act := range r.b.Acts() {
						verb, _, _ := strings.Cut(act, " ")
						switch verb {
						case "pane-usage", "agent-readiness", "list-conversations":
						default:
							t.Fatalf("%s: unexpected call %q", name, act)
						}
					}
				}
				row := phone.Row{Machine: "lab", Agent: &dc.Agent{Name: "reader", Harness: "codex", Window: "w8", Session: "web"}}
				if err := r.a.KeepUnsent(row, "report", "The pane is closed."); err != nil {
					t.Fatal(err)
				}
				r.SetPreferences(ui.Preferences{TextScale: 1.8})
				r.settle()
				target("Outbox, 1 message")
				if view == "offline" || view == "cached" {
					retry := r.box("Try again")
					if r.box("Outbox, 1 message").Y < retry.Y+retry.H {
						t.Fatal("Outbox must follow Try again")
					}
				}
				r.tap("Outbox, 1 message")
				target("Copy: report")
				target("Delete: report")
				r.tap("Copy: report")
				if copied != "report" {
					t.Fatal("copy failed")
				}
				target("Back")
				r.tap("Back")
				target("Outbox, 1 message")
			})
		}
	}
}

func TestHomeLargeOutboxAfterRotation(t *testing.T) {
	for _, view := range []string{"needs-you", "projects", "ask"} {
		t.Run(view, func(t *testing.T) {
			r := openSet(t, device{"small", 320, 640, 24, 0, 16, 0}, kept(), phone.Settings{HomeView: view})
			r.SetPreferences(ui.Preferences{TextScale: 1.8})
			row := phone.Row{Machine: "lab", Agent: &dc.Agent{Name: "reader", Harness: "codex", Window: "w8", Session: "web"}}
			for i := range 200 {
				if err := r.a.KeepUnsent(row, fmt.Sprintf("report %d", i), "The pane is closed."); err != nil {
					t.Fatal(err)
				}
			}
			r.settle()
			if view == "ask" {
				r.Scroll(ui.Point{X: 140, Y: 80}, 0, 160)
				r.settle()
			}
			item, ok := r.AccessNamed("Outbox, 200 messages")
			if !ok || item.UnclippedBounds.H > 72 {
				t.Fatalf("Outbox must fit on one line: %v", item.UnclippedBounds)
			}
			r.tap("Outbox, 200 messages")
			r.sees("report 0")
			r.Resize(768, 1024)
			r.settle()
			r.Resize(1024, 768)
			r.settle()
			r.Scroll(ui.Point{X: 800, Y: 500}, 0, 200000)
			r.settle()
			r.tap("Delete: report 199")
			r.tap("Back")
			r.sees("199")
		})
	}
}
