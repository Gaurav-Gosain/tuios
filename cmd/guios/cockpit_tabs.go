package main

import (
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
	"tuios.dev/ui/markdown"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type ckTabs struct {
	changes map[string]*ckDiff
	cps     map[string]*ckCheckpoints
	mail    *ckMail
	board   *ckBoard
	arts    map[string]*ckArtifacts
}

type ckDiff struct {
	loading        bool
	err            string
	base           string
	root           string
	files          []ckFile
	notes          []ckNote
	note, noteText string
	noteAt         *diffLinePick
	scroll         smoothScroll
	stage          ckStage
	scope          string
	against        string
	fetched        string
	gen            int
}

type diffLinePick struct {
	side  string
	line  int
	quote string
}
type ckFile struct {
	Path      string        `json:"path"`
	OldPath   string        `json:"old_path"`
	Status    string        `json:"status"`
	Added     int           `json:"added"`
	Removed   int           `json:"removed"`
	Hunks     []review.Hunk `json:"hunks"`
	Truncated bool          `json:"truncated"`
	Skipped   bool          `json:"skipped"`
	Reason    string        `json:"skip_reason"`
	diff      *transcriptview.Diff
}

type ckNote struct {
	ID   string `json:"id"`
	Path string `json:"path"`
	Line int    `json:"line"`
	Side string `json:"side"`
	Text string `json:"text"`
	Done bool   `json:"resolved"`
}

func (f *ckFile) asDiff() *transcriptview.Diff {
	if f.diff != nil {
		return f.diff
	}
	d := &transcriptview.Diff{File: f.Path, Added: f.Added, Removed: f.Removed}
	for _, h := range f.Hunks {
		th := transcriptview.Hunk{OldStart: h.OldStart, NewStart: h.NewStart}
		for _, l := range h.Lines {
			op := " "
			switch l.Op {
			case "add", "+":
				op = "+"
			case "del", "delete", "-":
				op = "-"
			}
			th.Lines = append(th.Lines, transcriptview.DiffLine{Op: op, Text: l.Text})
		}
		d.Hunks = append(d.Hunks, th)
	}
	f.diff = d
	return d
}

func (a *App) ckTabOpened() {
	ag, ok := a.ckSelectedAgent()
	switch a.ck.tab {
	case tabChanges:
		if ok {
			a.fetchAgentChanges(ag)
		}
	case tabCheckpoints:
		if ok {
			a.fetchCheckpoints(ag)
		}
	case tabMail:
		a.fetchMail()
	case tabArtifacts:
		if ok {
			a.fetchArtifacts(ag)
		}
	}
}

func (a *App) ckMailChanged(*proto.DaemonEvent) {
	if a.ck.tab == tabMail || a.ck.view == viewMail {
		a.fetchMail()
	}
}

func (a *App) ckTasksChanged() {
	if a.ck.view == viewBoard {
		a.fetchBoard()
	}
}

func (d *ckDiff) query(ag client.Agent) map[string]any {
	params := map[string]any{"session": ag.Session, "window": ag.Window}
	if d.scope == scopeUncommitted {
		params["uncommitted"] = true
	}
	if d.against != "" {
		params["base"] = d.against
	}
	return params
}

func (a *App) fetchAgentChanges(ag client.Agent) {
	cl := a.cockpitClient()
	t := &a.ck.tabs
	if t.changes == nil {
		t.changes = map[string]*ckDiff{}
	}
	d := t.changes[ag.Key()]
	if d == nil {
		d = &ckDiff{}
		t.changes[ag.Key()] = d
	}
	if cl == nil || d.loading {
		return
	}
	d.loading = true
	d.fetched = d.scope
	d.gen++
	gen := d.gen
	params := d.query(ag)
	go func() {
		var out struct {
			Base     string   `json:"base"`
			Worktree string   `json:"worktree"`
			Files    []ckFile `json:"files"`
			Notes    []ckNote `json:"notes"`
		}
		err := cl.VerbInto("review-diff", params, false, &out)
		var index *review.Index
		if err == nil && ag.Host == "" {
			index, _ = review.ReadIndex(reviewDiffFiles(cl), ag.Session, ag.Window)
		}
		a.update(func() {
			if gen != d.gen {
				return
			}
			d.loading = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.err, d.base, d.root, d.files, d.notes = "", out.Base, out.Worktree, out.Files, out.Notes
			d.stage.setIndex(index)
		})
	}()
}

func (a *App) changesView(c *ui.Context, pal *palette, ag client.Agent) {
	d := a.ck.tabs.changes[ag.Key()]
	if d == nil {
		a.fetchAgentChanges(ag)
		d = a.ck.tabs.changes[ag.Key()]
	}
	if ag.Host == "" && d != nil {
		a.shipBar(c, pal, ag, d)
	}
	a.diffPage(c, pal, ag, d, true, func() {
		if sizedButton(c, "send-review", locales.CockpitSendNotes(), "", true, 26, 7, pal) {
			a.sendReview(ag)
		}
	})
}

func (a *App) diffPage(c *ui.Context, pal *palette, ag client.Agent, d *ckDiff, notes bool, actions func()) {
	switch {
	case d == nil || d.loading && len(d.files) == 0:
		ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		return
	case d.err != "":
		a.ckMessage(c, pal, locales.CockpitNoChanges(), d.err)
		return
	case len(d.files) == 0:
		a.ckMessage(c, pal, locales.CockpitNoChanges(), "")
		return
	}
	mono := a.termFamily()
	added, removed := a.diffColorsFor(pal)
	page := d.scroll.track(c, ui.Scroll(c.Key("diff"))).Grow(1).MinHeight(0).Padding(14, 24, 18, 24)
	a.diffClip, a.diffScrollY = page.Bounds(), d.scroll.Y
	defer func() { a.diffClip = ui.Rect{} }()
	page.Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			ui.Row(c).Wrap().Gap(10).AlignItems(ui.Center).Children(func() {
				ta, tr := 0, 0
				for _, f := range d.files {
					ta += f.Added
					tr += f.Removed
				}
				ui.Text(c, locales.CockpitFilesChanged(len(d.files))).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text)
				ui.Text(c, fmt.Sprint("+", ta)).Font(mono).FontSize(fsSmall).TextColor(added)
				ui.Text(c, fmt.Sprint("−", tr)).Font(mono).FontSize(fsSmall).TextColor(removed)
				if d.base != "" && (!notes || ag.Host != "") {
					ui.Text(c, locales.CockpitAgainst(d.base)).FontSize(fsSmall).TextColor(pal.textFaint)
				}
				ui.Spacer(c)
				if actions != nil {
					actions()
				}
			})
			for i := range d.files {
				f := &d.files[i]
				ui.Column(c.Key(f.Path)).Radius(rControl).Background(ckCodeBg(pal)).Clip().Children(func() {
					ui.Row(c).Gap(8).AlignItems(ui.Center).Padding(8, 12).Children(func() {
						fileIconImage(c, pal, f.Path, false, false)
						ui.Text(c, f.Path).Font(mono).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Grow(1)
						ui.Text(c, fmt.Sprint("+", f.Added)).Font(mono).FontSize(fsSmall).TextColor(added)
						ui.Text(c, fmt.Sprint("−", f.Removed)).Font(mono).FontSize(fsSmall).TextColor(removed)
					})
					if f.Skipped {
						why := review.File{SkipReason: f.Reason}
						ui.Text(c, locales.CockpitNotRead(why.WhySkipped())).FontSize(fsSmall).TextColor(pal.textMuted).Padding(4, 12, 10, 12)
					} else if f.Truncated && len(f.Hunks) == 0 {
						a.diffCut(c, pal, ag, d, f)
					} else {
						if notes && ag.Host == "" {
							path := f.Path
							a.diffLine = func(l diffLinePick) {
								d.note, d.noteText, d.noteAt = path, "", &l
							}
						}
						if notes && ag.Host == "" && d.stage.index != nil {
							fi := i
							a.diffHunk = func(c *ui.Context, hi int) { a.hunkBar(c, pal, ag, d, fi, hi) }
						}
						a.diffView(c, pal, f.asDiff(), true, mono)
						a.diffLine, a.diffHunk = nil, nil
					}
					if notes {
						a.fileNotes(c, pal, ag, d, f)
					}
				})
			}
		})
	})
}

