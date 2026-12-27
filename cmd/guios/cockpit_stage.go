package main

import (
	"errors"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/review"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const hunkBarRows = 2

type ckStage struct {
	index      *review.Index
	marks      map[string][]review.HunkStage
	file, hunk int
	cursor     bool
	busy       bool
	undo       []review.StageUndo
}

func (s *ckStage) setIndex(x *review.Index) { s.index, s.marks = x, nil }

func (s *ckStage) mark(f *ckFile, hi int) review.HunkStage {
	if s.index == nil {
		return 0
	}
	m, ok := s.marks[f.Path]
	if !ok {
		m = s.index.Marks(&review.File{Path: f.Path, Hunks: f.Hunks})
		if s.marks == nil {
			s.marks = map[string][]review.HunkStage{}
		}
		s.marks[f.Path] = m
	}
	if hi < 0 || hi >= len(m) {
		return 0
	}
	return m[hi]
}

func reviewDiffFiles(cl *client.Client) review.DiffCall {
	return func(params map[string]any) ([]review.File, error) {
		var out struct {
			Files []review.File `json:"files"`
		}
		err := cl.VerbInto("review-diff", params, false, &out)
		return out.Files, err
	}
}

func (a *App) hunkBar(c *ui.Context, pal *palette, ag client.Agent, d *ckDiff, fi, hi int) {
	if fi >= len(d.files) || hi >= len(d.files[fi].Hunks) {
		return
	}
	f := &d.files[fi]
	h := &f.Hunks[hi]
	mark := d.stage.mark(f, hi)
	here := d.stage.cursor && d.stage.file == fi && d.stage.hunk == hi
	row := ui.Row(c).Grow(1).AlignSelf(ui.Stretch).AlignItems(ui.Center).Gap(8).Padding(0, 12, 0, 0)
	if here {
		row.Background(pal.rowHover)
	}
	row.Children(func() {
		edge := ui.Transparent
		if here {
			edge = pal.accent
		}
		ui.Box(c).Width(2).AlignSelf(ui.Stretch).Background(edge).Shrink(0)
		ui.Text(c, h.Header).Font(a.termFamily()).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1).Tooltip(h.Header).Padding(0, 0, 0, 8)
		switch mark {
		case review.InIndex:
			ui.Text(c, locales.CockpitStaged()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.done).SingleLine()
		case review.InIndex | review.InWork:
			ui.Text(c, locales.CockpitPartlyStaged()).FontSize(fsSmall).FontWeight(wMedium).TextColor(pal.attention).SingleLine()
		}
		if d.stage.busy {
			return
		}
		if mark != review.InIndex && hunkButton(c, "stage", plusIcon, locales.CockpitStage(), locales.CockpitStageTip(), pal) {
			a.defer_(func() { a.stageAt(ag, d, fi, hi, false, false) })
		}
		if mark&review.InIndex != 0 && hunkButton(c, "unstage", minusIcon, locales.CockpitUnstage(), locales.CockpitUnstageTip(), pal) {
			a.defer_(func() { a.stageAt(ag, d, fi, hi, true, false) })
		}
	})
}

func (a *App) stageAt(ag client.Agent, d *ckDiff, fi, hi int, unstage, whole bool) {
	cl := a.cockpitClient()
	if cl == nil || d.stage.busy || fi >= len(d.files) {
		return
	}
	f := d.files[fi]
	hunk := -1
	if !whole {
		if hi < 0 || hi >= len(f.Hunks) {
			return
		}
		hunk = hi
		d.stage.file, d.stage.hunk, d.stage.cursor = fi, hi, true
	}
	action, done := "stage", locales.CockpitFileStaged()
	switch {
	case unstage && whole:
		action, done = "unstage", locales.CockpitFileUnstaged()
	case unstage:
		action, done = "unstage", locales.CockpitHunkUnstaged()
	case !whole:
		done = locales.CockpitHunkStaged()
	}
	d.stage.busy = true
	sess, win, query := ag.Session, ag.Window, d.query(ag)
	go func() {
		params := map[string]any{"session": sess, "window": win, "action": action, "path": f.Path}
		stage := func(params map[string]any) (review.StageUndo, error) {
			var res struct {
				Undo review.StageUndo `json:"undo"`
			}
			err := cl.VerbInto("review-stage", params, true, &res)
			return res.Undo, err
		}
		var undo review.StageUndo
		var err error
		if hunk >= 0 {
			undo, err = review.StageHunk(reviewDiffFiles(cl), stage, query, &review.File{Path: f.Path, OldPath: f.OldPath, Hunks: f.Hunks}, hunk, params)
		} else {
			undo, err = stage(params)
		}
		index, _ := review.ReadIndex(reviewDiffFiles(cl), sess, win)
		a.update(func() {
			d.stage.busy = false
			d.stage.setIndex(index)
			if err != nil {
				a.toast(stageError(err))
				return
			}
			if len(undo.Entries) > 0 {
				d.stage.undo = append(d.stage.undo, undo)
			}
			a.toast(done)
		})
	}()
}

