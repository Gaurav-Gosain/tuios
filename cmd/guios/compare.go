package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const ckCompareTimeout = 30 * time.Second

const ckJudgeTimeout = 3 * time.Minute

type ckCompare struct {
	open       bool
	session    string
	gen        uint64
	loading    bool
	err        string
	res        *ckCompareResult
	focus      int
	focusOn    string
	armed      string
	armedGen   uint64
	askJudge   bool
	confirm    bool
	keepSig    string
	busy, note string
	verdictAt  int64
	judge      string
}

type ckCompareResult struct {
	Group    string         `json:"group"`
	FanID    string         `json:"fan_id"`
	Repo     string         `json:"repo"`
	RepoRoot string         `json:"repo_root"`
	Base     string         `json:"base"`
	Prompt   string         `json:"prompt"`
	Rows     []ckFanAttempt `json:"rows"`
	Verdict  *struct {
		Pick    string   `json:"pick"`
		Summary string   `json:"summary"`
		Reasons []string `json:"reasons"`
		By      string   `json:"by"`
		Judge   string   `json:"judge"`
		At      int64    `json:"at"`
	} `json:"verdict"`
}

type ckFanAttempt struct {
	Session string `json:"session"`
	Branch  string `json:"branch"`
	Agent   string `json:"agent"`
	Harness string `json:"harness"`
	State   string `json:"state"`
	Files   *int   `json:"files"`
	Added   *int   `json:"added"`
	Removed *int   `json:"removed"`
	Gone    bool   `json:"gone"`
	Note    string `json:"note"`
	Cost    string `json:"cost"`
	Verify  *struct {
		Command string `json:"command"`
		State   string `json:"state"`
	} `json:"verify"`
	FileList     []worktree.FileStat `json:"file_list"`
	Ignored      []string            `json:"ignored"`
	IgnoredCount int                 `json:"ignored_count"`
	IgnoredError string              `json:"ignored_error"`
	IgnoredHash  string              `json:"ignored_hash"`
}

func ckLetter(i int) string { return string(rune('A' + i%26)) }

func ckFanLetters(agents []client.Agent) map[string]string {
	groups := map[string][]string{}
	for _, ag := range agents {
		if ckFanOf(ag) && !slices.Contains(groups[ag.Group], ag.Session) {
			groups[ag.Group] = append(groups[ag.Group], ag.Session)
		}
	}
	var out map[string]string
	for _, ss := range groups {
		if len(ss) < 2 {
			continue
		}
		slices.SortFunc(ss, ckFanOrder)
		if out == nil {
			out = map[string]string{}
		}
		for i, s := range ss {
			out[s] = ckLetter(i)
		}
	}
	return out
}

func ckFanOrder(a, b string) int {
	num := func(s string) (string, int) {
		if i := strings.LastIndexByte(s, '-'); i > 0 {
			if n, err := strconv.Atoi(s[i+1:]); err == nil && n > 1 {
				return s[:i], n
			}
		}
		return s, 1
	}
	sa, na := num(a)
	sb, nb := num(b)
	if sa != sb {
		return strings.Compare(a, b)
	}
	return na - nb
}

func (a *App) ckAttemptLetter(ag client.Agent) string {
	if !ckFanOf(ag) {
		return ""
	}
	return a.ck.letters[ag.Session]
}

func (a *App) ckAgentName(ag client.Agent) string {
	if a.ckAttemptLetter(ag) == "" {
		return ag.Name
	}
	if p, _ := ag.Meta["prompt"].(string); strings.TrimSpace(p) != "" {
		line, _, _ := strings.Cut(strings.TrimSpace(p), "\n")
		return line
	}
	g := ag.Group
	if i := strings.LastIndexByte(g, '/'); i >= 0 {
		g = g[i+1:]
	}
	if i := strings.LastIndex(g, "fan-"); i >= 0 && i+4 < len(g) {
		g = g[i+4:]
	}
	if g = strings.TrimSpace(strings.ReplaceAll(g, "-", " ")); g != "" {
		return g
	}
	return ag.Name
}

