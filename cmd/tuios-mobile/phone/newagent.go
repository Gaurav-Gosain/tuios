package phone

import (
	"cmp"
	"encoding/json"
	"maps"
	"path"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	keptNew = "new"
	// offerFresh is how long the agents of a machine count as known.
	offerFresh = time.Minute
	keepAfter  = 500 * time.Millisecond
	placesLong = 3
)

// place is a folder on a machine.
type place struct{ Machine, Folder string }

// lastStart is what the person chose for the last agent on a machine.
type lastStart struct {
	Harness, Folder string
	Copy            bool
}

// keptForm is what the device keeps of the form of New.
type keptForm struct {
	Text    string
	Machine string
	By      map[string]lastStart
	Last    []startOn
	Voice   bool
}

// startOn is one of the last starts, the newest first.
type startOn struct {
	Machine string
	lastStart
}

const lastLong = 3

func (k *keptForm) started(at startOn) {
	k.Machine, k.By[at.Machine] = at.Machine, at.lastStart
	if at.Harness == "" || !path.IsAbs(at.Folder) {
		return
	}
	k.Last = slices.DeleteFunc(k.Last, func(o startOn) bool {
		return o.Machine == at.Machine && o.Folder == at.Folder && o.Harness == at.Harness
	})
	k.Last = append([]startOn{at}, k.Last[:min(len(k.Last), lastLong-1)]...)
}

// lastActs offers the last starts again. Each opens New with that agent and
// that folder.
func (a *App) lastActs() []act {
	var out []act
	for _, at := range a.form.kept.Last {
		if m := a.machineOf(at.Machine); m == nil || !m.Up() {
			continue
		}
		where := path.Base(at.Folder)
		if at.Copy {
			where = "a copy of " + where
		}
		out = append(out, act{icon: "plus", name: programName(at.Harness) + " in " + where, line: at.Machine + " · " + tilde(at.Folder), run: func() {
			a.change(func() {
				a.form.aside()
				a.form.at, a.form.pick = place{at.Machine, at.Folder}, at.Harness
				a.form.copy.Set(at.Copy)
			})
			a.newOpen.Set(true)
		}})
	}
	return out
}

// offer is what a machine offers for a new agent.
type offer struct {
	appui.StartChoices
	at      time.Time
	loading bool
	why     string
	// lacks is what the machine must allow before it says what it offers.
	lacks appui.Grant
}

// newForm is the form of New. It outlives its sheet, so a text that is not
// sent is there the next time. The main thread alone uses it. A view reads the
// signals, and the other fields after App.on.
type newForm struct {
	text   *ui.Signal[string]
	copy   *ui.Signal[bool]
	agents *ui.Signal[bool]
	places *ui.Signal[bool]
	more   *ui.Signal[bool]
	query  *ui.Signal[string]

	here place
	at   place
	// pin is where the agent starts while the person chose nothing, from the
	// moment that the form has work. It stays while its machine is away.
	pin   place
	pick  string
	card  *appui.Card
	edits uint64
	// back is what the box on Home had before New opened for a project or a
	// card.
	back   *pickOf
	draft  string
	pics   []picture
	files  []sentFile
	offers map[string]*offer
	kept   keptForm
	due    func()
	writer formWriter

	busy, note string
	asksVoice  bool
	starting   bool
	browse     folderList
	logs       map[string]*startLog
}

// pickOf is what the person picked for the next start.
type pickOf struct {
	at   place
	pick string
	copy bool
}

func (f *newForm) picked() pickOf { return pickOf{f.at, f.pick, f.copy.Peek()} }

func newFormOf(h Hooks) *newForm {
	f := &newForm{copy: ui.NewSignal(false), agents: ui.NewSignal(false), places: ui.NewSignal(false), more: ui.NewSignal(false), query: ui.NewSignal(""),
		offers: map[string]*offer{}, logs: map[string]*startLog{}}
	if h.Kept != nil {
		_ = json.Unmarshal(h.Kept(keptNew), &f.kept)
	}
	if f.kept.By == nil {
		f.kept.By = map[string]lastStart{}
	}
	f.text = ui.NewSignal(f.kept.Text)
	f.copy.Set(f.kept.By[f.kept.Machine].Copy)
	return f
}

