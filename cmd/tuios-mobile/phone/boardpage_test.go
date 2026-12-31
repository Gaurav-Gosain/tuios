package phone_test

import (
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func openBoard(r *rig) {
	r.t.Helper()
	if r.b.Tasks == nil {
		r.b.AnswerTasks()
	}
	r.a.SetTab(phone.TabMore)
	r.settle()
	for _, i := range r.AccessAll() {
		if strings.HasPrefix(i.Name, "Board, ") {
			r.tap(i.Name)
			return
		}
	}
	r.tap("Open the board")
}

func (r *rig) tabOf(col string) string {
	for _, i := range r.AccessAll() {
		if i.Role == ui.RoleTab && strings.HasPrefix(i.Name, col+", ") {
			return i.Name
		}
	}
	return ""
}

func (r *rig) column(name string) {
	r.t.Helper()
	if tab := r.tabOf(name); tab != "" {
		r.tap(tab)
	}
}

func theBoard(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	r := open(t, d, append([]func(*phonetest.Backend){(*phonetest.Backend).AnswerTasks}, prep...)...)
	openBoard(r)
	return r
}

func (r *rig) in(col, title string) {
	r.t.Helper()
	r.column(col)
	r.shows(title)
}

func (r *rig) notIn(title string) {
	r.t.Helper()
	for _, i := range r.AccessAll() {
		if strings.HasPrefix(i.Name, "More for "+title) && !i.Offscreen && i.Bounds.W > 0 {
			r.t.Fatalf("%q shows at %v", title, i.Bounds)
		}
	}
}

func (r *rig) spot(name string) ui.Point {
	r.t.Helper()
	for _, i := range r.AccessAll() {
		if strings.HasPrefix(i.Name, name) && i.Bounds.W > 0 && !i.Offscreen {
			return ui.Point{X: i.Bounds.X + i.Bounds.W/2, Y: i.Bounds.Y + i.Bounds.H/2}
		}
	}
	r.t.Fatalf("%q does not show", name)
	return ui.Point{}
}

func (r *rig) carry(from ui.Point, to string) {
	r.t.Helper()
	r.FingerDown(from)
	r.Advance(800 * time.Millisecond)
	r.FingerMove(ui.Point{X: from.X, Y: from.Y - 20})
	r.Advance(100 * time.Millisecond)
	p := r.spot(to)
	r.FingerMove(p)
	r.Advance(200 * time.Millisecond)
	r.FingerUp(p)
	r.settle()
}

func TestBoardShowsWhatNeedsYouFirst(t *testing.T) {
	r := theBoard(t, aPhone)
	r.shows("Refresh the login before it ends")
	r.sees("Fix the upload test that fails now and then")
	r.notIn("Split the billing service")
	r.in("At work", "Split the billing service")
	r.sees("Editing internal/billing/split.go")
	r.in("Finished", "Count retries in the rate limiter")
	r.sees("Finished at 06:41")
	r.sees("Finished yesterday")
}

func TestBoardOfATabletShowsEveryColumn(t *testing.T) {
	r := theBoard(t, aTablet)
	for _, title := range []string{"Add a dark mode to the settings page", "Split the billing service", "Refresh the login before it ends", "Keep the theme after a reload", "Update the packages"} {
		r.shows(title)
	}
}

func TestCardStartsAnAgent(t *testing.T) {
	var calls []caught
	r := theBoard(t, aPhone, func(b *phonetest.Backend) { catch(b, "start-agent", &calls) })
	r.in("To do", "Add a dark mode to the settings page")
	r.tap("Start an agent: Add a dark mode to the settings page")
	r.shows("New agent")
	r.shows("62% left. Full again at 18:00.")
	r.tap("Start")
	r.shows("Gave it your message")
	if len(calls) != 1 || calls[0].params["task"] != "t1" || calls[0].params["cwd"] != "/home/me/src/web" {
		t.Fatalf("started %+v", calls)
	}
	r.back()
	r.in("To do", "Write down how the invoices round their sums")
	r.notIn("Add a dark mode to the settings page")
	r.tap("Start an agent: Write down how the invoices round their sums")
	r.in("At work", "Write down how the invoices round their sums")
	r.hides("New agent")
	if len(calls) != 2 || calls[1].params["task"] != "t2" || calls[1].params["cwd"] != "/home/me/src/api" {
		t.Errorf("the second card did not start at once: %+v", calls)
	}
	r.tap("Undo")
	r.until("the agent closes", func() bool { return r.did("close-window") })
}

func TestCardStartKeepsTheTextOfNew(t *testing.T) {
	r := theBoard(t, aPhone)
	r.tap("Back")
	r.tap("New")
	r.write(newField, "Limit the login route")
	r.tap("Close")
	openBoard(r)
	r.in("To do", "Add a dark mode to the settings page")
	r.tap("Start an agent: Add a dark mode to the settings page")
	r.shows("62% left. Full again at 18:00.")
	r.hides("Limit the login route")
	r.tap("Start")
	r.shows("Gave it your message")
	r.back()
	r.back()
	r.tap("New")
	r.sees("Limit the login route")
}

func TestCardButtonsLeadToTheAgent(t *testing.T) {
	r := theBoard(t, aPhone)
	r.shows("Refresh the login before it ends")
	r.tap("Answer: Refresh the login before it ends")
	r.hides("Finished")
	r.back()
	r.in("Review", "Keep the theme after a reload")
	r.tap("See changes: Keep the theme after a reload")
	r.hides("Finished")
	r.back()
	r.sees("Keep the theme after a reload")
}

func TestMoveACardAndUndo(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("Review", "Keep the theme after a reload")
	r.tap("More for Keep the theme after a reload")
	r.tap("Finished")
	r.shows("Moved to Finished")
	r.in("Finished", "Keep the theme after a reload")
	r.tap("Undo")
	r.until("the card is back", func() bool { return r.did("set-task-stage") })
	r.in("Review", "Keep the theme after a reload")
}

func TestJoinUndoAfterAnotherMove(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		finish := b.On["finish-task"]
		b.On["finish-task"] = func(m string, p map[string]any) (any, error) {
			out, err := finish(m, p)
			if err == nil {
				b.ChangeTask(m, "t6", func(c *dc.Task) {
					c.Stage = dc.StageDoing
					c.StageAt += 1000
					c.Holder = &dc.TaskHolder{Window: "w9"}
				})
			}
			return out, err
		}
	})
	r.in("Review", "Keep the theme after a reload")
	r.tap("More for Keep the theme after a reload")
	r.tap("Finished")
	r.shows("Moved to Finished")
	r.tap("Undo")
	r.until("Undo reports the later change", func() bool { return r.HasText("The card changed. Undo skipped it.") })
	if r.did("set-task-stage") || r.did("claim-task") {
		t.Fatal("Undo sent a change for another pane")
	}
	if c := r.b.Tasks["devbox"][5]; c.Stage != dc.StageDoing || c.Holder == nil || c.Holder.Window != "w9" {
		t.Fatalf("Undo changed the card: %+v", c)
	}
}

