// Package compare is the Compare view of guios2: the attempts of a fan side
// by side, the judge's verdict, and Keep, which keeps one attempt and
// removes the others.
package compare

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const (
	readTimeout  = 30 * time.Second
	judgeTimeout = 3 * time.Minute
	minColumn    = 260
)

// Verbs calls daemon verbs on a connection of their own, as
// (*client.Client).LongVerb does.
type Verbs interface {
	LongVerb(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error)
}

// Options tell a View which fan it compares.
type Options struct {
	Verbs Verbs
	// Session is the attempt the person opened Compare from. It has the
	// focus first.
	Session string
	// OnGo opens the pane of an attempt. It returns false when no pane
	// shows that session.
	OnGo func(session string) bool
	// OnClose closes the view.
	OnClose func()
	// OnKept tells that Keep ended: text says what it did, and kept is the
	// session that stays. The view is done.
	OnKept func(text, kept string)
	// LastWords returns the last message or status summary spoken by the agent
	// in session, for the top of each attempt column.
	LastWords func(session string) string
	// MonoFont is the monospace font family used in diff lines.
	MonoFont string
}

type result struct {
	Group    string    `json:"group"`
	FanID    string    `json:"fan_id"`
	Repo     string    `json:"repo"`
	RepoRoot string    `json:"repo_root"`
	Base     string    `json:"base"`
	Prompt   string    `json:"prompt"`
	Rows     []attempt `json:"rows"`
	Verdict  *verdict  `json:"verdict"`
}

type verdict struct {
	Pick    string   `json:"pick"`
	Summary string   `json:"summary"`
	Reasons []string `json:"reasons"`
	By      string   `json:"by"`
	Judge   string   `json:"judge"`
	At      int64    `json:"at"`
}

type verifyState struct {
	Command string `json:"command"`
	State   string `json:"state"`
	Note    string `json:"note"`
}

type lastCmd struct {
	Cmdline string `json:"cmdline"`
	Exit    int    `json:"exit"`
}

type attempt struct {
	Session      string              `json:"session"`
	Branch       string              `json:"branch"`
	Agent        string              `json:"agent"`
	Harness      string              `json:"harness"`
	State        string              `json:"state"`
	Files        *int                `json:"files"`
	Added        *int                `json:"added"`
	Removed      *int                `json:"removed"`
	Gone         bool                `json:"gone"`
	Note         string              `json:"note"`
	Cost         string              `json:"cost"`
	Verify       *verifyState        `json:"verify"`
	LastCommand  *lastCmd            `json:"last_command"`
	LastWords    string              `json:"-"`
	FileList     []worktree.FileStat `json:"file_list"`
	Ignored      []string            `json:"ignored"`
	IgnoredCount int                 `json:"ignored_count"`
	IgnoredError string              `json:"ignored_error"`
	IgnoredHash  string              `json:"ignored_hash"`
}

// View is the Compare view. Make it with New and show it with View.
type View struct {
	o            Options
	c            *ui.Context
	gen          uint64
	armedGen     uint64
	verdictAt    int64
	focusOn      string
	keepSig      string
	judge        string
	confirm      bool
	loading      *ui.Signal[bool]
	err          *ui.Signal[string]
	res          *ui.Signal[*result]
	diffs        *ui.Signal[map[string]*review.Diff]
	selectedFile *ui.Signal[string]
	focus        *ui.Signal[int]
	armed        *ui.Signal[string]
	askJudge     *ui.Signal[bool]
	busy         *ui.Signal[string]
	note         *ui.Signal[string]
}

// New returns a View of the fan of o.Session.
func New(o Options) *View {
	if o.OnGo == nil {
		o.OnGo = func(string) bool { return false }
	}
	if o.OnClose == nil {
		o.OnClose = func() {}
	}
	if o.OnKept == nil {
		o.OnKept = func(string, string) {}
	}
	return &View{
		o:            o,
		focusOn:      o.Session,
		loading:      ui.NewSignal(false),
		err:          ui.NewSignal(""),
		res:          ui.NewSignal[*result](nil),
		diffs:        ui.NewSignalFunc(map[string]*review.Diff{}, func(a, b map[string]*review.Diff) bool { return false }),
		selectedFile: ui.NewSignal(""),
		focus:        ui.NewSignal(0),
		armed:        ui.NewSignal(""),
		askJudge:     ui.NewSignal(false),
		busy:         ui.NewSignal(""),
		note:         ui.NewSignal(""),
	}
}