// NewIn opens New for a folder on a machine, as the "+" of a project does.
func (a *App) NewIn(machine, folder string) {
	a.change(func() {
		a.form.aside()
		a.form.at, a.form.pick = place{machine, folder}, ""
		a.form.copy.Set(a.form.kept.By[machine].Copy)
	})
	a.newOpen.Set(true)
}

// newFor opens New for a task card.
func (a *App) newFor(c appui.Card) {
	a.change(func() {
		f := a.form
		if f.card == nil {
			f.draft = f.text.Peek()
		}
		f.aside()
		f.card, f.at, f.pick = &c, place{c.Machine, a.folderOf(c.Machine, c.Session, "")}, c.Harness
		f.copy.Set(c.Project != "" && f.kept.By[c.Machine].Copy)
		f.text.Set(c.Title)
	})
	a.newOpen.Set(true)
	edits := a.form.edits
	fetch(a, c.Machine, func() (string, error) {
		var out struct {
			Prompt string `json:"prompt"`
		}
		err := a.B.Call(c.Machine, "get-task", map[string]any{"session": c.Session, "id": c.ID}, &out)
		return strings.TrimSpace(out.Prompt), err
	}, func(prompt string, err error) {
		if f := a.form; err == nil && prompt != "" && f.card == &c && f.edits == edits && f.text.Peek() == c.Title {
			f.text.Set(prompt)
		}
	})
}

// aside keeps what the person picked on Home, while New is for something else.
func (f *newForm) aside() {
	if f.back == nil {
		was := f.picked()
		f.back = &was
	}
}

// readOffers reads what each machine offers, when that is not known or old.
func (a *App) readOffers() {
	changed := false
	for _, m := range a.snap.Machines {
		if m.Up() && a.loadOffer(m.Name) {
			changed = true
		}
	}
	if changed {
		a.change(func() {})
	}
}

// beginNew runs when New opens: it starts in the folder that the person looks
// at, and reads what each machine offers.
func (a *App) beginNew() {
	a.change(func() {
		f := a.form
		f.here, f.pin = a.placeHere(), place{}
		f.pin = a.likelyPlace()
		if f.at == (place{}) {
			f.copy.Set(f.kept.By[a.placeOf().Machine].Copy)
		}
	})
	a.readOffers()
}

// endNew runs when New closes. The text stays. The place of a card or of a
// project goes with it. The box on Home has what it had before.
func (a *App) endNew() {
	a.change(func() {
		f := a.form
		f.agents.Set(false)
		f.places.Set(false)
		f.more.Set(false)
		now := f.picked()
		if f.back != nil {
			now = *f.back
		}
		if ui.Untrack(a.homeNow) != viewAsk {
			now.at, now.pick = place{}, ""
		}
		f.at, f.pick = now.at, now.pick
		f.copy.Set(now.copy)
		f.here, f.pin, f.back, f.note, f.asksVoice = place{}, place{}, nil, "", false
		if f.card != nil {
			f.card = nil
			f.text.Set(f.draft)
		}
		a.pinPlace()
	})
	a.keepForm()
}

func (a *App) loadOffer(machine string) bool {
	f := a.form
	o := f.offers[machine]
	if o == nil {
		o = &offer{}
		f.offers[machine] = o
	}
	m := a.machineOf(machine)
	if m == nil || o.loading || o.why == "" && !o.at.IsZero() && a.now().Sub(o.at) < offerFresh {
		return false
	}
	o.loading = true
	st := m.State
	fetch(a, machine, func() (appui.StartChoices, error) { return appui.ReadStartChoices(a.caller(machine), st) }, func(c appui.StartChoices, err error) {
		o.loading, o.at = false, a.now()
		if o.why = ""; err != nil {
			o.why, o.lacks = refusedWords(machine, "list", err), appui.MissingGrant(err)
			return
		}
		o.StartChoices = c
	})
	return true
}

func (a *App) caller(machine string) appui.Caller {
	return func(verb string, params map[string]any, out any) error { return a.B.Call(machine, verb, params, out) }
}

