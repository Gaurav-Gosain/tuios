package main

import (
	"log"
	"math"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/editreview"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/integration"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type ckEdit struct {
	requestID string
	sha       string
	loading   bool
	body      *integration.EditBody
	err       string
	lines     []editreview.Line
	review    *editreview.Review
}

type CkEditView struct {
	Loading  bool
	Err      string
	Lines    []editreview.Line
	SHA      string
	Complete bool
	Left     int
}

func ckEditTool(tool string) bool { return slices.Contains(integration.EditTools, tool) }

func ckIsEdit(it daemonclient.AttentionItem) bool {
	return ckHeld(it) && it.Kind == daemonclient.AttentionApproval && it.HeldEdit
}

func (a *App) ckEditView(it daemonclient.AttentionItem, width int) CkEditView {
	if !ckIsEdit(it) {
		return CkEditView{Err: "This is not a held edit."}
	}
	e := a.ck.edit
	if e == nil || e.requestID != it.RequestID {
		a.ckFetchEdit(it)
		e = a.ck.edit
	}
	switch {
	case e.loading:
		return CkEditView{Loading: true}
	case e.err != "":
		return CkEditView{Err: e.err}
	}
	if e.review == nil || e.review.Width() != width {
		e.lines = editreview.Lines(*e.body, width)
		e.review = editreview.New(len(e.lines), width)
	}
	if e.lines == nil {
		return CkEditView{Err: "The card is too narrow to show the edit. Open the pane to answer it."}
	}
	return CkEditView{Lines: e.lines, SHA: e.sha, Complete: e.review.Complete(), Left: e.review.Left()}
}

func (a *App) ckEditShown(it daemonclient.AttentionItem, sha string, width, from, to int) {
	if e := a.ck.edit; e != nil && e.body != nil && e.requestID == it.RequestID && sha == e.sha {
		e.review.Shown(width, from, to)
	}
}

func (a *App) ckEditAllowSHA(it daemonclient.AttentionItem) (string, bool) {
	e := a.ck.edit
	if e == nil || e.body == nil || e.requestID != it.RequestID || !e.review.Complete() {
		return "", false
	}
	return e.sha, true
}

func (a *App) ckFetchEdit(it daemonclient.AttentionItem) {
	e := &ckEdit{requestID: it.RequestID, loading: true}
	a.ck.edit = e
	a.ck.editScroll.Y = 0
	cl := a.cockpitClient()
	if cl == nil {
		e.loading, e.err = false, "Not connected to the daemon."
		return
	}
	params := map[string]any{"request_id": it.RequestID, "session": it.Session}
	go func() {
		raw, err := cl.Verb("get-approval", params, false)
		var d session.ApprovalDetail
		if err == nil {
			err = jsonUnmarshal(raw, &d)
		}
		a.update(func() {
			if a.ck.edit != e {
				return
			}
			e.loading = false
			switch {
			case err != nil:
				log.Printf("Warning: get-approval %s: %v", it.RequestID, err)
				e.err = "Could not read the edit. Open the pane to answer it."
			case d.Edit == nil || d.EditSHA == "" || d.Edit.Digest() != d.EditSHA || !d.Edit.Showable():
				e.err = "The edit changed. Open the pane to answer it."
			default:
				e.body, e.sha = d.Edit, d.EditSHA
			}
			a.refreshCockpit()
		})
	}()
}

const ckEditRows = 14

const (
	ckEditMinRows = 4
	ckEditChrome  = 150
)

func (a *App) ckEditBlock(c *ui.Context, pal *palette, it daemonclient.AttentionItem) {
	ck := &a.ck
	mono := a.termFamily()
	rowH := float32(fsCode) * 1.5
	cell, _ := c.MeasureText(0, ui.Span{Text: "0000000000", Size: fsCode, Font: mono})
	cell /= 10
	width := 0
	if bw := ck.editBoxW; bw > 0 && cell > 0 {
		width = int((bw - 2*sp3 - ckEditGutter) / cell)
	}
	view := a.ckEditView(it, width)
	if e := ck.edit; e != nil && e.requestID == it.RequestID && e.body != nil {
		if ck.keptEdits == nil || len(ck.keptEdits) > 32 {
			ck.keptEdits = map[string]*integration.EditBody{}
		}
		ck.keptEdits[ckPromptKey(it)] = e.body
	}
	write := false
	if e := ck.edit; e != nil && e.requestID == it.RequestID && e.body != nil {
		write = e.body.Tool == "Write"
	}
	leadOf := func(v CkEditView) int {
		n := 0
		for write && n < len(v.Lines) && v.Lines[n].Kind == editreview.KindHead {
			n++
		}
		return n
	}
	if lead := leadOf(view); lead > 0 {
		var words []string
		for _, l := range view.Lines[:lead] {
			words = append(words, strings.TrimSpace(l.Text))
		}
		ui.Text(c, strings.Join(words, " ")).FontSize(fsBody).TextColor(pal.textMuted)
	}
	box := ui.Column(c.Key("edit-box")).Radius(rControl).Background(ckCodeBg(pal)).Clip()
	b := box.Bounds()
	if b.W != ck.editBoxW {
		ck.editBoxW = b.W
		width = 0
		if b.W > 0 && cell > 0 {
			width = int((b.W - 2*sp3 - ckEditGutter) / cell)
		}
		view = a.ckEditView(it, width)
	}
	lead := leadOf(view)
	box.Children(func() {
		switch {
		case b.W <= 0:
			c.AnimationFrame()
			ui.Box(c).Height(rowH)
		case view.Loading:
			ui.Text(c, locales.CockpitEditReading()).FontSize(fsSmall).TextColor(pal.textMuted).Padding(sp2, sp3)
		case view.Err != "":
			ui.Text(c, view.Err).FontSize(fsSmall).TextColor(pal.textMuted).Padding(sp2, sp3).MaxLines(3)
		default:
			n := len(view.Lines) - lead
			rows := ckEditRows
			if room := ck.tabH + ck.gapH + ck.cardView.H - ck.tabMin; ck.cardView.H > 0 {
				chrome := float32(ckEditChrome)
				if lb := ck.editLast[0]; ck.cardH > 0 && lb.H > 0 && ck.cardH > lb.H {
					chrome = ck.cardH - lb.H
				}
				rows = max(ckEditMinRows, min(ckEditRows, int((room-chrome)/rowH)))
			}
			sc := ui.Scroll(c.Key("edit-body")).TrackScroll(&ck.editScroll).Height(float32(min(n, rows)) * rowH)
			vb := sc.Bounds()
			top, bottom := vb.Y, vb.Y+vb.H
			if cv := ck.cardView; cv.H > 0 {
				top, bottom = max(top, cv.Y), min(bottom, cv.Y+cv.H)
			}
			step := rowH
			if total := ck.editScroll.MaxY + vb.H; vb.H > 0 && n > 0 && total > 0 {
				step = total / float32(n)
			}
			if vb.H <= 0 || vb != ck.editLast[0] || ck.cardView != ck.editLast[1] {
				ck.editLast = [2]ui.Rect{vb, ck.cardView}
				c.AnimationFrame()
			}
			if vb.H > 0 && bottom > top {
				from := int(math.Ceil(float64((top-vb.Y+ck.editScroll.Y)/step) - 0.01))
				to := int((bottom - vb.Y + ck.editScroll.Y + 0.5) / step)
				if from > 0 {
					from += lead
				}
				a.ckEditShown(it, view.SHA, width, from, min(to, n)+lead)
			}
			sc.Children(func() {
				ui.Column(c).Children(func() {
					for i := lead; i < len(view.Lines); i++ {
						l := view.Lines[i]
						ckEditRow(c, pal, mono, rowH, l)
					}
				})
			})
			if n > rows && ck.editScroll.Y < ck.editScroll.MaxY-0.5 {
				ui.Box(c.Key("edit-fade")).Absolute().Left(0).Right(0).Bottom(0).Height(24).PassThrough().
					LinearGradient(ui.LinearGradient{Angle: 180, From: ckCodeBg(pal).Alpha(0), To: ckCodeBg(pal)})
			}
		}
	})
	view = a.ckEditView(it, width)
	if !view.Loading && view.Err == "" && !view.Complete && view.Left > 0 {
		ui.Text(c, locales.CockpitEditLeft(view.Left)).FontSize(fsSmall).TextColor(pal.textMuted)
	}
}

const ckEditGutter = 14

func ckEditRow(c *ui.Context, pal *palette, mono string, rowH float32, l editreview.Line) {
	bg := ui.Transparent
	fg := pal.text
	switch l.Kind {
	case editreview.KindOld:
		bg = pal.danger.Alpha(0.12)
	case editreview.KindNew:
		bg = pal.done.Alpha(0.12)
	case editreview.KindHead:
		fg = pal.textMuted
	case editreview.KindNote:
		fg = pal.textFaint
	}
	ui.Row(c).Height(rowH).Padding(0, sp3).AlignItems(ui.Center).Background(bg).Children(func() {
		ui.Box(c).Width(ckEditGutter).Shrink(0).Children(func() {
			if l.Cont {
				ui.Text(c, "↳").FontSize(fsCaption).TextColor(pal.textFaint)
			}
		})
		t := ui.Text(c, l.Text).Font(mono).FontSize(fsCode).TextColor(fg).NoWrap()
		if l.Kind == editreview.KindHead {
			t.Font("").FontSize(fsSmall).FontWeight(wSemibold)
		}
	})
}

func (a *App) ckEditTitle(it daemonclient.AttentionItem, tool, path, cwd string) (title, folder, size string) {
	var body *integration.EditBody
	if e := a.ck.edit; e != nil && e.requestID == it.RequestID && e.body != nil {
		body = e.body
		tool, path = body.Tool, body.Path
	} else if kept := a.ckKeptEdit(it); kept != nil {
		body = kept
		tool, path = body.Tool, body.Path
	}
	dir, file := filepath.Split(filepath.Clean(path))
	if file == "" || file == "." {
		file, dir = path, ""
	}
	switch tool {
	case "Write":
		title = locales.CockpitWriteFile(file)
	case "MultiEdit":
		title = locales.CockpitMultiEditFile(file)
	default:
		title = locales.CockpitEditFile(file)
	}
	dir = strings.TrimSuffix(dir, "/")
	if cwd = strings.TrimSuffix(cwd, "/"); cwd != "" && (dir == cwd || strings.HasPrefix(dir, cwd+"/")) {
		dir = strings.TrimPrefix(strings.TrimPrefix(dir, cwd), "/")
	} else if dir != "" {
		dir = proto.ShortDir(dir)
	}
	if dir != "" {
		folder = dir + "/"
	}
	if body == nil {
		return title, folder, ""
	}
	lines := func(s string) int {
		if s == "" {
			return 0
		}
		return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
	}
	if tool == "Write" {
		n := 0
		for _, h := range body.Hunks {
			n += lines(h.New)
		}
		return title, folder, locales.CockpitEditLines(n)
	}
	added, removed := 0, 0
	for _, h := range body.Hunks {
		added += lines(h.New)
		removed += lines(h.Old)
	}
	size = "+" + strconv.Itoa(added) + " −" + strconv.Itoa(removed)
	if len(body.Hunks) > 1 {
		size = locales.CockpitEditCount(len(body.Hunks)) + " · " + size
	}
	return title, folder, size
}

func (a *App) ckKeptEdit(it daemonclient.AttentionItem) *integration.EditBody {
	if !a.ckHoldEnded(it) {
		return nil
	}
	return a.ck.keptEdits[ckPromptKey(it)]
}

const ckEndedEditRows = 4

func (a *App) ckEndedEdit(c *ui.Context, pal *palette, it daemonclient.AttentionItem) bool {
	body := a.ckKeptEdit(it)
	if body == nil {
		return false
	}
	ck := &a.ck
	mono := a.termFamily()
	rowH := float32(fsCode) * 1.5
	cell, _ := c.MeasureText(0, ui.Span{Text: "0000000000", Size: fsCode, Font: mono})
	cell /= 10
	width := editreview.MinWidth
	if bw := ck.editBoxW; bw > 0 && cell > 0 {
		width = max(width, int((bw-2*sp3-ckEditGutter)/cell))
	}
	var rows []editreview.Line
	for _, l := range editreview.Lines(*body, width) {
		if l.Kind != editreview.KindHead {
			rows = append(rows, l)
		}
	}
	if len(rows) == 0 {
		return false
	}
	box := ui.Column(c.Key("edit-box")).Radius(rControl).Background(ckCodeBg(pal)).Clip()
	ck.editBoxW = box.Bounds().W
	box.Children(func() {
		for _, l := range rows[:min(len(rows), ckEndedEditRows)] {
			ckEditRow(c, pal, mono, rowH, l)
		}
	})
	if left := len(rows) - ckEndedEditRows; left > 0 {
		ui.Text(c, locales.CockpitMore(left)).FontSize(fsSmall).TextColor(pal.textMuted)
	}
	return true
}