func ckFanOf(ag client.Agent) bool { return ag.Group != "" && ag.Host == "" && ag.Session != "" }

func (a *App) ckHasSiblings(ag client.Agent) bool {
	if !ckFanOf(ag) {
		return false
	}
	for _, x := range a.ck.agents {
		if x.Group == ag.Group && x.Host == "" && x.Session != ag.Session {
			return true
		}
	}
	return false
}

func (a *App) openCompare() {
	ag, ok := a.ckSelectedAgent()
	if !ok || !ckFanOf(ag) {
		a.toast(locales.CompareSelectAttempt())
		return
	}
	a.ck.cmp = &ckCompare{open: true, session: ag.Session, focusOn: ag.Session}
	a.compareFetch()
}

func (a *App) compareFetch() {
	cp := a.ck.cmp
	cl := a.cockpitClient()
	if cp == nil || cl == nil {
		return
	}
	cp.gen++
	cp.loading = true
	gen, sess := cp.gen, cp.session
	go func() {
		raw, err := cl.LongVerb("compare-fan", map[string]any{"session": sess, "detail": true}, ckCompareTimeout)
		var res ckCompareResult
		if err == nil {
			err = json.Unmarshal(raw, &res)
		}
		a.update(func() { a.applyCompare(gen, &res, err) })
	}()
}

func (a *App) applyCompare(gen uint64, res *ckCompareResult, err error) {
	cp := a.ck.cmp
	if cp == nil || gen != cp.gen {
		return
	}
	cp.loading = false
	if err != nil {
		cp.err = locales.CompareCannotRead(flat(err.Error()))
		cp.confirm = false
		return
	}
	cp.err, cp.res = "", res
	cp.focus = min(cp.focus, max(len(res.Rows)-1, 0))
	if cp.focusOn != "" {
		for i, r := range res.Rows {
			if r.Session == cp.focusOn {
				cp.focus = i
			}
		}
		cp.focusOn = ""
	}
	if v := res.Verdict; v != nil && v.At != cp.verdictAt {
		cp.verdictAt, cp.note = v.At, ""
		for i, r := range res.Rows {
			if r.Session == v.Pick && cp.armed == "" {
				cp.focus = i
			}
		}
	}
	if !cp.confirm {
		return
	}
	cp.confirm = false
	cp.armedGen = cp.gen
	if r, ok := cp.focused(); !ok || r.Session != cp.armed || ckIgnoredFailed(res.Rows, cp.focus) != "" {
		return
	}
	if sig := ckKeepSig(res.Rows, cp.focus); sig != cp.keepSig {
		cp.note = locales.CompareChanged()
		cp.keepSig = sig
		return
	}
	a.compareKeepNow()
}

func (a *App) compareEvent(sess string) {
	cp := a.ck.cmp
	if cp == nil || !cp.open || cp.loading || cp.busy != "" || cp.armed != "" || cp.res == nil {
		return
	}
	ours := sess == cp.judge
	for _, r := range cp.res.Rows {
		ours = ours || r.Session == sess
	}
	if ours {
		a.compareFetch()
	}
}

func (cp *ckCompare) focused() (ckFanAttempt, bool) {
	if cp.res == nil || cp.focus >= len(cp.res.Rows) {
		return ckFanAttempt{}, false
	}
	return cp.res.Rows[cp.focus], true
}

func ckKeepSig(rows []ckFanAttempt, keep int) string {
	var b strings.Builder
	for i, r := range rows {
		if i != keep {
			b.WriteString(r.Session)
			b.WriteString("\x00")
			b.WriteString(r.IgnoredHash)
			b.WriteString("\x00")
		}
	}
	return b.String()
}