// folderOf is the folder of an agent, or of its session.
func (a *App) folderOf(machine, session, window string) string {
	m := a.machineOf(machine)
	if m == nil {
		return ""
	}
	for _, ag := range m.State.Agents {
		if window != "" && ag.Session == session && ag.Window == window && ag.Host == "" && ag.Cwd != "" {
			return ag.Cwd
		}
	}
	for _, ss := range m.State.Sessions {
		if ss.Name == session {
			return ss.Folder()
		}
	}
	return ""
}

// placeHere is the folder of the page that the person looks at.
func (a *App) placeHere() place {
	r, over := a.peekTop()
	if !over || r.Session == "" {
		return place{}
	}
	if dir := a.folderOf(r.Machine, r.Session, r.Window); path.IsAbs(dir) {
		return place{r.Machine, dir}
	}
	return place{}
}

// placeOf is where the new agent starts: what the person chose, or the place
// that New opened with. It stays when its machine goes away, because only the
// person changes the machine. An agent of a card starts on the machine of the
// card.
func (a *App) placeOf() place {
	f := a.form
	p := f.at
	if p.Machine == "" {
		p = f.pin
	}
	if f.card != nil && p.Machine != f.card.Machine {
		p = place{Machine: f.card.Machine}
	}
	m := a.machineOf(p.Machine)
	switch {
	case f.card != nil && m == nil:
		return p
	case m == nil:
		return a.likelyPlace()
	case path.IsAbs(p.Folder):
		return p
	}
	if p.Folder = f.kept.By[p.Machine].Folder; path.IsAbs(p.Folder) {
		return p
	}
	if p.Folder = ""; len(a.foldersOn(*m)) > 0 {
		p.Folder = a.foldersOn(*m)[0]
	}
	return p
}

// nextPlace is where New puts the agent when it opens now from Home.
func (a *App) nextPlace() place {
	if a.form.at.Machine != "" {
		return a.placeOf()
	}
	return a.likelyPlace()
}

// likelyPlace is the place on a machine that answers which the person most
// likely wants: the page they came from, then the last start, then the project
// that they used last.
func (a *App) likelyPlace() place {
	f := a.form
	last := place{f.kept.Machine, f.kept.By[f.kept.Machine].Folder}
	for _, p := range []place{f.here, last} {
		if m := a.machineOf(p.Machine); m != nil && m.Up() && path.IsAbs(p.Folder) {
			return p
		}
	}
	if w := a.firstPlace(); w.session != "" {
		if dir := a.folderOf(w.machine, w.session, ""); path.IsAbs(dir) {
			return place{w.machine, dir}
		}
	}
	for _, m := range a.snap.Machines {
		if !m.Up() {
			continue
		}
		if dirs := a.foldersOn(m); len(dirs) > 0 {
			return place{m.Name, dirs[0]}
		}
	}
	for _, m := range a.snap.Machines {
		if m.Up() {
			return place{Machine: m.Name}
		}
	}
	return place{}
}

// pinPlace keeps the place where the agent starts from now on, when the form
// has work in it.
func (a *App) pinPlace() {
	f := a.form
	if work := strings.TrimSpace(f.text.Peek()) != "" || len(f.pics) > 0; !work && !a.newOpen.Peek() {
		f.pin = place{}
	} else if f.pin.Machine == "" {
		f.pin = a.likelyPlace()
	}
}

// holdPlace pins the place as soon as the form has work, unless the machine of
// the last start still connects.
func (a *App) holdPlace() {
	f := a.form
	ui.Watch(func() bool {
		a.on()
		last := a.machineOf(f.kept.Machine)
		return (strings.TrimSpace(f.text.Get()) != "" || len(f.pics) > 0) && a.likelyPlace().Machine != "" && (last == nil || last.Status.State != dc.TransportConnecting)
	}, func(_, _ bool) { a.change(a.pinPlace) })
}

func (a *App) foldersOn(m Machine) []string {
	if o := a.form.offers[m.Name]; o != nil && !o.at.IsZero() && o.why == "" {
		return o.Folders
	}
	return appui.OpenFolders(m.State)
}

