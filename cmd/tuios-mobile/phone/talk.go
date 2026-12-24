//go:build mygo0

package phone

import (
	"errors"
	"path"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type talk struct {
	r       Route
	conv    appui.Conversation
	list    ui.ListState
	open    map[string]bool
	queue   queueState
	mail    workerMail
	reading readingState
	rail    messageRail

	busy, tried, again bool
	gated              bool
	saved              bool
	mark               uint64
	stateAt            int64
	retryAt            time.Time
	failed             string
	why                *whyNot

	seen string
	used uint64
}

const (
	talksKept   = 8
	talkRetry   = 5 * time.Second
	talkNearTop = 4
	talkWidth   = 720
)

func (a *App) talkOf(r Route) *talk {
	t := a.talks[r.key()]
	if t == nil {
		t = &talk{r: r, open: map[string]bool{}}
		t.list.FollowEnd = true
		a.restoreTalk(t, r)
		if a.talks == nil {
			a.talks = map[string]*talk{}
		}
		a.talks[r.key()] = t
		for len(a.talks) > talksKept {
			oldest := ""
			for k, x := range a.talks {
				if x != t && (oldest == "" || x.used < a.talks[oldest].used) {
					oldest = k
				}
			}
			delete(a.talks, oldest)
		}
	}
	if t.used == 0 || t.used+1 < a.frame {
		a.promoteTalk(r)
	}
	t.used = a.frame
	return t
}

func (a *App) machineOf(name string) *Machine {
	for i := range a.snap.Machines {
		if a.snap.Machines[i].Name == name {
			return &a.snap.Machines[i]
		}
	}
	return nil
}

func (a *App) followTalk(c *ui.Context, r Route, t *talk, m *Machine, ag *dc.Agent) {
	if m == nil || !m.Up() || t.busy {
		return
	}
	if g := a.grantOf(r.Machine, "transcripts"); len(g.Missing) > 0 {
		if !t.gated {
			t.gated = true
			a.refuseTalk(t, missingGrant(r.Machine, r.Machine+" does not let this device read conversations.", g))
		}
		if t.again {
			t.again = false
			go a.B.AskRights(r.Machine)
		}
		return
	}
	if t.gated {
		t.gated, t.why, t.again = false, nil, true
	}
	mark := m.State.Mark(r.Window)
	at := int64(0)
	if ag != nil {
		at = ag.StateAt
	}
	waited := t.failed == ""
	if !waited {
		if left := t.retryAt.Sub(a.now()); left > 0 {
			c.After(left)
		} else {
			waited = true
		}
	}
	switch {
	case !t.tried, t.again, mark != t.mark, t.failed != "" && waited, t.why != nil && t.why.wait && at != t.stateAt:
		t.tried, t.again, t.mark, t.stateAt = true, false, mark, at
		a.readTalk(r, t, t.conv.Cursor(), "")
		return
	}
	first, last := t.list.Visible()
	if waited && t.conv.Older() != "" && (t.rail.older || last >= first && first <= talkNearTop) {
		a.readTalk(r, t, "", t.conv.Older())
	}
}

func (a *App) refuseTalk(t *talk, why *whyNot) {
	t.conv.Clear()
	t.saved = false
	a.saveTalk(t)
	t.rail = messageRail{}
	t.reading = readingState{}
	t.why, t.failed = why, ""
}

func (a *App) readTalk(r Route, t *talk, after, before string) {
	t.busy = true
	go func() {
		p, err := a.B.Transcript(r.Machine, r.Session, r.Window, after, before)
		a.pending <- func() {
			if a.talks[r.key()] != t {
				return
			}
			t.busy = false
			if err != nil {
				if why := whyNoTalk(r, err); why != nil {
					a.refuseTalk(t, why)
					return
				}
				t.failed, t.retryAt = err.Error(), a.now().Add(talkRetry)
				return
			}
			t.why, t.failed = nil, ""
			if p.Reset {
				t.rail = messageRail{}
				t.reading = readingState{}
			}
			t.rail.rows = nil
			t.mail.byReply = nil
			if before != "" {
				t.rail.older = false
				t.conv.TakeOlder(p)
				return
			}
			if t.saved {
				t.saved = false
				p.Reset = true
			}
			if t.conv.Take(p) > 0 && t.list.AtEnd() {
				t.rail.current = ""
			}
			if after == "" || p.Reset || len(p.Entries) > 0 {
				a.saveTalk(t)
			}
			t.again = after != "" && p.More && len(p.Entries) > 0
		}
		a.redraw()
	}()
}

type whyNot struct {
	title, body string
	setting     []string
	after       string
	wait        bool
	grant       bool
	missing     []string
}

func whyNoTalk(r Route, err error) *whyNot {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		return missingGrant(r.Machine, r.Machine+" does not let this device read conversations.", g)
	}
	if errors.Is(err, dc.ErrNotPerson) {
		return notPerson(r.Machine)
	}
	name := harnessName(r.Harness)
	switch dc.VerbErrCode(err) {
	case "not_human":
		return notPerson(r.Machine)
	case "no_transcript":
		w := &whyNot{
			title: r.Title + " has no conversation to show yet.",
			body:  "It shows here after the agent takes a prompt.",
			wait:  true,
		}
		if r.Harness != "" {
			w.body += " If it does not, run this on " + r.Machine + ". Then start the agent again."
			w.setting = []string{"tuios integration install " + r.Harness}
		}
		return w
	case "unsupported_harness":
		if name == "" {
			name = "this agent's"
		}
		return &whyNot{title: "tuios cannot read " + name + " conversations.", body: "Open the terminal to see what the agent does."}
	case dc.ErrVerbUnknownVerb:
		return &whyNot{title: r.Machine + " runs an older tuios.", body: "Update tuios on " + r.Machine + " to read conversations here."}
	case "window_not_found", "session_not_found":
		return &whyNot{title: r.Title + " is closed.", body: "Its pane is not on " + r.Machine + " now.", wait: true}
	case "forbidden":
		w := &whyNot{title: r.Machine + " refused to show this conversation.", grant: true}
		if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && ve.Hint != nil {
			w.body = ve.Hint.Detail
		}
		return w
	}
	return nil
}