func TestCarryACardWithAFinger(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := theBoard(t, d)
			r.in("Review", "Keep the theme after a reload")
			to := "Finished"
			if d.name == aTablet.name {
				to = "Count retries in the rate limiter"
			}
			r.carry(r.spot("Keep the theme after a reload"), to)
			r.shows("Moved to Finished")
			if !r.did("finish-task") {
				t.Errorf("calls %q", r.b.Calls())
			}
		})
	}
}

func TestCarryToAtWorkStartsAnAgent(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("To do", "Add a dark mode to the settings page")
	r.carry(r.spot("Add a dark mode to the settings page"), "At work, ")
	r.shows("New agent")
}

func TestCarryToNeedsYouDoesNothing(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("To do", "Add a dark mode to the settings page")
	r.carry(r.spot("Add a dark mode to the settings page"), "Needs you, ")
	r.sees("Add a dark mode to the settings page")
	if r.did("set-task-stage") {
		t.Error("the card moved")
	}
}

func TestFailedMovePutsTheCardBack(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.On["finish-task"] = func(string, map[string]any) (any, error) { return nil, errors.New("The check of this board failed.") }
	})
	r.in("Review", "Keep the theme after a reload")
	r.tap("More for Keep the theme after a reload")
	r.tap("Finished")
	r.shows("The request failed. Check the connection and try again.")
	r.in("Review", "Keep the theme after a reload")
}

func TestAddAndDeleteACard(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("To do", "Add a card")
	r.tap("Add a card")
	r.write("What do you want done?", "Check the links in the docs\nAll of them.")
	r.tap("Add")
	r.shows("Check the links in the docs")
	r.tap("More for Check the links in the docs")
	r.shows("All of them.")
	r.tap("Delete the card")
	r.shows("Deleted Check the links in the docs")
	r.tap("Undo")
	r.until("the card is back", func() bool { _, ok := r.AccessNamed("More for Check the links in the docs"); return ok })
}

func TestEmptyBoard(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) { b.Tasks = map[string][]dc.Task{} })
	r.shows("No cards yet")
	r.tap("Add a card")
	r.sees("Project")
	r.sees("api")
}