// placesNow are the folders that the form offers at once: the page, the last
// start, then the last folder of each machine in turn.
func (a *App) placesNow(chosen place) []place {
	f := a.form
	if f.card != nil {
		if path.IsAbs(chosen.Folder) {
			return []place{chosen}
		}
		return nil
	}
	var out []place
	add := func(p place) {
		m := a.machineOf(p.Machine)
		if m != nil && m.Up() && path.IsAbs(p.Folder) && !slices.Contains(out, p) && len(out) < placesLong {
			out = append(out, p)
		}
	}
	add(f.here)
	add(place{f.kept.Machine, f.kept.By[f.kept.Machine].Folder})
	for i := range 8 {
		for _, m := range a.snap.Machines {
			if dirs := a.foldersOn(m); i < len(dirs) {
				add(place{m.Name, dirs[i]})
			}
		}
	}
	if path.IsAbs(chosen.Folder) && !slices.Contains(out, chosen) {
		out = append([]place{chosen}, out[:min(len(out), placesLong-1)]...)
	}
	return out
}

// chosen is the start as the form has it now.
func (a *App) chosen() (machine string, c appui.StartChoices, n appui.NewAgent) {
	f := a.form
	p := a.placeOf()
	last := f.kept.By[p.Machine]
	if o := f.offers[p.Machine]; o != nil {
		c = o.StartChoices
	}
	n = appui.NewAgent{Text: strings.TrimSpace(f.text.Get()), Pictures: len(f.pics), Folder: p.Folder, Worktree: f.copy.Get(), Card: f.card}
	if _, ok := c.Agent(f.pick); ok {
		n.Harness = f.pick
	}
	return p.Machine, c, c.Defaults(n, appui.NewAgent{Harness: last.Harness})
}

// newView is what the form shows, as plain values.
type newView struct {
	place
	harness, agent string
	note, problem  string
	denied, table  string
	missing        []string
	pictures       int
	files          int
	places         []place
	ready, loading bool
	starting, away bool
	// connects is set while no machine is connected and one of them connects.
	connects       bool
	busy, said     string
	voice, canCopy bool
	// warns is set while note is a warning.
	warns bool
	// unplaced is set while the agent has no folder to start in, or its machine
	// does not answer.
	unplaced bool
	// others are places on machines that have an agent program, when this one
	// has none.
	others []place
}

func (a *App) newViewNow() newView {
	a.on()
	a.clock.Get()
	f := a.form
	machine, c, n := a.chosen()
	v := newView{place: place{machine, n.Folder}, harness: n.Harness, places: a.placesNow(place{machine, n.Folder}), starting: f.starting,
		busy: f.busy, said: f.note, voice: f.asksVoice, pictures: len(f.pics), files: len(f.files), away: !slices.ContainsFunc(a.snap.Machines, Machine.Up), canCopy: f.card == nil || f.card.Project != ""}
	if v.away {
		v.connects = slices.ContainsFunc(a.snap.Machines, func(m Machine) bool { return m.Status.State == dc.TransportConnecting })
		v.harness = cmp.Or(n.Harness, f.kept.By[machine].Harness, f.kept.By[f.kept.Machine].Harness)
		v.agent = programName(v.harness)
		if g, ok := c.Agent(v.harness); ok {
			v.agent = g.Label()
		}
		return v
	}
	if m := a.machineOf(machine); m == nil || !m.Up() {
		v.agent, v.harness = programName(n.Harness), n.Harness
		if g, ok := c.Agent(n.Harness); ok {
			v.agent = g.Label()
		}
		v.note, v.unplaced = machine+" does not answer. Wait for it, or choose another folder.", true
		if f.card != nil {
			v.note = machine + " does not answer. Its card can start only there."
			return v
		}
		v.others = a.withAgents(machine)
		return v
	}
	o := f.offers[machine]
	if v.loading = o == nil || o.at.IsZero(); v.loading {
		v.harness = cmp.Or(f.pick, f.kept.By[machine].Harness)
		v.agent = programName(v.harness)
		return v
	}
	if o.why != "" {
		v.problem = o.why
		if len(o.lacks.Missing) > 0 {
			v.denied = deniedTitle(machine, o.lacks.Missing)
			v.missing, v.table = o.lacks.Missing, o.lacks.Table
		}
		return v
	}
	g, ok := c.Agent(n.Harness)
	if v.agent = programName(""); ok {
		v.agent = g.Label()
		if g.Quota != nil && g.Ready() {
			if v.note = strings.Replace(g.Quota.Words(a.now()), " left, full", " left. Full", 1); v.note != "" {
				v.note += "."
			}
		}
	}
	if len(c.Agents) == 0 && f.card == nil {
		v.others = a.withAgents(machine)
	}
	if v.problem = c.Problem(machine, n); v.problem != "" && ok && g.Ready() && n.Folder == "" {
		v.problem, v.note, v.unplaced = "", v.problem, true
	}
	if v.problem == "" && !v.unplaced {
		if w := c.Warning(n); w != "" {
			v.note, v.warns = w, true
		}
	}
	m := a.machineOf(machine)
	if missing := m.Rights.Missing(n.Rights()...); len(missing) > 0 {
		v.denied = deniedTitle(machine, missing)
		v.missing, v.table = missing, m.Rights.Table
	}
	v.ready = v.problem == "" && !v.unplaced && v.denied == "" && f.busy == "" && !f.starting && !f.asksVoice
	return v
}