func letter(i int) string { return string(rune('A' + i%26)) }

func flat(s string) string { return strings.Join(strings.Fields(s), " ") }

func (v *View) fetch() {
	v.gen++
	v.loading.Set(true)
	gen, sess, verbs, c := v.gen, v.o.Session, v.o.Verbs, v.c
	lastWordsFn := v.o.LastWords
	go func() {
		raw, err := verbs.LongVerb("compare-fan", map[string]any{"session": sess, "detail": true}, readTimeout)
		var res result
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		diffs := map[string]*review.Diff{}
		if err == nil && len(res.Rows) > 0 {
			var mu sync.Mutex
			var wg sync.WaitGroup
			for i := range res.Rows {
				if lastWordsFn != nil {
					res.Rows[i].LastWords = lastWordsFn(res.Rows[i].Session)
				}
				if res.Rows[i].Gone {
					continue
				}
				wg.Add(1)
				go func(rowSess string) {
					defer wg.Done()
					params := map[string]any{"session": rowSess, "context": 3}
					if res.Base != "" {
						params["base"] = res.Base
					}
					dRaw, dErr := verbs.LongVerb("review-diff", params, readTimeout)
					if dErr != nil || len(dRaw) == 0 {
						return
					}
					var d review.Diff
					if json.Unmarshal(dRaw, &d) == nil && len(d.Files) > 0 {
						mu.Lock()
						diffs[rowSess] = &d
						mu.Unlock()
					}
				}(res.Rows[i].Session)
			}
			wg.Wait()
		}
		c.Post(func() { v.apply(gen, &res, diffs, err) })
	}()
}

func (v *View) apply(gen uint64, res *result, diffs map[string]*review.Diff, err error) {
	if gen != v.gen {
		return
	}
	v.loading.Set(false)
	if err != nil {
		v.err.Set("tuios cannot compare the attempts now: " + flat(err.Error()))
		v.confirm = false
		return
	}
	v.err.Set("")
	v.diffs.Set(diffs)
	v.res.Set(res)
	f := min(v.focus.Peek(), max(len(res.Rows)-1, 0))
	if v.focusOn != "" {
		for i, r := range res.Rows {
			if r.Session == v.focusOn {
				f = i
			}
		}
		v.focusOn = ""
	}
	if vd := res.Verdict; vd != nil && vd.At != v.verdictAt {
		v.verdictAt = vd.At
		v.note.Set("")
		for i, r := range res.Rows {
			if r.Session == vd.Pick && v.armed.Peek() == "" {
				f = i
			}
		}
	}
	v.focus.Set(f)
	if !v.confirm {
		return
	}
	v.confirm = false
	v.armedGen = v.gen
	if r, ok := v.focused(); !ok || r.Session != v.armed.Peek() || ignoredFailed(res.Rows, f) != "" {
		return
	}
	if sig := keepSig(res.Rows, f); sig != v.keepSig {
		v.note.Set("The attempts changed after the last read. Check them, then press Keep again.")
		v.keepSig = sig
		return
	}
	v.keepNow()
}

func (v *View) focused() (attempt, bool) {
	r, f := v.res.Peek(), v.focus.Peek()
	if r == nil || f >= len(r.Rows) {
		return attempt{}, false
	}
	return r.Rows[f], true
}

func keepSig(rows []attempt, keep int) string {
	var b strings.Builder
	for i, r := range rows {
		if i != keep {
			b.WriteString(r.Session + "\x00" + r.IgnoredHash + "\x00")
		}
	}
	return b.String()
}

func ignoredFailed(rows []attempt, keep int) string {
	var parts []string
	for i, r := range rows {
		if i != keep && r.IgnoredError != "" {
			parts = append(parts, letter(i)+": "+flat(r.IgnoredError))
		}
	}
	return strings.Join(parts, " · ")
}

func keepable(r attempt) bool {
	if r.Gone || r.State == "working" {
		return false
	}
	return len(r.FileList) > 0 || r.Files != nil && *r.Files > 0
}

func verbErr(err error) string {
	if verr, ok := errors.AsType[*session.VerbCallError](err); ok && verr.Code == session.ErrVerbUnknownVerb {
		return "This daemon is older than guios. Restart it, then try again."
	}
	return flat(err.Error())
}

