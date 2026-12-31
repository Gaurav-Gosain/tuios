package changes

import (
	"fmt"
	"strconv"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

// CheckpointList holds the checkpoints returned by list-checkpoints.
type CheckpointList struct {
	Enabled     bool
	Checkpoints []worktree.Checkpoint
}

// OpenCheckpoints switches Review to the Checkpoints view and loads the
// session's checkpoints asynchronously.
func (rs *ReviewScreen) OpenCheckpoints() {
	rs.ViewMode.Set("checkpoints")
	rs.CpConfirm.Set(0)
	rs.loadCheckpoints()
}

// CloseCheckpoints returns Review to the main diff view.
func (rs *ReviewScreen) CloseCheckpoints() {
	rs.ViewMode.Set("diff")
	rs.CpConfirm.Set(0)
}

func (rs *ReviewScreen) loadCheckpoints() {
	if rs.opts.OnListCheckpoints == nil {
		rs.CpErr.Set("Checkpoints are not connected. Select a live session and try again.")
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	rs.CpLoading.Set(true)
	rs.CpErr.Set("")
	fn := rs.opts.OnListCheckpoints
	c := rs.ctx
	apply := func(list CheckpointList, err error) {
		rs.CpLoading.Set(false)
		if err != nil {
			rs.CpErr.Set(err.Error())
			rs.Checkpoints.Set(nil)
			return
		}
		rs.CpErr.Set("")
		rs.Checkpoints.Set(list.Checkpoints)
		if len(list.Checkpoints) > 0 {
			chosen := list.Checkpoints[len(list.Checkpoints)-1].N
			rs.CpSelected.Set(chosen)
			rs.loadCheckpointDiff(chosen)
		} else {
			rs.CpSelected.Set(0)
			rs.CpDiff.Set(nil)
		}
	}
	if c == nil {
		list, err := fn(host, sess, win)
		apply(list, err)
		return
	}
	go func() {
		list, err := fn(host, sess, win)
		c.Post(func() { apply(list, err) })
	}()
}

func (rs *ReviewScreen) loadCheckpointDiff(n int) {
	if n <= 0 || rs.opts.OnCheckpointDiff == nil {
		rs.CpDiff.Set(nil)
		return
	}
	host, sess, win, ctxLines := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek(), rs.ContextLines.Peek()
	rs.CpSelected.Set(n)
	rs.CpConfirm.Set(0)
	rs.CpDiffLoading.Set(true)
	fn := rs.opts.OnCheckpointDiff
	c := rs.ctx
	apply := func(d *review.Diff, err error) {
		rs.CpDiffLoading.Set(false)
		if err != nil {
			rs.CpErr.Set(err.Error())
			rs.CpDiff.Set(nil)
			return
		}
		rs.CpDiff.Set(d)
	}
	if c == nil {
		d, err := fn(host, sess, win, n, ctxLines)
		apply(d, err)
		return
	}
	go func() {
		d, err := fn(host, sess, win, n, ctxLines)
		c.Post(func() { apply(d, err) })
	}()
}

func (rs *ReviewScreen) restoreSelectedCheckpoint() {
	n := rs.CpSelected.Peek()
	if n <= 0 || rs.opts.OnRestoreCheckpoint == nil {
		return
	}
	if rs.CpConfirm.Peek() != n {
		rs.CpConfirm.Set(n)
		return
	}
	rs.CpConfirm.Set(0)
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	fn := rs.opts.OnRestoreCheckpoint
	c := rs.ctx
	finish := func(err error) {
		if err != nil {
			rs.StatusErr.Set(true)
			rs.StatusText.Set(err.Error())
			if rs.opts.Notify != nil {
				rs.opts.Notify(err.Error())
			}
			return
		}
		msg := fmt.Sprintf("Restored checkpoint #%d.", n)
		rs.StatusErr.Set(false)
		rs.StatusText.Set(msg)
		if rs.opts.Notify != nil {
			rs.opts.Notify(msg)
		}
		rs.loadCheckpoints()
		if rs.Dir.Peek() != "" || rs.Session.Peek() != "" {
			rs.LoadTarget(LoadRequest{
				Host:    host,
				Session: sess,
				Window:  win,
				Dir:     rs.Dir.Peek(),
				Base:    rs.BaseName.Peek(),
				Context: rs.ContextLines.Peek(),
			})
		}
	}
	if c == nil {
		finish(fn(host, sess, win, n))
		return
	}
	go func() {
		err := fn(host, sess, win, n)
		c.Post(func() { finish(err) })
	}()
}

func (rs *ReviewScreen) checkpointsView() {
	ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.Height(s.Fill), s.Gap(12), s.MinHeight(0)).Children(func() {
		ui.Column().Style(rvLeftPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			ui.Row().Style(rvLeftHead).Children(func() {
				ui.Text("Checkpoints").Style(rvTitle, s.TextColor(theme.Text))
				ui.ButtonBase().Style(rvActBtn, s.Height(28), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
					Label("Back to changes").OnClick(rs.CloseCheckpoints).
					Children(func() { ui.Text("Changes") })
			})
			ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
				ui.Dynamic(func() {
					switch {
					case rs.CpLoading.Get():
						ui.Column().Style(s.Padding(24), s.Align(s.Center), s.Gap(8)).Children(func() {
							ui.Spinner()
							ui.Text("Loading checkpoints…").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
						})
						return
					case rs.CpErr.Get() != "":
						ui.Column().Style(s.Padding(16), s.Gap(6)).Children(func() {
							ui.Text("Could not load checkpoints").Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
							ui.Text(rs.CpErr.Get()).Style(s.FontSize(12.5), s.TextColor(theme.Text2))
						})
						return
					}
					cps := rs.Checkpoints.Get()
					if len(cps) == 0 {
						ui.Column().Style(s.Padding(20), s.Gap(6)).Children(func() {
							ui.Text("No checkpoints yet").Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
							ui.Text("A checkpoint is saved when an agent finishes a turn that changed files.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
						})
						return
					}
					for i := len(cps) - 1; i >= 0; i-- {
						cp := cps[i]
						active := rs.CpSelected.Get() == cp.N
						lbl := cp.Label
						if lbl == "" {
							lbl = "Turn " + strconv.FormatUint(cp.Turn, 10)
						}
						clockStr := ""
						if cp.At > 0 {
							var parsed time.Time
							switch {
							case cp.At < 1e12:
								parsed = time.Unix(cp.At, 0)
							case cp.At < 1e15:
								parsed = time.UnixMilli(cp.At)
							default:
								parsed = time.Unix(0, cp.At)
							}
							if parsed.Year() >= 2020 {
								clockStr = parsed.Format("15:04")
							}
						}
						bg := func() s.Color { return s.Transparent }
						if active {
							bg = theme.NavActive
						}
						ui.Column().Style(rvNoteItem, s.Background(bg), s.BorderColor(theme.Line)).
							Focusable().Role(ui.RoleButton).Label(fmt.Sprintf("Checkpoint #%d", cp.N)).
							OnClick(func() { rs.loadCheckpointDiff(cp.N) }).
							Children(func() {
								ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
									ui.Text("#"+strconv.Itoa(cp.N)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.AccentText), s.FontFeatures("tnum"))
									if clockStr != "" {
										ui.Text(clockStr).Style(s.FontSize(12), s.TextColor(theme.Text3), s.FontFeatures("tnum"))
									}
								})
								ui.Text(lbl).Style(s.FontSize(13), s.TextColor(theme.Text), s.MaxLines(2), s.Ellipsis("…"))
							})
					}
				})
			})
		})
		ui.Column().Style(rvRightPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
			ui.Dynamic(func() {
				n := rs.CpSelected.Get()
				if n == 0 {
					message("Select a checkpoint", "Choose a checkpoint on the left to inspect its diff or restore it.")
					return
				}
				confirming := rs.CpConfirm.Get() == n
				ui.Row().Style(rvDetailHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
					ui.Icon(rvIcHistory).Style(s.Width(16), s.Height(16), s.TextColor(theme.Text3), s.NoShrink(true))
					ui.Text(fmt.Sprintf("Checkpoint #%d", n)).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
					ui.Box().Style(s.Grow(1))
					if confirming {
						ui.Text("Saves a safety checkpoint first.").Style(s.FontSize(12), s.TextColor(theme.Text2))
						ui.ButtonBase().Style(rvActBtn, s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
							Label("Cancel restore").OnClick(func() { rs.CpConfirm.Set(0) }).
							Children(func() { ui.Text("Cancel") })
					}
					btnBg, btnFg, btnLabel := theme.Fill, theme.Text, "Restore checkpoint"
					if confirming {
						btnBg, btnFg, btnLabel = theme.Accent, theme.AccentInk, "Confirm restore"
					}
					ui.ButtonBase().Style(rvActBtn, s.Background(btnBg), s.BorderColor(theme.Line), s.TextColor(btnFg)).
						Label(btnLabel).OnClick(rs.restoreSelectedCheckpoint).
						Children(func() { ui.Text(btnLabel) })
				})
				if rs.CpDiffLoading.Get() {
					ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
						ui.Spinner()
						ui.Text("Loading checkpoint diff…").Style(s.FontSize(13), s.TextColor(theme.Text3))
					})
					return
				}
				d := rs.CpDiff.Get()
				if d == nil || len(d.Files) == 0 {
					message("No file changes in checkpoint", "This checkpoint matches its base.")
					return
				}
				rs.checkpointDiffBody(d)
			})
		})
	})
}