// withAgents are places on the machines beside not that can start an agent.
func (a *App) withAgents(not string) []place {
	var out []place
	for _, m := range a.snap.Machines {
		o := a.form.offers[m.Name]
		if m.Name == not || !m.Up() || o == nil || !slices.ContainsFunc(o.Agents, appui.AgentProgram.Ready) {
			continue
		}
		p := place{Machine: m.Name, Folder: a.form.kept.By[m.Name].Folder}
		if dirs := a.foldersOn(m); p.Folder == "" && len(dirs) > 0 {
			p.Folder = dirs[0]
		}
		out = append(out, p)
	}
	return out
}

func (a *App) newViewMemo() *ui.Memo[newView] {
	return ui.NewMemoFunc(a.newViewNow, func(x, y newView) bool { return reflect.DeepEqual(x, y) })
}

// programName is a name for a program that its machine did not name yet.
func programName(h string) string {
	switch h {
	case "":
		return "No agent"
	case "claude-code":
		return "Claude"
	}
	return strings.ToUpper(h[:1]) + h[1:]
}

// choosePlace has the agent start in p. A folder below "~" is in the home folder
// of the machine.
func (a *App) choosePlace(p place) {
	f := a.form
	if f.card != nil && p.Machine != f.card.Machine {
		a.change(func() { f.note = "This card is on " + f.card.Machine + ", so its agent starts there." })
		f.places.Set(false)
		return
	}
	if rest, ok := strings.CutPrefix(p.Folder, "~"); ok {
		a.change(func() { f.busy = "Finding " + p.Folder + " on " + p.Machine })
		fetch(a, p.Machine, func() (string, error) {
			var out struct {
				Home string `json:"home"`
			}
			err := a.B.Call(p.Machine, "file-list", map[string]any{"hidden": false, "limit": 1}, &out)
			return out.Home, err
		}, func(home string, err error) {
			f.busy = ""
			if err != nil || !path.IsAbs(home) {
				f.note = p.Machine + " did not say where ~ is. Type the whole path."
				return
			}
			f.at, f.note = place{p.Machine, path.Join(home, rest)}, ""
			a.loadOffer(p.Machine)
		})
		f.places.Set(false)
		return
	}
	a.change(func() {
		f.at, f.note = p, ""
		a.loadOffer(p.Machine)
	})
	f.places.Set(false)
}

func (a *App) chooseAgent(harness string) {
	a.change(func() { a.form.pick, a.form.note = harness, "" })
	a.form.agents.Set(false)
}

// keepForm keeps the form on the device soon.
func (a *App) keepForm() {
	if a.Hooks.Keep == nil || a.after == nil {
		return
	}
	f := a.form
	if f.due != nil {
		f.due()
	}
	f.due = a.after(keepAfter, a.keepFormNow)
}

func (a *App) keepFormNow() {
	f := a.form
	if f.due != nil {
		f.due()
		f.due = nil
	}
	f.kept.Text = f.text.Peek()
	if f.card != nil {
		f.kept.Text = f.draft
	}
	keep := a.Hooks.Keep
	if keep == nil {
		return
	}
	if data, err := json.Marshal(f.kept); err == nil {
		f.writer.save(func() { _ = keep(keptNew, data) })
	}
}