func (a *App) diffCut(c *ui.Context, pal *palette, ag client.Agent, d *ckDiff, f *ckFile) {
	ui.Row(c).Gap(10).AlignItems(ui.Center).Padding(4, 12, 10, 12).Children(func() {
		ui.Text(c, locales.CockpitDiffCut(f.Added+f.Removed)).FontSize(fsSmall).TextColor(pal.textMuted).Grow(1).MinWidth(0)
		if d.root == "" || ag.Host != "" || f.Status == "D" {
			return
		}
		full := filepath.Join(d.root, filepath.FromSlash(f.Path))
		if sizedButton(c, "open", locales.ChangesOpenFile(), "", false, 24, 6, pal) {
			a.openPath(full)
		}
	})
}

func (a *App) fileNotes(c *ui.Context, pal *palette, ag client.Agent, d *ckDiff, f *ckFile) {
	ui.Column(c).Gap(6).Padding(4, 12, 10, 12).Children(func() {
		for _, n := range d.notes {
			if n.Path != f.Path {
				continue
			}
			ui.Row(c.Key("n"+n.ID)).Gap(8).AlignItems(ui.Center).Padding(6, 10).Radius(rRow).Background(pal.accent.Alpha(0.1)).Children(func() {
				ui.Text(c, locales.CockpitNoteOn(n.Line)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.accent).Shrink(0)
				t := ui.Text(c, n.Text).FontSize(fsBody).TextColor(pal.text).Grow(1).MinWidth(0)
				if n.Done {
					t.Strikethrough().TextColor(pal.textMuted)
				}
				if sizedButton(c, "rm", locales.CockpitRemove(), "", false, 22, 5, pal) {
					a.reviewNote(ag, map[string]any{"action": "remove", "id": n.ID})
				}
			})
		}
		if d.note == f.Path {
			at := d.noteAt
			if at != nil {
				ui.Text(c, locales.CockpitNoteOn(at.line)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.accent)
			}
			in := textField(c, "note", &d.noteText, locales.CockpitNotePlaceholder(), 0, pal).AutoFocus()
			if in.Submitted() && strings.TrimSpace(d.noteText) != "" {
				p := map[string]any{"action": "add", "path": f.Path, "text": d.noteText}
				switch {
				case at != nil:
					p["side"], p["line"], p["quote"] = at.side, at.line, at.quote
				case len(f.Hunks) > 0:
					p["hunk"] = f.Hunks[0].Header
				}
				a.reviewNote(ag, p)
				d.note, d.noteText, d.noteAt = "", "", nil
			} else if in.Shortcut(0, ui.KeyEscape) {
				d.note, d.noteAt = "", nil
			}
			return
		}
		r := ui.Row(c.Key("add")).Cursor(ui.CursorPointer)
		if r.Clicked() {
			c.Invalidate()
			d.note, d.noteText, d.noteAt = f.Path, "", nil
		}
		r.Children(func() {
			ui.Text(c, locales.CockpitAddNote()).FontSize(fsSmall).TextColor(pal.accent)
		})
	})
}

