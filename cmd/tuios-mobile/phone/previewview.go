package phone

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const pageDraft = "page-"

type webView struct {
	servers
	page    PreviewPage
	refused error
	server  webServer
	gone    bool

	picking, finding bool
	el               *PageElement
	tall             float32
	comments         *ui.Signal[bool]
	to               string
	toID, toHarness  string
	offer            string
	hidden           map[string]bool
}

func (p *webView) port() string { return "port " + itoa(p.r.N) }

type pageAsk struct {
	words, yes, no string
	host           string
	file           bool
}

func (a *App) webPage(r Route) {
	p := &webView{servers: servers{r: r, now: func() {}}, server: webServer{Session: r.Session, Window: r.Window, Port: r.N}, hidden: map[string]bool{}, comments: ui.NewSignal(false)}
	shut := func() {
		if p.page != nil {
			p.page.Close()
		}
		p.page, p.refused, p.el, p.picking, p.finding, p.offer = nil, nil, nil, false, false, ""
	}
	tab := a.tab.Peek()
	ui.OnCleanup(shut)
	a.followServers(&p.servers, false, func() {
		i := slices.IndexFunc(p.all, func(w webServer) bool { return w.Port == r.N })
		if i >= 0 {
			p.server = p.all[i]
			if p.page != nil {
				if p.gone || p.page.State().Stopped {
					p.page.Reload()
				}
			}
		}
		p.gone = i < 0
	})
	open := func() {
		page, err := a.Hooks.OpenPage(r.Machine, r.N)
		if p.refused = err; err != nil {
			p.why, p.failed = whyNoPreview(r.Machine, err), refusedWords(r.Machine, "list", err)
			return
		}
		p.page = page
	}
	p.broke = func() error {
		if p.page == nil {
			return p.refused
		}
		return p.page.State().Err
	}
	p.again = func() {
		p.why, p.failed, p.refused = nil, "", nil
		if p.page != nil {
			p.page.Reload()
		}
	}
	ui.Watch(func() bool {
		a.on()
		return a.tab.Get() == tab && a.isUp(r.Machine) && p.page == nil && p.refused == nil
	}, func(want, _ bool) {
		if want {
			a.soon(func() {
				if p.page == nil {
					a.change(open)
				}
			})
		}
	})
	ui.Watch(func() bool { return a.tab.Get() == tab }, func(here, was bool) {
		if was && !here {
			a.change(shut)
		}
	})
	ui.Watch(func() bool { a.on(); return p.page != nil && !p.gone && a.isUp(r.Machine) }, func(ok, was bool) {
		if was && !ok {
			p.picking = false
		}
	})
	state := ui.NewMemo(func() PageState {
		a.on()
		if p.page == nil {
			return PageState{Loading: true, Path: "/"}
		}
		return p.page.State()
	})
	a.webHead(p, state)
	ui.DynamicOn(func() previewFace { a.on(); return a.webFace(p, state.Get()) }, func(f previewFace) { a.webBody(p, state, f) })
	a.pageCommentSheet(p)
}

func (a *App) webFace(p *webView, st PageState) previewFace {
	why := p.why
	if st.Err != nil {
		why = whyNoPreview(p.r.Machine, st.Err)
	}
	switch {
	case !a.isUp(p.r.Machine):
		return previewAway
	case why != nil && len(why.missing) > 0:
		return previewRefused
	case why != nil:
		return previewWhy
	case st.Err != nil:
		return previewFailed
	case p.gone || st.Stopped:
		return previewStopped
	case p.refused != nil:
		return previewUnopened
	case p.page == nil:
		return previewLooks
	}
	return previewShows
}

func (a *App) webHead(p *webView, state *ui.Memo[PageState]) {
	r := p.r
	row(s.Gap(4), s.MinHeight(64), s.NoShrink(true), s.Padding(4, 12, 4, 8)).Children(func() {
		iconButton("x", "Close the page", func() { a.back() })
		column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
			line(func() string { return cmp.Or(oneLine(state.Get().Title, 80), r.Label) }, font.Header, tone.Text).Role(ui.RoleHeading)
			pathLine(func() string { return "localhost:" + itoa(r.N) + oneLine(state.Get().Path, 120) + ", " + r.Machine }, font.Line, tone.Text2).Style(tabular)
		})
		ui.Show(func() bool { a.on(); return a.webFace(p, state.Get()) == previewShows }, func() {
			ui.Show(func() bool { return state.Get().Loading }, func() {
				row(s.Size(s.Px(48)), s.Justify(s.Center)).Label("Loading").Children(func() { ui.Spinner().Style(s.Size(s.Px(18))) })
			}, func() {
				iconButton("refresh-cw", "Reload", func() {
					if p.page != nil {
						p.page.Reload()
					}
				})
			})
		})
	})
}