func ckIgnoredFailed(rows []ckFanAttempt, keep int) string {
	var parts []string
	for i, r := range rows {
		if i != keep && r.IgnoredError != "" {
			parts = append(parts, ckLetter(i)+": "+flat(r.IgnoredError))
		}
	}
	return strings.Join(parts, " · ")
}

func (a *App) compareJudge() {
	cp := a.ck.cmp
	cl := a.cockpitClient()
	if cp == nil || cl == nil || cp.busy != "" || cp.res == nil {
		return
	}
	cp.armed = ""
	if len(cp.res.Rows) < 2 {
		cp.note = locales.CompareOneLeft()
		return
	}
	cp.busy, cp.note = "judge", ""
	gen, sess := cp.gen, cp.session
	go func() {
		raw, err := cl.LongVerb("judge-fan", map[string]any{"session": sess}, ckJudgeTimeout)
		var res struct {
			JudgeSession string `json:"judge_session"`
			Ready        bool   `json:"ready"`
			Reason       string `json:"reason"`
		}
		if err == nil {
			_ = json.Unmarshal(raw, &res)
		}
		a.update(func() {
			cp := a.ck.cmp
			if cp == nil || cp.gen < gen {
				return
			}
			cp.busy = ""
			switch {
			case err != nil:
				cp.note = locales.CompareJudgeFailed(compareErr(err))
				return
			case !res.Ready && res.Reason != "":
				cp.judge = res.JudgeSession
				cp.note = locales.CompareJudgeNotReady(res.JudgeSession, flat(res.Reason))
			default:
				cp.judge = res.JudgeSession
				cp.note = locales.CompareJudgeStarted(res.JudgeSession)
			}
			a.refreshCockpit()
			a.compareFetch()
		})
	}()
}

func compareErr(err error) string {
	if verr, ok := errors.AsType[*session.VerbCallError](err); ok && verr.Code == session.ErrVerbUnknownVerb {
		return locales.CompareOldDaemon()
	}
	return flat(err.Error())
}

func (a *App) compareKeep(confirmed bool) {
	cp := a.ck.cmp
	if cp == nil || cp.busy != "" {
		return
	}
	r, ok := cp.focused()
	if !ok {
		return
	}
	if !ckKeepable(r) {
		cp.armed, cp.note = "", locales.CompareNothingToKeep(ckLetter(cp.focus))
		return
	}
	if cp.armed != r.Session {
		cp.armed, cp.confirm, cp.note, cp.askJudge = r.Session, false, "", false
		a.compareFetch()
		cp.armedGen = cp.gen
		return
	}
	if !confirmed {
		return
	}
	if cp.loading || cp.confirm || cp.armedGen != cp.gen {
		return
	}
	if ckIgnoredFailed(cp.res.Rows, cp.focus) != "" {
		a.compareFetch()
		cp.armedGen = cp.gen
		return
	}
	cp.keepSig, cp.confirm, cp.note = ckKeepSig(cp.res.Rows, cp.focus), true, ""
	a.compareFetch()
}

func (a *App) compareKeepNow() {
	cp := a.ck.cmp
	cl := a.cockpitClient()
	r, ok := cp.focused()
	if !ok || cl == nil {
		return
	}
	var siblings []string
	ignored := map[string]string{}
	for i, x := range cp.res.Rows {
		if i != cp.focus {
			siblings = append(siblings, x.Session)
			ignored[x.Session] = x.IgnoredHash
		}
	}
	cp.armed, cp.busy, cp.note = "", "keep", ""
	kept, letter := r.Session, ckLetter(cp.focus)
	params := map[string]any{"session": kept, "stash": true, "group": cp.res.Group, "repo_root": cp.res.RepoRoot, "fan_id": cp.res.FanID,
		"siblings": siblings, "ignored": ignored}
	go func() {
		raw, err := cl.LongVerb("keep-fan", params, ckCompareTimeout)
		var res struct {
			Removed []struct {
				Removed bool `json:"removed"`
			} `json:"removed"`
			Left int `json:"left"`
		}
		if err == nil {
			_ = json.Unmarshal(raw, &res)
		}
		a.update(func() {
			if cp := a.ck.cmp; cp != nil {
				cp.busy = ""
				if err != nil {
					cp.note = locales.CompareKeepFailed(compareErr(err))
					return
				}
				a.ck.cmp = nil
			}
			if err != nil {
				a.toast(locales.CompareKeepFailed(compareErr(err)))
				return
			}
			n := len(res.Removed) - res.Left
			text := locales.CompareKept(n, letter, kept)
			if res.Left > 0 {
				text += " " + locales.CompareKeptLeft(res.Left)
			}
			a.toast(text)
			for _, ag := range a.ck.agents {
				if ag.Host == "" && ag.Session == kept {
					a.ck.selectWhenSeen = ag.Key()
				}
			}
			a.refreshCockpit()
		})
	}()
}

