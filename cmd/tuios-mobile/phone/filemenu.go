package phone

import (
	"context"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

type fileMenu struct {
	title  string
	source string
	header func()
	lines  int
	body   func()
	closed func()
}

func (f *filing) show(m *fileMenu) {
	f.leave()
	f.menu.Set(m)
	f.open.Set(true)
}

func (f *filing) hide() { f.open.Set(false) }

func (f *filing) leave() {
	if m := f.menu.Peek(); m != nil && m.closed != nil {
		fn := m.closed
		m.closed = nil
		fn()
	}
}

func (f *filing) sheets() {
	ui.Watch(f.open.Get, func(on, was bool) {
		if was && !on {
			f.leave()
		}
	})
	f.followCamera()
	size := ui.Current().Size()
	ui.DynamicOn(f.menu.Get, func(m *fileMenu) {
		if m == nil {
			return
		}
		tall := float32(0.92)
		if h := ui.Untrack(size.Get).Height; m.lines > 0 && h > 0 {
			tall = min(tall, (176+58*float32(m.lines))*max(1, ui.Untrack(f.a.scale))/h)
		}
		if m.header == nil {
			f.a.sheet(f.open, m.title, tall, m.body)
			return
		}
		f.a.sheetFrame(f.open, m.title, tall, func() bool { return false }, func(grow s.Attr, height *ui.Signal[float32]) {
			top := row(s.NoShrink(true), s.Gap(func() float32 {
				if size.Get().Width < 360 {
					return 4
				}
				return 12
			}), s.Padding(8, 8, 8, margin)).Children(func() {
				m.header()
				iconButton("x", "Close", f.hide).Style(s.AlignSelf(s.Start))
			})
			var under ui.Element
			ui.ScrollView().Style(grow, s.MinHeight(0)).Children(func() {
				under = column(s.Padding(8, margin, 24, margin), s.Gap(12)).Children(m.body)
			})
			ui.Watch(func() float32 { return top.Size().Get().Height + under.Size().Get().Height }, func(v, _ float32) { height.Set(v) })
		})
	})
}

type fileChoice struct {
	icon, name, line string
	run              func()
}

func (f *filing) choices(title string, list ...fileChoice) *fileMenu {
	return &fileMenu{title: title, lines: len(list), body: func() {
		column(s.MarginX(-8)).Children(func() { f.rowsOf(list) })
	}}
}

func (f *filing) rowsOf(list []fileChoice) {
	size := ui.Current().Size()
	low := func() bool { return size.Get().Height < lowSheet }
	for i, c := range list {
		separate := c.icon == "trash-2"
		if separate && i > 0 {
			ui.Box().Style(s.Height(12), s.NoShrink(true))
		}
		it := item{Icon: c.icon, Name: fixed(c.name), First: i == 0 || separate, NoChevron: true, Danger: separate, Tap: func() {
			f.hide()
			c.run()
		}}
		if c.line != "" {
			it.Line, it.Path = fixed(c.line), strings.Contains(c.line, "/")
		}
		el := it.show()
		if separate {
			el.Style(s.Background(tone.Err.Alpha(0.08)), s.Radius(12))
		}
		el.Style(s.MinHeight(func() float32 {
			if low() {
				return touch
			}
			return 48
		}), s.PaddingY(func() float32 {
			if low() {
				return 2
			}
			return 8
		}))
	}
}

func (f *filing) named(title, old, ok string, run func(string)) *fileMenu {
	return &fileMenu{title: title, body: func() {
		name := ui.NewSignal(old)
		done := func() {
			if v := strings.TrimSpace(name.Peek()); v != "" && v != old {
				f.hide()
				run(v)
			}
		}
		field(name, "Name", "").OnSubmit(done).ReturnKey(ui.ReturnDone)
		button(ok, lookMain, done).Disabled(func() bool { v := strings.TrimSpace(name.Get()); return v == "" || v == old })
	}}
}

func (a *App) copyPath(p string) {
	if a.Hooks.Copy != nil {
		a.Hooks.Copy(p)
	}
	a.say("Copied the path.", nil)
}

func (p *folderPage) menu() *fileMenu {
	a, m, at := p.a, p.r.Machine, p.place.Peek()
	var list []fileChoice
	if !p.find && at.Known && at.Files && !at.Write {
		list = append(list, fileChoice{"arrow-up", "Send files here", "", func() {
			a.fs.show(&fileMenu{title: "Send files here", lines: 2, body: func() {
				txt("This folder takes no files from this device.", font.Line, tone.Text2)
				if at.Root != "" {
					a.toReceive(m, "Open "+a.fs.short(m, at.Root), func(dir string) { a.fs.hide(); a.openFiles(m, dir) })
				} else {
					txt("Choose a different folder.", font.Line, tone.Text2)
				}
			}})
		}})
	}
	if at.Write && !p.find {
		list = append(list, fileChoice{"plus", "New folder", "", func() {
			a.fs.show(a.fs.named("New folder", "", "Make the folder", func(name string) {
				p.change(func() error {
					_, err := a.Hooks.Files.MakeFolder(m, at.Dir, name)
					return err
				})
			}))
		}})
	}
	hidden := fileChoice{"file-text", "Show hidden files", "Names that start with a dot", nil}
	if p.ask.Peek().Hidden {
		hidden.name, hidden.line = "Hide hidden files", ""
	}
	hidden.run = func() { p.ask.Update(func(q listAsk) listAsk { q.Hidden = !q.Hidden; return q }) }
	dir := at.Dir
	if dir == "" {
		dir = p.r.Label
	}
	list = append(list, hidden,
		fileChoice{"rotate-ccw", "Read it again", "", p.again},
		fileChoice{"copy", "Copy the path", a.fs.short(m, dir), func() { a.copyPath(dir) }})
	return a.fs.choices(p.r.Title, list...)
}

func (p *folderPage) change(fn func() error) {
	go func() {
		if err := fn(); err != nil {
			p.a.Toast(files.Explain(p.r.Machine, err).Text)
		}
		p.a.later(p.again)
	}()
}

func (p *folderPage) rowMenu(r fileRow) *fileMenu {
	a, m, at := p.a, p.r.Machine, p.place.Peek()
	list := []fileChoice{{r.icon(), "Open", "", func() { p.open(r) }}}
	if at.Files {
		list = append(list, a.fileChoices(m, r)...)
	}
	list = append(list, fileChoice{"copy", "Copy the path", "", func() { a.copyPath(r.Path) }})
	if at.Write {
		list = append(list,
			fileChoice{"pencil", "Rename", "", func() {
				a.fs.show(a.fs.named("Rename", r.Name, "Rename", func(name string) {
					p.change(func() error { return a.Hooks.Files.Rename(m, r.Path, name) })
				}))
			}},
			fileChoice{"trash-2", "Move to the trash", "", func() {
				p.change(func() error {
					gone, err := a.Hooks.Files.Trash(m, r.Path)
					if len(gone) > 0 {
						a.offer(r.Name+" is in the trash of "+m+".", func() error {
							defer a.later(p.again)
							return a.Hooks.Files.Untrash(m, gone)
						})
					}
					return err
				})
			}})
	}
	var copyTo []fileChoice
	if at.Files {
		copyTo = a.machineCopy(m, r)
	}
	menu := a.fs.choices(r.Name, list...)
	menu.source = r.Path
	menu.header = func() {
		location := a.fs.short(m, path.Dir(r.Path))
		ui.DynamicOn(func() bool { return a.scale() >= largeText }, func(large bool) {
			if !large {
				row(s.Size(s.Px(44)), s.NoShrink(true), s.Radius(12), s.Background(tone.Accent.Alpha(0.08)), s.Justify(s.Center)).Children(func() { Icon(r.icon(), 24, tone.Accent) })
			}
			details := column(s.Grow(1), s.Basis(0), s.MinWidth(0))
			details.Children(func() {
				title := font.Sheet
				if large {
					title = font.Name
				}
				line(r.Name, title, tone.Text).Role(ui.RoleHeading).TruncateMiddle()
				ui.Show(func() bool { return large && details.Size().Get().Width < 312 }, func() {
					row(s.Gap(8)).Children(func() {
						Icon(r.icon(), 16, tone.Accent)
						pathLine(m, font.Small, tone.Text2).Style(s.Grow(1), s.Basis(0))
					})
					locationPath(fixed(location))
				}, func() {
					row(s.Gap(4)).Children(func() {
						if large {
							Icon(r.icon(), 16, tone.Accent)
						}
						pathLine(m, font.Small, tone.Text2).Style(s.MaxWidth(s.Percent(54)))
						Icon("chevron-right", 14, tone.Text3)
						locationPath(fixed(location)).Style(s.Grow(1), s.Basis(0))
					})
				})
			})
		})
	}
	menu.body = func() {
		size := ui.Current().Size()
		ui.Show(func() bool {
			return at.Files && size.Get().Width >= 360 && size.Get().Height >= 640 && a.scale() < largeText
		}, func() {
			for start := 0; start < 4; start += 2 {
				row(s.Gap(8), s.Align(s.Stretch), s.NoShrink(true), s.MarginBottom(-4)).Children(func() {
					for i, c := range list[start : start+2] {
						fill, ink, sign := tone.Accent.Alpha(0.08), tone.Text, tone.Accent
						if start+i == 0 {
							fill, ink, sign = tone.PrimBg, tone.PrimFg, tone.PrimFg
						}
						tap(c.name, func() { a.fs.hide(); c.run() }).Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.MinHeight(74), s.Direction(s.Vertical), s.Align(s.Center), s.Justify(s.Center), s.Gap(4), s.Padding(10, 6), s.Radius(16), s.Background(fill)).Children(func() {
							Icon(c.icon, 20, sign)
							txt(c.name, font.Line, ink).Style(s.FontWeight(600), s.TextAlign(s.Center))
							if c.line != "" {
								txt(c.line, font.Small, ink).Style(s.TextAlign(s.Center))
							}
						})
					}
				})
			}
			column(s.MarginX(-8)).Children(func() { a.fs.rowsOf(slices.Concat(copyTo, list[4:])) })
		}, func() {
			column(s.MarginX(-8)).Children(func() { a.fs.rowsOf(slices.Insert(slices.Clone(list), 1, copyTo...)) })
		})
	}
	return menu
}

