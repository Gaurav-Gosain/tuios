package phone

import (
	"path"
	"slices"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

// newParts is the sheet of New: the work, which stays over the keyboard, and
// under it the folder.
func (a *App) newParts() (stays, rest func()) {
	v := a.newViewMemo()
	ui.Watch(a.form.text.Get, func(_, _ string) { a.keepForm() })
	a.sheetAs(a.form.agents, "Agent", func() string { return "Agent on " + v.Get().Machine }, 0.62, func() { a.agentList(v) })
	a.sheetAs(a.form.places, "Folder", fixed("Folder"), 0.92, a.folderPage)
	away := func() bool { return v.Get().away }
	return func() { a.newComposer(v, false) },
		func() { ui.Show(away, a.nothingAnswers, func() { a.newWhere(v) }) }
}

// newWhere is the part of New below the text: why it cannot start, and where
// the agent works.
func (a *App) newWhere(v *ui.Memo[newView]) {
	column(s.MarginTop(-8), s.Gap(4)).Children(func() { a.newNotes(v, false) })
	column().Children(func() {
		ui.Show(func() bool { return v.Get().canCopy }, func() { a.copyRow(v) })
		section("Start in", "").Style(s.PaddingTop(12))
		places := ui.NewMemoFunc(func() []place { return v.Get().places }, slices.Equal)
		ui.For(places, func(p place) place { return p }, func(p place) {
			a.placeRow(p, func() bool { return v.Get().place == p })
		})
		choiceRow("folder", fixed("Another folder"), fixed(""), nil, func() { a.openPlaces() })
		hairline(0)
		choiceRow("terminal", fixed("Open a terminal instead"), fixed(""), nil, func() {
			a.openTerminal(v.Peek().place, nil)
		})
	})
}

// nothingAnswers is New while no machine is connected.
func (a *App) nothingAnswers() {
	away := ui.NewMemoFunc(func() []place {
		a.on()
		var out []place
		for _, m := range a.snap.Machines {
			if m.Advice = ""; m.Name != "" {
				out = append(out, place{m.Name, machineWords(m)})
			}
		}
		return out
	}, slices.Equal)
	column(s.Gap(16), s.Padding(4, 0)).Children(func() {
		txt("No machine answers now. Start one, then try again. Your text stays here.", font.Body, tone.Text2)
		column(s.Gap(12)).Children(func() {
			ui.For(away, func(m place) string { return m.Machine }, func(m place) {
				row(s.Gap(14), s.Align(s.Start)).Children(func() {
					Icon("laptop", 20, tone.Text2)
					column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
						line(m.Machine, font.Name, tone.Text)
						txt(m.Folder, font.Line, tone.Text2)
					})
				})
			})
		})
		button("Try again", lookMain, func() {
			for _, m := range a.snap.Machines {
				a.B.Retry(m.Name)
			}
		})
	})
}