func (a *App) compareGo() {
	cp := a.ck.cmp
	r, ok := cp.focused()
	if !ok {
		return
	}
	for _, ag := range a.ck.agents {
		if ag.Host == "" && ag.Session == r.Session {
			a.ck.cmp = nil
			a.goToAgent(ag)
			return
		}
	}
	cp.note = locales.CompareNoPane(r.Session)
}

func (a *App) compareView(c *ui.Context, pal *palette) {
	cp := a.ck.cmp
	if cp == nil || !a.ck.open {
		return
	}
	n := 0
	if cp.res != nil {
		n = len(cp.res.Rows)
	}
	ui.DialogBase(c.Key("compare"), &cp.open, func(backdrop, panel ui.Element) {
		dialogMotion(backdrop, panel, pal.overlay)
		ww, wh := c.Size()
		w := min(1180, ww-2*sp4)
		floating(panel.Width(w).Height(min(680, wh-2*sp4)).Padding(sp5).Gap(sp3).Radius(rSheet).Background(pal.popover), pal).Label(locales.CompareTitle())
		a.compareKeys(c, panel, cp, n)
		a.compareHeader(c, pal, cp)
		switch {
		case cp.res == nil && cp.err != "":
			ui.Text(c, cp.err).FontSize(fsBody).TextColor(pal.danger).MaxLines(3)
			ui.Spacer(c)
		case cp.res == nil:
			ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		default:
			a.compareVerdict(c, pal, cp)
			colW := (w - 2*sp5 - float32(max(n-1, 0))*sp3 - 4) / float32(max(n, 1))
			cols := func() {
				for i, r := range cp.res.Rows {
					a.compareAttempt(c, pal, cp, i, r, max(colW, 260))
				}
			}
			if colW >= 260 {
				ui.Row(c.Key("cols")).Grow(1).MinHeight(0).Gap(sp3).AlignItems(ui.Stretch).Padding(2).
					Focusable().FocusRing(false).AutoFocus().Label(locales.CompareTitle()).Children(cols)
			} else {
				ui.ScrollHorizontal(c.Key("cols")).Grow(1).MinHeight(0).Focusable().FocusRing(false).AutoFocus().Label(locales.CompareTitle()).Children(func() {
					ui.Row(c).Gap(sp3).AlignItems(ui.Stretch).Padding(2).Children(cols)
				})
			}
		}
		a.compareFoot(c, pal, cp)
	})
	if !cp.open && a.ck.cmp == cp {
		a.ck.cmp = nil
		a.ck.fleetFocus.Focus()
	}
}