func notPerson(machine string) *whyNot {
	return &whyNot{
		title: machine + " shows conversations only to you, and it cannot tell that this device is yours.",
		body:  "Update tuios on " + machine + " and start its daemon again. Then try again here.",
		grant: true,
	}
}

func (a *App) openTerminal(r Route) {
	if top := a.top(); top == nil || top.Kind != routeTalk || top.key() != r.key() {
		a.Open(r, a.lay.Regions > 1)
	}
	a.lastTalk = &r
	a.Open(Route{Kind: routePane, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness}, false)
}

func (a *App) talkScreen(c *ui.Context, s *Style, r Route, alone bool) {
	t := a.talkOf(r)
	m := a.machineOf(r.Machine)
	ag, it := a.agentOf(r.Machine, r.Session, r.Window)
	if ag != nil && ag.Name != "" {
		r.Title = ag.Name
	}
	t.r = r
	a.inView[r.key()] = true
	a.followTalk(c, r, t, m, ag)
	row := Row{Machine: r.Machine, Agent: ag, Item: it}
	if ag != nil {
		row.State, row.Since = ag.State, ag.StateAt
	}
	if it != nil {
		row.Since = it.Since
	}
	t.reading.update(t.list.AtEnd())
	a.talkHeader(c, s, r, row, alone, &t.reading)
	var workers AgentList
	if ag != nil {
		workers = a.workers(r)
	}
	a.followMail(c, t, m, workers)
	if workers.Count() > 0 {
		a.workerBar(c, s, r, workers)
	}
	_, _, bottom, _ := c.SafeArea()
	typing := bottom >= keyboardAtLeast
	up := m != nil && m.Up()
	if !up && t.conv.Loaded() && !t.saved {
		a.talkNote(c, s, r.Machine+" is not connected. Messages you send wait here.")
	} else if t.failed != "" && t.conv.Loaded() {
		a.talkNote(c, s, "New messages did not load. The app tries again.")
	}
	body := ui.Column(c.Key("talk-" + r.key())).Grow(1).Basis(0)
	body.Children(func() {
		switch {
		case t.why != nil:
			a.talkRefused(c, s, r, t)
		case t.conv.Loaded():
			a.talkList(c, s, r, t, row)
		case !up:
			a.talkRefusedAs(c, s, r, t, whyNot{title: r.Machine + " is not connected.", body: "The conversation shows here when it connects again."}, false)
		case t.failed != "":
			a.talkRefusedAs(c, s, r, t, whyNot{title: "The conversation did not load.", body: "The app tries again."}, true)
		default:
			ui.Row(c).Fill().Center().Gap(10).Children(func() {
				if !c.Preferences().ReduceMotion {
					ui.Spinner(c).Size(16, 16)
				}
				s.Txt(c, "Loading the conversation", s.Type.RowLine, s.Text2)
			})
		}
	})
	if appui.Answerable(it) {
		if !typing {
			a.column(c.Key("ask"), func() { a.floatingCard(c, s, row, false) })
		}
	} else if waitsForAnswer(it) {
		a.column(c.Key("ask"), func() { a.promptCard(c, s, row, typing) })
	}
	if t.why != nil && t.why.grant {
		return
	}
	a.column(c.Key("compose"), func() {
		if t.reading.compact {
			a.readingBar(c, s, t)
			return
		}
		box := ui.Column(c.Key("expanded")).Shrink(0)
		t.reading.height = box.LayoutBounds().H
		box.Children(func() {
			a.unsentRows(c, s, r)
			if ag != nil && ag.Harness != "" && up {
				a.loadQueue(r, &t.queue)
				a.queuedRows(c, s, r, &t.queue, waitsForAnswer(it))
			}
			a.composer(c, s, r, ag, a.answerable(row), t.latest)
		})
	})
}

func (a *App) column(c *ui.Context, fn func()) {
	ui.Row(c).Justify(ui.Center).Shrink(0).Children(func() {
		ui.Column(c).Grow(1).Basis(0).MaxWidth(talkWidth + 24).Children(fn)
	})
}

func (a *App) talkNote(c *ui.Context, s *Style, words string) {
	ui.Row(c.Key("note")).Margin(8, 12, 8, 12).Padding(10, 14).Gap(10).Radius(12).Background(s.Well).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Shrink(0)
		s.Txt(c, words, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
	})
}