func TestBoardNamesTheMachineThatIsAway(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) { b.Machines[2] = phonetest.Down(b.Machines[2]) })
	r.shows("build-01 does not answer.")
	r.shows("Refresh the login before it ends")
}

func TestBoardOfOneProjectOrTeam(t *testing.T) {
	r := theBoard(t, aPhone, (*phonetest.Backend).AddTeam)
	r.shows("Refresh the login before it ends")
	r.tap("Show: All")
	r.tap("api")
	r.shows("Fix the upload test that fails now and then")
	r.hides("Refresh the login before it ends")
	r.tap("Show: api")
	r.tap("auth-refresh, and its agents")
	r.shows("Refresh the login before it ends")
	r.hides("Fix the upload test that fails now and then")
	r.in("At work", "Split the billing service")
	r.hides("Bring the docs up to date")
}

func TestBoardFollowsTheMachine(t *testing.T) {
	r := theBoard(t, aPhone)
	r.in("At work", "Split the billing service")
	r.b.ChangeTask("devbox", "t3", func(c *dc.Task) { c.Stage = dc.StageReview })
	r.until("the card moves", func() bool { r.a.Redraw(); return r.tabOf("At work") == "At work, 1" })
	r.in("Review", "Split the billing service")
}

// TestBoardOfADeviceThatOnlyLooks: the board says before a touch that this
// device may not change the cards, and nothing changes them.
func TestBoardOfADeviceThatOnlyLooks(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.Machines[0].Rights = phone.Rights{May: map[string]bool{"write": false, "open": false}, Table: "[hosts.my-phone]"}
	})
	r.shows("devbox does not let this device change its cards.")
	r.in("To do", "Add a dark mode to the settings page")
	r.hold(r.spot("Add a dark mode to the settings page"))
	r.hides("Move to Finished")
	r.tap("Copy the title")
	r.tap("More for Add a dark mode to the settings page")
	for _, n := range []string{"Finished", "Delete the card"} {
		_ = r.Click(n)
		r.settle()
	}
	for _, verb := range []string{"set-task-stage", "remove-task", "add-task"} {
		if r.did(verb) {
			t.Errorf("%s ran without the right", verb)
		}
	}
}

// TestNewCardShowsAtOnce: the card is there before its machine has it, and a
// card that the machine refuses gives its text back.
func TestNewCardShowsAtOnce(t *testing.T) {
	gate, refuse := make(chan struct{}), false
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		was := b.On["add-task"]
		b.On["add-task"] = func(m string, p map[string]any) (any, error) {
			<-gate
			if refuse {
				return nil, errors.New("the disk is full")
			}
			return was(m, p)
		}
	})
	add := func(text string) {
		t.Helper()
		r.in("To do", "Add a card")
		r.tap("Add a card")
		r.write("What do you want done?", text)
		r.tap("Add")
		r.sees(text)
		r.sees("Saving")
		if r.named("More for " + text) {
			t.Error("a card that is not saved has a menu")
		}
	}
	add("Check the links")
	gate <- struct{}{}
	r.until("the card is saved", func() bool { return !r.HasText("Saving") && r.named("More for Check the links") })
	refuse = true
	add("Check the pictures")
	gate <- struct{}{}
	r.until("the card is gone", func() bool { return !r.HasText("Saving") })
	r.settle()
	r.tap("Add a card")
	r.sees("Check the pictures")
}

// TestCardWithoutItsAgent says that nothing is known of the agent, in place of
// an empty line.
func TestCardWithoutItsAgent(t *testing.T) {
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.ChangeTask("devbox", "t3", func(c *dc.Task) { c.Holder.Window = "gone" })
	})
	r.in("At work", "Split the billing service")
	r.sees("No news from this agent")
}

// TestAddStaysWithItsProject: the sheet of a new card is open, and another
// project takes the name of the chosen one. The card goes to the project that
// the person chose, and to none when that one ended.
func TestAddStaysWithItsProject(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			var added asked
			r := theBoard(t, d, func(b *phonetest.Backend) {
				b.Machines = b.Machines[:1]
				b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "web", ID: "s1"}}
				b.Tasks = map[string][]dc.Task{}
				add := b.On["add-task"]
				added = ask(b, "add-task", nil)
				seen := b.On["add-task"]
				b.On["add-task"] = func(m string, p map[string]any) (any, error) {
					_, _ = seen(m, p)
					return add(m, p)
				}
			})
			r.tap("Add a card")
			r.write("What do you want done?", "Work for the first project")
			r.sessions(dc.SessionRow{Name: "web", ID: "s2"})
			r.sees("web: This project ended. Look at the list of projects.")
			r.tap("Add")
			added.none(t)
			r.sees("Work for the first project")
			r.sessions(dc.SessionRow{Name: "web", ID: "s2"}, dc.SessionRow{Name: "renamed", ID: "s1"})
			r.tap("Add")
			if p := added.next(r); p["session"] != "renamed" {
				t.Errorf("the card went to %v", p["session"])
			}
		})
	}
}