func fileSymbol(name, fallback string) string {
	if icon(name) != nil {
		return name
	}
	return fallback
}

func (a *App) machineCopy(machine string, r fileRow) []fileChoice {
	var places []fileChoice
	for _, m := range a.snap.Machines {
		if !m.Up() || m.Name == machine || len(m.Rights.Missing("files")) > 0 {
			continue
		}
		places = append(places, fileChoice{"folder", "Downloads on " + m.Name, "", func() { a.place(outgoing{machine: machine, row: r}, m.Name, "") }})
	}
	if len(places) == 0 {
		return nil
	}
	return []fileChoice{{"laptop", "Copy to another machine", "", func() { a.fs.show(a.fs.choices("Copy "+r.Name, places...)) }}}
}

func (a *App) fileChoices(machine string, r fileRow) []fileChoice {
	save := ""
	if r.Folder {
		save = "As a zip file"
	}
	list := []fileChoice{
		{"arrow-up", "Send to an agent", "", func() { a.fs.show(a.sendMenu(outgoing{machine: machine, row: r})) }},
		{fileSymbol("save", "arrow-down"), "Save to this device", save, func() { a.want(machine, r.Path, files.ToSave) }},
		{fileSymbol("share", "external-link"), "Share", "", func() { a.want(machine, r.Path, files.ToShare) }},
		{"folder", "Copy to a folder", "On this machine or another one", func() {
			a.fs.show(a.folderMenu("Copy "+r.Name, "", func(to, dir string) {
				a.act(to, func() error { _, err := a.Hooks.Files.Between(machine, r.Path, to, dir); return err })
			}))
		}},
	}
	if !a.agentsOn(machine) {
		return list[1:]
	}
	return list
}