func (a *App) talkHeader(c *ui.Context, s *Style, r Route, row Row, alone bool, reading *readingState) {
	words, dot := "Closed", (*ui.Color)(nil)
	if row.Agent != nil {
		g := appui.GroupOf(*row.Agent, row.Item)
		words, dot = groupNames[g], s.groupDot(row, g)
		if row.State == dc.AgentErrored {
			words = "Failed"
		}
	}
	location := meta(r.Session, r.Machine)
	if t := a.talks[r.key()]; t != nil && t.saved {
		words, dot = "Connecting", nil
		if a.reconnects(r.Machine) {
			words = reconnecting
		}
		if a.lay.Regions == 1 {
			location = r.Machine
		}
	}
	ring := s.Ground
	if a.lay.Regions > 1 {
		ring = s.Pane
	}
	head := ui.Row(c.Key("talk-header")).ObserveInput(reading.tap).AlignItems(ui.Center).Shrink(0)
	button := func(c *ui.Context, b ui.Element, icon, label string, filled bool) ui.Element {
		if !reading.compact {
			return s.iconFace(c, b, icon, label, 48, filled)
		}
		return b.Size(44, 44).Center().PaddingBottom(4).Label(label).Children(func() {
			disc := ui.Box(c).Size(32, 32).Radius(16).Center()
			if filled {
				disc.Background(s.Fill)
			}
			disc.Children(func() { Icon(c, icon, 18, s.Text2) })
		})
	}
	if reading.compact {
		head.PaddingX(4).Gap(2).Height(44).MarginBottom(-4).ZIndex(1)
	} else {
		head.Padding(8, 12, 8, 4).Gap(10)
	}
	head.Children(func() {
		if alone {
			if button(c, ui.ButtonBase(c.Key("back")), "chevron-left", "Back", false).Clicked() {
				a.leavePage()
			}
		} else {
			ui.Box(c).Width(8)
		}
		if reading.compact {
			if dot == nil {
				dot = &s.Text3
			}
			ui.Box(c).Size(8, 8).Radius(4).Background(*dot).Margin(0, 6, 4, 4).Shrink(0)
			s.paneTitle(c, r.Title, fontNav).SingleLine().Ellipsis("...").Grow(1).Basis(0).MarginBottom(4).Label(r.Title + ", " + words)
		} else {
			if w, _ := c.Size(); w >= largeTextWidth {
				s.Tile(c, r.Harness, appui.PhoneTile, dot, ring)
			}
			ui.Column(c).Grow(1).Basis(0).Children(func() {
				s.paneTitle(c, r.Title, fontHeader).SingleLine().Ellipsis("...")
				s.Txt(c, words+" · "+location, fontSubhead, s.Text2).SingleLine().Ellipsis("...")
			})
		}
		if !reading.compact && a.lay.Regions > 1 {
			term := ui.ButtonBase(c.Key("terminal")).Row().Height(48).Radius(24).PaddingX(16).Gap(8).AlignItems(ui.Center).Background(s.Fill).Label("Terminal").Children(func() {
				Icon(c, "terminal", 18, s.Text2)
				s.Txt(c, "Terminal", fontNav, s.Text).SingleLine()
			})
			s.press(term)
			if term.Clicked() {
				a.openTerminal(r)
			}
		} else if button(c, ui.ButtonBase(c.Key("terminal")), "terminal", "Terminal", true).Clicked() {
			a.openTerminal(r)
		}
		a.menuButton(c, s, "talk-menu", func(b ui.Element) { button(c, b, "ellipsis", "Conversation menu", true) }, func() menuSpec {
			spec := menuSpec{title: r.Title, items: []menuItem{
				{icon: "terminal", label: "Open terminal", run: func() { a.openTerminal(r) }},
				{icon: "file-pen", label: "Changes", gap: true, run: func() { a.openOver(r, routeReview) }},
				{icon: "history", label: "Checkpoints", run: func() { a.openOver(r, routeCheckpoints) }},
				{icon: "mail", label: "Messages", run: func() { a.openOver(r, routeThread) }},
			}}
			if a.canPreview() {
				spec.items = append(spec.items, menuItem{icon: "monitor", label: "Preview", run: func() { a.openOver(r, routePreview) }})
			}
			return spec
		})
	})
	s.Hairline(c, 0)
}

func (a *App) openOver(r Route, k routeKind) {
	r.Kind = k
	a.Open(r, false)
}

func (a *App) talkRefused(c *ui.Context, s *Style, r Route, t *talk) {
	a.talkRefusedAs(c, s, r, t, *t.why, true)
}