func (a *App) compareKeys(c *ui.Context, panel ui.Element, cp *ckCompare, n int) {
	step := func(d int) {
		if f := min(max(cp.focus+d, 0), n-1); f != cp.focus && f >= 0 {
			cp.focus, cp.armed, cp.askJudge = f, "", false
		}
	}
	if _, ok := typedText(panel); ok {
		cp.armed, cp.askJudge = "", false
		a.toast(locales.CompareKeysHere())
		c.Invalidate()
		return
	}
	key := func(k ui.Key) bool { return panel.Shortcut(0, k) }
	if d, to, ok := listMove(panel); ok || key(ui.KeyLeft) || key(ui.KeyRight) {
		switch {
		case key(ui.KeyLeft):
			step(-1)
		case key(ui.KeyRight):
			step(1)
		case to < 0:
			step(-n)
		case to > 0:
			step(n)
		default:
			step(d)
		}
		c.Invalidate()
		return
	}
	switch {
	case chordHit(panel, chJudge):
		if cp.busy == "" && cp.res != nil {
			cp.armed, cp.askJudge = "", true
		}
	case chordHit(panel, chKeep):
		a.compareKeep(false)
	case key(ui.KeyEnter) && cp.askJudge:
		cp.askJudge = false
		a.compareJudge()
	case key(ui.KeyEnter) && cp.armed != "":
		a.compareKeep(true)
	case key(ui.KeyEnter):
		a.compareGo()
	default:
		return
	}
	c.Invalidate()
}

func ckKeepable(r ckFanAttempt) bool {
	if r.Gone || r.State == "working" {
		return false
	}
	return len(r.FileList) > 0 || r.Files != nil && *r.Files > 0
}

func (a *App) compareHeader(c *ui.Context, pal *palette, cp *ckCompare) {
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Text(c, locales.CompareTitle()).FontSize(fsTitle).FontWeight(wSemibold).TextColor(pal.text).SingleLine().Shrink(0)
		if r := cp.res; r != nil {
			what := r.Group
			if r.Base != "" {
				what = locales.CompareFromBase(r.Group, r.Base)
			}
			oneLine(c, what, fsSmall, 0).TextColor(pal.textFaint)
		}
		ui.Spacer(c)
		if cp.loading {
			ui.Spinner(c)
		}
		iconButton(c, "cmp-close", closeIcon, locales.CompareBack()+" (Esc)", pal, func() { cp.open = false })
	})
	if r := cp.res; r != nil && r.Prompt != "" {
		ui.Text(c, flat(r.Prompt)).FontSize(fsBody).TextColor(pal.textMuted).MaxLines(2).Shrink(0)
	}
}

func (a *App) compareVerdict(c *ui.Context, pal *palette, cp *ckCompare) {
	v := cp.res.Verdict
	if v == nil {
		return
	}
	pick := v.Pick
	for i, r := range cp.res.Rows {
		if r.Session == v.Pick {
			pick = ckLetter(i) + ", " + r.Branch
		}
	}
	ui.Column(c).Shrink(0).Gap(4).Padding(sp3).Radius(rCard).Background(pal.accent.Alpha(0.1)).InsetShadow(0, 0, 0, 1, pal.accent.Alpha(0.35)).Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ui.Text(c, locales.CompareVerdictPick(pick)).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text).SingleLine()
			if by := strings.TrimSpace(v.Judge + " " + v.By); by != "" {
				oneLine(c, by, fsSmall, 0).TextColor(pal.textFaint)
			}
		})
		if v.Summary != "" {
			ui.Text(c, v.Summary).FontSize(fsBody).TextColor(pal.textMuted).MaxLines(3)
		}
		for _, r := range v.Reasons {
			ui.Text(c, "· "+flat(r)).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2)
		}
	})
}