// newComposer is the text field of New with the agent, pictures, voice and
// Start below the text. On Home it is lower, and has the folder in place of the
// pictures, as New has the places below it. The text is the same.
func (a *App) newComposer(v *ui.Memo[newView], home bool) {
	f := a.form
	label, least, most := "What do you need done?", 3, 9
	large, chevrons, start := a.ownLine, func() bool { return true }, a.startNew
	if home {
		room := a.homeRoom()
		label, least, most = "Describe the work", 1, 4
		large = func() bool { return room() < 340*a.scale() }
		chevrons = func() bool { return room() >= 250*a.scale() && large() || room() >= 380*a.scale() }
		start = func() {
			if ui.Untrack(func() bool { return a.somethingToDo(v) }) {
				a.startNew()
			}
		}
	}
	column(s.Background(tone.Raised), s.Radius(24), s.BorderWidth(1), s.BorderColor(tone.Line2), s.Padding(6)).Children(func() {
		in := ui.TextAreaBase(f.text).Placeholder(label).Lines(least, most)
		in.Label(label).Style(s.Padding(12, 12, 8, 12), face(font.Body), s.MaxHeight(a.composerHeight(large)), s.TextColor(tone.Text), s.PlaceholderColor(tone.Text3))
		if home {
			in.OnFocus(func(on bool) {
				if on {
					a.readOffers()
				}
			})
		} else if ui.Untrack(f.text.Get) == "" {
			in.AutoFocus()
		}
		in.OnSubmit(start)
		column(s.PaddingX(12)).Children(func() {
			a.pictureStrip(func() []picture { return f.pics }, func(id int) {
				a.change(func() { f.pics = slices.DeleteFunc(slices.Clone(f.pics), func(p picture) bool { return p.id == id }) })
			})
		})
		ui.Show(func() bool { return v.Get().voice }, a.voiceQuestion)
		who := func() {
			tap(func() string { return "Agent: " + v.Get().agent }, func() { f.agents.Set(true) }).Disabled(func() bool { return v.Get().away }).
				Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinHeight(48), s.Padding(0, 10, 0, 8), s.Radius(24), s.Background(tone.Fill), s.Shrink(1), s.NoShrink(home), s.MinWidth(0)).Children(func() {
				ui.DynamicOn(func() string { return v.Get().harness }, func(h string) { tile(h, 26, lampOff, tone.Raised) })
				line(func() string { return v.Get().agent }, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0))
				ui.Show(chevrons, func() { Icon("chevron-down", 16, tone.Text2) })
			})
		}
		pills := who
		if home {
			pills = func() {
				a.folderPill(v, chevrons)
				who()
			}
		}
		ui.Show(large, func() { row(s.Gap(4), s.PaddingTop(4)).Children(pills) })
		row(s.PaddingTop(4)).Children(func() {
			ui.Show(func() bool { return !large() }, func() { row(s.Gap(4), s.Shrink(1), s.MinWidth(0)).Children(pills) })
			ui.Box().Style(s.Grow(1))
			if a.Hooks.Pick != nil && !home {
				plainIcon("image", "Add pictures", a.addPictures).Disabled(func() bool { return v.Get().busy != "" })
			}
			if a.Hooks.Dictate != nil {
				plainIcon("mic", "Speak", a.askVoice).Disabled(func() bool { return v.Get().busy != "" })
			}
			if home {
				a.startArrow(v, start)
				return
			}
			word := func() string {
				if v.Get().starting {
					return "Starting"
				}
				return "Start"
			}
			button(word, lookMain, start).Disabled(func() bool { return !v.Get().ready })
		})
	})
}

// homeRoom is the width of Home, which is a list on a tablet.
func (a *App) homeRoom() func() float32 {
	size := ui.Current().Size()
	return func() float32 {
		if a.wide() {
			return a.listWidth()
		}
		return size.Get().Width
	}
}

// somethingToDo reports whether the box on Home has work that can start. An
// empty box is always there, so it starts nothing.
func (a *App) somethingToDo(v *ui.Memo[newView]) bool {
	n := v.Get()
	return n.ready && (n.pictures > 0 || strings.TrimSpace(a.form.text.Get()) != "")
}

// folderPill is the folder that the agent starts in. A touch leads to the
// others.
func (a *App) folderPill(v *ui.Memo[newView], chevrons func() bool) {
	f := a.form
	name := func() string {
		if p := v.Get().Folder; p != "" {
			return path.Base(p)
		}
		return "Folder"
	}
	tap(func() string {
		p := v.Get()
		switch {
		case p.Folder == "":
			return "Choose a folder"
		case f.copy.Get():
			return "Folder: a copy of " + name() + " on " + p.Machine
		}
		return "Folder: " + name() + " on " + p.Machine
	}, a.openPlaces).Disabled(func() bool { return v.Get().away }).
		Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6), s.MinHeight(48), s.Padding(0, 10, 0, 12), s.Radius(24), s.Background(tone.Fill), s.Shrink(1), s.NoShrink(false), s.MinWidth(0)).Children(func() {
		ui.DynamicOn(func() string {
			if f.copy.Get() {
				return "copy"
			}
			return "folder"
		}, func(i string) { Icon(i, 18, tone.Text2) })
		line(name, font.Button, tone.Text).Style(s.Shrink(1), s.MinWidth(0), s.MaxLines(1))
		ui.Show(chevrons, func() { Icon("chevron-down", 16, tone.Text2) })
	})
}

