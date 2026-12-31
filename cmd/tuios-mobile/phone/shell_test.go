package phone_test

import (
	"image/color"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type device struct {
	name                     string
	w, h                     float32
	top, right, bottom, left float32
}

var (
	aPhone  = device{"phone", 402, 874, 62, 0, 34, 0}
	aTablet = device{"tablet", 1376, 1032, 32, 0, 20, 0}
	devices = []device{aPhone, aTablet}
)

type rig struct {
	*ui.Tester
	t *testing.T
	a *phone.App
	b *phonetest.Backend
	f *phonetest.Files
}

func open(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	return openWith(t, d, phone.Hooks{}, prep...)
}

func openWith(t *testing.T, d device, h phone.Hooks, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	return openSet(t, d, h, phone.Settings{Notifications: true}, prep...)
}

func openSet(t *testing.T, d device, h phone.Hooks, set phone.Settings, prep ...func(*phonetest.Backend)) *rig {
	t.Helper()
	r := newRig(t, h, set, prep...)
	r.Tester = ui.NewTesterWith(r.a.View, d.w, d.h, ui.TesterOptions{Dark: true})
	t.Cleanup(r.Close)
	r.SetInsets(d.top, d.right, d.bottom, d.left)
	r.settle()
	return r
}

func newRig(t *testing.T, h phone.Hooks, set phone.Settings, prep ...func(*phonetest.Backend)) *rig {
	b := phonetest.New()
	for _, fn := range prep {
		fn(b)
	}
	f := phonetest.NewFiles()
	h.Files = f
	a := phone.New(b, h, set)
	f.Moved = a.FilesChanged
	a.Now = func() time.Time { return phonetest.Now }
	return &rig{nil, t, a, b, f}
}

// Keep the window and its fonts across a series of sizes. Remount the app
// so each case starts with its own navigation, input and backend.
func testWindow(t *testing.T) func(*testing.T, device, ...func(*phonetest.Backend)) *rig {
	current := ui.NewSignal[*phone.App](nil)
	tt := ui.NewTesterWith(func() {
		ui.DynamicOn(current.Get, func(a *phone.App) {
			if a != nil {
				a.View()
			}
		})
	}, aPhone.w, aPhone.h, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	return func(t *testing.T, d device, prep ...func(*phonetest.Backend)) *rig {
		r := newRig(t, phone.Hooks{}, phone.Settings{Notifications: true}, prep...)
		r.Tester = tt
		tt.Burst(func() {
			tt.Resize(d.w, d.h)
			tt.SetInsets(d.top, d.right, d.bottom, d.left)
			tt.SetPreferences(ui.Preferences{})
		})
		current.Set(r.a)
		t.Cleanup(func() {
			r.a.SetAway(true)
			tt.Frame()
			current.Set(nil)
			tt.Frame()
		})
		r.settle()
		return r
	}
}

func (r *rig) settle() { r.Advance(time.Second) }

func (r *rig) until(what string, ok func() bool) {
	r.t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); r.settle() {
		if time.Now().After(end) {
			r.t.Fatalf("%s: %q", what, r.Texts())
		}
		runtime.Gosched()
	}
}

func (r *rig) tap(name string) {
	r.t.Helper()
	if err := r.touch(name); err != nil {
		r.t.Fatal(err)
	}
	r.settle()
}

func (r *rig) touch(name string) error {
	phonetest.Reach(r.Tester, name, func(d time.Duration) { r.Advance(d) })
	err := r.Click(name)
	for i := 0; err != nil && i < 8 && (r.HasText(name) || r.named(name)); i++ {
		r.Scroll(ui.Point{X: 180, Y: 300}, 0, 160)
		r.settle()
		err = r.Click(name)
	}
	return err
}

func (r *rig) named(name string) bool {
	_, ok := r.AccessNamed(name)
	return ok
}

func (r *rig) back() bool {
	took := r.Back()
	r.settle()
	return took
}

func (r *rig) sees(text string) {
	r.t.Helper()
	if !r.HasText(text) {
		r.t.Fatalf("%q does not show, but these do: %q", text, r.Texts())
	}
}

func (r *rig) hides(text string) {
	r.t.Helper()
	if r.HasText(text) {
		r.t.Fatalf("%q shows", text)
	}
}

type screen struct {
	name string
	show func(*rig)
}

var screens = []screen{
	{"home", func(*rig) {}},
	{"conversation", func(r *rig) { r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0]) }},
	{"question", func(r *rig) { r.a.OpenAlert(*phone.BuildInbox(r.b.Machines, "").Decision) }},
	{"new", func(r *rig) {
		r.b.AnswerStarts()
		r.tap("New")
		r.shows("62% left. Full again at 18:00.")
	}},
	{"new agents", func(r *rig) {
		r.b.AnswerStarts()
		r.tap("New")
		r.shows("62% left. Full again at 18:00.")
		r.typing(300)
		r.tap("Agent: Claude")
	}},
	{"new folder", func(r *rig) { r.b.AnswerStarts(); r.tap("New"); r.tap("Another folder") }},
	{"new browse", func(r *rig) {
		r.b.AnswerStarts()
		r.tap("New")
		r.tap("Another folder")
		r.tap("All folders on devbox")
		r.shows("Documents")
	}},
	{"board", openBoard},
	{"board card", func(r *rig) {
		openBoard(r)
		const more = "More for Refresh the login before it ends"
		r.until("the board has no cards", func() bool { _, ok := r.AccessNamed(more); return ok })
		r.tap(more)
	}},
	{"board add", func(r *rig) {
		openBoard(r)
		r.until("The board did not load.", func() bool { return r.tabOf("To do") != "" || r.named("Add a card") })
		r.column("To do")
		r.tap("Add a card")
	}},
	{"messages", func(r *rig) { phone.Pages()["messages"](r.a) }},
	{"projects", func(r *rig) { r.a.SetTab(phone.TabProjects) }},
	{"terminal", func(r *rig) { r.a.SetTab(phone.TabTerminal) }},
	{"more", func(r *rig) { r.a.SetTab(phone.TabMore) }},
	{"add a machine", func(r *rig) { r.tap("More"); r.tap("Add a machine") }},
	{"address", func(r *rig) { r.tap("More"); r.tap("Add a machine"); r.tap("Type an address") }},
	{"comparing", func(r *rig) {
		(&pairing{hold: make(chan struct{})}).on(r.b)
		r.a.OpenLink("tuios://pair?x")
		r.waits("482 913")
	}},
	{"name in use", func(r *rig) {
		(&pairing{fail: []error{phone.ErrNameInUse}}).on(r.b)
		r.a.OpenLink("tuios://pair?x")
		r.waits("Name of this device")
	}},
	{"machine", func(r *rig) { r.b.Machines[0].Rights = allows("list"); r.machine("devbox") }},
	{"machine away", func(r *rig) { downAt(0)(r.b); r.machine("devbox") }},
	{"no machine", func(r *rig) { r.b.Machines = nil; r.a.Redraw() }},
	{"no agent", func(r *rig) {
		for i := range r.b.Machines {
			m := &r.b.Machines[i]
			m.State.Agents, m.State.Items, m.State.Inbox = nil, nil, appui.Inbox{}
		}
		r.a.Redraw()
	}},
	{"no answer", func(r *rig) { allDown(r.b); r.a.Redraw() }},
	{"files", func(r *rig) { r.walk("More", "Files") }},
	{"folder", func(r *rig) { r.f.Set(phonetest.Copying()[:2]); r.walk("More", "Files", "web") }},
	{"changed", func(r *rig) { r.walk("More", "Files", "web", "Changed") }},
	{"find", func(r *rig) { r.walk("More", "Files", "web", "Find a file in web") }},
	{"file-menu", func(r *rig) { r.walk("More", "Files", "web", "More for README.md") }},
	{"locked", func(r *rig) { r.walk("More", "Files", "infra") }},
	{"code", func(r *rig) { r.walk("More", "Files", "web", "Changed", "token.go") }},
	{"changes", func(r *rig) { r.walk("More", "Files", "web", "Changed", "token.go", "Changes") }},
	{"readme", func(r *rig) { r.walk("More", "Files", "web", "README.md") }},
	{"picture", func(r *rig) { r.walk("More", "Files", "web", "login-screen.png") }},
	{"send", func(r *rig) { r.walk("More", "Files", "web", "README.md", "Send to an agent") }},
	{"choose-folder", func(r *rig) { r.walk("More", "Files", "web", "More for README.md", "Copy to a folder", "laptop") }},
	{"transfers", func(r *rig) { r.f.Set(phonetest.Copying()); r.walk("More", "Transfers") }},
	{"tailscale", func(r *rig) { openTailnet(r, phonetest.SignedIn()) }},
	{"tailscale-sign-in", func(r *rig) {
		openTailnet(r, phone.TailnetState{Phase: phone.TailnetSignIn, Asked: true, Page: phonetest.SignInPage})
	}},
	{"settings", func(r *rig) { r.settings() }},
	{"key order", func(r *rig) { r.settings("Key order") }},
	{"notifications", func(r *rig) { r.settings("Notifications") }},
	{"shortcuts", func(r *rig) { r.settings("Keyboard shortcuts") }},
	{"pane", func(r *rig) { showPane(r) }},
	{"pane tray", func(r *rig) {
		r.a.Set(func(s *phone.Settings) { s.KeyBar = phone.KeyBarAlways })
		showPane(r)
		r.tap("Actions")
	}},
	{"pane search", func(r *rig) {
		showPane(r)
		if _, ok := r.AccessNamed("Menu of auth-refresh"); ok {
			r.tap("Menu of auth-refresh")
			r.tap("Find in pane")
			return
		}
		r.tap("Pane menu")
		if r.named("Pane actions") {
			r.tap("Pane actions")
		}
		r.tap("Find")
	}},
	{"actions", func(r *rig) { r.a.SetTab(phone.TabMore); r.settle(); r.tap("Search all actions") }},
}