func (a *App) reviewNote(ag client.Agent, p map[string]any) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	p["session"], p["window"] = ag.Session, ag.Window
	go func() {
		_, err := cl.Verb("review-note", p, false)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.fetchAgentChanges(ag)
		})
	}()
}

func (a *App) sendReview(ag client.Agent) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	go func() {
		_, err := cl.Verb("send-review", map[string]any{"session": ag.Session, "window": ag.Window}, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.toast(locales.CockpitNotesSent(ag.Name))
			a.fetchAgentChanges(ag)
		})
	}()
}

type ckCheckpoints struct {
	loading bool
	err     string
	list    []ckCheckpoint
	chosen  int
	diff    *ckDiff
	confirm int
}

type ckCheckpoint struct {
	N     int    `json:"n"`
	Label string `json:"label"`
	State string `json:"state"`
	At    int64  `json:"at"`
	Turn  int    `json:"turn"`
}

func (a *App) fetchCheckpoints(ag client.Agent) {
	cl := a.cockpitClient()
	t := &a.ck.tabs
	if t.cps == nil {
		t.cps = map[string]*ckCheckpoints{}
	}
	cp := t.cps[ag.Key()]
	if cp == nil {
		cp = &ckCheckpoints{}
		t.cps[ag.Key()] = cp
	}
	if cl == nil || cp.loading {
		return
	}
	cp.loading = true
	go func() {
		var out struct {
			Checkpoints []ckCheckpoint `json:"checkpoints"`
		}
		err := cl.VerbInto("list-checkpoints", map[string]any{"session": ag.Session, "window": ag.Window}, false, &out)
		a.update(func() {
			cp.loading = false
			if err != nil {
				cp.err = err.Error()
				return
			}
			cp.err, cp.list = "", out.Checkpoints
			slices.Reverse(cp.list)
			if len(cp.list) > 0 && cp.chosen == 0 {
				a.chooseCheckpoint(ag, cp, cp.list[0].N)
			}
		})
	}()
}