// startArrow is Start on Home.
func (a *App) startArrow(v *ui.Memo[newView], start func()) {
	on := func() bool { return a.somethingToDo(v) }
	tap(func() string {
		if v.Get().starting {
			return "Starting"
		}
		return "Start"
	}, start).Disabled(func() bool { return !on() }).DimDisabled(false).Style(s.Size(s.Px(48)), s.Radius(24), s.Align(s.Center), s.Justify(s.Center), s.Background(func() s.Color {
		if on() {
			return tone.PrimBg
		}
		return tone.Fill
	}), s.Disabled(s.Opacity(1))).Children(func() {
		ui.Icon(icon("arrow-up")).Style(s.Size(s.Px(20)), s.TextColor(func() s.Color {
			if on() {
				return tone.PrimFg
			}
			return tone.Text3
		}))
	})
}

// composerHeight is the most that the text takes, so that Start stays in sight
// over the keyboard.
func (a *App) composerHeight(large func() bool) func() s.Length {
	room, body := sheetRoom(), textSize(font.Body)
	return func() s.Length {
		below := float32(84)
		if large() {
			below += 54
		}
		return s.Px(max(room()-below, body()*1.5+20))
	}
}

// ownLine reports whether the button of the agent has a line of its own, as its
// words do not fit beside the others.
func (a *App) ownLine() bool {
	return a.scale() >= largeText && a.lay.Get().Width == appui.Compact && !a.side.Get()
}

func plainIcon(name, label string, fn func()) ui.Element {
	return tap(label, fn).Style(s.Size(s.Px(touch), s.Px(48)), s.Radius(22), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon(name, 21, tone.Text2) })
}

func (a *App) addPictures() {
	f := a.form
	a.change(func() { f.busy, f.note = "Adding pictures", "" })
	a.pickPictures(f.pics, func(list []picture, why string) {
		a.change(func() { f.pics, f.note, f.busy = list, why, "" })
	})
}

// askVoice asks once before the voice of the person goes to the speech service
// of the device.
func (a *App) askVoice() {
	if a.form.kept.Voice {
		a.hear()
		return
	}
	a.change(func() { a.form.asksVoice = true })
}

func (a *App) hear() {
	f := a.form
	a.change(func() { f.asksVoice, f.busy, f.note = false, "Listening", "" })
	a.dictate(func(words string) {
		a.change(func() {
			f.busy = ""
			if words = strings.TrimSpace(words); words == "" {
				f.note = "No speech recorded. Type instead."
				return
			}
			text := f.text.Peek()
			if text != "" && !strings.HasSuffix(text, " ") && !strings.HasSuffix(text, "\n") {
				text += " "
			}
			f.text.Set(text + words)
		})
	})
}

func (a *App) voiceQuestion() {
	column(s.Gap(8), s.Padding(8, 12)).Children(func() {
		txt("The speech service of this device can send your voice to its maker.", font.Small, tone.Text2)
		row(s.Gap(8), s.Justify(s.End)).Children(func() {
			button("Cancel", lookQuiet, func() { a.change(func() { a.form.asksVoice = false }) })
			button("Speak", lookPlain, func() {
				a.form.kept.Voice = true
				a.keepForm()
				a.hear()
			})
		})
	})
}

// newNotes says below the text what is left of the limits of the agent, or why
// it cannot start. On Home, where they are always there, they say only what the
// person must know.
func (a *App) newNotes(v *ui.Memo[newView], home bool) {
	words := func() string {
		n := v.Get()
		switch {
		case n.busy != "":
			return n.busy
		case n.said != "":
			return n.said
		case n.denied != "":
			return n.denied
		case n.problem != "":
			return n.problem
		case home && !n.warns && !n.unplaced:
			return ""
		case n.loading:
			return "Reading the agents on " + n.Machine
		}
		return n.note
	}
	color := func() s.Color {
		if n := v.Get(); n.busy == "" && (n.said != "" || n.denied != "" && !home || n.problem != "") {
			return tone.Err
		}
		return tone.Text3
	}
	says := func() {
		ui.Text(words).Style(face(font.Small), s.TextColor(color), s.PaddingX(8), s.Grow(1), s.MinWidth(0), s.Basis(func() s.Length {
			if a.scale() >= largeText {
				return s.Percent(100)
			}
			return s.Px(0)
		})).Role(ui.RoleStatus)
	}
	denied := func() bool { n := v.Get(); return n.denied != "" && n.busy == "" && n.said == "" }
	allow := func() {
		button(howToAllow, lookPlain, func() {
			n := v.Peek()
			a.offerAccess(n.Machine, appui.Grant{Missing: n.missing, Table: n.table})
		})
	}
	ui.Show(func() bool { return words() != "" }, func() {
		row(s.Gap(8), s.Wrap(func() bool { return a.scale() >= largeText })).Children(func() {
			says()
			if home {
				ui.Show(denied, allow)
			}
		})
	})
	others := ui.NewMemoFunc(func() []place { return v.Get().others }, slices.Equal)
	ui.Show(func() bool { return len(others.Get()) > 0 }, func() {
		row(s.Gap(8), s.Wrap(true), s.PaddingTop(4)).Children(func() {
			ui.For(others, func(p place) place { return p }, func(p place) {
				button("Use "+p.Machine, lookPlain, func() { a.choosePlace(p) })
			})
		})
	})
	if !home {
		ui.Show(denied, func() { row(s.PaddingTop(4)).Children(allow) })
	}
}