func (a *App) sourceMenu(machine, dir string) *fileMenu {
	take := func(pick func() ([]files.Taken, error)) func() {
		return func() {
			go func() {
				got, err := pick()
				if err != nil {
					a.Toast("No file came. " + err.Error())
					return
				}
				if len(got) == 0 {
					return
				}
				if _, err := a.Hooks.Files.Put(machine, dir, got); err != nil {
					a.Toast(files.Explain(machine, err).Text)
				}
				a.FilesChanged()
			}()
		}
	}
	return a.fs.choices("Send files to "+folderName(dir),
		fileChoice{"file-text", "Choose files", "Pictures, documents, anything", take(a.Hooks.Files.PickFiles)},
		fileChoice{"camera", "Take a photo", "", func() { a.withCamera(take(a.Hooks.Files.TakePhoto)) }})
}

// Incoming shows where files go that another app shared with this one. It is
// safe on any goroutine.
func (a *App) Incoming(list []files.Taken, err error) {
	a.later(func() {
		switch {
		case err != nil:
			a.say("No file came. "+err.Error(), nil)
		case len(list) > 0:
			a.newOpen.Set(false)
			a.fs.show(a.sendMenu(outgoing{taken: list}))
		}
	})
}

// IncomingText shows which agent gets a text or a link that another app shared
// with this one. It is safe on any goroutine.
func (a *App) IncomingText(text string) {
	a.later(func() {
		if text = strings.TrimSpace(text); text != "" && a.Hooks.Files != nil {
			a.newOpen.Set(false)
			if a.terminalsOnly() {
				a.dialog.Set(&dialog{title: "Copy the text?", note: "Paste it into a terminal when you are ready.", ok: "Copy", submit: func(string) { a.copy(text) }})
				return
			}
			a.fs.show(a.sendMenu(outgoing{text: text}))
		}
	})
}