func showPane(r *rig) {
	r.a.Open(phone.Route{Kind: phone.RoutePane, Machine: "devbox", Session: "web", Window: "w1", Title: "reader", Harness: "claude-code"}, false)
	r.settle()
}

func onEach(t *testing.T, fn func(t *testing.T, r *rig, d device)) {
	mount := testWindow(t)
	for _, d := range devices {
		for _, sc := range screens {
			t.Run(d.name+"/"+sc.name, func(t *testing.T) {
				r := mount(t, d)
				sc.show(r)
				r.settle()
				fn(t, r, d)
			})
		}
	}
}

func touchable(i ui.AccessInfo) bool {
	switch i.Role {
	case ui.RoleButton, ui.RoleTab, ui.RoleLink, ui.RoleSwitch, ui.RoleCheckBox, ui.RoleTextField, ui.RoleMenuItem, ui.RoleMenuButton:
		return !i.Offscreen && i.Bounds.W > 0
	}
	return false
}

var barKeys = []string{"Stop", "Mode", "Ctrl", "Left", "Up", "Down", "Right", "Tab", "Esc", "Alt", "^C", "Home", "End", "PgUp", "PgDn", "Inbox", "Actions", "Keyboard"}

func TestTouchTargets(t *testing.T) {
	onEach(t, func(t *testing.T, r *rig, d device) {
		n := 0
		for _, i := range r.AccessAll() {
			if !touchable(i) {
				continue
			}
			n++
			least := float32(44)
			if d.w < 600 && slices.Contains(barKeys, i.Name) {
				least = 30
			}
			if b := i.UnclippedBounds; b.W < least || b.H < 44 {
				t.Errorf("%q is %v by %v, under 44", i.Name, b.W, b.H)
			}
			if i.Name == "" {
				t.Errorf("a touch target at %v has no name", i.Bounds)
			}
		}
		if n == 0 {
			t.Error("nothing to touch")
		}
	})
}