func (a *App) webBody(p *webView, state *ui.Memo[PageState], f previewFace) {
	m := p.r.Machine
	again := func() {
		a.change(func() {
			p.again()
			p.now()
		})
	}
	st := ui.Untrack(state.Get)
	switch f {
	case previewLooks:
		column(s.PaddingX(margin)).Children(a.loadingLine)
	case previewAway:
		a.sayWhy(whyNot{title: m + " is not connected.", body: "The page opens again when it connects."}, nil)
	case previewRefused:
		if p.why == nil {
			p.why = whyNoPreview(m, st.Err)
		}
		a.refusedPages(&p.servers)
	case previewWhy:
		why := p.why
		if why == nil {
			why = whyNoPreview(m, st.Err)
		}
		a.sayWhy(*why, again)
	case previewFailed:
		a.sayWhy(whyNot{title: "The page did not load.", body: refusedWords(m, "list", st.Err)}, again)
	case previewStopped:
		a.sayWhy(whyNot{title: "The server on " + p.port() + " stopped.", body: "Start it again on " + m + ". The page opens again when the server answers."}, again)
	case previewUnopened:
		a.sayWhy(whyNot{title: "The page did not open.", body: refusedWords(m, "list", p.refused)}, again)
	case previewShows:
		box := column(s.Grow(1), s.Basis(0), s.MinHeight(0), s.Overflow(s.Clip))
		box.Children(func() {
			p.page.View().Style(s.Grow(1), s.Basis(0), s.MinHeight(0))
			a.pickLayer(p)
		})
		ui.Show(func() bool { return state.Get().CanBack }, func() {
			ui.Shortcut(0, ui.KeyBack, func() { p.page.Back() })
		})
		a.pageAsks(p, state)
		ui.Show(func() bool { return a.agentsOn(p.r.Machine) || state.Get().CanBack }, func() { a.pageBar(p, state) })
	}
}

func (a *App) pickLayer(p *webView) {
	ui.Show(func() bool { a.on(); return p.picking }, func() {
		var down ui.Point
		moved := false
		layer := ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.BorderWidth(2), s.BorderColor(tone.Accent), ui.Animate(colorMove), s.Enter(s.Opacity(0))).Role(ui.RoleButton).Label("Tap the part that you mean")
		layer.OnPointer(func(ev ui.PointerEvent) {
			switch ev.Kind {
			case ui.PointerPress:
				down, moved = ev.Window, false
			case ui.PointerMove:
				moved = moved || math.Hypot(float64(ev.Window.X-down.X), float64(ev.Window.Y-down.Y)) >= fingerSlop
			case ui.PointerRelease:
				if box := layer.Bounds(); !moved && box.W > 0 && box.H > 0 {
					p.tall = box.H
					a.pick(p, float64(ev.X/box.W), float64(ev.Y/box.H))
				}
			}
		})
	})
	ui.DynamicOn(func() *PageElement { a.on(); return p.el }, func(el *PageElement) {
		if el == nil {
			return
		}
		at := func(i int, whole float32) float32 { return float32(min(max(el.Box[i], 0), 1)) * whole }
		if x0, y0, x1, y1 := at(0, 100), at(1, p.tall), at(2, 100), at(3, p.tall); x1 > x0 && y1 > y0 {
			ui.Box().Style(s.Position(s.Absolute), s.Left(s.Percent(x0)), s.Top(y0), s.Width(s.Percent(x1-x0)), s.Height(y1-y0), s.BorderWidth(2), s.BorderColor(tone.Accent), s.Radius(4))
		}
	})
}

func (a *App) pick(p *webView, x, y float64) {
	page := p.page
	if p.finding || page == nil {
		return
	}
	p.finding = true
	page.Pick(x, y, func(el PageElement, ok bool) {
		a.soon(func() {
			if p.page != page {
				return
			}
			p.finding = false
			if ok && p.picking {
				a.change(func() { p.picking, p.el = false, &el })
				p.comments.Set(true)
			}
		})
	})
}