type outgoing struct {
	text    string
	taken   []files.Taken
	machine string
	row     fileRow
	to, say string
}

func (o outgoing) words() string {
	if o.text != "" {
		return o.text
	}
	if len(o.taken) == 0 {
		return o.row.Name + " on " + o.machine
	}
	var size int64
	for _, f := range o.taken {
		size += f.Size
	}
	names := o.taken[0].Name
	switch n := len(o.taken); {
	case n == 2:
		names += " and " + o.taken[1].Name
	case n > 2:
		names += " and " + strconv.Itoa(n-1) + " more"
	}
	return names + ", " + sizeWords(size)
}

func (o outgoing) title() string {
	if n := len(o.taken); n > 1 {
		return "Send " + strconv.Itoa(n) + " files"
	}
	if o.text != "" {
		return "Send to an agent"
	}
	return "Send a file"
}

const mostAgents = 4

type target struct {
	Agent files.Agent
	Line  string
	Lamp  lamp
	Fits  bool
}

func (t target) key() string {
	return strings.Join([]string{t.Agent.Machine, t.Agent.Session, t.Agent.Window}, "\x00")
}

func (a *App) targets(o outgoing) []target {
	var out []target
	for _, m := range a.snap.Machines {
		if !m.Up() {
			continue
		}
		homes := map[string]bool{}
		for _, ss := range m.State.Sessions {
			dir := strings.TrimRight(ss.Folder(), "/")
			homes[ss.Name] = m.Name == o.machine && dir != "" && strings.HasPrefix(o.row.Path, dir+"/")
		}
		for _, ag := range m.State.Agents {
			if !isAgent(ag) || slices.Contains(shells, ag.Harness) {
				continue
			}
			t := target{Agent: files.Agent{Machine: m.Name, Session: ag.Session, Window: ag.Window, Name: Row{Machine: m.Name, Agent: &ag}.Name(), Harness: ag.Harness, Talk: ag.AgentSessionID}, Fits: homes[ag.Session]}
			word := "finished"
			switch t.Lamp = lampOk; ag.State {
			case dc.AgentNeedsInput:
				word, t.Lamp = "needs you", lampNeed
			case dc.AgentWorking:
				word, t.Lamp = "at work", lampWork
			case dc.AgentErrored:
				word, t.Lamp = "stopped", lampErr
			case dc.AgentUnknown:
				word, t.Lamp = "quiet", lampOff
			}
			t.Line = ag.Session + " on " + m.Name + ", " + word
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(x, y target) int {
		rank := func(t target) int {
			n := 0
			if !t.Fits {
				n = 4
			}
			if t.Lamp != lampWork && t.Lamp != lampNeed {
				n += 2
			}
			if t.Agent.Machine != o.machine {
				n++
			}
			return n
		}
		return rank(x) - rank(y)
	})
	return out
}

func (a *App) startFor(o outgoing) {
	words := o.text
	if o.row.Path != "" {
		if !a.may(o.machine, "open") {
			return
		}
		words = pathWords("", []string{o.row.Path})
	}
	a.fs.hide()
	if words != "" {
		a.form.text.Set(strings.TrimSpace(strings.TrimSpace(a.form.text.Peek()) + "\n" + words))
	}
	if o.row.Path != "" {
		a.NewIn(o.machine, path.Dir(o.row.Path))
		return
	}
	a.newOpen.Set(true)
}

func (a *App) sendMenu(o outgoing) *fileMenu {
	m := &fileMenu{title: o.title()}
	if len(o.taken) > 0 {
		m.closed = func() { a.Hooks.Files.Drop(o.taken) }
	}
	sent := func() {
		m.closed = nil
		a.fs.hide()
	}
	m.body = func() {
		txt(o.words(), font.Line, tone.Text2).Style(s.MarginTop(-10), s.MaxLines(2))
		if a.agentsOn(o.machine) {
			a.sendToAgent(o, sent)
		}
		if o.text != "" {
			return
		}
		column(s.Gap(8)).Children(func() {
			label := "Copy to a folder"
			if a.agentsOn(o.machine) {
				label = "Or copy " + map[bool]string{true: "it", false: "them"}[len(o.taken) < 2] + " to a folder"
			}
			txt(label, font.Section, tone.Text2).Role(ui.RoleHeading)
			card(func() {
				first := true
				for _, mc := range a.snap.Machines {
					if !mc.Up() || mc.Name == o.machine || len(mc.Rights.Missing("files")) > 0 {
						continue
					}
					item{Icon: "folder", Name: fixed("Downloads on " + mc.Name), First: first, NoChevron: true, Tap: func() {
						sent()
						a.place(o, mc.Name, "")
					}}.show()
					first = false
				}
				item{Icon: "folder", Name: fixed("Another folder"), First: first, Tap: func() {
					next := a.folderMenu("Choose a folder", o.machine, func(machine, dir string) { a.place(o, machine, dir) })
					next.closed, m.closed = m.closed, nil
					a.fs.show(next)
				}}.show()
			})
		})
	}
	return m
}

func (a *App) sendToAgent(o outgoing, sent func()) {
	agents := ui.NewMemoFunc(func() []target { a.on(); return a.targets(o) }, slices.Equal)
	all := ui.NewSignal(false)
	few := ui.NewMemoFunc(func() []target {
		list := agents.Get()
		if len(list) > mostAgents+1 && !all.Get() {
			return list[:mostAgents]
		}
		return list
	}, slices.Equal)
	chosen := ui.NewSignal(o.to)
	if list := ui.Untrack(agents.Get); o.to == "" && len(list) > 0 && list[0].Fits {
		chosen = ui.NewSignal(list[0].key())
	}
	pick := func() (target, bool) {
		for _, t := range agents.Get() {
			if t.key() == chosen.Get() {
				return t, true
			}
		}
		return target{}, false
	}
	none := func() bool {
		_, ok := pick()
		return !ok
	}
	left := func() bool { return chosen.Get() != "" && none() }
	say := ui.NewSignal(o.say)
	ui.Show(func() bool { return len(agents.Get()) > 0 }, func() {
		column(s.Gap(8)).Children(func() {
			txt("Give to an agent", font.Section, tone.Text2).Role(ui.RoleHeading)
			card(func() {
				ui.For(few, target.key, func(t target) {
					if ui.Untrack(agents.Get)[0] != t {
						hairline(60)
					}
					on := func() bool { return chosen.Get() == t.key() }
					tap(t.Agent.Name+", "+t.Line, func() { chosen.Set(t.key()) }).AccessSelected(on).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(12), s.Padding(8, 16), s.MinHeight(64)).Children(func() {
						tile(t.Agent.Harness, 32, t.Lamp, tone.Raised)
						column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
							line(t.Agent.Name, font.Name, tone.Text)
							line(t.Line, font.Line, tone.Text2)
						})
						ui.Show(on, func() { Icon("check", 20, tone.Accent) }, func() { ui.Box().Style(s.Width(20), s.NoShrink(true)) })
					})
				})
				ui.Show(func() bool { return len(few.Get()) < len(agents.Get()) }, func() {
					hairline(60)
					tap("Show all agents", func() { all.Set(true) }).Style(s.Direction(s.Horizontal), s.MinHeight(52), s.Align(s.Center), s.Justify(s.Start), s.PaddingLeft(60)).Children(func() {
						txt(func() string { return "Show all " + strconv.Itoa(len(agents.Get())) }, font.Name, tone.Text2)
					})
				})
			})
		})
		field(say, "Say what to do with "+map[bool]string{true: "it", false: "them"}[len(o.taken) < 2], "").ReturnKey(ui.ReturnDone)
		ui.Show(left, func() {
			txt("The agent that you chose has left. Choose another one.", font.Line, tone.Text2)
		})
		a.arrowButton(func() string {
			if t, ok := pick(); ok {
				return "Send to " + t.Agent.Name
			}
			return "Send"
		}, lookMain, func() {
			t, ok := pick2(pick)
			if !ok {
				return
			}
			o.to, o.say = t.key(), say.Peek()
			if a.give(o, t.Agent) {
				sent()
			}
		}).Disabled(none).Label(func() string {
			if t, ok := pick(); ok {
				return "Send to " + t.Agent.Name
			}
			if chosen.Get() == "" {
				return "Send. Choose an agent first."
			}
			return "Send"
		})
	}, func() {
		words := "No agent runs now."
		if len(o.taken) > 0 {
			words = "No agent runs now. Start one, then send " + map[bool]string{true: "the file", false: "the files"}[len(o.taken) == 1] + " again."
		}
		txt(words, font.Body, tone.Text2)
		button("New agent", lookMain, func() { a.startFor(o) }).Style(s.AlignSelf(s.Start))
	})
}

