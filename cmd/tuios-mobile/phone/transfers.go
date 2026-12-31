package phone

import (
	"cmp"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const handNow = 6 * time.Second

type filing struct {
	a       *App
	ver     *ui.Signal[uint64]
	due     atomic.Bool
	copies  *ui.Memo[[]copyRow]
	menu    *ui.Signal[*fileMenu]
	open    *ui.Signal[bool]
	homes   map[string]string
	found   *ui.Signal[int]
	seeks   map[string]bool
	wanted  map[string]time.Time
	telling map[string]bool
	untold  map[string]string
	other   map[string]bool
	anyway  map[string]files.Agent
	camera  func()
}

func newFiling(a *App) *filing {
	return &filing{a: a, ver: ui.NewSignal(uint64(0)), menu: ui.NewSignal[*fileMenu](nil), open: ui.NewSignal(false),
		homes: map[string]string{}, found: ui.NewSignal(0), seeks: map[string]bool{}, wanted: map[string]time.Time{}, telling: map[string]bool{}, untold: map[string]string{}, other: map[string]bool{}, anyway: map[string]files.Agent{}}
}

func (f *filing) start() {
	f.copies = ui.NewMemoFunc(func() []copyRow {
		f.ver.Get()
		f.a.on()
		if f.a.Hooks.Files == nil {
			return nil
		}
		return f.rows(slices.DeleteFunc(f.a.Hooks.Files.Copies(), func(c files.Copy) bool {
			return c.For == files.ToMessage || c.For == files.ToAgent && !f.a.agentsOn(c.Agent.Machine)
		}))
	}, slices.Equal)
}

// FilesChanged shows the copies as they are now. It is safe on any goroutine,
// and many calls before the next frame are one.
func (a *App) FilesChanged() {
	post := a.post.Load()
	if post == nil || a.fs.due.Swap(true) {
		return
	}
	(*post)(func() {
		a.fs.due.Store(false)
		a.fs.ver.Update(func(n uint64) uint64 { return n + 1 })
		a.fs.follow()
	})
}

var homeGuess = regexp.MustCompile(`^(/home/[^/]+|/Users/[^/]+|/root)`)

func (f *filing) setHome(machine, home string) {
	if home != "" && f.homes[machine] != home {
		f.homes[machine] = home
		f.found.Update(func(n int) int { return n + 1 })
	}
}

func (f *filing) findHome(machine, dir string) {
	if dir == "" || f.homes[machine] != "" || f.seeks[machine] || homeGuess.MatchString(dir) || f.a.Hooks.Files == nil {
		return
	}
	f.seeks[machine] = true
	go func() {
		at, err := f.a.Hooks.Files.Open(machine, "", 0, false)
		f.a.later(func() {
			delete(f.seeks, machine)
			if err == nil {
				f.setHome(machine, at.Home)
			}
		})
	}()
}

func (f *filing) short(machine, dir string) string {
	home := f.homes[machine]
	if home == "" {
		home = homeGuess.FindString(dir)
	}
	switch {
	case dir == "" || dir == home && home != "":
		return "~"
	case home != "" && strings.HasPrefix(dir, home+"/"):
		return "~" + dir[len(home):]
	}
	return dir
}

func (f *filing) follow() {
	a := f.a
	if a.Hooks.Files == nil {
		return
	}
	if len(a.sends.carry) > 0 {
		a.redraw()
	}
	for _, c := range a.Hooks.Files.Copies() {
		if at, ok := f.wanted[c.ID]; ok && c.Ended() {
			delete(f.wanted, c.ID)
			switch {
			case !c.Complete():
			case a.now().Sub(at) < handNow:
				a.hand(c)
			default:
				a.say(c.Name+" is here. You find it in Transfers.", nil)
			}
		}
		if c.For == files.ToAgent && a.agentsOn(c.Agent.Machine) && c.Complete() && !c.Taken && !c.Tried && !f.telling[c.Group] {
			f.tell(c)
		}
	}
}

func (a *App) hand(c files.Copy) {
	go func() {
		if c.For == files.ToShare {
			if err := a.Hooks.Files.Share(c); err != nil {
				a.Toast("Not shared. " + err.Error())
			}
			a.FilesChanged()
			return
		}
		if c.For == files.ToOpen {
			if err := a.Hooks.Files.OpenWith(c); err != nil {
				a.Toast("No app opens this file. " + err.Error())
			}
			a.FilesChanged()
			return
		}
		saved, err := a.Hooks.Files.Save(c)
		switch {
		case err != nil:
			a.Toast("Not saved. " + err.Error())
		case saved:
			a.Toast("Saved " + c.Name + " to this device.")
		default:
			a.Toast("Not saved. " + c.Name + " stays in Transfers for a day.")
		}
		a.FilesChanged()
	}()
}

func (f *filing) tell(c files.Copy) {
	a := f.a
	ag, paths, ready := a.Hooks.Files.Given(c.Group)
	if !ready {
		return
	}
	if to, ok := f.anyway[c.Group]; ok {
		ag = to
	}
	f.telling[c.Group] = true
	delete(f.untold, c.Group)
	delete(f.other, c.Group)
	a.Hooks.Files.MarkTried(c.Group)
	go func() {
		err := a.message(ag, "files-"+c.Group, c.Say, paths)
		if err == nil {
			a.Hooks.Files.MarkTaken(c.Group)
			a.Toast(ag.Name + " has " + countOf(len(paths), "file", "files") + ".")
		}
		a.later(func() {
			delete(f.telling, c.Group)
			switch {
			case isOther(err):
				f.untold[c.Group], f.other[c.Group] = agentGone(ag.Name), true
			case err != nil:
				f.untold[c.Group] = files.Explain(ag.Machine, err).Text
			}
		})
	}()
}

func (f *filing) tellAnyway(c files.Copy) {
	ag, _, _ := f.a.Hooks.Files.Given(c.Group)
	r := Route{Machine: ag.Machine, Session: ag.Session, Window: ag.Window, Title: ag.Name}
	if now := f.a.sawAgent(r); now.Harness != "" {
		ag.Name, ag.Harness, ag.Talk = f.a.nameAt(r), now.Harness, now.AgentSessionID
		f.anyway[c.Group] = ag
	}
	f.tell(c)
}

func pathWords(say string, paths []string) string {
	say = strings.TrimSpace(say)
	if say == "" && len(paths) > 0 {
		say = "Look at " + map[bool]string{true: "this file", false: "these files"}[len(paths) == 1] + ":"
	}
	return strings.TrimSpace(say + "\n" + strings.Join(paths, "\n"))
}

func (a *App) message(ag files.Agent, id, say string, paths []string) error {
	if a.Settings().OnlyTerminals {
		return errors.New("The message is on this device. Restore all features to send it.")
	}
	if a.Hooks.Working != nil {
		defer a.Hooks.Working("Sending to " + ag.Name)()
	}
	text := pathWords(say, paths)
	to := Unsent{Machine: ag.Machine, Session: ag.Session, Window: ag.Window, Harness: ag.Harness, Talk: ag.Talk}
	switch m := a.B.Snapshot().machine(ag.Machine); {
	case m != nil && !m.State.Fresh():
		return errors.New(ag.Machine + " still connects. Try again in a moment.")
	case to.forOther(m):
		return errOther(ag.Name)
	}
	if ag.Harness == "" {
		return a.B.Mail(ag.Machine, ag.Session, ag.Window, text)
	}
	_, err := a.B.Queue(ag.Machine, dc.QueuedPrompt{Session: ag.Session, Window: ag.Window, Text: text, ID: id, Expect: to.to()})
	return err
}

func (a *App) want(machine, file string, p files.Purpose) {
	at := a.now()
	go func() {
		c, err := a.Hooks.Files.Get(machine, file, p)
		if err != nil {
			a.Toast(files.Explain(machine, err).Text)
			return
		}
		a.later(func() {
			a.fs.wanted[c.ID] = at
			a.fs.follow()
		})
	}()
}

type copyPart int

const (
	partMoving copyPart = iota
	partNeeds
	partDone
)

type copyRow struct {
	Key        string
	IDs        string
	Part       copyPart
	Ask        string
	Name, Line string
	Up, Wrong  bool
	Still      bool
	State      string
	Done       float64
	Machine    string
	Dir        string
}

func (r copyRow) ids() []string { return strings.Split(r.IDs, " ") }

func (r copyRow) each(fn func(id string) error) error {
	for _, id := range r.ids() {
		if err := fn(id); err != nil {
			return err
		}
	}
	return nil
}

func partOf(c files.Copy) copyPart {
	switch c.State {
	case "conflict", "failed":
		return partNeeds
	case "done":
		return partDone
	}
	return partMoving
}

func (f *filing) rows(list []files.Copy) []copyRow {
	var out []copyRow
	for len(list) > 0 {
		c := list[0]
		part, group := partOf(c), []files.Copy{c}
		rest := list[1:]
		if c.Group != "" && part != partNeeds {
			rest = slices.DeleteFunc(slices.Clone(rest), func(o files.Copy) bool {
				same := o.Group == c.Group && partOf(o) == part
				if same {
					group = append(group, o)
				}
				return same
			})
		}
		list = rest
		if c.State != "cancelled" {
			out = append(out, f.row(part, group))
		}
	}
	return out
}

func (f *filing) row(part copyPart, group []files.Copy) copyRow {
	c := group[0]
	r := copyRow{Key: strconv.Itoa(int(part)) + cmp.Or(map[bool]string{true: c.Group}[part != partNeeds], c.ID), Part: part, Name: c.Name, Up: c.Dst.Host != "", State: c.State, Machine: c.Machine()}
	var done, size, eta int64
	var ids []string
	for _, x := range group {
		ids = append(ids, x.ID)
		done, size, eta = done+x.Done, size+x.Size, max(eta, x.ETAms)
		switch x.State {
		case "waiting", "paused":
		case "queued":
			if r.State == "waiting" || r.State == "paused" {
				r.State = x.State
			}
		default:
			r.State = x.State
		}
	}
	if len(group) > 1 {
		r.Name = strconv.Itoa(len(group)) + " files"
	}
	if c.For == files.ToAgent {
		r.Machine = c.Agent.Name
	}
	r.IDs = strings.Join(ids, " ")
	if size > 0 {
		r.Done = float64(done*200/size) / 200
	}
	amount := partSize(done, size)
	switch part {
	case partMoving:
		r.Still = r.State == "waiting" || r.State == "paused" || r.State == "queued"
		switch r.State {
		case "waiting":
			r.Line = "Waiting for " + c.Machine()
			if done > 0 {
				r.Line += "\n" + amount
			}
		case "paused":
			r.Line = "Paused, " + amount
		case "verifying":
			r.Line = "Checking " + sizeWords(size)
		case "queued":
			r.Line = "Waiting for the previous copy"
		default:
			if r.Line = amount; eta > 0 {
				r.Line += ", " + leftWords(time.Duration(eta)*time.Millisecond)
			}
		}
	case partNeeds:
		f.needRow(&r, c)
	case partDone:
		where := "From " + r.Machine
		if r.Up {
			where, r.Dir = "To "+r.Machine, dirOf(c)
		}
		r.Line = where + ", " + sizeWords(size) + ", checked"
		if !c.Verified {
			r.Line = where + ", " + sizeWords(size)
		}
		switch {
		case c.Ready() && c.For == files.ToShare:
			r.Ask = "share"
		case c.Ready() && c.For == files.ToOpen:
			r.Ask = "open"
		case c.Ready():
			r.Ask = "save"
		case c.For == files.ToAgent && !c.Taken:
			r.Line = "Waits for the other files"
			if why := f.untold[c.Group]; why != "" || c.Tried && !f.telling[c.Group] {
				r.Part, r.Ask, r.Wrong = partNeeds, "tell", why != ""
				r.Line = cmp.Or(why, r.Machine+" may not have the message about it.")
				if f.other[c.Group] {
					r.Ask = "anyway"
				}
			}
		}
	}
	return r
}

func dirOf(c files.Copy) string {
	p := cmp.Or(c.Final, c.Target, c.Dst.Path)
	if i := strings.LastIndexByte(p, '/'); i > 0 && c.For == files.ToFolder {
		return p[:i]
	}
	return ""
}

func (f *filing) needRow(r *copyRow, c files.Copy) {
	if c.State != "conflict" {
		r.Ask, r.Wrong, r.Line = "retry", true, files.Why(c).Text
		if c.Code == "forbidden" && r.Up {
			r.Ask = "folder"
		}
		return
	}
	r.Ask = "conflict"
	r.Name = c.Name + " is on " + c.Machine() + " already"
	if c.ConflictCount > 1 {
		r.Name = strconv.Itoa(c.ConflictCount) + " files of " + c.Name + " are on " + c.Machine() + " already"
	} else if len(c.Conflicts) > 0 {
		x := c.Conflicts[0]
		if x.Protected {
			r.Ask = "protected"
			r.Name = "Write the protected file on " + c.Machine() + "?"
			if x.Existing {
				r.Name = "Replace the protected file on " + c.Machine() + "?"
			}
			r.Line = x.Path
			return
		}
		age := func(size, ms int64) string {
			if ms <= 0 {
				return sizeWords(size)
			}
			return sizeWords(size) + ", " + whenWords(f.a.now(), time.UnixMilli(ms))
		}
		r.Line = "On " + cmp.Or(c.Dst.Host, "this device") + ", " + age(x.DstSize, x.DstMTime) +
			"\nFrom " + cmp.Or(c.Src.Host, "this device") + ", " + age(x.SrcSize, x.SrcMTime)
	}
}

func partSize(done, size int64) string {
	all, now := sizeWords(size), sizeWords(done)
	n, unit, _ := strings.Cut(now, " ")
	if _, u, _ := strings.Cut(all, " "); u == unit {
		return n + " of " + all
	}
	return now + " of " + all
}

func leftWords(d time.Duration) string {
	switch {
	case d < time.Minute:
		return strconv.Itoa(max(1, int(d.Round(time.Second).Seconds()))) + " s left"
	case d < time.Hour:
		return strconv.Itoa(int(d.Round(time.Minute).Minutes())) + " min left"
	}
	return countOf(int(d.Round(time.Hour).Hours()), "hour", "hours") + " left"
}

func (f *filing) part(p copyPart) func() []copyRow {
	return func() []copyRow {
		return slices.DeleteFunc(slices.Clone(f.copies.Get()), func(r copyRow) bool { return r.Part != p })
	}
}

func (f *filing) progress() string {
	var moving, waiting int
	for _, r := range f.copies.Get() {
		if r.Part != partMoving {
			continue
		}
		if r.Still {
			waiting++
		} else {
			moving++
		}
	}
	var parts []string
	if moving > 0 {
		parts = append(parts, strconv.Itoa(moving)+" moving")
	}
	if waiting > 0 {
		parts = append(parts, strconv.Itoa(waiting)+" waiting")
	}
	return strings.Join(parts, ", ")
}

func (f *filing) line() string {
	line := f.progress()
	if needs := len(f.part(partNeeds)()); needs > 0 {
		if line != "" {
			line += ", "
		}
		return line + countOf(needs, "needs you", "need you")
	}
	return cmp.Or(line, "Nothing moves now")
}

func (a *App) transfersPage(r Route) {
	if a.Hooks.Files == nil {
		a.noFiles(r)
		return
	}
	a.fileHeading(fixed("Transfers"), func() {
		txt(a.fs.line, font.Line, tone.Text2).Style(tabular)
	}, func() {})
	a.scroll(false, func() {
		ui.Show(func() bool { return len(a.fs.copies.Get()) == 0 }, func() {
			column(s.PaddingTop(16), s.Gap(24)).Children(func() {
				txt("Files that you send, save or copy show here until they are finished.", font.Body, tone.Text2)
				button("Open files", lookPlain, a.goTo(routeFiles, "Files"))
			})
		})
		a.copyPart("Needs you", partNeeds, a.needCard)
		a.columns(func() {
			a.movingPart("Moving", false)
			a.movingPart("Waiting", true)
		}, func() {
			a.copyPart("Finished", partDone, a.doneRow)
			ui.Show(func() bool { return len(a.fs.part(partDone)()) > 0 }, func() {
				row(s.PaddingTop(8)).Children(func() {
					button("Clear the finished ones", lookQuiet, func() {
						for _, r := range a.fs.part(partDone)() {
							_ = r.each(func(id string) error { a.Hooks.Files.Clear(id); return nil })
						}
						a.FilesChanged()
					})
				})
			})
		})
	})
}

func (a *App) copyPart(name string, p copyPart, view func(copyRow)) {
	rows := ui.NewMemoFunc(a.fs.part(p), slices.Equal)
	ui.Show(func() bool { return len(rows.Get()) > 0 }, func() {
		section(name, func() string { return strconv.Itoa(len(rows.Get())) })
		column(s.Gap(10)).Children(func() {
			ui.For(rows, func(r copyRow) string { return r.Key }, view)
		})
	})
}

func (a *App) act(machine string, fn func() error) {
	go func() {
		if err := fn(); err != nil {
			a.Toast(files.Explain(machine, err).Text)
		}
		a.FilesChanged()
	}()
}

func (a *App) movingPart(title string, waiting bool) {
	keys := ui.NewMemoFunc(func() []string {
		var out []string
		for _, r := range a.fs.copies.Get() {
			if r.Part == partMoving && r.Still == waiting {
				out = append(out, r.Key)
			}
		}
		return out
	}, slices.Equal)
	ui.Show(func() bool { return len(keys.Get()) > 0 }, func() {
		section(title, func() string { return strconv.Itoa(len(keys.Get())) })
		column(s.Gap(10)).Children(func() {
			ui.For(keys, func(k string) string { return k }, func(k string) {
				r := a.fs.byKey(k)
				card(func() {
					row(s.Padding(12, 10, 12, 18), s.Gap(10)).Children(func() {
						a.copyFace(r, "")
						a.pauseButton(r)
						iconButton("x", "Stop "+r.Peek().Name, func() {
							r := r.Peek()
							a.act(r.Machine, func() error { return r.each(a.Hooks.Files.Cancel) })
						})
					})
				})
			})
		})
	})
}

func (f *filing) byKey(key string) *ui.Memo[copyRow] {
	var last copyRow
	return ui.NewMemo(func() copyRow {
		for _, r := range f.copies.Get() {
			if r.Key == key {
				last = r
			}
		}
		return last
	})
}

func (a *App) copyFace(r *ui.Memo[copyRow], more string) {
	name := "arrow-down"
	if ui.Untrack(r.Get).Up {
		name = "arrow-up"
	}
	Icon(name, 20, tone.Text2)
	column(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Gap(2)).Children(func() {
		line(func() string { return r.Get().Name }, font.Name, tone.Text)
		txt(func() string { return r.Get().Line + more }, font.Line, tone.Text2).Style(tabular)
		ui.ProgressBar(func() float64 { return r.Get().Done }).Label(func() string { return r.Get().Name }).Style(s.Height(4), s.Radius(2), s.MarginTop(5), s.Background(tone.Fill2))
	})
}

func (a *App) pauseButton(r *ui.Memo[copyRow]) {
	do := func(fn func(string) error) func() {
		return func() {
			r := r.Peek()
			a.act(r.Machine, func() error { return r.each(fn) })
		}
	}
	ui.DynamicOn(func() string { return r.Get().State }, func(st string) {
		name := ui.Untrack(r.Get).Name
		switch st {
		case "running", "queued":
			iconButton("pause", "Pause "+name, do(a.Hooks.Files.Pause))
		case "paused":
			iconButton("play", "Go on with "+name, do(a.Hooks.Files.Resume))
		}
	})
}

func (a *App) needCard(r copyRow) {
	fs := a.Hooks.Files
	first := ui.NewMemo(func() bool {
		list := a.fs.part(partNeeds)()
		return len(list) > 0 && list[0].Key == r.Key
	})
	card(func() {
		column(s.Padding(16, 18), s.Gap(12)).Children(func() {
			column(s.Gap(2)).Children(func() {
				txt(r.Name, font.Name, tone.Text)
				if r.Line != "" {
					color := tone.Text2
					if r.Wrong {
						color = tone.Err
					}
					txt(r.Line, font.Line, color)
				}
				if r.Ask == "conflict" {
					txt("Replace removes the file that is there now.", font.Line, tone.Text2)
				}
			})
			ui.DynamicOn(first.Get, func(first bool) {
				main := lookPlain
				if first {
					main = lookMain
				}
				row(s.Gap(8), s.Wrap(true)).Children(func() {
					answer := func(choice string) func() {
						return func() { a.act(r.Machine, func() error { return fs.Answer(r.IDs, choice) }) }
					}
					drop := func() {
						_ = r.each(func(id string) error { fs.Clear(id); return nil })
						a.FilesChanged()
					}
					switch r.Ask {
					case "protected":
						button("No", main, answer("skip"))
						button("Yes", lookPlain, answer("replace"))
						return
					case "conflict":
						button("Keep both", main, answer("keep-both"))
						button("Replace", lookPlain, answer("replace"))
						button("Skip", lookQuiet, answer("skip"))
						return
					case "folder":
						button("Choose a folder", main, func() {
							a.fs.show(a.folderMenu("Choose a folder", r.Machine, func(machine, dir string) {
								a.act(machine, func() error { return fs.Elsewhere(r.IDs, machine, dir) })
							}))
						})
					case "tell", "anyway":
						word, tell := "Send it again", a.fs.tell
						if r.Ask == "anyway" {
							word, tell = "Send anyway", a.fs.tellAnyway
						}
						button(word, main, func() {
							for _, c := range fs.Copies() {
								if c.ID == r.ids()[0] {
									tell(c)
									a.FilesChanged()
								}
							}
						})
					default:
						button("Try again", main, func() { a.act(r.Machine, func() error { return r.each(fs.Resume) }) })
					}
					button("Remove", lookQuiet, drop)
				})
			})
		})
	})
}

func (a *App) doneRow(r copyRow) {
	card(func() {
		row(s.Padding(8, 10, 8, 18), s.Gap(14), s.MinHeight(68), s.Wrap(true)).Children(func() {
			face := func() {
				Icon("check", 20, tone.Ok)
				column(s.Grow(1), s.Basis(0), s.MinWidth(120), s.Gap(1)).Children(func() {
					line(r.Name, font.Name, tone.Text)
					txt(r.Line, font.Line, tone.Text2).Style(s.MaxLines(2))
				})
			}
			if r.Dir != "" {
				tap(r.Name+", "+r.Line+", open its folder", func() { a.openFiles(r.Machine, r.Dir) }).Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Shrink(1), s.Gap(14), s.Radius(12)).Children(func() {
					face()
					Icon("chevron-right", 18, tone.Text3)
				})
				return
			}
			face()
			label := map[string]string{"save": "Save to this device", "share": "Share", "open": "Open"}[r.Ask]
			if label == "" {
				return
			}
			button(label, lookPlain, func() {
				for _, c := range a.Hooks.Files.Copies() {
					if c.ID == r.IDs {
						a.hand(c)
					}
				}
			})
		})
	})
}