// formWriter writes one snapshot at a time. While the device writes, only
// the newest snapshot waits. The writer can finish while the app is away.
type formWriter struct {
	mu   sync.Mutex
	busy bool
	next func()
}

func (w *formWriter) save(write func()) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.busy {
		w.next = write
		return
	}
	w.busy = true
	go w.run(write)
}

func (w *formWriter) run(write func()) {
	for write != nil {
		write()
		w.mu.Lock()
		write, w.next = w.next, nil
		w.busy = write != nil
		w.mu.Unlock()
	}
}

// startLog is what happened to an agent that this app started, until its
// conversation has a first step.
type startLog struct {
	place
	started  appui.StartedAgent
	daemon   string
	agent    string
	message  string
	pictures int
	// pics and files are what the form had, for Undo.
	pics  []picture
	files []sentFile
	begun time.Time
	// aside is set for a start from the board, which leaves the form and the
	// page as they are.
	aside bool
	// from is the page that a start from Home left, so that a person who went on
	// stays where they are.
	from string
	// ran, listed and given are when the program ran, when the machine saw the
	// agent, and when it took the message.
	ran, listed, given time.Time
	// taken is set once the person deleted or edited the message.
	taken bool
}

// startNew starts the agent of the form.
func (a *App) startNew() {
	v := ui.Untrack(a.newViewNow)
	if !v.ready {
		return
	}
	f := a.form
	machine, c, n := "", appui.StartChoices{}, appui.NewAgent{}
	ui.Untrack(func() bool { machine, c, n = a.chosen(); return true })
	images := make([][]byte, len(f.pics))
	for i, p := range f.pics {
		images[i] = p.data
	}
	log := &startLog{place: v.place, agent: v.agent, message: n.Text, pictures: len(images), pics: f.pics, files: f.files, begun: a.now()}
	if !a.newOpen.Peek() {
		log.from = a.standing()
	}
	text, edits := f.text.Peek(), f.edits
	st := a.machineOf(machine).State
	a.change(func() { f.starting, f.note = true, "" })
	go func() {
		got, err := c.Start(a.caller(machine), st, n)
		a.later(func() {
			f.starting = false
			if err != nil {
				a.startFailed(machine, n, err)
				return
			}
			log.aside = f.card != n.Card || n.Card != nil && (f.edits != edits || f.text.Peek() != text)
			log.started, log.daemon, log.ran = got, st.Daemon, a.now()
			a.started(log, n, images)
		})
	}()
}

func (a *App) startFailed(machine string, n appui.NewAgent, err error) {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		a.feel(FeelWrong)
		a.offerAccess(machine, g)
		return
	}
	why := refusedWords(machine, "open", err)
	if n.Worktree && dc.VerbErrCode(err) != "forbidden" && strings.Contains(strings.ToLower(why), "git repo") {
		why = path.Base(n.Folder) + " is not a Git project, so there is no copy of it. Turn off Work on a copy."
	}
	a.form.note = why
	a.feel(FeelWrong)
	if !a.newOpen.Peek() {
		a.say("Not started. "+why, nil)
	}
}

// started shows the conversation of a new agent and gives it the message.
func (a *App) started(log *startLog, n appui.NewAgent, images [][]byte) {
	f, got := a.form, log.started
	r := Route{Kind: routeTalk, Machine: log.Machine, Session: got.Session, Window: got.Window, Title: got.Name, Harness: got.Harness}
	f.logs[r.key()] = log
	if !log.aside {
		f.kept.started(startOn{log.Machine, lastStart{Harness: n.Harness, Folder: n.Folder, Copy: n.Worktree}})
	}
	id := ""
	if n.Text != "" || len(images) > 0 || len(log.files) > 0 {
		var err error
		if id, err = a.send(r, message{Text: n.Text, Images: images, Files: log.files, Starts: true}); err != nil {
			got.Note = err.Error()
			log.message, log.pictures, log.files = "", 0, nil
		}
	}
	if !log.aside && (id != "" || n.Text == "" && len(images) == 0 && len(log.files) == 0) {
		text := ""
		if n.Card != nil {
			text = f.draft
		}
		if n.Card != nil || strings.TrimSpace(f.text.Peek()) == n.Text {
			f.text.Set(text)
		}
		f.pics, f.files, f.card = nil, nil, nil
	}
	a.keepFormNow()
	if !log.aside && (a.newOpen.Peek() || log.from == a.standing()) {
		f.at, f.pin, f.pick, f.back = place{}, place{}, "", nil
		a.newOpen.Set(false)
		a.Open(r, a.isWide() && a.tab.Peek() == TabHome)
	}
	words := "Started " + got.Name
	if got.Note != "" {
		words += ". " + got.Note
	}
	a.say(words, func() error { return a.undoStart(r, log, n, id) })
	a.feel(FeelDone)
	a.B.Refresh()
}