func pick2(fn func() (target, bool)) (target, bool) {
	var ok bool
	t := ui.Untrack(func() target {
		t, yes := fn()
		ok = yes
		return t
	})
	return t, ok
}

func (a *App) give(o outgoing, ag files.Agent) bool {
	words := ""
	switch {
	case len(o.taken) > 0:
	case o.text != "":
		words = strings.TrimSpace(o.say + "\n" + o.text)
	case o.machine == ag.Machine:
		words = pathWords(o.say, []string{o.row.Path})
	}
	if words != "" {
		to := Route{Kind: routeTalk, Machine: ag.Machine, Session: ag.Session, Window: ag.Window, Title: ag.Name, Harness: ag.Harness}
		if _, err := a.send(to, message{Text: words}); err != nil {
			a.Toast(err.Error())
			return false
		}
		return true
	}
	go func() {
		var err error
		var begun []files.Copy
		if len(o.taken) > 0 {
			begun, err = a.Hooks.Files.Give(ag, o.say, o.taken)
		} else {
			_, err = a.Hooks.Files.Hand(ag, o.say, o.machine, o.row.Path, o.row.Size)
		}
		if err != nil {
			a.Toast("Not sent. " + a.explain(ag.Machine, err).Text)
			if len(begun) == 0 {
				a.askAgain(o)
			}
		}
		a.FilesChanged()
	}()
	return true
}