func (a *App) chooseCheckpoint(ag client.Agent, cp *ckCheckpoints, n int) {
	cl := a.cockpitClient()
	cp.chosen, cp.confirm = n, 0
	d := &ckDiff{loading: true}
	cp.diff = d
	if cl == nil {
		return
	}
	go func() {
		var out struct {
			Base     string   `json:"base"`
			Worktree string   `json:"worktree"`
			Files    []ckFile `json:"files"`
		}
		err := cl.VerbInto("checkpoint-diff", map[string]any{"session": ag.Session, "window": ag.Window, "n": n}, false, &out)
		a.update(func() {
			d.loading = false
			if err != nil {
				d.err = err.Error()
				return
			}
			d.base, d.root, d.files = out.Base, out.Worktree, out.Files
		})
	}()
}

func (a *App) checkpointsView(c *ui.Context, pal *palette, ag client.Agent) {
	cp := a.ck.tabs.cps[ag.Key()]
	if cp == nil {
		a.fetchCheckpoints(ag)
		cp = a.ck.tabs.cps[ag.Key()]
	}
	switch {
	case cp == nil || cp.loading && len(cp.list) == 0:
		ui.Column(c).Grow(1).Center().Children(func() { ui.Spinner(c) })
		return
	case cp.err != "":
		a.ckMessage(c, pal, locales.CockpitNoCheckpoints(), cp.err)
		return
	case len(cp.list) == 0:
		a.ckMessage(c, pal, locales.CockpitNoCheckpoints(), locales.CockpitNoCheckpointsDetail())
		return
	}
	ui.Row(c).Grow(1).MinHeight(0).AlignItems(ui.Stretch).Children(func() {
		ui.Scroll(c.Key("cps")).Width(240).Shrink(0).Padding(12, 10).Children(func() {
			for i, k := range cp.list {
				on := k.N == cp.chosen
				row := ui.Row(c.Key(k.N)).Gap(10).Padding(7, 10).Radius(rRow).AlignItems(ui.Start).Cursor(ui.CursorPointer)
				switch {
				case on:
					chosen(row.Background(pal.rowSelected), pal)
				case row.Hovered():
					row.Background(pal.rowHover)
				}
				if row.Clicked() {
					c.Invalidate()
					a.chooseCheckpoint(ag, cp, k.N)
				}
				row.Children(func() {
					dot := pal.textFaint
					if i == 0 {
						dot = pal.accent
					}
					ui.Box(c).Size(8, 8).Radius(4).Background(dot).Margin(5, 0, 0, 0)
					ui.Column(c).Gap(2).Grow(1).MinWidth(0).Children(func() {
						label := k.Label
						if label == "" {
							label = locales.CockpitTurn(k.Turn)
						}
						ui.Text(c, label).FontSize(fsBody).TextColor(pal.text).MaxLines(2).Ellipsis("…")
						ui.Text(c, fmt.Sprintf("#%d · %s", k.N, clock(k.At/int64(time.Millisecond)))).FontSize(fsSmall).TextColor(pal.textFaint).FontFeatures("tnum")
					})
				})
			}
		})
		ui.Box(c).Width(1).Shrink(0).Background(pal.divider)
		ui.Column(c).Grow(1).Basis(0).MinWidth(0).AlignItems(ui.Stretch).Children(func() {
			a.diffPage(c, pal, ag, cp.diff, false, func() {
				label := locales.CockpitRestore()
				if cp.confirm == cp.chosen {
					label = locales.CockpitRestoreConfirm()
				}
				if sizedButton(c, "restore", label, "", cp.confirm == cp.chosen, 26, 7, pal) {
					if cp.confirm != cp.chosen {
						cp.confirm = cp.chosen
					} else {
						a.restoreCheckpoint(ag, cp)
					}
				}
			})
		})
	})
}

