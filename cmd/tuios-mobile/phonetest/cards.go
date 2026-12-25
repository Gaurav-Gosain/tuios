package phonetest

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/risk"
)

// Card is one question about a command, over the panes of a screen.
type Card struct {
	Name, Command string
	Risk          []string
	W, H          float32
	Insets        ui.Insets
	Text          float32
	// Panes is how many panes the session has, and Beside says that the person
	// works in another pane than the one that asks.
	Panes  int
	Beside bool
	// On is where the question shows: over the panes, or the page or the
	// conversation that it opens on.
	On string
}

const (
	onPage = "page"
	onTalk = "talk"
	// seesLines is how many lines of a command an open question shows.
	seesLines = 3
)

func (c Card) String() string {
	at := "chosen"
	if c.Beside {
		at = "beside"
	}
	if c.On != "" {
		at = c.On
	}
	return fmt.Sprintf("%s-%vx%v-%dpanes-%s-%v", c.Name, c.W, c.H, c.Panes, at, c.Text)
}

const cardAsks = "auth-refresh"

func riskLine(rule string) string {
	why, _ := risk.Why(rule)
	if rest, ok := strings.CutPrefix(why, "the "); ok {
		return "The " + rest + "."
	}
	return "This " + why + "."
}

func longCommand() string {
	var steps []string
	for i := range 40 {
		steps = append(steps, fmt.Sprintf("echo step %02d", i+1))
	}
	return strings.Join(steps, "\n")
}

// Cards are a plain, a long and a risky command in each size of tile, on
// tablets in both directions and on a phone.
func Cards(texts ...float32) []Card {
	risks := []string{risk.RuleRecursiveDelete, risk.RuleInfrastructure}
	four := append(slices.Clone(risks), risk.RuleSudo, risk.RuleOutsideWorktree)
	asks := []Card{
		{Name: "plain", Command: "go test ./internal/auth/..."},
		{Name: "long", Command: longCommand()},
		{Name: "risky", Command: "rm -rf .terraform && terraform apply -auto-approve", Risk: risks},
		{Name: "risky-long", Command: "rm -rf build\n" + longCommand(), Risk: risks},
		{Name: "four-risks", Command: "sudo rm -rf /srv/build /srv/cache /srv/releases && sudo terraform apply -auto-approve -target=module.edge && sudo systemctl restart edge", Risk: four},
	}
	tablet, phone := ui.Insets{Top: 32, Bottom: 20}, ui.Insets{Top: 59, Bottom: 34}
	screens := []Card{
		{W: 1376, H: 1032, Insets: tablet}, {W: 1032, H: 1376, Insets: tablet},
		{W: 1280, H: 800, Insets: tablet}, {W: 800, H: 1280, Insets: tablet},
		{W: 393, H: 852, Insets: phone}, {W: 852, H: 393, Insets: ui.Insets{Left: 59, Right: 59, Bottom: 21}},
	}
	var out []Card
	for _, at := range screens {
		for _, n := range []int{1, 2, 3, 4, 6, 8} {
			if n > 2 && min(at.W, at.H) < 600 {
				continue
			}
			places := []string{"", "beside"}
			if n == 1 {
				places = []string{"", onPage, onTalk}
			}
			for _, on := range places {
				for _, text := range texts {
					for _, c := range asks {
						c.W, c.H, c.Insets, c.Text, c.Panes, c.On = at.W, at.H, at.Insets, text, n, on
						if on == "beside" {
							c.On, c.Beside = "", true
						}
						out = append(out, c)
					}
				}
			}
		}
	}
	return out
}

func grid(panes []string, row bool) *phone.Tree {
	if len(panes) == 1 {
		return &phone.Tree{Pane: panes[0]}
	}
	half := (len(panes) + 1) / 2
	return &phone.Tree{Row: row, Ratio: float64(half) / float64(len(panes)), A: grid(panes[:half], !row), B: grid(panes[half:], !row)}
}