func (rs *ReviewScreen) checkpointDiffBody(d *review.Diff) {
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		for _, f := range d.Files {
			file := f
			ui.Row().Style(rvHunkRow, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
				ui.Text(file.Path).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
				if file.Added > 0 {
					ui.Text("+"+strconv.Itoa(file.Added)).Style(rvStatTxt, s.TextColor(theme.Ok))
				}
				if file.Removed > 0 {
					ui.Text("-"+strconv.Itoa(file.Removed)).Style(rvStatTxt, s.TextColor(theme.Err))
				}
			})
			hl := rs.fileSpans(&file)
			for hi, h := range file.Hunks {
				ui.Row().Style(rvHunkRow, s.Background(theme.Well), s.BorderColor(theme.Line)).Children(func() {
					ui.Text(h.Header).Style(s.Font(rs.opts.MonoFont), s.FontSize(12), s.TextColor(theme.Text3))
				})
				for li, ln := range h.Lines {
					var sp []diffview.Span
					if hi < len(hl) && li < len(hl[hi]) {
						sp = hl[hi][li]
					}
					bg := func() s.Color { return s.Transparent }
					opChar, opCol := " ", theme.Text3
					switch ln.Op {
					case review.OpAdd:
						bg = theme.OkSoft
						opChar, opCol = "+", theme.Ok
					case review.OpDelete:
						bg = theme.ErrSoft
						opChar, opCol = "-", theme.Err
					}
					oldNum, newNum := "", ""
					if ln.Old > 0 {
						oldNum = strconv.Itoa(ln.Old)
					}
					if ln.New > 0 {
						newNum = strconv.Itoa(ln.New)
					}
					ui.Row().Style(rvCodeRow, s.Background(bg)).Children(func() {
						ui.Text(oldNum).Style(rvLineNum, s.Font(rs.opts.MonoFont), s.TextColor(theme.Text3))
						ui.Text(newNum).Style(rvLineNum, s.Font(rs.opts.MonoFont), s.TextColor(theme.Text3))
						ui.Text(opChar).Style(rvOpSign, s.Font(rs.opts.MonoFont), s.TextColor(opCol))
						ui.Spans(theme.CodeSpans(ln.Text, sp)).Style(rvCodeTxt, s.Font(rs.opts.MonoFont))
					})
				}
			}
		}
	})
}