func (a *App) undoStage(ag client.Agent, d *ckDiff) {
	cl := a.cockpitClient()
	if cl == nil || d.stage.busy {
		return
	}
	n := len(d.stage.undo)
	if n == 0 {
		a.toast(locales.CockpitNothingToUndo())
		return
	}
	undo := d.stage.undo[n-1]
	d.stage.busy = true
	sess, win := ag.Session, ag.Window
	go func() {
		_, err := cl.Verb("review-stage", map[string]any{"session": sess, "window": win, "action": "undo", "undo": undo}, true)
		index, _ := review.ReadIndex(reviewDiffFiles(cl), sess, win)
		a.update(func() {
			d.stage.busy = false
			d.stage.setIndex(index)
			if err != nil {
				a.toast(stageError(err))
				return
			}
			d.stage.undo = d.stage.undo[:len(d.stage.undo)-1]
			a.toast(locales.CockpitStageUndone())
		})
	}()
}

func stageError(err error) string {
	if errors.Is(err, review.ErrNothingToStage) {
		return locales.CockpitNothingToStage()
	}
	return locales.CockpitStageFailed(err.Error())
}

var reviewKeyActions = map[string]bool{
	"review_next_hunk": true, "review_prev_hunk": true, "review_next_file": true, "review_prev_file": true,
	"review_stage_hunk": true, "review_unstage_hunk": true, "review_stage_file": true, "review_unstage_file": true,
	"review_undo_stage": true,
}

func (a *App) reviewKeyAction(action string) {
	ag, ok := a.ckSelectedAgent()
	var d *ckDiff
	if ok && a.ck.open && a.ck.tab == tabChanges {
		d = a.ck.tabs.changes[ag.Key()]
	}
	switch {
	case d == nil || len(d.files) == 0:
		a.toast(locales.CockpitOpenChangesFirst())
		return
	case ag.Host != "" || d.stage.index == nil:
		a.toast(locales.CockpitStageHereOnly())
		return
	}
	st := &d.stage
	st.file = min(max(st.file, 0), len(d.files)-1)
	switch action {
	case "review_next_hunk", "review_prev_hunk":
		step := 1
		if action == "review_prev_hunk" {
			step = -1
		}
		if st.cursor {
			st.file, st.hunk = stepHunk(d.files, st.file, st.hunk, step)
		}
		st.cursor = true
	case "review_next_file", "review_prev_file":
		step := 1
		if action == "review_prev_file" {
			step = -1
		}
		if st.cursor {
			st.file = (st.file + step + len(d.files)) % len(d.files)
		}
		st.hunk, st.cursor = 0, true
	case "review_stage_hunk", "review_unstage_hunk":
		a.stageAt(ag, d, st.file, st.hunk, action == "review_unstage_hunk", false)
		st.cursor = true
	case "review_stage_file", "review_unstage_file":
		a.stageAt(ag, d, st.file, 0, action == "review_unstage_file", true)
	case "review_undo_stage":
		a.undoStage(ag, d)
	}
}

func stepHunk(files []ckFile, fi, hi, step int) (int, int) {
	n := 0
	for _, f := range files {
		n += len(f.Hunks)
	}
	if n == 0 {
		return fi, hi
	}
	at := hi
	for i := range fi {
		at += len(files[i].Hunks)
	}
	at = (at + step + n) % n
	for i, f := range files {
		if at < len(f.Hunks) {
			return i, at
		}
		at -= len(f.Hunks)
	}
	return fi, hi
}