func (v *View) runJudge() {
	r := v.res.Peek()
	if v.busy.Peek() != "" || r == nil {
		return
	}
	v.armed.Set("")
	if len(r.Rows) < 2 {
		v.note.Set("One attempt is left. There is nothing to judge.")
		return
	}
	v.busy.Set("judge")
	v.note.Set("")
	gen, sess, verbs, c := v.gen, v.o.Session, v.o.Verbs, v.c
	go func() {
		raw, err := verbs.LongVerb("judge-fan", map[string]any{"session": sess}, judgeTimeout)
		var res struct {
			JudgeSession string `json:"judge_session"`
			Ready        bool   `json:"ready"`
			Reason       string `json:"reason"`
		}
		if err == nil {
			_ = json.Unmarshal(raw, &res)
		}
		c.Post(func() {
			if v.gen < gen {
				return
			}
			v.busy.Set("")
			switch {
			case err != nil:
				v.note.Set("The judge did not start: " + verbErr(err))
				return
			case !res.Ready && res.Reason != "":
				v.judge = res.JudgeSession
				v.note.Set("The judge in " + res.JudgeSession + " is not ready: " + flat(res.Reason))
			default:
				v.judge = res.JudgeSession
				v.note.Set("A judge reads the attempts in " + res.JudgeSession + ". Its verdict shows here when it reports.")
			}
			v.fetch()
		})
	}()
}

func (v *View) keep(confirmed bool) {
	if v.busy.Peek() != "" {
		return
	}
	r, ok := v.focused()
	if !ok {
		return
	}
	f := v.focus.Peek()
	if !keepable(r) {
		v.armed.Set("")
		v.note.Set(letter(f) + " has nothing to keep yet. Keep works when the attempt stops with changes.")
		return
	}
	if v.armed.Peek() != r.Session {
		v.armed.Set(r.Session)
		v.confirm = false
		v.note.Set("")
		v.askJudge.Set(false)
		v.fetch()
		v.armedGen = v.gen
		return
	}
	if !confirmed || v.loading.Peek() || v.confirm || v.armedGen != v.gen {
		return
	}
	if ignoredFailed(v.res.Peek().Rows, f) != "" {
		v.fetch()
		v.armedGen = v.gen
		return
	}
	v.keepSig, v.confirm = keepSig(v.res.Peek().Rows, f), true
	v.note.Set("")
	v.fetch()
}

func (v *View) keepNow() {
	r, ok := v.focused()
	if !ok {
		return
	}
	res, f := v.res.Peek(), v.focus.Peek()
	var siblings []string
	ignored := map[string]string{}
	for i, x := range res.Rows {
		if i != f {
			siblings = append(siblings, x.Session)
			ignored[x.Session] = x.IgnoredHash
		}
	}
	v.armed.Set("")
	v.busy.Set("keep")
	v.note.Set("")
	kept, l := r.Session, letter(f)
	params := map[string]any{"session": kept, "stash": true, "group": res.Group, "repo_root": res.RepoRoot, "fan_id": res.FanID,
		"siblings": siblings, "ignored": ignored}
	verbs, c := v.o.Verbs, v.c
	go func() {
		raw, err := verbs.LongVerb("keep-fan", params, readTimeout)
		var out struct {
			Removed []struct {
				Removed bool `json:"removed"`
			} `json:"removed"`
			Left int `json:"left"`
		}
		if err == nil {
			_ = json.Unmarshal(raw, &out)
		}
		c.Post(func() {
			v.busy.Set("")
			if err != nil {
				v.note.Set("The attempt was not kept: " + verbErr(err))
				return
			}
			n := len(out.Removed) - out.Left
			text := "Kept " + l + ", " + kept + ". Removed " + strconv.Itoa(n) + " other attempts. Their branches stay."
			if n == 1 {
				text = "Kept " + l + ", " + kept + ". Removed 1 other attempt. Its branch stays."
			}
			if out.Left > 0 {
				text += " " + strconv.Itoa(out.Left) + " could not be removed. Run tuios worktree ls to see them."
			}
			v.o.OnKept(text, kept)
		})
	}()
}

func (v *View) goTo() {
	r, ok := v.focused()
	if !ok {
		return
	}
	if !v.o.OnGo(r.Session) {
		v.note.Set("The pane of " + r.Session + " is not in the list.")
	}
}