func (a *App) askOfPage(p *webView, st PageState) pageAsk {
	if p.page == nil || p.picking {
		return pageAsk{}
	}
	var closed, open string
	still := false
	for _, site := range p.page.Sites() {
		still = still || site.Host == p.offer
		switch {
		case p.hidden[site.Host]:
		case site.Can:
			open = cmp.Or(open, site.Host)
		default:
			closed = cmp.Or(closed, site.Host)
		}
	}
	if !still {
		p.offer = ""
	}
	if p.offer == "" && !st.Loading {
		p.offer = open
	}
	switch host := p.offer; {
	case st.WantsFile:
		return pageAsk{words: "This page asks for a file. It can read each file that you choose.", yes: "Choose a file", no: "Cancel", file: true}
	case host != "":
		return pageAsk{words: "This page loads from " + host + ". The preview blocks that site.", yes: "Allow", no: "Not now", host: host}
	case st.Away != "":
		return pageAsk{words: "This page tried to open " + oneLine(st.Away, 80) + ". A preview stays on its own server."}
	case closed != "":
		return pageAsk{words: "This page tried to load from " + oneLine(closed, 100) + ". A preview cannot open that address.", no: "Hide", host: closed}
	}
	return pageAsk{}
}

func (a *App) answerPage(p *webView, q pageAsk, yes bool) {
	if p.page == nil {
		return
	}
	switch {
	case q.file:
		p.page.AnswerFile(yes)
	case yes:
		p.offer = ""
		p.page.Allow(q.host)
	default:
		p.hidden[q.host], p.offer = true, ""
	}
	a.change(func() {})
}

func (a *App) pageAsks(p *webView, state *ui.Memo[PageState]) {
	size, safe := ui.Current().Size(), ui.Current().SafeArea()
	ui.DynamicOn(func() pageAsk { a.on(); return a.askOfPage(p, state.Get()) }, func(q pageAsk) {
		if q.words == "" {
			return
		}
		armed, holds := ui.NewSignal(false), 0
		hold := func() {
			holds++
			mine := holds
			armed.Set(false)
			a.after(askSettle, func() {
				if mine == holds {
					armed.Set(true)
				}
			})
		}
		box := column(s.NoShrink(true), s.Gap(10), s.Padding(12, margin, 4, margin))
		tall := box.Size()
		early := false
		box.Children(func() {
			txt(q.words, font.Line, tone.Text)
			if q.no == "" {
				return
			}
			row(s.Gap(8), s.Wrap(true)).Children(func() {
				answer := func(label string, k look, yes bool) {
					button(label, k, func() {
						if early || !armed.Peek() {
							early = false
							hold()
							return
						}
						a.answerPage(p, q, yes)
					}).OnPress(func(down bool) {
						if !down {
							return
						}
						if early = !armed.Peek(); early {
							hold()
						}
					}).Style(s.Opacity(func() float32 {
						if armed.Get() {
							return 1
						}
						return 0.45
					}))
				}
				if q.yes != "" {
					answer(q.yes, lookMain, true)
				}
				answer(q.no, lookPlain, false)
			})
		})
		ui.Watch(func() string {
			a.on()
			return fmt.Sprint(size.Get(), safe.Get(), tall.Get(), p.comments.Get(), a.away.Get())
		}, func(string, string) { hold() })
		if q.no != "" {
			ui.Shortcut(0, ui.KeyBack, func() { a.answerPage(p, q, false) })
		}
	})
}