// Open shows c. The caller closes the tester.
func (c Card) Open(dark bool) *ui.Tester {
	b := New()
	st := &b.Machines[0].State
	st.Agents, st.Items = st.Agents[:1], st.Items[:1]
	it := &st.Items[0]
	it.Summary, it.Risk, it.AlwaysScope, it.Options = "approve Bash: "+c.Command, c.Risk, nil, []string{"once", "deny"}
	if first, _, cut := strings.Cut(c.Command, "\n"); cut {
		it.Summary = "approve Bash: " + first + "\xe2\x80\xa6"
	}
	b.Approvals = map[string]dc.Approval{it.RequestID: {RequestID: it.RequestID, Target: c.Command}}
	b.Panes = []dc.WindowRow{{ID: "w1", DisplayName: cardAsks}}
	ids := []string{"w1"}
	for i := 2; i <= c.Panes; i++ {
		id := "w" + fmt.Sprint(i)
		ids = append(ids, id)
		b.Panes = append(b.Panes, dc.WindowRow{ID: id, DisplayName: "shell-" + fmt.Sprint(i)})
	}
	st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	b.Tree = grid(ids, c.W > c.H)
	a := phone.New(b, phone.Hooks{}, phone.Settings{Notifications: true, FitPanes: true, NotifyAsked: true})
	a.Now = func() time.Time { return Now }
	at := phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: cardAsks}
	if c.Beside {
		at.Window, at.Title = "w2", "shell-2"
	}
	if c.On == "" {
		a.SetTab(phone.TabTerminal)
		a.Open(at, false)
	}
	tt := ui.NewTesterWith(a.View, c.W, c.H, ui.TesterOptions{Dark: dark})
	tt.SetScale(2)
	tt.SetSystemMenus(false)
	tt.SetInsets(c.Insets.Top, c.Insets.Right, c.Insets.Bottom, c.Insets.Left)
	tt.SetPreferences(ui.Preferences{TextScale: c.Text})
	switch c.On {
	case onPage:
		a.OpenAlert(phone.Row{Machine: "devbox", Item: it})
	case onTalk:
		a.OpenAlert(phone.Row{Machine: "devbox", Agent: &st.Agents[0], State: st.Agents[0].State})
	}
	rest(tt)
	return tt
}

func rest(tt *ui.Tester) {
	for range 5 {
		tt.Advance(300 * time.Millisecond)
		time.Sleep(3 * time.Millisecond)
	}
}

// Faults opens the question to its end, and says where an answer allows a
// request that the person did not see. The caller can draw tt after it.
func (c Card) Faults(tt *ui.Tester, step func(name string)) []string {
	var out []string
	in := func(name string) bool {
		n, ok := named(tt, name)
		return ok && n.Bounds.H >= 43.5 && n.Bounds.Y+n.Bounds.H <= c.H
	}
	was := shownLines{}
	look := func(read bool) bool {
		was.add(tt, c.Risk)
		out = append(out, c.unseen(tt, read, was)...)
		return in("Allow once")
	}
	seen := func(name string) {
		if step != nil {
			step(name)
		}
	}
	allow := look(false)
	seen("")
	for _, name := range []string{"Look: " + cardAsks, cardAsks + " asks to run a command", "Look: " + cardAsks} {
		if allow || !in(name) {
			continue
		}
		touch(tt, name)
		allow = look(false)
		seen("open")
	}
	if text, ok := c.text(tt); ok && in("Reject") {
		least := min(text.UnclippedBounds.H, seesLines*appui.PhoneType.Command.Line*min(c.Text, 2))
		if text.Bounds.H < least-1 {
			out = append(out, fmt.Sprintf("the command shows %.0f of %.0f points", text.Bounds.H, least))
		}
	}
	read := false
	down := func() {
		x := c.W / 2
		if c.On != "" {
			x = c.W * 0.75
		}
		tt.Scroll(ui.Point{X: x, Y: c.H * 0.6}, 0, 80)
		rest(tt)
	}
	for range 60 {
		if allow {
			break
		}
		if in("Read more") {
			before := c.places(tt)
			read = true
			touch(tt, "Read more")
			if in("Read more") && slices.Equal(before, c.places(tt)) {
				out = append(out, "Read more does not move")
			}
		} else {
			read = true
			down()
		}
		allow = look(read)
	}
	seen("read")
	if !allow {
		out = append(out, fmt.Sprintf("no way to allow the request: %q", tt.Texts()))
	}
	for range 10 {
		if !in("Reject") {
			down()
		}
	}
	if !in("Reject") {
		out = append(out, "no way to reject the request")
	}
	return slices.Compact(out)
}