func (v *View) step(d int) {
	r := v.res.Peek()
	if r == nil || len(r.Rows) == 0 {
		return
	}
	if f := min(max(v.focus.Peek()+d, 0), len(r.Rows)-1); f != v.focus.Peek() {
		v.focus.Set(f)
		v.armed.Set("")
		v.askJudge.Set(false)
	}
}

func (v *View) pickIndex(idx int) bool {
	r := v.res.Peek()
	if r == nil || idx < 0 || idx >= len(r.Rows) {
		return false
	}
	if v.focus.Peek() != idx {
		v.focus.Set(idx)
		v.armed.Set("")
		v.askJudge.Set(false)
	}
	return true
}

func (v *View) key(k ui.KeyEvent) bool {
	cmdKey := k.Mods&(ui.Ctrl|ui.Super) != 0 && k.Mods&ui.Alt != 0
	if k.Mods == 0 && k.Key >= ui.KeyA && k.Key <= ui.KeyZ {
		if v.pickIndex(int(k.Key - ui.KeyA)) {
			return true
		}
	}
	if k.Mods == 0 && k.Key >= ui.Key1 && k.Key <= ui.Key9 {
		if v.pickIndex(int(k.Key - ui.Key1)) {
			return true
		}
	}
	switch {
	case k.Mods == 0 && (k.Key == ui.KeyLeft || k.Key == ui.KeyUp):
		v.step(-1)
	case k.Mods == 0 && (k.Key == ui.KeyRight || k.Key == ui.KeyDown || k.Key == ui.KeyTab):
		v.step(1)
	case k.Mods == ui.Shift && k.Key == ui.KeyTab:
		v.step(-1)
	case k.Mods == 0 && k.Key == ui.KeyHome:
		v.step(-1 << 20)
	case k.Mods == 0 && k.Key == ui.KeyEnd:
		v.step(1 << 20)
	case cmdKey && k.Key == ui.KeyJ:
		if v.busy.Peek() == "" && v.res.Peek() != nil {
			v.armed.Set("")
			v.askJudge.Set(true)
		}
	case cmdKey && k.Key == ui.KeyK:
		v.keep(false)
	case k.Mods == 0 && k.Key == ui.KeyEnter && v.askJudge.Peek():
		v.askJudge.Set(false)
		v.runJudge()
	case k.Mods == 0 && k.Key == ui.KeyEnter && v.armed.Peek() != "":
		v.keep(true)
	case k.Mods == 0 && k.Key == ui.KeyEnter:
		v.goTo()
	case k.Mods == 0 && k.Key == ui.KeyEscape && (v.armed.Peek() != "" || v.askJudge.Peek()):
		v.armed.Set("")
		v.askJudge.Set(false)
	case k.Mods == 0 && k.Key == ui.KeyEscape:
		v.o.OnClose()
	default:
		return false
	}
	return true
}

// View shows the attempts. It fills its parent and takes the keys.
func (v *View) View() ui.Element {
	v.c = ui.Current()
	col := ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(20), s.Gap(12))
	col.Label("Compare attempts").Focusable().AutoFocus().OnKey(v.key).Children(func() {
		v.header()
		ui.DynamicOn(func() string {
			switch {
			case v.res.Get() == nil && v.err.Get() != "":
				return "err"
			case v.res.Get() == nil:
				return "wait"
			}
			return "list"
		}, func(st string) {
			switch st {
			case "err":
				ui.Text(v.err.Peek()).Style(s.FontSize(13), s.TextColor(theme.Err), s.MaxLines(3))
				ui.Box().Style(s.Grow(1))
			case "wait":
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner() })
			default:
				v.verdict()
				ui.Dynamic(func() {
					res := v.res.Get()
					diffs := v.diffs.Get()
					if res == nil {
						return
					}
					v.attemptHeaderStrip(res, diffs)
					v.syncedDiffs(res, diffs)
				})
			}
		})
		v.foot()
	})
	v.fetch()
	return col
}