func (a *App) compareAttempt(c *ui.Context, pal *palette, cp *ckCompare, i int, r ckFanAttempt, w float32) {
	focused := i == cp.focus
	picked := cp.res.Verdict != nil && cp.res.Verdict.Pick == r.Session
	col := ui.Column(c.Key("att-" + r.Session)).Width(w).Shrink(0).Gap(sp2).Padding(sp3).Radius(rCard).Background(pal.card).Cursor(ui.CursorPointer)
	switch {
	case focused:
		col.InsetShadow(0, 0, 0, 2, pal.accent)
	default:
		col.InsetShadow(0, 0, 0, 1, pal.divider)
	}
	if col.Clicked() {
		if cp.focus != i {
			cp.armed = ""
		}
		cp.focus = i
		c.Invalidate()
	}
	if col.DoubleClicked() {
		a.compareGo()
	}
	col.Children(func() {
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Size(20, 20).Radius(rChip).Background(pal.accent.Alpha(0.18)).Center().Shrink(0).Children(func() {
				ui.Text(c, ckLetter(i)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.accent)
			})
			oneLine(c, r.Branch, fsBody, wSemibold).TextColor(pal.text)
			ui.Spacer(c)
			if picked {
				chip(c, pal, pal.accent.Alpha(0.15), pal.accent, func() {
					ui.Text(c, locales.CompareJudgePick()).FontSize(fsSmall).FontWeight(wMedium).SingleLine()
				}).Shrink(0)
			}
		})
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			ui.Icon(c, harnessIcon(r.Harness)).Size(12, 12).TextColor(pal.textFaint).Shrink(0)
			oneLine(c, cmp.Or(r.Agent, harnessName(r.Harness)), fsSmall, 0).TextColor(pal.textMuted)
			ui.Spacer(c)
			word, colr := compareState(pal, r)
			chip(c, pal, colr.Alpha(0.15), colr, func() {
				ui.Text(c, word).FontSize(fsSmall).FontWeight(wMedium).SingleLine()
			}).Shrink(0)
		})
		ui.Row(c).Gap(sp2).AlignItems(ui.Center).Children(func() {
			if r.Files != nil {
				ui.Text(c, locales.CompareFiles(*r.Files)).FontSize(fsSmall).TextColor(pal.textMuted).FontFeatures("tnum").SingleLine()
			}
			if r.Added != nil {
				ui.Text(c, fmt.Sprintf("+%d", *r.Added)).FontSize(fsSmall).TextColor(pal.done).FontFeatures("tnum").SingleLine()
			}
			if r.Removed != nil {
				ui.Text(c, fmt.Sprintf("−%d", *r.Removed)).FontSize(fsSmall).TextColor(pal.danger).FontFeatures("tnum").SingleLine()
			}
			ui.Spacer(c)
			if v := r.Verify; v != nil && v.State != "" {
				colr := pal.textMuted
				switch v.State {
				case "pass", "passed":
					colr = pal.done
				case "fail", "failed":
					colr = pal.danger
				}
				oneLine(c, locales.CompareVerify(v.State), fsSmall, wMedium).TextColor(colr).Tooltip(v.Command)
			}
		})
		if r.Note != "" {
			ui.Text(c, flat(r.Note)).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(3)
		}
		ui.Box(c).Height(1).Background(pal.divider)
		ui.Scroll(c.Key("files")).Grow(1).MinHeight(0).Children(func() {
			ui.Column(c).Gap(2).Children(func() {
				if len(r.FileList) == 0 {
					ui.Text(c, locales.CompareNoChanges()).FontSize(fsSmall).TextColor(pal.textFaint)
				}
				for _, f := range r.FileList {
					ui.Row(c).Gap(sp2).AlignItems(ui.Center).Height(22).Children(func() {
						pathLine(c, "p-"+f.Path, f.Path, fsSmall, pal.text)
						ui.Text(c, fmt.Sprintf("+%d", f.Added)).FontSize(fsSmall).TextColor(pal.done).FontFeatures("tnum").SingleLine().Shrink(0)
						ui.Text(c, fmt.Sprintf("−%d", f.Removed)).FontSize(fsSmall).TextColor(pal.danger).FontFeatures("tnum").SingleLine().Shrink(0)
					})
				}
			})
		})
	})
}