// choiceRow is a row of a sheet: an icon, a name, small words after it and a
// check when it is the one in use. Without on it leads somewhere.
func choiceRow(icon string, name, words func() string, on func() bool, fn func()) ui.Element {
	el := tap(func() string {
		if w := words(); w != "" {
			return name() + ", " + w
		}
		return name()
	}, fn).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.MinHeight(52), s.PaddingX(8), s.MarginX(-8), s.Radius(14), s.Disabled(s.Opacity(1))).Children(func() {
		ui.Box().Style(s.NoShrink(true), dimStyle).Children(func() { Icon(icon, 20, tone.Text2) })
		scale := textScale()
		row(s.Grow(1), s.Basis(0), s.MinWidth(0), s.GapX(10), s.Wrap(func() bool { return scale() >= largeText }), s.Justify(s.Start)).Children(func() {
			line(name, font.Name, tone.Text).Style(s.NoShrink(true), s.MaxWidth(func() s.Length {
				if scale() >= largeText || words() == "" {
					return s.Percent(100)
				}
				return s.Percent(75)
			}), dimStyle)
			line(words, font.Line, tone.Text2).Style(s.Shrink(1000), s.MinWidth(0))
		})
		if on == nil {
			Icon("chevron-right", 18, tone.Text3)
			return
		}
		ui.Show(on, func() { Icon("check", 20, tone.Text) })
	})
	if on != nil {
		el.AccessSelected(on)
	}
	return el
}

func (a *App) placeRow(p place, on func() bool) {
	choiceRow("folder", fixed(path.Base(p.Folder)), fixed(p.Machine+" · "+tilde(p.Folder)), on, func() { a.choosePlace(p) })
}

func (a *App) copyRow(v *ui.Memo[newView]) {
	f := a.form
	sub := func() string {
		if p := v.Get(); f.copy.Get() && p.Folder != "" {
			return "Your files in " + path.Base(p.Folder) + " stay as they are"
		}
		return "The agent changes your files"
	}
	ui.SwitchBase(f.copy).Label("Work on a copy").Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.MinHeight(64), s.PaddingX(8), s.MarginX(-8), s.Radius(14), pressStyle).Children(func() {
		Icon("copy", 20, tone.Text2)
		column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(1)).Children(func() {
			txt("Work on a copy", font.Name, tone.Text)
			txt(sub, font.Small, tone.Text3)
		})
		switchFace(f.copy.Get)
	})
}

// switchFace is the track and the knob of a switch.
func switchFace(on func() bool) {
	pick := func(yes, no s.Color) func() s.Color {
		return func() s.Color {
			if on() {
				return yes
			}
			return no
		}
	}
	ui.Box().Style(s.Size(s.Px(52), s.Px(32)), s.NoShrink(true), s.Radius(16), s.Background(pick(tone.PrimBg, tone.Fill2))).Children(func() {
		ui.Box().Style(s.Position(s.Absolute), s.Top(4), s.Size(s.Px(24)), s.Radius(12), s.Background(pick(tone.PrimFg, tone.Text2)), s.Left(func() s.Length {
			if on() {
				return s.Px(24)
			}
			return s.Px(4)
		}))
	})
}

// agentRow is an agent program as the list shows it.
type agentRow struct {
	harness, name, words string
	left                 float32
	bar, low, out, on    bool
}