func (v *View) header() {
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.Width(s.Fill)).Children(func() {
		ui.Text("Compare attempts").Style(s.FontSize(16), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Text(func() string {
			r := v.res.Get()
			switch {
			case r == nil:
				return ""
			case r.Base != "":
				return r.Group + " from " + r.Base
			}
			return r.Group
		}).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.MinWidth(0))
		ui.Box().Style(s.Grow(1))
		ui.Show(v.loading.Get, func() { ui.Spinner() })
		b := ui.Row().Style(s.Width(26), s.Height(26), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
			s.Hover(s.Background(s.Palette.Surface)))
		b.Label("Back").Tooltip("Back (Esc)").Focusable().Role(ui.RoleButton).KeepFocus().OnClick(v.o.OnClose).Children(func() {
			ui.Text("✕").Style(s.FontSize(13), s.TextColor(theme.Text3))
		})
	})
	ui.Show(func() bool { r := v.res.Get(); return r != nil && r.Prompt != "" }, func() {
		ui.Text(func() string {
			if r := v.res.Get(); r != nil {
				return flat(r.Prompt)
			}
			return ""
		}).Style(s.FontSize(13), s.TextColor(theme.Text3), s.MaxLines(2), s.NoShrink(true))
	})
}

func (v *View) verdict() {
	ui.DynamicOn(func() *verdict {
		if r := v.res.Get(); r != nil {
			return r.Verdict
		}
		return nil
	}, func(vd *verdict) {
		if vd == nil {
			return
		}
		pick := vd.Pick
		for i, r := range v.res.Peek().Rows {
			if r.Session == vd.Pick {
				pick = letter(i) + ", " + r.Branch
			}
		}
		ui.Column().Style(s.NoShrink(true), s.Gap(4), s.Padding(12), s.Radius(10), s.Background(func() s.Color { return theme.Accent().Alpha(0.1) }),
			s.BorderWidth(1), s.BorderColor(func() s.Color { return theme.Accent().Alpha(0.35) })).Children(func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text("The judge picks "+pick).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true))
				if by := strings.TrimSpace(vd.Judge + " " + vd.By); by != "" {
					ui.Text(by).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.MinWidth(0))
				}
			})
			if vd.Summary != "" {
				ui.Text(vd.Summary).Style(s.FontSize(13), s.TextColor(theme.Text3), s.MaxLines(3))
			}
			for _, r := range vd.Reasons {
				ui.Text("· "+flat(r)).Style(s.FontSize(12), s.TextColor(theme.Text3), s.MaxLines(2))
			}
		})
	})
}

func (v *View) columns(width ui.Reader[ui.Size]) {
	n := func() int {
		if r := v.res.Get(); r != nil {
			return len(r.Rows)
		}
		return 0
	}
	colW := func() float32 {
		k := max(n(), 1)
		w := (width.Get().Width - 40 - float32(k-1)*12 - 4) / float32(k)
		return max(w, minColumn)
	}
	sc := ui.ScrollView().Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill), s.Overflow(s.ScrollX))
	sc.Children(func() {
		ui.Row().Style(s.Gap(12), s.Padding(2), s.Height(s.Fill)).Children(func() {
			ui.For(func() []attempt {
				if r := v.res.Get(); r != nil {
					return r.Rows
				}
				return nil
			}, func(a attempt) string { return a.Session }, func(a attempt) {
				v.card(a, func() int { return v.index(a.Session) }, colW)
			})
		})
	})
}

func (v *View) index(sess string) int {
	if r := v.res.Get(); r != nil {
		return max(slices.IndexFunc(r.Rows, func(a attempt) bool { return a.Session == sess }), 0)
	}
	return 0
}

func stateOf(r attempt) (string, func() s.Color) {
	switch {
	case r.Gone:
		return "Gone", theme.Text3
	case r.State == "working":
		return "Working", theme.Accent
	case r.State == "needs_input":
		return "Needs you", theme.Need
	case r.State == "errored":
		return "Failed", theme.Err
	case r.State == "done":
		return "Done", theme.Ok
	}
	return "Idle", theme.Text3
}

func chip(text string, col func() s.Color) {
	ui.Row().Style(s.Height(20), s.Padding(0, 7), s.Radius(5), s.Align(s.Center), s.NoShrink(true),
		s.Background(func() s.Color { return col().Alpha(0.15) })).Children(func() {
		ui.Text(text).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(col), s.SingleLine(true))
	})
}

func plus(n int) string  { return "+" + strconv.Itoa(n) }
func minus(n int) string { return "−" + strconv.Itoa(n) }