// TestCornerOfTablet keeps the corner free where iPadOS draws the handle that
// resizes the window.
func TestCornerOfTablet(t *testing.T) {
	onEach(t, func(t *testing.T, r *rig, d device) {
		if d.name != aTablet.name {
			return
		}
		corner := ui.Rect{X: d.w - 28, Y: d.h - 28, W: 28, H: 28}
		for _, i := range r.AccessAll() {
			if touchable(i) && !i.Bounds.Intersect(corner).Empty() {
				t.Errorf("%q at %v is in the corner", i.Name, i.Bounds)
			}
		}
	})
}

func TestReadsAreBound(t *testing.T) {
	onEach(t, func(t *testing.T, r *rig, _ device) {
		if at := r.Untracked(); len(at) > 0 {
			t.Errorf("read once and never again: %q", at)
		}
		if at := r.StaticEffects(); len(at) > 0 {
			t.Errorf("effects that follow nothing: %q", at)
		}
		if at := r.OwnedWrites(); len(at) > 0 {
			t.Errorf("signals written while the view is made: %q", at)
		}
	})
}

func TestBackGoesHomeThenOut(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	r.tap("Search all actions")
	r.sees("All actions")
	if !r.back() {
		t.Fatal("Back did nothing on a page")
	}
	r.hides("All actions")
	r.sees("Add a machine")
	if !r.back() {
		t.Fatal("Back did nothing on More")
	}
	r.sees("2 need you")
	if r.back() {
		t.Fatal("Back on Home stays in the app")
	}
}

func TestBackClosesTheSheetFirst(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			r.tap("More")
			r.tap("New")
			r.sees("New agent")
			r.back()
			r.hides("New agent")
			r.sees("Add a machine")
			r.tap("New")
			r.sees("New agent")
			r.tap("Close")
			r.hides("New agent")
		})
	}
}