func (a *App) talkRefusedAs(c *ui.Context, s *Style, r Route, t *talk, w whyNot, up bool) {
	ui.Scroll(c.Key("why")).Grow(1).Basis(0).Children(func() {
		ui.Row(c).Justify(ui.Center).Children(func() {
			ui.Column(c).Grow(1).Basis(0).MaxWidth(520).Padding(40, appui.PhoneMargin, 32, appui.PhoneMargin).Gap(12).Children(func() {
				s.Txt(c, w.title, fontCardT, s.Text).LetterSpacing(-0.3).Wrap()
				if w.body != "" {
					s.Txt(c, w.body, s.Type.RowLine, s.Text2).Wrap()
				}
				if len(w.setting) > 0 {
					a.settingBox(c, s, w)
				}
				if w.after != "" {
					s.Txt(c, w.after, s.Type.RowLine, s.Text2).Wrap()
				}
				if !up {
					return
				}
				ui.Row(c).Padding(12, 0, 0, 0).Gap(12).Wrap().Children(func() {
					if s.Pill(c.Key("open"), "Open terminal", btnPrimary, 48).Clicked() {
						a.openTerminal(r)
					}
					label := "Try again"
					if t.busy {
						label = "Trying"
					}
					if s.Pill(c.Key("again"), label, btnSecondary, 48).Clicked() && !t.busy {
						t.again, t.retryAt = true, time.Time{}
					}
					if w.grant && len(w.missing) > 0 && a.Hooks.AskAccess != nil && s.Pill(c.Key("ask"), "Ask "+r.Machine, btnSecondary, 48).Clicked() {
						go a.requestAccess(r.Machine, w.missing)
					}
				})
			})
		})
	})
}

func (a *App) settingBox(c *ui.Context, s *Style, w whyNot) {
	text := strings.Join(w.setting, "\n")
	clip := text
	if w.after != "" {
		clip = strings.TrimSuffix(strings.TrimPrefix(w.setting[len(w.setting)-1], "allow = [..., "), "]")
	}
	ui.Row(c.Key("setting")).Radius(14).Background(s.Well).Padding(6, 6, 6, 16).Gap(8).AlignItems(ui.Center).Children(func() {
		s.Mono(c, text, s.Type.Command, s.Text).Wrap().Selectable().Grow(1).Basis(0).PaddingY(8)
		if s.IconButton(c.Key("copy"), "copy", "Copy", 48, false).Clicked() && a.Hooks.Copy != nil {
			a.Hooks.Copy(clip)
			a.toast, a.toastAt = "Copied "+clip, a.now()
		}
	})
}

func (a *App) talkList(c *ui.Context, s *Style, r Route, t *talk, row Row) {
	blocks := t.conv.Blocks()
	if len(blocks) == 0 && row.State != dc.AgentWorking {
		if len(a.unsentFor(r)) > 0 {
			return
		}
		ui.Column(c).Fill().Center().Gap(6).Padding(24).Children(func() {
			s.Txt(c, "No messages yet.", s.Type.RowName, s.Text)
			s.Txt(c, "Send the first prompt below.", s.Type.RowLine, s.Text2)
		})
		return
	}
	t.rail.index(blocks)
	live := row.State == dc.AgentWorking
	n := len(blocks)
	if live {
		n++
	}
	key := func(i int) any {
		if i < len(blocks) {
			return blocks[i].Key
		}
		return "\x00live"
	}
	t.list.Key = key
	stage := ui.Box(c.Key("stage")).Grow(1).Basis(0)
	stage.Children(func() {
		list := ui.List(c.Key("turns"), &t.list, n, func(i int) {
			ui.Row(c).Justify(ui.Center).PaddingX(appui.PhoneMargin).Children(func() {
				col := ui.Column(c).Grow(1).Basis(0).MinWidth(0).MaxWidth(talkWidth)
				top := float32(8)
				if i < len(blocks) && blocks[i].Kind == appui.BlockPrompt {
					top = 20
				}
				if i == 0 && t.conv.Older() == "" {
					top = 16
				}
				low := float32(8)
				if i == n-1 {
					low = 20
				}
				col.Padding(top, 0, low, 0).Children(func() {
					if i < len(blocks) {
						a.block(c, s, t, &blocks[i])
						return
					}
					a.workingRow(c, s, row, blocks)
				})
			})
		}).FillHeight().ObserveInput(t.reading.tap).HandleInput(t.scroll)
		if t.reading.compact {
			list.PaddingTop(24)
		}
		if len(t.rail.rows) >= 3 {
			list.Scrollbars(false).PaddingRight(backInset())
		}
		a.latestButton(c, s, t, blocks)
		t.messageMarks(c, s, blocks, stage.LayoutBounds())
		if t.busy && t.conv.Older() != "" {
			if first, last := t.list.Visible(); !t.rail.drag && last >= first && first <= talkNearTop {
				ui.Row(c.Key("older")).Absolute().Top(8).Left(0).Right(0).Justify(ui.Center).Children(func() {
					ui.Row(c).Height(32).Radius(16).PaddingX(14).Gap(8).AlignItems(ui.Center).Background(s.Raised).Border(1, s.Line2).Children(func() {
						if !c.Preferences().ReduceMotion {
							ui.Spinner(c).Size(12, 12)
						}
						s.Txt(c, "Loading older messages", s.Type.Meta, s.Text2)
					})
				})
			}
		}
	})
}

func (t *talk) latest() {
	t.rail.current, t.rail.previous = "", ""
	t.list.ScrollToEnd()
}