func (a *App) askAgain(o outgoing) { a.later(func() { a.fs.show(a.sendMenu(o)) }) }

func (a *App) place(o outgoing, machine, dir string) {
	where := "Downloads"
	if dir != "" {
		where = folderName(dir)
	}
	a.act(machine, func() error {
		if len(o.taken) > 0 {
			begun, err := a.Hooks.Files.Put(machine, dir, o.taken)
			if err != nil && len(begun) == 0 {
				a.askAgain(o)
				return err
			}
			what := countOf(len(o.taken), "file", "files")
			if len(o.taken) == 1 {
				what = o.taken[0].Name
			}
			a.offerCancel("Copying "+what+" to "+where+" on "+machine+".", machine, begun)
			return err
		}
		c, err := a.Hooks.Files.Between(o.machine, o.row.Path, machine, dir)
		if err == nil {
			a.offerCancel("Copying "+o.row.Name+" to "+where+" on "+machine+".", machine, []files.Copy{c})
		}
		return err
	})
}

func (a *App) offerCancel(text, machine string, begun []files.Copy) {
	a.later(func() { a.sayWith(text, "Cancel", a.takeBack(machine, begun)) })
}

func (a *App) takeBack(machine string, begun []files.Copy) func() error {
	return func() error {
		defer a.FilesChanged()
		var errs []error
		var whole []string
		for _, c := range a.Hooks.Files.Copies() {
			if !slices.ContainsFunc(begun, func(b files.Copy) bool { return b.ID == c.ID }) {
				continue
			}
			var err error
			if c.Complete() {
				whole = append(whole, c.Name)
			} else if !c.Ended() {
				err = a.Hooks.Files.Cancel(c.ID)
			}
			if err != nil {
				errs = append(errs, errors.New(files.Explain(machine, err).Text))
			}
		}
		switch {
		case len(errs) > 0:
			return errors.Join(errs...)
		case len(whole) == 1:
			return undone("The copy was complete. " + whole[0] + " stays on " + machine + ".")
		case len(whole) > 1:
			return undone(countOf(len(whole), "copy was", "copies were") + " complete. The files stay on " + machine + ".")
		}
		return undone("The copy is cancelled.")
	}
}

