package phone_test

import (
	"errors"
	"maps"
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func TestAHeldStartKeepsItsMachine(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			got := make(chan string, 4)
			r := openNew(t, d, func(b *phonetest.Backend) {
				b.On["start-agent"] = func(m string, p map[string]any) (any, error) {
					got <- m + " " + p["cwd"].(string)
					return nil, errors.New("test stopped here")
				}
			})
			r.shows("Claude has 62% left. It is full again at 18:00.")
			r.write(newField, "Fix devbox")
			for range 5 {
				time.Sleep(time.Millisecond)
				r.settle()
			}
			p := middle(r.box("Start"))
			r.Press(p, 0)
			r.Frame()
			r.b.Change(func() { r.b.Machines[0] = phonetest.Down(r.b.Machines[0]) })
			r.a.Redraw()
			r.Advance(50 * time.Millisecond)
			r.Release(p)
			r.settle()
			select {
			case dest := <-got:
				if !strings.HasPrefix(dest, "devbox ") {
					t.Errorf("pressed Start for devbox, called %s", dest)
				}
			case <-time.After(50 * time.Millisecond):
			}
		})
	}
}

// others are what can take the place of what a button acts on: a pane, a
// request of the same agent, or the machine.
var others = map[string]func(b *phonetest.Backend){
	"pane": func(b *phonetest.Backend) {
		b.Panes = []dc.WindowRow{{ID: "w1-next", DisplayName: "next"}, {ID: "w2-next", DisplayName: "other"}}
		b.Tree = &phone.Tree{Row: true, Ratio: 0.5, A: &phone.Tree{Pane: "w1-next"}, B: &phone.Tree{Pane: "w2-next"}}
		for m := range b.Machines {
			st := &b.Machines[m].State
			st.Agents, st.Items = slices.Clone(st.Agents), slices.Clone(st.Items)
			for i := range st.Agents {
				st.Agents[i].Window += "-next"
			}
			for i := range st.Items {
				st.Items[i].Window += "-next"
			}
			st.Inbox = appui.BuildInbox(st.Agents, st.Items)
		}
	},
	"request": func(b *phonetest.Backend) {
		for m := range b.Machines {
			st := &b.Machines[m].State
			st.Items = slices.Clone(st.Items)
			for i := range st.Items {
				st.Items[i].RequestID += "-next"
				st.Items[i].Summary = "approve Bash: rm -r next"
			}
			st.Inbox = appui.BuildInbox(st.Agents, st.Items)
		}
		b.Asks.PromptID += "-next"
	},
	"machine": func(b *phonetest.Backend) { b.Machines[0] = phonetest.Down(b.Machines[0]) },
}

// reads are the verbs that change nothing.
var reads = regexp.MustCompile("^(list-|get-|read-|pane-usage|agent-readiness)")

func (r *rig) buttons() []string {
	var names []string
	for _, i := range r.AccessAll() {
		if i.Role == ui.RoleButton && !i.Disabled && i.Bounds.W > 0 && !slices.Contains(names, i.Name) {
			names = append(names, i.Name)
		}
	}
	return names
}

// TestAPressStaysWithItsTarget holds each button of each page, changes what it
// acts on, and lets it go. Nothing may reach what took the place. It is for the
// buttons of tomorrow too: give one that fails its key with PressKey. It takes
// minutes, so without TUIOS_WALK=1 it walks the pages that act on what can
// change, on the phone.
func TestAPressStaysWithItsTarget(t *testing.T) {
	pages := phone.Pages()
	for _, d := range devices {
		bar := []string{}
		walk := []string{"item", "new", "pane", "talk"}
		if os.Getenv("TUIOS_WALK") != "" {
			walk = append([]string{"home"}, slices.Sorted(maps.Keys(pages))...)
		} else if d != aPhone {
			continue
		}
		for _, page := range walk {
			start := func(t *testing.T) *rig {
				r := open(t, d, (*phonetest.Backend).AnswerTasks, func(b *phonetest.Backend) {
					b.Asks = dc.Prompt{Found: true, PromptID: "p1", Message: "Which one?", Actions: []string{"text"}}
				})
				pages[page](r.a)
				for range 4 {
					r.settle()
					time.Sleep(time.Millisecond)
				}
				if page == "new" {
					r.write(newField, "Fix it")
				}
				return r
			}
			t.Run(d.name+"/"+page, func(t *testing.T) {
				names := start(t).buttons()
				if len(names) == 0 {
					t.Fatal("no button shows")
				}
				for who, swap := range others {
					var r *rig
					for _, name := range names {
						if page != "home" && slices.Contains(bar, name) {
							continue
						}
						if r == nil {
							r = start(t)
						}
						x, ok := r.AccessNamed(name)
						if !ok {
							continue
						}
						p, b := mid(x.Bounds), r.b
						machines, panes, tree, asks := slices.Clone(b.Machines), b.Panes, b.Tree, b.Asks
						r.Press(p, 0)
						r.Frame()
						b.Change(func() { swap(b) })
						r.a.Redraw()
						for range 3 {
							r.Advance(20 * time.Millisecond)
							time.Sleep(time.Millisecond)
						}
						was := len(b.Acts())
						r.Release(p)
						for range 4 {
							r.Advance(40 * time.Millisecond)
							time.Sleep(time.Millisecond)
						}
						for _, act := range b.Acts()[was:] {
							if !reads.MatchString(act) && (strings.Contains(act, "-next") || who == "machine" && !strings.Contains(act, " devbox")) {
								t.Errorf("%q was held as the %s changed, and did: %s", name, who, act)
							}
						}
						if len(b.Acts()) != was {
							r = nil
							continue
						}
						b.Change(func() { b.Machines, b.Panes, b.Tree, b.Asks = machines, panes, tree, asks })
						r.a.Redraw()
						r.Advance(300 * time.Millisecond)
						if !slices.Equal(r.buttons(), names) {
							r = nil
						}
					}
				}
				if page == "home" {
					bar = names
				}
			})
		}
	}
}