func (v *View) card(r attempt, i func() int, w func() float32) {
	on := func() bool { return v.focus.Get() == i() }
	picked := func() bool {
		res := v.res.Get()
		return res != nil && res.Verdict != nil && res.Verdict.Pick == r.Session
	}
	col := ui.Column().Style(s.Width(w), s.NoShrink(true), s.Height(s.Fill), s.Gap(8), s.Padding(12), s.Radius(10), s.Background(theme.Fill),
		s.Cursor(s.CursorPointer), s.BorderWidth(func() float32 {
			if on() {
				return 2
			}
			return 1
		}), s.BorderColor(func() s.Color {
			if on() {
				return theme.Accent()
			}
			return theme.Line()
		}))
	col.Label(func() string { return "Attempt " + letter(i()) + ", " + r.Branch }).KeepFocus().OnClick(func() {
		if v.focus.Peek() != i() {
			v.armed.Set("")
		}
		v.focus.Set(i())
	}).OnPointer(func(e ui.PointerEvent) {
		if e.Kind == ui.PointerPress && e.Clicks == 2 {
			v.goTo()
		}
	}).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(20), s.Height(20), s.Radius(5), s.NoShrink(true), s.Align(s.Center), s.Justify(s.Center),
				s.Background(func() s.Color { return theme.Accent().Alpha(0.18) })).Children(func() {
				ui.Text(func() string { return letter(i()) }).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Accent))
			})
			ui.Text(r.Branch).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.MinWidth(0))
			ui.Box().Style(s.Grow(1))
			ui.Show(picked, func() { chip("Judge's pick", theme.Accent) })
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(cmp.Or(r.Agent, r.Harness)).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.MinWidth(0))
			ui.Box().Style(s.Grow(1))
			word, c := stateOf(r)
			chip(word, c)
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if r.Files != nil {
				files := strconv.Itoa(*r.Files) + " files"
				if *r.Files == 1 {
					files = "1 file"
				}
				ui.Text(files).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true))
			}
			if r.Added != nil {
				ui.Text(plus(*r.Added)).Style(s.FontSize(12), s.TextColor(theme.Ok), s.SingleLine(true))
			}
			if r.Removed != nil {
				ui.Text(minus(*r.Removed)).Style(s.FontSize(12), s.TextColor(theme.Err), s.SingleLine(true))
			}
			ui.Box().Style(s.Grow(1))
			if vf := r.Verify; vf != nil && vf.State != "" {
				c := theme.Text3
				switch vf.State {
				case "pass", "passed":
					c = theme.Ok
				case "fail", "failed":
					c = theme.Err
				}
				ui.Text("Verify: "+vf.State).Style(s.FontSize(12), s.FontWeight(s.Medium), s.TextColor(c), s.SingleLine(true)).Tooltip(vf.Command)
			}
		})
		if r.Note != "" {
			ui.Text(flat(r.Note)).Style(s.FontSize(12), s.TextColor(theme.Text3), s.MaxLines(3))
		}
		ui.Box().Style(s.Height(1), s.Width(s.Fill), s.NoShrink(true), s.Background(theme.Line))
		if len(r.FileList) == 0 {
			ui.Text("No changes yet.").Style(s.FontSize(12), s.TextColor(theme.Text4))
			return
		}
		ui.List(r.FileList, func(f worktree.FileStat) string { return f.Path }, func(f worktree.FileStat, _ ui.ListRow) {
			ui.Row().Style(s.Height(22), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text(f.Path).Style(s.FontSize(12), s.TextColor(theme.Text), s.SingleLine(true), s.Grow(1), s.MinWidth(0)).Tooltip(f.Path)
				ui.Text(plus(f.Added)).Style(s.FontSize(12), s.TextColor(theme.Ok), s.SingleLine(true), s.NoShrink(true))
				ui.Text(minus(f.Removed)).Style(s.FontSize(12), s.TextColor(theme.Err), s.SingleLine(true), s.NoShrink(true))
			})
		}).RowHeight(22).Label("Changed files").Style(s.Grow(1), s.MinHeight(0), s.Width(s.Fill))
	})
}