// agentList is the choice of who does the work.
func (a *App) agentList(v *ui.Memo[newView]) {
	rows := ui.NewMemoFunc(func() []agentRow {
		a.on()
		now := v.Get()
		o := a.form.offers[now.Machine]
		if o == nil {
			return nil
		}
		var out []agentRow
		for _, g := range o.Agents {
			r := agentRow{harness: g.Harness, name: g.Label(), out: g.SignedIn == "no", on: g.Harness == now.harness}
			switch {
			case r.out:
				r.words = "Not signed in on " + now.Machine
			case g.Quota != nil:
				r.words, r.left, r.bar = g.Quota.Words(a.now()), g.Quota.Share(), true
				r.low = r.left < 0.1
			case g.UsageLimit:
				r.words = "At its usage limit"
			default:
				r.words = "Its limits are not known"
			}
			out = append(out, r)
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		column().Children(func() {
			ui.For(rows, func(r agentRow) string { return r.harness }, a.agentChoice)
		})
	}, func() {
		txt(func() string {
			n := v.Get()
			if n.loading {
				return "Reading the agents on " + n.Machine
			}
			return n.problem
		}, font.Body, tone.Text2)
	})
}

func (a *App) agentChoice(r agentRow) {
	row(s.Gap(8)).Children(func() {
		face := tap(r.name+", "+r.words, func() { a.chooseAgent(r.harness) }).Disabled(r.out).AccessSelected(r.on)
		face.Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(14), s.Grow(1), s.Basis(0), s.MinWidth(0), s.NoShrink(false), s.Padding(12, 8), s.MarginLeft(-8), s.Radius(16), s.Disabled(s.Opacity(1))).Children(func() {
			tile(r.harness, 36, lampOff, tone.Sheet).Style(dimStyle)
			column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
				line(r.name, font.Name, tone.Text).Style(dimStyle)
				txt(r.words, font.Line, tone.Text2)
				if r.bar {
					ui.Box().Style(s.Height(4), s.Radius(2), s.MarginTop(6), s.Background(tone.Fill2)).Children(func() {
						color := tone.Text2
						if r.low {
							color = tone.Need
						}
						ui.Box().Style(s.Height(4), s.Radius(2), s.Width(s.Percent(max(1, r.left*100))), s.Background(color))
					})
				}
			})
			if !r.out {
				ui.Box().Style(s.Size(s.Px(20)), s.NoShrink(true)).Children(func() {
					if r.on {
						Icon("check", 20, tone.Text)
					}
				})
			}
		})
		if r.out {
			button("Sign in", lookPlain, func() { a.signIn(r.harness) })
		}
	})
}

// signIn opens the program of an agent in a terminal, where it asks the person
// to sign in.
func (a *App) signIn(harness string) {
	p := ui.Untrack(a.newViewNow).place
	o := a.form.offers[p.Machine]
	if o == nil {
		return
	}
	if g, ok := o.Agent(harness); ok {
		o.at = o.at.Add(-offerFresh)
		a.openTerminal(p, []string{g.Command})
	}
}

func (a *App) openPlaces() {
	a.change(func() { a.form.browse = folderList{} })
	a.form.query.Set("")
	a.form.places.Set(true)
}

// folderPage finds a folder: the last ones of each machine, a path that the
// person types, or a look into the folders of a machine.
func (a *App) folderPage() {
	f := a.form
	browsing := ui.NewMemo(func() bool { a.on(); return f.browse.Machine != "" })
	ui.Show(browsing, a.browsePage, func() {
		field(f.query, "Find a folder or type a path", "search")
		machines := ui.NewMemoFunc(func() []string {
			a.on()
			var out []string
			for _, m := range a.snap.Machines {
				if m.Up() {
					out = append(out, m.Name)
				}
			}
			return out
		}, slices.Equal)
		column().Children(func() {
			ui.For(machines, func(m string) string { return m }, a.machineFolders)
		})
	})
}