// TestAddAfterTheMachineStartsAgain: the machine starts again while the sheet of
// a new card is open. The text stays, and the person chooses the project again.
func TestAddAfterTheMachineStartsAgain(t *testing.T) {
	var added asked
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.Machines = b.Machines[:1]
		b.Machines[0].State.Daemon = "one"
		b.Machines[0].State.Sessions = []dc.SessionRow{{Name: "web", ID: "s1"}}
		b.Tasks = map[string][]dc.Task{}
		added = ask(b, "add-task", nil)
	})
	r.tap("Add a card")
	r.write("What do you want done?", "Work on one")
	r.b.Change(func() {
		st := &r.b.Machines[0].State
		st.Daemon = "two"
		st.Opened++
		st.Read = st.Opened
	})
	r.a.Redraw()
	r.settle()
	r.sees("tuios on devbox started again. Choose the project again.")
	r.tap("Add")
	added.none(t)
	r.sees("Work on one")
	r.tap("web")
	r.hides("tuios on devbox started again. Choose the project again.")
	r.tap("Add")
	if p := added.next(r); p["session"] != "web" || p["if_session_id"] != "s1" {
		t.Errorf("the card went to %v", p)
	}
}

// TestAnotherPaneTakesTheCard: another pane takes the card between the last look
// and the change. The card stays as that pane has it.
func TestAnotherPaneTakesTheCard(t *testing.T) {
	var taken atomic.Bool
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		get := b.On["get-task"]
		b.On["get-task"] = func(m string, p map[string]any) (any, error) {
			was, err := get(m, p)
			if taken.Load() {
				b.ChangeTask(m, p["id"].(string), func(c *dc.Task) { c.Holder = &dc.TaskHolder{Window: "w9"} })
			}
			return was, err
		}
	})
	r.in("Review", "Keep the theme after a reload")
	r.tap("More for Keep the theme after a reload")
	taken.Store(true)
	r.tap("Finished")
	r.until("the app says so", func() bool { return r.HasText("Not done: The card changed. Open it again and check who holds it.") })
	if c := r.b.Tasks["devbox"][5]; c.Stage != dc.StageReview || c.Holder.Window != "w9" {
		t.Errorf("the card is %+v", c)
	}
}

// TestAnOlderDaemonKeepsItsCards: a daemon that cannot compare gets no change
// that stays. The app gives the command that helps. A change of the stage goes,
// without the conditions.
func TestAnOlderDaemonKeepsItsCards(t *testing.T) {
	var gone, done, staged asked
	copied := ""
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		b.OldDaemon = true
		gone, done, staged = ask(b, "remove-task", nil), ask(b, "finish-task", nil), ask(b, "set-task-stage", nil)
	})
	r.a.Hooks.Copy = func(s string) { copied = s }
	const words = "Update tuios on devbox to do this from here."
	r.in("Review", "Keep the theme after a reload")
	r.tap("More for Keep the theme after a reload")
	r.tap("Finished")
	r.until("the app says so", func() bool { return r.HasText(words) })
	r.tap("Copy the command")
	r.until("the command is copied", func() bool { return r.HasText("Copied. Run it on devbox.") })
	if copied != "tuios update" {
		t.Errorf("the app copied %q", copied)
	}
	r.in("To do", "Add a dark mode to the settings page")
	r.tap("More for Add a dark mode to the settings page")
	r.tap("Delete the card")
	r.until("the app says so again", func() bool { return r.HasText(words) })
	done.none(t)
	gone.none(t)
	r.tap("More for Add a dark mode to the settings page")
	r.tap("Review")
	if p := staged.next(r); p["stage"] != dc.StageReview || p["if_stage_at"] != nil || p["if_session_id"] != nil {
		t.Errorf("the stage went as %v", p)
	}
}