// standing is the page that the person looks at on Home.
func (a *App) standing() string {
	return tabs[a.tab.Peek()].label + ui.Untrack(a.routers[a.tab.Peek()].Path)
}

func (a *App) undoStart(r Route, log *startLog, n appui.NewAgent, id string) error {
	held := id != "" && a.out.hold(id)
	t := Target{Machine: log.Machine, Daemon: log.daemon}
	card, stays := n.Card, ""
	if card != nil {
		switch knows, err := a.B.Conditions(t); {
		case err != nil:
			a.out.letGo(id)
			return err
		case !knows:
			card, stays = nil, "The agent stopped. Its card does not go back. Update tuios on "+log.Machine+" to move it from here."
		}
	}
	kept, err := log.started.Undo(func(verb string, params map[string]any, out any) error { return a.B.CallAs(t, verb, params, out) }, card)
	kept = cmp.Or(stays, kept)
	if err == nil && held {
		if u, ok := a.out.take(id); ok {
			a.later(func() { a.stopFiles(u) })
		}
	}
	a.out.letGo(id)
	if err != nil {
		a.later(func() {})
		return err
	}
	if n.Card != nil {
		a.reread(log.Machine, n.Card.Key())
	}
	a.later(func() {
		maps.DeleteFunc(a.form.logs, func(_ string, l *startLog) bool { return l == log })
		if now, over := a.peekTop(); over && now.key() == r.key() {
			a.back()
		}
		if f := a.form; f.text.Peek() == "" && len(f.pics) == 0 && len(f.files) == 0 && n.Card == nil {
			f.text.Set(n.Text)
			f.pics = log.pics
			if held {
				f.files = log.files
			}
			a.keepForm()
		}
	})
	if kept != "" {
		return undone(kept)
	}
	return nil
}

// watchStarts notes when each new agent showed.
func (a *App) watchStarts() {
	for key, log := range a.form.logs {
		m := a.machineOf(log.Machine)
		if m == nil {
			delete(a.form.logs, key)
			continue
		}
		if log.listed.IsZero() && log.started.Listed(m.State) {
			log.listed = a.now()
		}
	}
}

// step is one line of what happened before the first answer of a new agent.
type step struct {
	words, took string
	done        bool
}

// firstSteps are the lines for a conversation that has no step of its agent
// yet. It is empty for an agent that this app did not start. A binding that
// reads it calls App.on first.
func (a *App) firstSteps(r Route) []step {
	log := a.form.logs[r.key()]
	if log == nil {
		return nil
	}
	var out []step
	took := func(at time.Time) string {
		return strconv.Itoa(max(1, int(at.Sub(log.begun).Seconds()+0.5))) + " s"
	}
	if log.started.Branch != "" {
		out = append(out, step{"Made a copy of " + path.Base(log.Folder) + ". Merge it when the work is good.", took(log.ran), true})
	}
	if log.listed.IsZero() {
		return append(out, step{words: "Starting " + log.agent})
	}
	out = append(out, step{"Started " + log.agent, took(log.listed), true})
	if log.taken || log.message == "" && log.pictures == 0 && len(log.files) == 0 {
		return out
	}
	var parts []string
	if log.message != "" {
		parts = append(parts, "your message")
	}
	if log.pictures > 0 {
		parts = append(parts, plural(log.pictures, "picture", "pictures"))
	}
	if n := len(log.files); n > 0 {
		parts = append(parts, plural(n, "file", "files"))
	}
	what := strings.Join(parts, " and ")
	if log.given.IsZero() {
		return append(out, step{words: "Giving it " + what})
	}
	a.clock.Get()
	return append(out, step{"Gave it " + what, took(log.given), true}, step{words: log.agent + " reads " + what, took: Age(a.now(), log.given.UnixNano(), true)})
}