func (a *App) restoreCheckpoint(ag client.Agent, cp *ckCheckpoints) {
	cl := a.cockpitClient()
	n := cp.chosen
	cp.confirm = 0
	if cl == nil {
		return
	}
	go func() {
		_, err := cl.Verb("restore-checkpoint", map[string]any{"session": ag.Session, "window": ag.Window, "n": n}, false)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			a.toast(locales.CockpitRestored(n))
			a.fetchCheckpoints(ag)
		})
	}()
}

type ckMail struct {
	loading   bool
	err       string
	msgs      []ckMsg
	draft     string
	replyTo   int64
	md        map[string][]markdown.Block
	replySess string
	focus     ui.Handle
	cur       string
}

func mailKey(msg ckMsg) string { return msg.Session + "/" + itoa(int(msg.ID)) }

func (a *App) mailReplied(m *ckMail, sess string, id int64) {
	if m == nil || a.ck.view != viewMail {
		return
	}
	m.cur = sess + "/" + itoa(int(id))
	m.focus.Focus()
}

type ckMsg = daemonclient.Message

func (a *App) fetchMail() {
	cl := a.cockpitClient()
	t := &a.ck.tabs
	if t.mail == nil {
		t.mail = &ckMail{md: map[string][]markdown.Block{}}
	}
	m := t.mail
	if cl == nil || m.loading {
		return
	}
	var sessions []string
	seen := map[string]bool{}
	add := func(s string) {
		if s != "" && !seen[s] {
			seen[s] = true
			sessions = append(sessions, s)
		}
	}
	for _, ag := range a.ck.agents {
		if ag.Host == "" {
			add(ag.Session)
		}
	}
	for _, it := range a.ck.items {
		if it.Host == "" {
			add(it.Session)
		}
	}
	m.loading = true
	go func() {
		var all []ckMsg
		var err error
		for _, s := range sessions {
			var out struct {
				Messages []ckMsg `json:"messages"`
			}
			if e := cl.VerbInto("read-agent-messages", map[string]any{"session": s, "peek": true, "limit": 200}, false, &out); e != nil {
				err = e
				continue
			}
			for i := range out.Messages {
				if out.Messages[i].Session == "" {
					out.Messages[i].Session = s
				}
			}
			all = append(all, out.Messages...)
		}
		sort.SliceStable(all, func(i, j int) bool { return all[i].SentAt < all[j].SentAt })
		a.update(func() {
			m.loading = false
			if err != nil && len(all) == 0 {
				m.err = err.Error()
				return
			}
			m.err, m.msgs = "", all
		})
	}()
}