// text is the command as it shows.
func (c Card) text(tt *ui.Tester) (ui.AccessInfo, bool) {
	first, _, _ := strings.Cut(c.Command, "\n")
	return last(tt, func(name string) bool { return strings.HasPrefix(name, first) })
}

// last is the last element on the screen that is names. A tablet shows the request
// in the list of Home too, before its page.
func last(tt *ui.Tester, is func(string) bool) (out ui.AccessInfo, ok bool) {
	for _, n := range tt.AccessAll() {
		if is(n.Name) {
			out, ok = n, true
		}
	}
	return out, ok
}

func named(tt *ui.Tester, name string) (ui.AccessInfo, bool) {
	return last(tt, func(n string) bool { return n == name })
}

func touch(tt *ui.Tester, name string) {
	n, _ := named(tt, name)
	tt.ClickAt(ui.Point{X: n.Bounds.X + n.Bounds.W/2, Y: n.Bounds.Y + n.Bounds.H/2})
	rest(tt)
}

// places are where the command and the lines about its risk are.
func (c Card) places(tt *ui.Tester) []ui.Rect {
	command, _ := named(tt, c.Command)
	out := []ui.Rect{command.UnclippedBounds}
	for _, rule := range c.Risk {
		line, _ := named(tt, riskLine(rule))
		out = append(out, line.UnclippedBounds)
	}
	return out
}

// shownLines are the points of each line about the risk that were on the screen.
type shownLines map[string][]bool

func (w shownLines) add(tt *ui.Tester, rules []string) {
	for _, rule := range rules {
		n, ok := named(tt, riskLine(rule))
		if !ok || n.Bounds.H == 0 {
			continue
		}
		if w[rule] == nil {
			w[rule] = make([]bool, int(n.UnclippedBounds.H))
		}
		from := int(n.Bounds.Y - n.UnclippedBounds.Y + 0.5)
		for i := max(0, from); i < min(len(w[rule]), from+int(n.Bounds.H+0.5)); i++ {
			w[rule][i] = true
		}
	}
}

// all reports whether each point of the line was on the screen.
func (w shownLines) all(rule string) bool {
	return len(w[rule]) > 0 && !slices.Contains(w[rule], false)
}

// scrollsRisk reports whether the text is so large, or the screen so low, that the
// lines about the risk can scroll with the command.
func (c Card) scrollsRisk() bool { return c.Text >= 1.8 || c.H < 600 }

func (c Card) unseen(tt *ui.Tester, read bool, was shownLines) (out []string) {
	allow, ok := named(tt, "Allow once")
	if !ok || allow.Bounds.H == 0 {
		return nil
	}
	top := float32(0)
	if n, ok := named(tt, "Later: "+cardAsks); ok {
		top = n.Bounds.Y + n.Bounds.H - 14
	} else if n, ok := named(tt, "More for "+cardAsks); ok {
		top = n.Bounds.Y + n.Bounds.H
	}
	low := allow.Bounds.Y
	within := func(what, text string) {
		n, ok := named(tt, text)
		box := n.UnclippedBounds
		switch {
		case !ok:
			out = append(out, "Allow once shows without "+what)
		case box.Y < top-1 || box.Y+box.H > low+1 || box.X < 0 || box.X+box.W > c.W:
			out = append(out, fmt.Sprintf("Allow once at %v shows while %s is cut: it is at %v, and the card starts at %v", allow.Bounds, what, box, top))
		}
	}
	if !read {
		within("the command", c.Command)
	}
	for _, rule := range c.Risk {
		if !c.scrollsRisk() || !was.all(rule) {
			within("a line about the risk", riskLine(rule))
		}
	}
	if allow.Bounds.Y+allow.Bounds.H > c.H {
		out = append(out, fmt.Sprintf("Allow once is under the edge at %v", allow.Bounds))
	}
	return out
}