// openTerminal opens a new terminal in a folder. command runs in it, and nil is
// a shell. Without a folder it opens in the home folder.
func (a *App) openTerminal(p place, command []string) {
	m := a.machineOf(p.Machine)
	if m == nil {
		return
	}
	turn, fromNew := a.beginNavigation(), a.newOpen.Peek()
	st := m.State
	go func() {
		r := Route{Kind: routePane, Machine: p.Machine, Title: path.Base(cmp.Or(p.Folder, "home"))}
		r.Session = appui.SessionFor(cmp.Or(p.Folder, "home"), st)
		var out struct {
			Session string `json:"session"`
			Window  string `json:"window_id"`
		}
		verb, params := "new-session", map[string]any{"name": r.Session, "cwd": p.Folder}
		if slices.ContainsFunc(st.Sessions, func(s dc.SessionRow) bool { return s.Name == r.Session }) {
			verb, params = "new-window", map[string]any{"session": r.Session, "cwd": p.Folder, "focus": false}
		}
		if p.Folder == "" {
			delete(params, "cwd")
		}
		if len(command) > 0 {
			params["command"] = command
			r.Title = command[0]
		}
		if err := a.B.Call(p.Machine, verb, params, &out); err != nil {
			if g := appui.MissingGrant(err); len(g.Missing) > 0 {
				a.fail(p.Machine, "Not opened", err)
				return
			}
			a.later(func() { a.form.note = refusedWords(p.Machine, "open", err) })
			return
		}
		r.Session, r.Window = cmp.Or(out.Session, r.Session), out.Window
		a.later(func() {
			if turn == a.navSeq.Load() && fromNew == a.newOpen.Peek() {
				a.newOpen.Set(false)
				a.showPage(r, false)
			}
			a.B.Refresh()
		})
	}()
}

// folderList is a folder that the person looks into to choose one.
type folderList struct {
	place
	home, parent string
	names        []string
	loading      bool
	why          string
}

// browseTo reads the folders in p. An empty folder is the home folder.
func (a *App) browseTo(p place) {
	f := a.form
	next := folderList{place: p, home: f.browse.home, loading: true}
	if p.Folder != "" {
		next.parent = path.Dir(p.Folder)
	}
	a.change(func() { f.browse = next })
	type folders struct {
		Dir     string `json:"dir"`
		Home    string `json:"home"`
		Parent  string `json:"parent"`
		Entries []struct {
			Name string `json:"name"`
			Kind string `json:"kind"`
			Link string `json:"link_kind"`
		} `json:"entries"`
	}
	fetch(a, p.Machine, func() (out folders, err error) {
		params := map[string]any{"hidden": false, "limit": 2000}
		if p.Folder != "" {
			params["dir"] = p.Folder
		}
		err = a.B.Call(p.Machine, "file-list", params, &out)
		return out, err
	}, func(out folders, err error) {
		if f.browse.place != p {
			return
		}
		b := folderList{place: place{p.Machine, cmp.Or(out.Dir, p.Folder)}, home: out.Home, parent: out.Parent}
		if err != nil {
			b.why = refusedWords(p.Machine, "files", err)
		}
		for _, e := range out.Entries {
			if e.Kind == "dir" || e.Link == "dir" {
				b.names = append(b.names, e.Name)
			}
		}
		f.browse = b
	})
}

// tilde writes a folder below a home folder as people do: ~/src/web.
func tilde(dir string) string {
	for _, homes := range []string{"/home/", "/Users/"} {
		if rest, ok := strings.CutPrefix(dir, homes); ok {
			if _, below, ok := strings.Cut(rest, "/"); ok {
				return "~/" + below
			}
			return "~"
		}
	}
	return dir
}