func (a *App) latestButton(c *ui.Context, s *Style, t *talk, blocks []appui.Block) {
	if len(blocks) == 0 {
		return
	}
	first, last := t.list.Visible()
	if t.list.AtEnd() || last < first {
		t.seen = blocks[len(blocks)-1].Key
		return
	}
	unseen := 0
	for i := len(blocks) - 1; i >= 0 && blocks[i].Key != t.seen; i-- {
		unseen++
	}
	label := "Latest"
	if unseen > 0 && unseen < len(blocks) {
		label = itoa(unseen) + " new"
	}
	low := float32(8)
	if t.reading.compact {
		low += max(0, t.reading.height-readingBarHeight)
	}
	bar := ui.Row(c.Key("latest")).Absolute().Left(0).Right(0).Bottom(low).Justify(ui.Center)
	bar.Transition(ui.ElementTransition{Duration: 160 * time.Millisecond, Colors: true, Enter: &ui.Motion{}, Exit: &ui.Motion{}})
	bar.Children(func() {
		b := ui.ButtonBase(c.Key("to-latest")).Row().Height(48).Radius(24).Padding(0, 18, 0, 14).Gap(6).AlignItems(ui.Center).
			Background(s.Raised).Border(1, s.Line2).Label("Jump to the latest message").Children(func() {
			Icon(c, "arrow-down", 16, s.Text2)
			s.Txt(c, label, fontNav, s.Text).SingleLine().FontFeatures("tnum")
		})
		s.press(b)
		if b.Clicked() {
			t.latest()
		}
	})
}

func (a *App) workingRow(c *ui.Context, s *Style, row Row, blocks []appui.Block) {
	words := "Working"
	if row.Agent != nil && strings.TrimSpace(row.Agent.Message) != "" {
		words = strings.TrimSpace(row.Agent.Message)
	} else if n := len(blocks); n > 0 {
		if st := blocks[n-1].Running(); st != nil {
			words = transcriptview.ActivityRow(st.Tool, stepTarget(st))
		}
	}
	ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(8, 8).Radius(4).Background(s.Work).Shrink(0)
		s.Txt(c, words, s.Type.RowLine, s.Text2).SingleLine().Ellipsis("...").Grow(1).Basis(0)
	})
}

func (a *App) hasDetail(r Row, v *askView) bool {
	it := r.Item
	switch {
	case it.Kind == dc.AttentionApproval, risky(it), v.busy && !v.loaded:
		return true
	case asksInPane(it) && v.prompt != nil && v.prompt.Found:
		text := strings.TrimSpace(promptText(v.prompt, true))
		return text != "" && text != strings.TrimSpace(askTitle(r, v))
	}
	return false
}

func (a *App) promptCard(c *ui.Context, s *Style, r Row, brief bool) {
	it := r.Item
	v := a.askOf(r)
	a.readAsk(c, r, v)
	armed, swapped := a.surface(c, "talk-"+talkRoute(r).key(), askSig(r))
	_, h := c.Size()
	pad, room := float32(16), max(104, h*0.32)
	if a.lay.Short {
		pad, room = 12, 176
	}
	card := s.card(c.Key("question"))
	width := card.LayoutBounds().W - 36
	title := func() {
		ui.Row(c.Key("title")).Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Margin(7, 0, 0, 0).Shrink(0)
			lines := 6
			if brief {
				lines = 2
			}
			s.Txt(c, askTitle(r, v), s.Type.RowName, s.Text).Wrap().MaxLines(lines).Grow(1).Basis(0)
		})
	}
	held := heldItem(it) && !isAsk(it) || a.lay.Short && a.hasDetail(r, v) && !a.needsPane(r, v)
	inside := a.lay.Short && !brief && !held
	card.Margin(8, 12, 4, 12).Padding(pad, 18).Gap(12).Radius(appui.FloatRadius).Shrink(0).Children(func() {
		if !inside {
			title()
		}
		if brief {
			return
		}
		if !held && a.hasDetail(r, v) {
			ui.Scroll(c.Key("detail-" + v.sig + promptOf(v))).MaxHeight(max(96, h*0.24)).Children(func() {
				ui.Column(c).Gap(10).Children(func() { a.askDetail(c, s, r, v) })
			})
		}
		a.askState(c, s, r, v, swapped)
		if held {
			a.quickAnswers(c, s, r, v, armed, true)
			return
		}
		ui.Scroll(c.Key("options-" + v.sig + promptOf(v))).MaxHeight(room).Children(func() {
			ui.Column(c).Gap(12).Children(func() {
				if inside {
					title()
				}
				a.askRow(c, s, r, v, armed, width)
			})
		})
	})
}

func (a *App) block(c *ui.Context, s *Style, t *talk, b *appui.Block) {
	switch b.Kind {
	case appui.BlockPrompt:
		a.promptBlock(c, s, b.Entry)
	case appui.BlockProse:
		if updates := t.mail.byReply[b.Key]; len(updates) > 0 {
			a.updateFold(c, s, t, "updates-"+b.Key, updates)
		}
		box := ui.Box(c.Key("reply"))
		scope := ui.Local(box, "scope", func() int { return 0 })
		box.Children(func() {
			view := a.markdown(c.Key(*scope), s, b.Entry.Text)
			if a.selectReply(c, t.r, view) {
				*scope++
			}
		})
		if b.Entry.Truncated {
			s.Txt(c, "The rest is in the terminal.", s.Type.Meta, s.Text3).Margin(6, 0, 0, 0)
		}
	case appui.BlockWork:
		a.workBlock(c, s, t, b)
	case appui.BlockEdit:
		a.editBlock(c, s, t, b)
	case appui.BlockPlan:
		a.planBlock(c, s, b.Entry)
	case appui.BlockTodos:
		a.todosBlock(c, s, b.Entry)
	case appui.BlockError:
		ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
			ui.Box(c).Margin(1, 0, 0, 0).Shrink(0).Children(func() { Icon(c, "circle-alert", 18, s.Err) })
			s.Txt(c, b.Entry.Text, s.Type.RowLine, s.Err).Wrap().Selectable().Grow(1).Basis(0)
		})
	case appui.BlockStop:
		s.Txt(c, "You stopped the agent.", s.Type.Meta, s.Text3).TextAlign(ui.Center)
	case appui.BlockImage:
		ui.Row(c).Justify(ui.End).Children(func() {
			ui.Box(c).Padding(10, 16).Radius(18).Background(s.Fill2).Children(func() {
				words := "Image"
				if im := b.Entry.Image; im != nil && im.Width > 0 {
					words += ", " + itoa(im.Width) + " by " + itoa(im.Height)
				}
				s.Txt(c, words, s.Type.RowLine, s.Text2)
			})
		})
	}
}