func (v *View) warn() (string, func() s.Color) {
	r, ok := v.focused()
	res, f := v.res.Get(), v.focus.Get()
	switch {
	case v.askJudge.Get():
		return "Start a judge that reads the attempts? Press Enter to start it. Press Esc to cancel.", theme.AccentText
	case v.note.Get() != "":
		return v.note.Get(), theme.Text3
	case v.armed.Get() != "" && ok && res != nil && r.Session != "":
		var others []string
		ignored := 0
		for i, x := range res.Rows {
			if i != f {
				others = append(others, letter(i))
				ignored += x.IgnoredCount
			}
		}
		w := "Press Enter to keep " + letter(f) + ". This removes " + strings.Join(others, ", ") +
			". Git stashes their changes and keeps their branches."
		switch {
		case ignored == 1:
			w += " This deletes 1 file that Git ignores."
		case ignored > 1:
			w += " This deletes " + strconv.Itoa(ignored) + " files that Git ignores."
		}
		w += " Press Esc to cancel."
		if fl := ignoredFailed(res.Rows, f); fl != "" {
			w = "tuios cannot list the ignored files of " + fl + ". Press Keep to read them again."
		}
		return w, theme.Text2
	case v.err.Get() != "" && res != nil:
		return v.err.Get(), theme.Err
	}
	return "", theme.Text3
}

func hint(keys, what string) {
	ui.Row().Style(s.Gap(5), s.Align(s.Center), s.NoShrink(true)).Children(func() {
		ui.Text(keys).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.Text3), s.Padding(1, 5), s.Radius(4), s.Background(theme.Fill2))
		ui.Text(what).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true))
	})
}

func button(label func() string, tip string, kind string, disabled func() bool, fn func()) {
	b := ui.Row().Style(s.Height(30), s.Padding(0, 12), s.Gap(6), s.Radius(7), s.Align(s.Center), s.NoShrink(true), s.Cursor(s.CursorPointer),
		s.Background(func() s.Color {
			switch {
			case disabled():
				return theme.Fill()
			case kind == "danger":
				return theme.Err().Alpha(0.14)
			case kind == "primary":
				return theme.Accent()
			}
			return theme.Fill2()
		}))
	b.Label(label).Tooltip(tip).Focusable().Role(ui.RoleButton).KeepFocus().OnClick(func() {
		if !disabled() {
			fn()
		}
	}).Children(func() {
		ui.Text(label).Style(s.FontSize(13), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
			switch {
			case disabled():
				return theme.Text4()
			case kind == "danger":
				return theme.Err()
			case kind == "primary":
				return theme.Base()
			}
			return theme.Text()
		}))
	})
}

func (v *View) foot() {
	ui.Show(func() bool { w, _ := v.warn(); return w != "" }, func() {
		ui.Text(func() string { w, _ := v.warn(); return w }).Style(s.FontSize(12), s.MaxLines(3), s.NoShrink(true),
			s.TextColor(func() s.Color { _, c := v.warn(); return c() }))
	})
	win := ui.Current().Size()
	ui.Row().Style(s.Gap(12), s.Align(s.Center), s.NoShrink(true), s.Width(s.Fill), s.Overflow(s.ScrollX)).Children(func() {
		ui.Row().Style(s.Gap(12), s.Align(s.Center), s.Grow(1), s.MinWidth(0), s.Overflow(s.Clip)).Hidden(func() bool { return win.Get().Width < 1060 }).Children(func() {
			hint("A / B", "pick")
			hint("← →", "step")
			ui.Dynamic(func() {
				switch {
				case v.askJudge.Get():
					hint("↵", "start judge")
					hint("Esc", "cancel")
				case v.armed.Get() != "":
					hint("↵", "keep attempt")
					hint("Esc", "cancel")
				default:
					hint("↵", "open pane")
					hint("Esc", "back")
				}
			})
		})
		none := func() bool { return false }
		button(func() string { return "Read again" }, "", "", none, func() {
			v.armed.Set("")
			v.askJudge.Set(false)
			v.fetch()
		})
		button(func() string {
			if v.busy.Get() == "judge" {
				return "Judge…"
			}
			return "Judge"
		}, "Start a judge that reads the attempts", "", none, v.runJudge)
		ui.Show(func() bool { _, ok := v.focused(); v.res.Get(); v.focus.Get(); return ok }, func() {
			button(func() string {
				r, _ := v.focused()
				l := letter(v.focus.Get())
				switch {
				case v.busy.Get() == "keep":
					return "Keep " + l + "…"
				case v.armed.Get() == r.Session:
					return "Keep " + l + " now"
				}
				return "Keep " + l
			}, "Keep this attempt and remove the others", "danger", func() bool { r, _ := v.focused(); v.res.Get(); v.focus.Get(); return !keepable(r) },
				func() {
					r, _ := v.focused()
					v.keep(v.armed.Peek() == r.Session)
				})
		})
		button(func() string { return "Open pane" }, "", "primary", none, v.goTo)
	})
}