func (a *App) folderMenu(title, machine string, put func(machine, dir string)) *fileMenu {
	m := &fileMenu{title: title}
	m.body = func() {
		at := ui.NewSignal([2]string{machine, ""})
		ui.DynamicOn(at.Get, func(v [2]string) {
			if v[0] == "" {
				a.fileMachines(func(name string) { at.Set([2]string{name, ""}) })
				return
			}
			a.pickFolder(v[0], v[1], func(name, dir string) { at.Set([2]string{name, dir}) }, func(dir string) {
				m.closed = nil
				a.fs.hide()
				put(v[0], dir)
			})
		})
	}
	return m
}

func (a *App) fileMachines(open func(name string)) {
	card(func() {
		first := true
		for _, m := range a.snap.Machines {
			if m.Up() {
				item{Icon: "laptop", Name: fixed(m.Name), First: first, Tap: func() { open(m.Name) }}.show()
				first = false
			}
		}
		if first {
			txt("No machine answers now.", font.Body, tone.Text2).Style(s.Padding(16))
		}
	})
}

func (a *App) pickFolder(machine, dir string, open func(machine, dir string), here func(dir string)) {
	type found struct {
		files.Folder
		problem string
		ok      bool
	}
	again := ui.NewSignal(0)
	got := ui.NewAsync(again.Get, func(ctx context.Context, _ int) (found, error) {
		all := found{ok: true}
		for at := 0; ctx.Err() == nil; {
			f, err := a.Hooks.Files.Open(machine, dir, at, false)
			if err != nil {
				return found{problem: files.Explain(machine, err).Text}, nil
			}
			subs := slices.DeleteFunc(f.Entries, func(e files.Entry) bool { return !e.Folder() })
			subs = append(all.Entries, subs...)
			next := f.Next
			all.Folder, all.Entries = f, subs
			if next <= at || len(subs) > 500 {
				break
			}
			at = next
		}
		return all, nil
	})
	a.eachLink(machine, func() {
		if !got.Peek().ok {
			again.Update(func(n int) int { return n + 1 })
		}
	})
	ui.Loading(func() { txt("Reading the folder", font.Body, tone.Text2) }, func() {
		ui.DynamicOn(func() string { return got.Get().Dir }, func(string) {
			f := got.Peek()
			up := func() { open(machine, f.Parent) }
			if f.Parent == "" || f.Parent == f.Dir {
				up = func() { open("", "") }
			}
			where, name := f.Dir, folderName(f.Dir)
			switch {
			case f.Dir == f.Home || f.Dir == "":
				where, name = "~", "Home folder"
			case f.Home != "" && strings.HasPrefix(f.Dir, f.Home+"/"):
				where = "~" + f.Dir[len(f.Home):]
			}
			top := f.Parent == "" || f.Parent == f.Dir
			if top || f.Dir == f.Home {
				row().Children(func() {
					tap("All machines", func() { open("", "") }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.PaddingRight(16), s.Radius(22)).Children(func() {
						Icon("arrow-left", 20, tone.Text2)
						txt("All machines", font.Name, tone.Text2)
					})
				})
			}
			row(s.Gap(8)).Children(func() {
				if !top {
					iconButton("arrow-left", "The folder above", up)
				}
				column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
					line(name, font.Name, tone.Text)
					pathLine(machine+", "+where, font.Line, tone.Text2)
				})
			})
			if f.problem != "" {
				txt(f.problem, font.Line, tone.Err)
				return
			}
			switch {
			case f.Access == nil || f.Access.Write:
				button("Put it in "+strings.Replace(name, "Home folder", "the home folder", 1), lookMain, func() { here(f.Dir) })
			default:
				txt("This folder takes no files from this device.", font.Line, tone.Text2)
				if len(f.Access.Roots) > 0 {
					root := f.Access.Roots[0]
					a.toReceive(machine, "Go to "+folderName(root)+", which does", func(dir string) { open(machine, dir) })
				}
			}
			if len(f.Entries) == 0 {
				txt("No folders in it.", font.Line, tone.Text2)
				return
			}
			card(func() {
				for i, e := range f.Entries {
					item{Icon: "folder", Name: fixed(e.Name), First: i == 0, Tap: func() { open(machine, e.Path) }}.show()
				}
			})
		})
	})
}