// TestBackLeavesOtherTabsAlone keeps the page of a main screen that is out of
// sight.
func TestBackLeavesOtherTabsAlone(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	r.tap("Settings")
	r.sees("Appearance")
	r.tap("Projects")
	r.sees("New project")
	r.back()
	r.sees("2 need you")
	r.tap("More")
	r.sees("Appearance")
	r.tap("More")
	r.sees("Add a machine")
}

// TestTabsStandOverTheEdge keeps the tabs and New above what the system draws at
// the lower edge: the home indicator, or the buttons of Android.
func TestTabsStandOverTheEdge(t *testing.T) {
	for _, inset := range []float32{0, 24, 34, 48} {
		d := aPhone
		d.bottom = inset
		r := open(t, d)
		for _, name := range []string{"More", "New"} {
			i, ok := r.AccessNamed(name)
			if !ok {
				t.Fatalf("no %q", name)
			}
			if gap := d.h - inset - i.UnclippedBounds.Y - i.UnclippedBounds.H; gap < 8 || gap > 24 {
				t.Errorf("%q ends %v pt over an inset of %v", name, gap, inset)
			}
		}
	}
}

func TestTabsHideInAConversation(t *testing.T) {
	r := open(t, aPhone)
	r.tap("New")
	r.tap("Close")
	r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
	r.settle()
	if _, ok := r.AccessNamed("Projects"); ok {
		t.Error("the tabs show in a conversation")
	}
	r.back()
	if _, ok := r.AccessNamed("Projects"); !ok {
		t.Error("the tabs do not come back")
	}
}

func TestNotificationOpensOverHome(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	row := phone.BuildInbox(r.b.Machines, "").Waiting[0]
	r.a.OpenAlert(row)
	r.settle()
	r.sees("flaky-tests")
	if !r.a.LooksAt(row.Machine, row.Session(), row.Window()) {
		t.Error("the app does not say that the person looks at the agent")
	}
	if on, known := r.a.OnScreen(row.Machine, row.Item.ID); !on || !known {
		t.Errorf("OnScreen = %v, %v", on, known)
	}
	r.back()
	r.sees("2 need you")
	if r.a.LooksAt(row.Machine, row.Session(), row.Window()) {
		t.Error("the app still says that the person looks at the agent")
	}
}

func TestApprovalOpensItself(t *testing.T) {
	for _, d := range devices {
		t.Run(d.name, func(t *testing.T) {
			r := open(t, d)
			row := *phone.BuildInbox(r.b.Machines, "").Decision
			r.a.OpenAlert(row)
			r.settle()
			r.sees("Run this command?")
			if on, _ := r.a.OnScreen(row.Machine, row.Item.ID); !on {
				t.Error("the app does not say that the question shows")
			}
			if r.a.LooksAt(row.Machine, row.Session(), row.Window()) {
				t.Error("the page of the question counts as the page of the agent")
			}
		})
	}
}

func TestQuestionOnHomeNeedsNoNotification(t *testing.T) {
	r := open(t, aPhone)
	row := *phone.BuildInbox(r.b.Machines, "").Decision
	seen := func(want bool, when string) {
		t.Helper()
		if on, known := r.a.OnScreen(row.Machine, row.Item.ID); on != want || !known {
			t.Errorf("%s: OnScreen = %v, %v, want %v, true", when, on, known, want)
		}
	}
	seen(true, "on Home")
	r.tap("New")
	seen(false, "under a sheet")
	r.back()
	seen(true, "after the sheet")
	r.tap("More")
	seen(false, "on More")
}

func TestHomeFollowsTheMachines(t *testing.T) {
	r := open(t, aPhone)
	r.sees("2 need you")
	r.b.Machines[0].State.Items = nil
	r.b.Machines[0].State.Agents = r.b.Machines[0].State.Agents[2:3]
	r.b.Machines[0].State.Inbox = appui.BuildInbox(r.b.Machines[0].State.Agents, nil)
	r.b.Machines[2] = phonetest.Down(r.b.Machines[2])
	r.a.Redraw()
	r.settle()
	r.sees("No questions")
	r.hides("auth-refresh")
	r.sees("billing-split")
	r.sees("build-01 does not answer")
}

func TestUndo(t *testing.T) {
	r := open(t, aPhone)
	r.a.Toast("Saved.")
	r.settle()
	r.sees("Saved.")
	r.Advance(5 * time.Second)
	r.hides("Saved.")
}