func compareState(pal *palette, r ckFanAttempt) (string, ui.Color) {
	switch {
	case r.Gone:
		return locales.CompareGone(), pal.textMuted
	case r.State == "working":
		return locales.StatusWorking(), pal.work
	case r.State == "needs_input":
		return locales.StatusNeedsYou(), pal.attention
	case r.State == "errored":
		return locales.StatusFailed(), pal.danger
	case r.State == "done":
		return locales.CompareDone(), pal.done
	}
	return locales.CockpitIdle(), pal.textMuted
}

func (a *App) compareFoot(c *ui.Context, pal *palette, cp *ckCompare) {
	r, ok := cp.focused()
	switch {
	case cp.askJudge:
		ui.Text(c, locales.CompareAskJudge()).FontSize(fsSmall).TextColor(pal.attention).MaxLines(2).Shrink(0)
	case cp.armed != "" && ok && cp.res != nil:
		var others []string
		ignored := 0
		for i, x := range cp.res.Rows {
			if i != cp.focus {
				others = append(others, ckLetter(i))
				ignored += x.IgnoredCount
			}
		}
		warn := locales.CompareKeepWarn(ckLetter(cp.focus), strings.Join(others, ", "))
		if ignored > 0 {
			warn += " " + locales.CompareKeepIgnored(ignored)
		}
		if f := ckIgnoredFailed(cp.res.Rows, cp.focus); f != "" {
			warn = locales.CompareIgnoredFailed(f)
		}
		ui.Text(c, warn).FontSize(fsSmall).TextColor(pal.attention).MaxLines(3).Shrink(0)
	case cp.note != "":
		ui.Text(c, cp.note).FontSize(fsSmall).TextColor(pal.textMuted).MaxLines(2).Shrink(0)
	case cp.err != "" && cp.res != nil:
		ui.Text(c, cp.err).FontSize(fsSmall).TextColor(pal.danger).MaxLines(2).Shrink(0)
	}
	ui.Row(c).Gap(sp3).AlignItems(ui.Center).Shrink(0).Children(func() {
		ui.Row(c).Gap(sp3).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
			keyHint(c, pal, "← →", locales.CompareHintPick())
			keyHint(c, pal, "↵", locales.CockpitHintOpen())
			keyHint(c, pal, "Esc", locales.CockpitHintBack())
		})
		if button(c, "cmp-read", locales.CompareReadAgain(), "", false, pal) {
			cp.armed, cp.askJudge = "", false
			a.compareFetch()
		}
		if button(c, "cmp-judge", busyLabel(cp.busy == "judge", locales.CompareJudge()), chordName(chJudge), false, pal) {
			a.compareJudge()
		}
		switch {
		case ok && !ckKeepable(r):
			label := locales.CompareKeep(ckLetter(cp.focus))
			b := ui.ButtonBase(c.Key("cmp-keep")).Height(hControl).Padding(0, sp3).Gap(6).Radius(rControl).AlignItems(ui.Center).Shrink(0).
				Label(label).Disabled(true).Tooltip(locales.CompareNothingToKeep(ckLetter(cp.focus)))
			face(b, pal, pal.control).TextColor(pal.textFaint)
			b.Children(func() {
				ui.Text(c, label).FontSize(fsBody).FontWeight(wMedium).SingleLine()
				ui.Text(c, chordName(chKeep)).FontSize(fsSmall).SingleLine()
			})
		case ok:
			label := locales.CompareKeep(ckLetter(cp.focus))
			if cp.armed == r.Session {
				label = locales.CompareKeepAgain(ckLetter(cp.focus))
			}
			if kindButton(c, "cmp-keep", busyLabel(cp.busy == "keep", label), chordName(chKeep), btnDanger, hControl, rControl, pal, false) {
				a.compareKeep(cp.armed == r.Session)
			}
		}
		if button(c, "cmp-open", locales.CockpitOpenPane(), "↵", true, pal) {
			a.compareGo()
		}
	})
}

func busyLabel(busy bool, label string) string {
	if busy {
		return label + "…"
	}
	return label
}