func (a *App) promptBlock(c *ui.Context, s *Style, e appui.Entry) {
	ui.Column(c).AlignItems(ui.End).Gap(6).PaddingLeft(48).Children(func() {
		ui.Box(c).Padding(10, 16).Radius(20, 20, 6, 20).Background(s.Fill2).Children(func() {
			s.Txt(c, strings.TrimSpace(e.Text), fontProse, s.Text).Wrap().Selectable()
		})
		if e.At > 0 {
			s.Txt(c, clockOf(a.now(), e.At), s.Type.Meta, s.Text3).FontFeatures("tnum")
		}
	})
}

func clockOf(now time.Time, ms int64) string {
	t := time.UnixMilli(ms).In(now.Location())
	if y, m, d := now.Date(); t.Year() == y && t.Month() == m && t.Day() == d {
		return t.Format("15:04")
	}
	if now.Sub(t) < 6*24*time.Hour {
		return t.Format("Mon 15:04")
	}
	return t.Format("2 Jan 15:04")
}

var fontProse = appui.Font{Size: 16, Line: 24, Weight: 400}

func (a *App) markdown(c *ui.Context, s *Style, text string) ui.Element {
	if a.prose == nil || a.proseDark != s.Dark {
		a.proseDark = s.Dark
		a.prose = &markdown.Options{
			Theme: &markdown.Theme{
				FontSize: 16, Font: UIFont, CodeFont: MonoFont, LineHeight: 1.24, CodeLineHeight: 1.15,
				Text: s.Text, Muted: s.Text2, Link: s.Accent, Strong: s.Text,
				Code: s.Text, CodeBackground: s.Fill2, CodeSize: 0.8125, InlineCodeSize: 0.875,
				BlockSpacing: 0.75, ItemSpacing: 0.375, ListIndent: 1.5,
				Headings: [6]markdown.HeadingStyle{
					{Size: 1.25, Weight: 600, Top: 1, Bottom: 0.5}, {Size: 1.125, Weight: 600, Top: 1, Bottom: 0.5}, {Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
					{Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4}, {Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4}, {Size: 1, Weight: 600, Top: 0.9, Bottom: 0.4},
				},
				QuoteBar: s.Line2, QuoteText: s.Text2, Rule: s.Line2,
				CodeBlockBackground: s.Well, CodeBlockRadius: 14,
				TableBorder: s.Line2, TableHeader: s.Fill, Checkbox: s.Accent,
			},
			CodeBlock: a.codeBlock,
		}
	}
	return markdown.View(c, text, a.prose)
}

func (a *App) codeBlock(c *ui.Context, b *markdown.CodeBlockView) {
	s := a.Style()
	ui.Column(c).Radius(14).Background(s.Well).Clip().Children(func() {
		ui.Row(c).Height(48).Padding(0, 4, 0, 14).AlignItems(ui.Center).Children(func() {
			lang := b.Language
			if lang == "" {
				lang = "Code"
			}
			s.Txt(c, lang, s.Type.Meta, s.Text3).Grow(1).Basis(0).Unselectable()
			if s.IconButton(c.Key("copy"), "copy", "Copy the code", 48, false).Clicked() && a.Hooks.Copy != nil {
				a.Hooks.Copy(strings.TrimSuffix(b.Code(), "\n"))
				a.toast, a.toastAt = "Copied the code", a.now()
			}
		})
		b.Body(c)
	})
}

func (a *App) unfold(t *talk, key string) {
	t.open[key] = !t.open[key]
	t.list.HoldPlace()
}

func (a *App) workBlock(c *ui.Context, s *Style, t *talk, b *appui.Block) {
	if len(b.Steps) == 1 {
		a.stepRow(c, s, t, &b.Steps[0], true)
		return
	}
	open := t.open[b.Key]
	ui.Column(c).Radius(14).Background(s.Well).Clip().Children(func() {
		head := ui.ButtonBase(c.Key("head")).Row().MinHeight(48).Padding(10, 12, 10, 14).Gap(10).AlignItems(ui.Center).Label(b.Summary()).Children(func() {
			Icon(c, workIcon(b), 18, s.Text2).Shrink(0)
			s.Txt(c, b.Summary(), appui.Font{Size: 14, Line: 20, Weight: 400}, s.Text2).Wrap().TextAlign(ui.Start).Grow(1).Basis(0)
			if n := b.Failed(); n > 0 {
				s.Txt(c, itoa(n)+" failed", s.Type.Meta, s.Err).SingleLine().Shrink(0)
			}
			Icon(c, chevron(open), 18, s.Text3).Shrink(0)
		})
		s.press(head)
		if head.Clicked() {
			a.unfold(t, b.Key)
		}
		if !open {
			return
		}
		for i := range b.Steps {
			s.Hairline(c, 14)
			a.stepRow(c.Key(b.Steps[i].ID), s, t, &b.Steps[i], false)
		}
	})
}

func chevron(open bool) string {
	if open {
		return "chevron-up"
	}
	return "chevron-down"
}

func actionIcon(act transcriptview.Action) string {
	switch act {
	case transcriptview.ActionEdit:
		return "file-pen"
	case transcriptview.ActionRead:
		return "file-text"
	case transcriptview.ActionSearch:
		return "search"
	}
	return "terminal"
}

func workIcon(b *appui.Block) string {
	icon := "ellipsis"
	best := transcriptview.NumActions
	for i := range b.Steps {
		if b.Steps[i].Kind == transcriptview.KindToolCall {
			if act := transcriptview.ToolAction(b.Steps[i].Tool, false); act < best {
				best, icon = act, actionIcon(act)
			}
		}
	}
	return icon
}

func stepTarget(st *appui.Step) string {
	if transcriptview.ShellTool(st.Tool) {
		return transcriptview.CommandLabel(st.Target)
	}
	return st.Target
}

func (a *App) stepRow(c *ui.Context, s *Style, t *talk, st *appui.Step, card bool) {
	thought := st.Kind == transcriptview.KindThinking
	name, target, more := st.Tool, stepTarget(st), ""
	if thought {
		name, target, more = "Thought", "", strings.TrimSpace(st.Text)
	} else if st.Result != nil {
		more = strings.TrimRight(st.Result.Text, "\n")
	}
	can := more != "" || len(target) > 40
	key := "step-" + st.ID
	open := can && t.open[key]
	box := ui.Column(c)
	if card {
		box.Radius(14).Background(s.Well).Clip()
	}
	box.Children(func() {
		head := ui.ButtonBase(c.Key("step")).Row().MinHeight(48).Padding(10, 12, 10, 14).Gap(10).AlignItems(ui.Center).Label(strings.TrimSpace(name + " " + target)).Children(func() {
			icon := "ellipsis"
			if !thought {
				icon = actionIcon(transcriptview.ToolAction(st.Tool, false))
			}
			Icon(c, icon, 18, s.Text2).Shrink(0)
			s.Txt(c, name, appui.Font{Size: 15, Line: 20, Weight: 500}, s.Text).SingleLine().Shrink(0)
			s.Mono(c, target, appui.Font{Size: 13, Line: 20, Weight: 400}, s.Text2).SingleLine().Ellipsis("…").Grow(1).Basis(0)
			switch st.Status {
			case transcriptview.StatusOK:
				Icon(c, "check", 16, s.Ok).Shrink(0)
			case transcriptview.StatusError:
				s.Txt(c, "Failed", s.Type.Meta, s.Err).SingleLine().Shrink(0)
			case transcriptview.StatusDeclined:
				s.Txt(c, "Denied", s.Type.Meta, s.Text2).SingleLine().Shrink(0)
			case transcriptview.StatusRunning:
				ui.Box(c).Size(8, 8).Radius(4).Background(s.Work).Shrink(0)
			}
			if can {
				Icon(c, chevron(open), 18, s.Text3).Shrink(0)
			}
		})
		s.press(head)
		if can && head.Clicked() {
			a.unfold(t, key)
		}
		if !open {
			return
		}
		ui.Column(c.Key("more")).Padding(2, 14, 14, 14).Gap(8).Children(func() {
			if thought {
				s.Txt(c, more, s.Type.RowLine, s.Text2).Wrap().Selectable()
				return
			}
			s.Mono(c, target, s.Type.Terminal, s.Text).Wrap().Selectable()
			if more != "" {
				s.Mono(c, strings.ReplaceAll(more, "\t", "    "), s.Type.Terminal, s.Text2).Wrap().Selectable()
			}
			if st.Result != nil && st.Result.Truncated {
				s.Txt(c, "The rest is in the terminal.", s.Type.Meta, s.Text3)
			}
		})
	})
}

func (a *App) editBlock(c *ui.Context, s *Style, t *talk, b *appui.Block) {
	ui.Column(c).Radius(14).Background(s.Well).Clip().Children(func() {
		for i := range b.Steps {
			if i > 0 {
				s.Hairline(c, 14)
			}
			ui.Column(c.Key(b.Steps[i].ID)).Children(func() { a.editRow(c, s, t, &b.Steps[i]) })
		}
	})
}

func (a *App) editRow(c *ui.Context, s *Style, t *talk, st *appui.Step) {
	d := st.Diff
	key := "step-" + st.ID
	open := t.open[key]
	name := d.File
	if name == "" {
		name = st.Target
	}
	head := ui.ButtonBase(c.Key("edit")).Row().MinHeight(48).Padding(10, 12, 10, 14).Gap(10).AlignItems(ui.Center).Label("Edited " + name).Children(func() {
		Icon(c, "file-pen", 18, s.Text2).Shrink(0)
		ui.Row(c).Gap(8).Grow(1).Basis(0).AlignItems(ui.Center).Children(func() {
			s.Mono(c, path.Base(name), appui.Font{Size: 14, Line: 20, Weight: 400}, s.Text).SingleLine().Ellipsis("...").Shrink(1)
			if dir := path.Dir(name); dir != "." && dir != "/" {
				s.Txt(c, shortPath(dir), s.Type.Meta, s.Text3).SingleLine().Ellipsis("...").Grow(1).Basis(0)
			}
		})
		switch st.Status {
		case transcriptview.StatusError:
			s.Txt(c, "Failed", s.Type.Meta, s.Err).SingleLine().Shrink(0)
		case transcriptview.StatusDeclined:
			s.Txt(c, "Denied", s.Type.Meta, s.Text2).SingleLine().Shrink(0)
		default:
			if d.Added > 0 {
				s.Txt(c, "+"+itoa(d.Added), s.Type.Meta, s.Ok).FontFeatures("tnum").Shrink(0)
			}
			if d.Removed > 0 {
				s.Txt(c, "-"+itoa(d.Removed), s.Type.Meta, s.Err).FontFeatures("tnum").Shrink(0)
			}
		}
		Icon(c, chevron(open), 18, s.Text3).Shrink(0)
	})
	s.press(head)
	if head.Clicked() {
		a.unfold(t, key)
	}
	if !open {
		return
	}
	a.diffLines(c, s, d)
	if st.Status == transcriptview.StatusError || st.Status == transcriptview.StatusDeclined {
		return
	}
	s.Hairline(c, 14)
	see := ui.ButtonBase(c.Key("changes")).Row().MinHeight(48).Padding(10, 12, 10, 14).Gap(10).AlignItems(ui.Center).Label("Review in Changes").Children(func() {
		s.Txt(c, "Review in Changes", s.Type.Meta, s.Text2).Grow(1).Basis(0)
		Icon(c, "arrow-right", 18, s.Text3).Shrink(0)
	})
	s.press(see)
	if see.Clicked() {
		a.openChange(t.r, d, name)
	}
}

func (a *App) diffLines(c *ui.Context, s *Style, d *transcriptview.Diff) {
	font := appui.Font{Size: 12.5, Line: 18, Weight: 400}
	ui.Column(c.Key("diff")).Padding(0, 0, 10, 0).Selectable().Children(func() {
		for hi, h := range d.Hunks {
			if hi > 0 {
				ui.Box(c).Height(10)
			}
			was, is := h.OldStart, h.NewStart
			for li, l := range h.Lines {
				n, fg, bg := is, s.Text2, ui.Color{}
				switch l.Op {
				case "+":
					fg, bg = s.Text, s.Ok.Alpha(0.13)
					is++
				case "-":
					n, fg, bg = was, s.Text, s.Err.Alpha(0.13)
					was++
				default:
					was++
					is++
				}
				ui.Row(c.Key(hi*100000+li)).Padding(0, 12, 0, 8).Gap(8).AlignItems(ui.Start).Background(bg).Children(func() {
					s.Mono(c, itoa(n), font, s.Text3).Width(32).Shrink(0).TextAlign(ui.End).Unselectable()
					s.Mono(c, l.Op, font, fg).Width(8).Shrink(0).Unselectable()
					s.Mono(c, strings.ReplaceAll(l.Text, "\t", "    "), font, fg).Wrap().Grow(1).Basis(0).MinWidth(0)
				})
			}
		}
		if d.Truncated {
			s.Txt(c, "The rest of this change is in the terminal.", s.Type.Meta, s.Text3).Padding(8, 14, 0, 14)
		}
	})
}

func (a *App) planBlock(c *ui.Context, s *Style, e appui.Entry) {
	text := e.Plan
	if text == "" {
		text = e.Text
	}
	ui.Column(c).Radius(18).Border(1, s.Line2).Padding(16, 18).Gap(10).Children(func() {
		s.Txt(c, "Plan", s.Type.Section, s.Text2)
		a.markdown(c, s, text)
	})
}

func (a *App) todosBlock(c *ui.Context, s *Style, e appui.Entry) {
	done := 0
	for _, td := range e.Todos {
		if td.Status == "completed" {
			done++
		}
	}
	ui.Column(c).Radius(14).Background(s.Well).Padding(12, 14).Gap(8).Children(func() {
		ui.Row(c).Gap(6).Children(func() {
			s.Txt(c, "Tasks", s.Type.Section, s.Text2)
			s.Txt(c, itoa(done)+" of "+itoa(len(e.Todos)), s.Type.Section, s.Text3).FontFeatures("tnum")
		})
		for i, td := range e.Todos {
			ui.Row(c.Key(i)).Gap(10).AlignItems(ui.Start).Children(func() {
				mark := ui.Box(c).Size(18, 20).Center().Shrink(0)
				clr := s.Text
				switch td.Status {
				case "completed":
					clr = s.Text3
					mark.Children(func() { Icon(c, "check", 16, s.Ok) })
				case "in_progress":
					mark.Children(func() { ui.Box(c).Size(8, 8).Radius(4).Background(s.Work) })
				default:
					clr = s.Text2
					mark.Children(func() { ui.Box(c).Size(10, 10).Radius(5).Border(1.5, s.Text3) })
				}
				s.Txt(c, td.Text, s.Type.RowLine, clr).Wrap().Grow(1).Basis(0)
			})
		}
	})
}