// TestDeleteLeavesAnotherCard: the card behind the open sheet is another one
// now, under the same number. Delete leaves it.
func TestDeleteLeavesAnotherCard(t *testing.T) {
	var gone asked
	r := theBoard(t, aPhone, func(b *phonetest.Backend) { gone = ask(b, "remove-task", nil) })
	r.b.Change(func() { r.b.Tasks["devbox"][0].Title = "Another card" })
	r.in("To do", "Add a dark mode to the settings page")
	r.tap("More for Add a dark mode to the settings page")
	r.tap("Delete the card")
	r.until("the app says so", func() bool { return r.HasText("Not deleted: The card changed. Open it again and check who holds it.") })
	gone.none(t)
}

func TestBoardReadsOnlyWhileVisible(t *testing.T) {
	for _, where := range []string{"background", "other tab"} {
		t.Run(where, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				r := theBoard(t, aPhone)
				r.shows("Refresh the login before it ends")
				if where == "background" {
					r.a.SetAway(true)
				} else {
					r.a.SetTab(phone.TabHome)
				}
				r.settle()
				synctest.Wait()
				before := len(r.called("list-tasks"))
				r.b.ChangeTask("devbox", "t4", func(c *dc.Task) { c.Title = "Refresh the login now" })
				r.a.Redraw()
				r.settle()
				synctest.Wait()
				if n := len(r.called("list-tasks")) - before; n != 0 {
					t.Errorf("The hidden board sent %d requests.", n)
				}
				if where == "background" {
					r.a.SetAway(false)
				} else {
					r.a.SetTab(phone.TabMore)
				}
				r.shows("Refresh the login now")
			})
		})
	}
}

func TestBoardRetriesFailedRead(t *testing.T) {
	var ready atomic.Bool
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		read := b.On["list-tasks"]
		b.On["list-tasks"] = func(m string, args map[string]any) (any, error) {
			if m == "devbox" && !ready.Load() {
				return nil, errors.New("Cannot read the cards.")
			}
			return read(m, args)
		}
	})
	r.shows("Try again")
	r.sees("devbox · The request failed. Check the connection and try again.")
	ready.Store(true)
	r.tap("Try again")
	r.in("Needs you", "Refresh the login before it ends")
	r.hides("Try again")
}

func TestBoardShowsUnknownCountsUntilTheCardsArrive(t *testing.T) {
	var ready atomic.Bool
	r := theBoard(t, aPhone, func(b *phonetest.Backend) {
		read := b.On["list-tasks"]
		b.On["list-tasks"] = func(m string, args map[string]any) (any, error) {
			if !ready.Load() {
				return nil, errors.New("Cannot read the cards.")
			}
			return read(m, args)
		}
	})
	r.shows("Try again")
	for _, col := range []string{"To do", "At work", "Needs you", "Review", "Finished"} {
		if got := r.tabOf(col); got != col+", count unavailable" {
			t.Errorf("Missing cards give %q for %s", got, col)
		}
	}
	r.column("Needs you")
	r.hides("Nothing needs you.")
	ready.Store(true)
	r.tap("Try again")
	r.until("The count did not update.", func() bool { return r.tabOf("Needs you") == "Needs you, 2" })
}

func TestBoardKeepsPlaceAcrossRotation(t *testing.T) {
	for _, d := range []device{anIPhone, {name: "tablet", w: 1024, h: 768, top: 24, bottom: 20}} {
		t.Run(d.name, func(t *testing.T) {
			r := theBoard(t, d, func(b *phonetest.Backend) {
				for i := range 10 {
					task := b.Tasks["devbox"][0]
					task.ID = "extra-" + string(rune('a'+i))
					task.Title = "Review chapter " + string(rune('A'+i))
					b.Tasks["devbox"] = append(b.Tasks["devbox"], task)
				}
			})
			r.column("To do")
			r.settle()
			r.Scroll(ui.Point{X: 181, Y: 405}, 0, 485)
			r.settle()
			visible := func() map[string]float32 {
				items := map[string]float32{}
				for _, v := range r.AccessAll() {
					if !v.Offscreen && v.Bounds.H > 35 && strings.HasPrefix(v.Name, "More for Review chapter ") {
						items[v.Name] = v.Bounds.Y
					}
				}
				return items
			}
			before := visible()
			if len(before) == 0 || before["More for Review chapter A"] > 0 {
				t.Fatalf("could not scroll: %v", before)
			}
			r.Resize(d.h, d.w)
			r.settle()
			if tab, ok := r.AccessByRole(ui.RoleTab, r.tabOf("To do")); !ok || !tab.Selected {
				t.Fatal("rotation moved away from the column the person scrolled")
			}
			r.Resize(d.w, d.h)
			r.settle()
			after := visible()
			for name, y := range before {
				if diff := after[name] - y; diff > 1 || diff < -1 {
					t.Fatalf("cards moved after rotation: %v to %v", before, after)
				}
			}
		})
	}
}