func (a *App) pageBar(p *webView, state *ui.Memo[PageState]) {
	safe := ui.Current().SafeArea()
	row(s.NoShrink(true), s.Gap(8), s.Justify(s.Center), s.Padding(8, margin, 0, margin), s.PaddingBottom(func() float32 {
		if safe.Get().Bottom > 0 {
			return 8
		}
		return 14
	})).Children(func() {
		ui.Show(func() bool { a.on(); return p.picking }, func() {
			stop := func() { a.change(func() { p.picking = false }) }
			ui.Shortcut(0, ui.KeyBack, stop)
			ui.Show(func() bool { return a.scale() < largeText }, func() { Icon("scan-line", 20, tone.Accent) })
			txt(func() string {
				if a.scale() >= largeText {
					return "Tap a part."
				}
				return "Tap the part that you mean."
			}, font.Line, tone.Text).Style(s.Grow(1), s.Basis(0), s.MinWidth(0))
			button("Cancel", lookPlain, stop)
		}, func() {
			ui.Show(func() bool { return state.Get().CanBack }, func() {
				iconButton("arrow-left", "Previous page", func() { p.page.Back() }).Style(s.Background(tone.Fill))
			})
			if !a.agentsOn(p.r.Machine) {
				return
			}
			tap("Comment on the page", func() { a.change(func() { p.picking = true }) }).Style(s.Direction(s.Horizontal), s.MinHeight(52), s.Gap(8), s.Padding(8, 16), s.Background(tone.Fill), s.Radius(controlRadius), s.Align(s.Center), s.Justify(s.Center), s.Shrink(1), s.NoShrink(false), s.MinWidth(touch)).Children(func() {
				ui.Show(func() bool { return a.scale() < hugeText }, func() { Icon("message-square", 20, tone.Text) })
				txt("Comment", font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
			})
		})
	})
}

func (a *App) commentAgents(p *webView) []dc.Agent {
	m, r := a.machineOf(p.r.Machine), p.r
	if m == nil {
		return nil
	}
	rank := func(ag dc.Agent) int {
		switch {
		case ag.Window == p.to:
			return 0
		case ag.Window == r.Window && p.server.Session == r.Session:
			return 1
		case ag.Window == p.server.Window:
			return 2
		case ag.Session == p.server.Session:
			return 3
		case ag.Window == r.Window:
			return 4
		}
		return 5
	}
	var out []dc.Agent
	for _, ag := range m.State.Agents {
		if ag.Host == "" && ag.Harness != "" && rank(ag) < 5 {
			out = append(out, ag)
		}
	}
	slices.SortStableFunc(out, func(x, y dc.Agent) int { return cmp.Compare(rank(x), rank(y)) })
	return out
}

func (a *App) pageCommentSheet(p *webView) {
	room, size := sheetRoom(), ui.Current().Size()
	ui.Watch(p.comments.Get, func(on, was bool) {
		if was && !on {
			a.change(func() { p.el = nil })
		}
	})
	a.sheetOver(p.comments, "Comment on the page", func() string {
		a.on()
		if p.el == nil {
			return "Comment"
		}
		if room() < tightRoom && a.scale() >= largeText {
			words := oneLine(p.el.Words, 40)
			heading := s.Of(s.Font(UIFont), s.FontSize(font.Sheet.Size*a.scale()), s.FontWeight(font.Sheet.Weight))
			if words != "" && ui.ShapeText(words, heading, 0).Width <= size.Get().Width-2*margin-60 {
				return words
			}
			return "Comment"
		}
		return p.el.label()
	}, 0.9, func() (func(), func()) {
		return func() { a.pageComment(p) }, func() {}
	})
}

type commentTo struct{ window, session, name, harness, id string }

func (a *App) pageComment(p *webView) {
	d := a.draft(pageDraft + p.r.key())
	if to, ok := a.draftTo[d]; ok && d.Peek() != "" {
		p.to, p.toID, p.toHarness = to.window, to.agent.AgentSessionID, to.agent.Harness
	}
	choose := func(t commentTo) {
		p.to, p.toID, p.toHarness = t.window, t.id, t.harness
		a.draftTo[d] = recipient{t.window, dc.Expect{Harness: t.harness, AgentSessionID: t.id}}
	}
	agents := ui.NewMemoFunc(func() []commentTo {
		a.on()
		var out []commentTo
		for _, ag := range a.commentAgents(p) {
			out = append(out, commentTo{ag.Window, ag.Session, cmp.Or(ag.Name, ag.Window), ag.Harness, ag.AgentSessionID})
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(agents.Get()) == 0 }, func() {
		txt("No agent runs in this project. Start one, then comment again.", font.Body, tone.Text2)
	})
	chosen := func(t commentTo) bool {
		a.on()
		return p.to == "" || p.to == t.window && p.toID == t.id && p.toHarness == t.harness
	}
	missing := func() bool { l := agents.Get(); return len(l) > 0 && !chosen(l[0]) }
	ui.Show(missing, func() { txt("The selected agent left. Choose an agent for this comment.", font.Body, tone.Text2) })
	ui.Show(func() bool { return len(agents.Get()) > 1 || missing() }, func() {
		at := ui.NewScrollState()
		withMark(ui.Row().Style(s.Overflow(s.ScrollX), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).TrackScroll(at), MarkWide).Children(func() {
			txt("To", font.Line, tone.Text2).Style(s.NoShrink(true))
			byName := func() []commentTo {
				return slices.SortedStableFunc(slices.Values(agents.Get()), func(x, y commentTo) int { return strings.Compare(x.name+x.window, y.name+y.window) })
			}
			ui.For(byName, func(t commentTo) string { return t.window + "\x00" + t.id + "\x00" + t.harness }, func(t commentTo) {
				on := func() bool { l := agents.Get(); return len(l) > 0 && l[0].window == t.window && chosen(l[0]) }
				chip := tap("Send to "+t.name, func() {
					a.change(func() { choose(t) })
					a.keepDrafts()
				}).KeepFocus().AccessSelected(on).Style(s.Padding(8, 12), s.Radius(12), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
					if on() {
						return tone.PrimBg
					}
					return tone.Fill
				})).Children(func() {
					txt(t.name, font.Section, tone.Text).Style(s.NoWrap(true), s.TextColor(func() s.Color {
						if on() {
							return tone.PrimFg
						}
						return tone.Text
					}))
				})
				inSight(chip, on, at)
				ui.Watch(textScale(), func(_, _ float32) {
					if ui.Untrack(on) {
						afterFrame(func() { chip.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true}) })
					}
				})
			})
		})
	})
	ui.Watch(d.Get, func(now, was string) {
		if now != was {
			if now != "" {
				if l := agents.Get(); len(l) > 0 && chosen(l[0]) {
					choose(l[0])
				}
			}
			a.keepDrafts()
		}
	})
	voice := ui.NewSignal(voiceOff)
	ui.DynamicOn(func() commentTo {
		if l := agents.Get(); len(l) > 0 && chosen(l[0]) {
			return l[0]
		}
		return commentTo{}
	}, func(t commentTo) {
		if t.window == "" {
			return
		}
		hint := "Tell " + t.name + " what to change"
		shown := func() string {
			switch voice.Get() {
			case voiceOn:
				return "Listening"
			case voiceNone:
				return "No speech recorded. Type instead."
			}
			if a.scale() >= largeText || len([]rune(hint)) > 28 {
				return "What to change"
			}
			return hint
		}
		var speak func()
		if a.Hooks.Dictate != nil {
			speak = func() { a.speakIn(d, voice) }
			a.voiceAsk(d, voice)
		}
		room := sheetRoom()
		input := sendBox(d, hint, s.Background(tone.Fill), shown, func() bool { return true }, func() bool { return voice.Get() == voiceOn }, speak, func(bool) {}, func() { a.sendComment(p, t, d) })
		input.Style(s.Dynamic(func() s.Attr {
			line := font.Body.Line * a.scale()
			lines := max(1, int((room()*0.45-24)/line))
			height := float32(lines) * line
			if line >= touch {
				return s.Of(s.MarginY(12), s.PaddingY(0), s.MaxHeight(height))
			}
			return s.MaxHeight(height + 24)
		}))
		input.Focus()
	})
}

func (a *App) sendComment(p *webView, t commentTo, d *ui.Signal[string]) {
	r := Route{Kind: routeTalk, Machine: p.r.Machine, Session: t.session, Window: t.window, Title: t.name, Harness: t.harness}
	if p.el == nil || !a.may(r.Machine, messageRight(r.Harness)) {
		return
	}
	if now := a.sawAgent(r); now.AgentSessionID != t.id || now.Harness != t.harness {
		a.say("The agent changed. Choose an agent for this comment.", nil)
		return
	}
	if _, err := a.send(r, message{Text: pageCommentMessage(d.Peek(), p.r.N, *p.el)}); err != nil {
		a.say(err.Error(), nil)
		a.feel(FeelWrong)
		return
	}
	d.Set("")
	a.flushDrafts(draftRetry)
	p.comments.Set(false)
	a.feel(FeelDone)
	a.say("Sending your comment to "+t.name, nil)
}