func (a *App) copyCard() {
	if a.Hooks.Files == nil {
		return
	}
	first := ui.NewMemo(func() string {
		if moving := a.fs.part(partMoving)(); len(moving) > 0 {
			return moving[0].Key
		}
		return ""
	})
	others := ui.NewMemo(func() string {
		if n := len(a.fs.part(partMoving)()) - 1; n > 0 {
			return ", and " + strconv.Itoa(n) + " more"
		}
		return ""
	})
	needs := ui.NewMemo(func() int { return len(a.fs.part(partNeeds)()) })
	ui.Show(func() bool { return needs.Get() > 0 }, func() {
		card(func() {
			item{Icon: "circle-alert", First: true, Name: func() string { return countOf(needs.Get(), "copy needs you", "copies need you") }, Tap: a.goTo(routeTransfers, "Transfers"), Line: a.fs.progress}.show()
		})
	})
	ui.DynamicOn(func() string { return strconv.FormatBool(needs.Get() > 0) + first.Get() + others.Get() }, func(string) {
		key, more := first.Peek(), others.Peek()
		if key == "" || needs.Peek() > 0 {
			return
		}
		r := a.fs.byKey(key)
		card(func() {
			row(s.PaddingRight(10)).Children(func() {
				tap(func() string { r := r.Get(); return r.Name + ", " + r.Line + more }, a.goTo(routeTransfers, "Transfers")).
					Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Grow(1), s.Basis(0), s.MinWidth(0), s.Shrink(1), s.Gap(14), s.Padding(12, 10, 12, 18)).Children(func() { a.copyFace(r, more) })
				a.pauseButton(r)
			})
		})
	})
}