func (a *App) mailView(c *ui.Context, pal *palette, ag client.Agent) {
	m := a.ck.tabs.mail
	if m == nil {
		a.fetchMail()
		m = a.ck.tabs.mail
	}
	var mine []ckMsg
	for _, msg := range m.msgs {
		if msg.Session == ag.Session && (msg.From == ag.Window || msg.To == ag.Window || msg.To == "") {
			mine = append(mine, msg)
		}
	}
	ui.Scroll(c.Key("mail")).Grow(1).MinHeight(0).Padding(14, 24, 10, 24).Children(func() {
		ui.Column(c).Gap(12).Children(func() {
			if len(mine) == 0 {
				a.ckMessage(c, pal, locales.CockpitNoMail(), locales.CockpitNoMailDetail(ag.Name))
			}
			for _, msg := range mine {
				a.mailCard(c, pal, m, msg, msg.To == ag.Window)
			}
		})
	})
}

func (a *App) mailCard(c *ui.Context, pal *palette, m *ckMail, msg ckMsg, in bool) {
	mono := a.termFamily()
	card := ui.Column(c.Key(msg.Session+"/"+itoa(int(msg.ID)))).Gap(6).Padding(10, 14).Radius(rCard).Background(ckGround(pal))
	switch {
	case m.replyTo == msg.ID && m.replySess == msg.Session:
		card.Background(pal.accent.Alpha(0.10)).Border(1, pal.accent.Alpha(0.45))
	case a.ck.view == viewMail && m.cur == mailKey(msg) && m.replyTo == 0:
		card.Border(2, pal.accent)
	}
	card.Children(func() {
		ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
			arrow := "→"
			if in {
				arrow = "←"
			}
			ui.Text(c, arrow).FontSize(fsBody).TextColor(pal.accent)
			to := msg.ToName
			if to == "" {
				to = locales.CockpitEveryone()
			}
			ui.Text(c, msg.FromName).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text)
			ui.Text(c, "→ "+to).FontSize(fsSmall).TextColor(pal.textMuted)
			if msg.Subject != "" {
				ui.Text(c, "· "+msg.Subject).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Ellipsis("…").MinWidth(0)
			}
			ui.Spacer(c)
			if msg.Unread {
				ui.Box(c).Size(7, 7).Radius(rChip).Background(pal.attention)
			}
			ui.Text(c, ago(msg.SentAt/int64(time.Millisecond), c.Now())).FontSize(fsSmall).TextColor(pal.textFaint)
		})
		mk := msg.Session + "/" + itoa(int(msg.ID))
		blocks, ok := m.md[mk]
		if !ok {
			blocks, _ = markdown.Parse(msg.Text)
			m.md[mk] = blocks
		}
		a.markdownView(c, pal, blocks, mono)
		if msg.To == "human" {
			for _, rep := range m.msgs {
				if rep.Session == msg.Session && rep.Thread == msg.Thread && rep.From == "human" && rep.SentAt > msg.SentAt {
					ui.Column(c.Key("rep-"+itoa(int(rep.ID)))).Gap(4).Margin(4, 0, 0, 0).Padding(8, 12).Radius(rControl).Background(pal.accent.Alpha(0.10)).Children(func() {
						ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
							ui.Text(c, locales.CockpitYouTo(rep.ToName)).FontSize(fsSmall).FontWeight(wSemibold).TextColor(pal.text)
							if rep.Unread {
								chip(c, pal, pal.chip, pal.textMuted, func() {
									ui.Text(c, locales.CockpitQueued()).FontSize(fsSmall).FontWeight(wMedium).SingleLine()
								}).Shrink(0)
							}
							ui.Spacer(c)
							ui.Text(c, ago(rep.SentAt/int64(time.Millisecond), c.Now())).FontSize(fsSmall).TextColor(pal.textFaint)
						})
						ui.Text(c, rep.Text).FontSize(fsBody).TextColor(pal.text).MaxLines(6).Selectable()
					})
				}
			}
		}
		r := ui.Row(c.Key("reply")).Cursor(ui.CursorPointer)
		if r.Clicked() {
			c.Invalidate()
			a.mailReplyTo(m, msg)
		}
		r.Children(func() {
			ui.Text(c, locales.CockpitReplyAsYou()).FontSize(fsSmall).TextColor(pal.accent)
		})
	})
}