func (a *App) machineFolders(machine string) {
	f := a.form
	found := ui.NewMemoFunc(func() []place {
		a.on()
		m := a.machineOf(machine)
		if m == nil {
			return nil
		}
		q := strings.TrimSpace(f.query.Get())
		var out []place
		for _, dir := range a.foldersOn(*m) {
			if strings.Contains(strings.ToLower(dir), strings.ToLower(q)) || strings.HasPrefix(tilde(dir), q) {
				out = append(out, place{machine, dir})
			}
		}
		typed := place{machine, path.Clean(q)}
		known := func(p place) bool { return p == typed || tilde(p.Folder) == typed.Folder }
		if (path.IsAbs(q) || q == "~" || strings.HasPrefix(q, "~/")) && !slices.ContainsFunc(out, known) {
			out = append([]place{typed}, out...)
		}
		return out
	}, slices.Equal)
	known := func() []string {
		a.on()
		if m := a.machineOf(machine); m != nil {
			return a.foldersOn(*m)
		}
		return nil
	}
	section(machine, "")
	now := ui.NewMemo(func() place { a.on(); return a.placeOf() })
	ui.For(found, func(p place) place { return p }, func(p place) {
		name, words := path.Base(p.Folder), tilde(p.Folder)
		if !slices.Contains(ui.Untrack(known), p.Folder) {
			name, words = "Use "+words, ""
		}
		choiceRow("folder", fixed(name), fixed(words), func() bool { return now.Get() == p }, func() { a.choosePlace(p) })
	})
	choiceRow("folder", fixed("All folders on "+machine), fixed(""), nil, func() { a.browseTo(place{Machine: machine}) })
}

// browsePage shows the folders in one folder of a machine.
func (a *App) browsePage() {
	f := a.form
	at := ui.NewMemoFunc(func() folderList { a.on(); return f.browse }, func(x, y folderList) bool {
		return x.place == y.place && x.parent == y.parent && x.loading == y.loading && x.why == y.why && slices.Equal(x.names, y.names)
	})
	column(s.Gap(12)).Children(func() {
		line(func() string {
			b := at.Get()
			if b.Folder == "" {
				return b.Machine
			}
			return b.Machine + " · " + tilde(b.Folder)
		}, font.Line, tone.Text2)
		button(func() string {
			if b := at.Get(); b.Folder != "" {
				return "Use " + path.Base(b.Folder)
			}
			return "Use this folder"
		}, lookMain, func() { a.choosePlace(at.Peek().place) }).Disabled(func() bool { b := at.Get(); return b.loading || b.Folder == "" })
	})
	column().Children(func() {
		choiceRow("arrow-left", func() string {
			if at.Get().parent == "" || at.Get().Folder == at.Get().home {
				return "All machines"
			}
			return "Folder above"
		}, fixed(""), func() bool { return false }, func() {
			b := at.Peek()
			if b.parent == "" || b.Folder == b.home {
				a.change(func() { f.browse = folderList{} })
				return
			}
			a.browseTo(place{b.Machine, b.parent})
		})
		hairline(0)
		ui.Show(func() bool { b := at.Get(); return b.why != "" || b.loading || len(b.names) == 0 }, func() {
			txt(func() string {
				switch b := at.Get(); {
				case b.why != "":
					return b.why
				case b.loading:
					return "Reading the folder"
				}
				return "No folders in here."
			}, font.Body, tone.Text2).Style(s.PaddingY(16))
		})
		names := ui.NewMemoFunc(func() []string { return at.Get().names }, slices.Equal)
		ui.For(names, func(n string) string { return n }, func(n string) {
			choiceRow("folder", fixed(n), fixed(""), nil, func() {
				b := at.Peek()
				a.browseTo(place{b.Machine, path.Join(b.Folder, n)})
			})
		})
	})
}

// firstLines shows what happened to a new agent before its first answer.
func (a *App) firstLines(r Route) {
	steps := ui.NewMemoFunc(func() []step { a.on(); return a.firstSteps(r) }, slices.Equal)
	ui.Show(func() bool { return len(steps.Get()) > 0 }, func() {
		column(s.Gap(14), s.PaddingY(12)).Children(func() {
			ui.For(steps, func(x step) string { return x.words }, func(x step) {
				row(s.Gap(12), s.Align(s.Start)).Children(func() {
					ui.Box().Style(s.Size(s.Px(20)), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
						if x.done {
							Icon("check", 18, tone.Text2)
							return
						}
						ui.Box().Style(s.Size(s.Px(8)), s.Radius(4), s.Background(tone.Work))
					})
					color := tone.Text
					if x.done {
						color = tone.Text2
					}
					txt(x.words, font.Line, color).Style(s.Grow(1), s.Basis(0))
					txt(x.took, font.Small, tone.Text3).Style(s.NoWrap(true))
				})
			})
		})
	})
}