func TestSearchFindsActionsByOtherWords(t *testing.T) {
	r := open(t, aPhone)
	r.tap("More")
	r.tap("Search all actions")
	if err := r.Focus("Search"); err != nil {
		t.Fatal(err)
	}
	r.Type("scan")
	r.settle()
	r.sees("Add a machine")
	r.hides("Open the board")
	r.Type("zzz")
	r.settle()
	r.sees("Nothing has these words.")
}

func TestSearchFindsSingleSettings(t *testing.T) {
	r := openWith(t, aPhone, phone.Hooks{Feel: func(phone.Feel) {}}, sleeping)
	r.tap("More")
	r.tap("Search all actions")
	if err := r.Focus("Search"); err != nil {
		t.Fatal(err)
	}
	r.Type("haptic")
	r.settle()
	r.tap("Haptics")
	r.sees("Settings")
	r.sees("Fit terminals to this device")
}

// TestSmallTextIsReadable holds each grey to 4.5 to 1 on each ground.
func TestSmallTextIsReadable(t *testing.T) {
	for name, k := range map[string]appui.Tokens{"dark": appui.Dark, "light": appui.Light, "grey": appui.Grey, "grey light": appui.GreyLight} {
		for _, ground := range []color.Color{k.Ground, k.Raised, k.Sheet, k.Pane} {
			for word, text := range map[string]color.Color{"Text2": k.Text2, "Text3": k.Text3, "Err": k.Err, "Ok": k.Ok} {
				under := over(k.Fill, ground)
				if c := contrast(text, under); c < 4.5 {
					t.Errorf("%s: %s has %.2f to 1", name, word, c)
				}
			}
		}
	}
}

func over(top, under color.Color) color.Color {
	a, b := color.NRGBAModel.Convert(top).(color.NRGBA), color.NRGBAModel.Convert(under).(color.NRGBA)
	mix := func(x, y uint8) uint8 {
		return uint8((float64(x)*float64(a.A) + float64(y)*float64(255-a.A)) / 255)
	}
	return color.NRGBA{mix(a.R, b.R), mix(a.G, b.G), mix(a.B, b.B), 255}
}

func contrast(x, y color.Color) float64 {
	light := func(c color.Color) float64 {
		n := color.NRGBAModel.Convert(c).(color.NRGBA)
		part := func(v uint8) float64 {
			f := float64(v) / 255
			if f <= 0.03928 {
				return f / 12.92
			}
			return math.Pow((f+0.055)/1.055, 2.4)
		}
		return 0.2126*part(n.R) + 0.7152*part(n.G) + 0.0722*part(n.B)
	}
	a, b := light(x), light(y)
	return (max(a, b) + 0.05) / (min(a, b) + 0.05)
}

// TestTheClockStopsOutOfSight: the ages stand still while the app is out of
// sight, and are right at once when it is back.
func TestTheClockStopsOutOfSight(t *testing.T) {
	r := open(t, aTablet)
	now := phonetest.Now
	r.a.Now = func() time.Time { return now }
	r.Advance(2 * time.Second)
	r.sees("4:12")
	r.a.SetAway(true)
	r.settle()
	r.Advance(2 * time.Second)
	now = now.Add(10 * time.Second)
	r.Advance(5 * time.Second)
	r.sees("4:12")
	r.a.SetAway(false)
	r.settle()
	r.sees("4:22")
}

func TestTabReversalKeepsTheLastPage(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		r := open(t, aPhone)
		r.SetPreferences(ui.Preferences{ReduceMotion: reduce, TextScale: 1})
		r.settle()
		home, ok := r.AccessNamed("Allow once")
		if !ok {
			t.Fatal("Missing decision on Home.")
		}
		for _, name := range []string{"Projects", "Home", "More", "Projects", "Home"} {
			tab, ok := r.AccessByRole(ui.RoleTab, name)
			if !ok {
				t.Fatalf("Missing tab %s.", name)
			}
			r.FingerDown(tab.Bounds.Center())
			r.FingerUp(tab.Bounds.Center())
			r.Advance(32 * time.Millisecond)
		}
		if reduce {
			n, ok := r.AccessNamed("Allow once")
			if !ok || n.UnclippedBounds != home.UnclippedBounds {
				t.Errorf("The decision moved with reduced motion. It was at %v and is now at %v.", home.UnclippedBounds, n.UnclippedBounds)
			}
		}
		r.settle()
		last, ok := r.AccessNamed("Allow once")
		if !ok || last.UnclippedBounds != home.UnclippedBounds || r.named("New project") || r.named("Add a machine") {
			t.Errorf("The last tab does not show Home. Reduced motion %v. %v", reduce, r.Texts())
		}
	}
}