func (a *App) mailReplyTo(m *ckMail, msg ckMsg) {
	m.replyTo, m.replySess, m.cur = msg.ID, msg.Session, mailKey(msg)
	switch {
	case a.ck.view == viewAgents:
		if ag, ok := a.ckSelectedAgent(); ok {
			a.ckSendAs(ag, true)
		}
		a.ckFocusReply()
	case a.ck.view == viewMail:
		if ag, ok := a.ck.agentByWindow(msg.Session, msg.From); ok {
			a.ckSendAs(ag, true)
			a.ck.reply.focusNext = true
		}
	}
}

func (a *App) mailCompose(c *ui.Context, pal *palette, m *ckMail, sess, to, name string) {
	ui.Row(c.Key("mail-compose")).Shrink(0).Gap(8).AlignItems(ui.Center).Padding(8, a.ckSide(24), 8, a.ckSide(24)).Children(func() {
		ph := locales.CockpitMailTo(name)
		if m.replyTo != 0 {
			ph = locales.CockpitMailReply(int(m.replyTo))
		}
		in := textField(c, "mail-text-"+itoa(int(m.replyTo)), &m.draft, ph, 0, pal).Grow(1).AutoFocus()
		send := sizedButton(c, "mail-send", locales.CockpitSendMail(), "", false, 28, 7, pal)
		if (in.Submitted() || send) && strings.TrimSpace(m.draft) != "" {
			a.sendMail(sess, to, m)
		}
		if in.Shortcut(0, ui.KeyEscape) {
			m.replyTo = 0
			m.focus.Focus()
		}
	})
}

func (a *App) sendMail(sess, to string, m *ckMail) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	p := map[string]any{"session": sess, "to": to, "text": m.draft, "from": "human"}
	if m.replyTo != 0 {
		p["reply_to"] = m.replyTo
	}
	name := to
	for _, msg := range m.msgs {
		if msg.Session == sess && msg.From == to && msg.FromName != "" {
			name = msg.FromName
		}
	}
	go func() {
		_, err := cl.Verb("send-agent-message", p, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
				return
			}
			id := m.replyTo
			m.draft, m.replyTo = "", 0
			a.mailAnswered(sess, to, name)
			if id != 0 {
				a.mailReplied(m, sess, id)
			}
		})
	}()
}

func (a *App) mailAnswered(sess, from, name string) {
	cl := a.cockpitClient()
	m := a.ck.tabs.mail
	if cl == nil {
		return
	}
	threads := map[int64]bool{}
	if m != nil {
		for i := range m.msgs {
			msg := &m.msgs[i]
			if msg.Session == sess && msg.From == from && msg.To == "human" && msg.Unread {
				threads[msg.Thread] = true
				msg.Unread = false
			}
		}
	}
	a.toast(locales.CockpitQueuedFor(name))
	go func() {
		for t := range threads {
			_, _ = cl.Verb("read-agent-messages", map[string]any{"session": sess, "to": "human", "thread": t, "limit": 50}, false)
		}
		a.update(func() {
			a.fetchMail()
			a.refreshCockpit()
		})
	}()
}

func (a *App) ckPassHeld(it daemonclient.AttentionItem) {
	cl := a.cockpitClient()
	if cl == nil || it.HeldID == 0 {
		return
	}
	go func() {
		_, err := cl.Verb("release-agent-message", map[string]any{"session": it.Session, "id": it.HeldID}, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.refreshCockpit()
		})
	}()
}
