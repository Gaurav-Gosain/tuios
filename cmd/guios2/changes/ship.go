package changes

import (
	"fmt"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

// ShipPreview describes what a push or pull-request verb will do before the
// person confirms it.
type ShipPreview struct {
	Lines        []string
	ConfirmToken string
	Summary      string
}

// ShipResult reports a completed commit, push, or pull request.
type ShipResult struct {
	Branch string
	Commit string
	Remote string
	PRURL  string
	Text   string
}

// OpenShip opens the Ship sheet (Commit, Push, Pull request) in Review.
func (rs *ReviewScreen) OpenShip() {
	rs.ShipOpen.Set(true)
	rs.SelectShipTab("commit")
}

// CloseShip closes the Ship sheet.
func (rs *ReviewScreen) CloseShip() {
	rs.previewSeq++
	rs.ShipOpen.Set(false)
	rs.ShipErr.Set("")
	rs.ShipPreview.Set(ShipPreview{})
}

// SelectShipTab switches between "commit", "push", and "pr" and loads the
// dry-run preview for outbound actions before anything is sent.
func (rs *ReviewScreen) SelectShipTab(tab string) {
	rs.previewSeq++
	rs.ShipTab.Set(tab)
	rs.ShipErr.Set("")
	rs.ShipPreview.Set(ShipPreview{})
	switch tab {
	case "commit":
		rs.previewCommit()
	case "push":
		rs.previewPush()
	case "pr":
		rs.previewPR()
	}
}

func (rs *ReviewScreen) previewCommit() {
	rs.previewSeq++
	seq := rs.previewSeq
	rs.commitPreview.Set(nil)
	read := rs.opts.OnShipCommitPreview
	if read == nil {
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	run := func(stageErr error) {
		if seq != rs.previewSeq {
			return
		}
		if stageErr != nil {
			rs.ShipErr.Set(stageErr.Error())
			return
		}
		apply := func(p *review.CommitPreview, err error) {
			if seq != rs.previewSeq {
				return
			}
			if err != nil {
				rs.ShipErr.Set(err.Error())
				return
			}
			rs.commitPreview.Set(p)
		}
		if rs.ctx == nil {
			apply(read(host, sess, win))
			return
		}
		go func() {
			p, err := read(host, sess, win)
			rs.post(func() { apply(p, err) })
		}()
	}
	if len(rs.stages.Peek()) > 0 {
		rs.afterStages = run
		return
	}
	run(nil)
}

func (rs *ReviewScreen) previewPush() {
	if rs.opts.OnShipPushPreview == nil {
		rs.ShipErr.Set("Push is not connected. Select a live session and try again.")
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	rs.ShipBusy.Set(true)
	rs.ShipErr.Set("")
	fn := rs.opts.OnShipPushPreview
	c := rs.ctx
	apply := func(p ShipPreview, err error) {
		rs.ShipBusy.Set(false)
		if err != nil {
			rs.ShipErr.Set(err.Error())
			rs.ShipPreview.Set(ShipPreview{})
			return
		}
		rs.ShipPreview.Set(p)
	}
	if c == nil {
		p, err := fn(host, sess, win)
		apply(p, err)
		return
	}
	go func() {
		p, err := fn(host, sess, win)
		c.Post(func() { apply(p, err) })
	}()
}

func (rs *ReviewScreen) previewPR() {
	if rs.opts.OnShipPRPreview == nil {
		rs.ShipErr.Set("Pull request is not connected. Select a live session and try again.")
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	title, draft := strings.TrimSpace(rs.ShipPRTitle.Peek()), rs.ShipPRDraft.Peek()
	rs.ShipBusy.Set(true)
	rs.ShipErr.Set("")
	fn := rs.opts.OnShipPRPreview
	c := rs.ctx
	apply := func(p ShipPreview, err error) {
		rs.ShipBusy.Set(false)
		if err != nil {
			rs.ShipErr.Set(err.Error())
			rs.ShipPreview.Set(ShipPreview{})
			return
		}
		rs.ShipPreview.Set(p)
	}
	if c == nil {
		p, err := fn(host, sess, win, title, draft)
		apply(p, err)
		return
	}
	go func() {
		p, err := fn(host, sess, win, title, draft)
		c.Post(func() { apply(p, err) })
	}()
}

func (rs *ReviewScreen) runCommit() {
	if rs.ShipBusy.Peek() {
		return
	}
	previous := rs.commitPreview.Peek()
	if rs.opts.OnShipCommitPreview != nil && (previous == nil || len(previous.Files) == 0) {
		return
	}
	if rs.opts.OnShipCommit == nil {
		rs.ShipErr.Set("Commit is not connected. Select a live session and try again.")
		return
	}
	msg := strings.TrimSpace(rs.ShipCommitMsg.Peek())
	if msg == "" {
		rs.ShipErr.Set("Enter a commit message first.")
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	rs.ShipBusy.Set(true)
	rs.ShipErr.Set("")
	fn := rs.opts.OnShipCommit
	c := rs.ctx
	apply := func(res ShipResult, err error) {
		rs.ShipBusy.Set(false)
		if err != nil {
			rs.ShipErr.Set(err.Error())
			return
		}
		rs.ShipCommitMsg.Set("")
		rs.ShipOpen.Set(false)
		note := res.Text
		if note == "" {
			sha := res.Commit
			if len(sha) > 9 {
				sha = sha[:9]
			}
			note = fmt.Sprintf("Committed %s on %s.", sha, res.Branch)
		}
		rs.StatusErr.Set(false)
		rs.StatusText.Set(note)
		if rs.opts.Notify != nil {
			rs.opts.Notify(note)
		}
		rs.LoadTarget(LoadRequest{
			Host:    host,
			Session: sess,
			Window:  win,
			Dir:     rs.Dir.Peek(),
			Base:    rs.BaseName.Peek(),
			Context: rs.ContextLines.Peek(),
		})
	}
	run := func(stageErr error) {
		if stageErr != nil {
			rs.ShipBusy.Set(false)
			rs.ShipErr.Set("Nothing was committed, because a change was not staged: " + stageErr.Error())
			return
		}
		if c == nil {
			res, err := fn(host, sess, win, msg, previous)
			apply(res, err)
			return
		}
		go func() {
			res, err := fn(host, sess, win, msg, previous)
			c.Post(func() { apply(res, err) })
		}()
	}
	if len(rs.stages.Peek()) > 0 {
		rs.afterStages = run
		return
	}
	run(nil)
}

func (rs *ReviewScreen) runPush() {
	if rs.opts.OnShipPush == nil {
		rs.ShipErr.Set("Push is not connected. Select a live session and try again.")
		return
	}
	prev := rs.ShipPreview.Peek()
	if prev.ConfirmToken == "" {
		rs.previewPush()
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	rs.ShipBusy.Set(true)
	rs.ShipErr.Set("")
	fn := rs.opts.OnShipPush
	c := rs.ctx
	apply := func(res ShipResult, fresh *ShipPreview, err error) {
		rs.ShipBusy.Set(false)
		if fresh != nil {
			rs.ShipPreview.Set(*fresh)
			rs.ShipErr.Set("What would be pushed changed. Review the updated preview and confirm again.")
			return
		}
		if err != nil {
			rs.ShipErr.Set(err.Error())
			return
		}
		rs.ShipOpen.Set(false)
		note := res.Text
		if note == "" {
			note = fmt.Sprintf("Pushed %s to %s.", res.Branch, res.Remote)
		}
		rs.StatusErr.Set(false)
		rs.StatusText.Set(note)
		if rs.opts.Notify != nil {
			rs.opts.Notify(note)
		}
	}
	if c == nil {
		res, fresh, err := fn(host, sess, win, prev.ConfirmToken)
		apply(res, fresh, err)
		return
	}
	go func() {
		res, fresh, err := fn(host, sess, win, prev.ConfirmToken)
		c.Post(func() { apply(res, fresh, err) })
	}()
}

func (rs *ReviewScreen) runPR() {
	if rs.opts.OnShipPR == nil {
		rs.ShipErr.Set("Pull request is not connected. Select a live session and try again.")
		return
	}
	prev := rs.ShipPreview.Peek()
	if prev.ConfirmToken == "" {
		rs.previewPR()
		return
	}
	host, sess, win := rs.Host.Peek(), rs.Session.Peek(), rs.Window.Peek()
	title, draft := strings.TrimSpace(rs.ShipPRTitle.Peek()), rs.ShipPRDraft.Peek()
	rs.ShipBusy.Set(true)
	rs.ShipErr.Set("")
	fn := rs.opts.OnShipPR
	c := rs.ctx
	apply := func(res ShipResult, fresh *ShipPreview, err error) {
		rs.ShipBusy.Set(false)
		if fresh != nil {
			rs.ShipPreview.Set(*fresh)
			rs.ShipErr.Set("Pull request preview changed. Review it and confirm again.")
			return
		}
		if err != nil {
			rs.ShipErr.Set(err.Error())
			return
		}
		rs.ShipOpen.Set(false)
		note := res.Text
		if note == "" {
			if res.PRURL != "" {
				note = "Pull request ready: " + res.PRURL
			} else {
				note = fmt.Sprintf("Opened pull request for %s.", res.Branch)
			}
		}
		rs.StatusErr.Set(false)
		rs.StatusText.Set(note)
		if rs.opts.Notify != nil {
			rs.opts.Notify(note)
		}
	}
	if c == nil {
		res, fresh, err := fn(host, sess, win, title, draft, prev.ConfirmToken)
		apply(res, fresh, err)
		return
	}
	go func() {
		res, fresh, err := fn(host, sess, win, title, draft, prev.ConfirmToken)
		c.Post(func() { apply(res, fresh, err) })
	}()
}

func (rs *ReviewScreen) shipSheet() {
	ui.Show(rs.ShipOpen.Get, func() {
		ui.Column().Style(s.Margin(12, 20), s.Padding(16, 18), s.Gap(12), s.Radius(12), s.BorderWidth(1),
			s.Background(theme.AskCard), s.BorderColor(theme.Line2), s.NoShrink(true)).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				ui.Text("Ship changes").Style(s.FontSize(14.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
				ui.Box().Style(s.Grow(1))
				tabs := [][2]string{{"commit", "Commit"}, {"push", "Push"}, {"pr", "Pull request"}}
				for _, tb := range tabs {
					id, lbl := tb[0], tb[1]
					ui.ButtonBase().Style(rvActBtn, s.Height(28),
						s.Background(func() s.Color {
							if rs.ShipTab.Get() == id {
								return theme.NavActive()
							}
							return theme.Fill()
						}),
						s.BorderColor(theme.Line),
						s.TextColor(func() s.Color {
							if rs.ShipTab.Get() == id {
								return theme.AccentText()
							}
							return theme.Text2()
						})).
						Label("Ship tab " + lbl).OnClick(func() { rs.SelectShipTab(id) }).
						Children(func() { ui.Text(lbl) })
				}
				ui.ButtonBase().Style(rvActBtn, s.Height(28), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text3)).
					Label("Close ship").OnClick(rs.CloseShip).
					Children(func() { ui.Text("Close") })
			})
			ui.Dynamic(func() {
				switch rs.ShipTab.Get() {
				case "commit":
					rs.shipCommitBody()
				case "push":
					rs.shipOutboundBody("push")
				case "pr":
					rs.shipOutboundBody("pr")
				}
			})
			ui.Show(func() bool { return rs.ShipErr.Get() != "" }, func() {
				ui.Text(rs.ShipErr.Get).Style(s.FontSize(12.5), s.TextColor(theme.Err))
			})
		})
	})
}

func (rs *ReviewScreen) shipCommitBody() {
	p := rs.commitPreview.Get()
	if p == nil {
		if rs.ShipErr.Get() == "" {
			ui.Text("Checking changes…").Style(s.FontSize(12), s.TextColor(theme.Text2))
		}
	} else {
		ui.Column().Style(s.Padding(10, 12), s.Gap(4), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
			ui.Text("What commit will do:").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text2))
			if br := rs.Branch.Get(); br != "" {
				ui.Text("Commit changes on branch "+br).Style(s.Font(rs.opts.MonoFont), s.FontSize(12), s.TextColor(theme.Text3))
			}
			ui.Text(p.Summary()).Style(s.FontSize(13), s.TextColor(theme.Text))
			if len(p.Files) > 0 {
				ui.ScrollView().Style(s.Height(float32(min(6, len(p.Files))*19)), s.Width(s.Fill)).Children(func() {
					for _, f := range p.Files {
						ui.Text(fmt.Sprintf("%s (+%d -%d)", f.Path, f.Added, f.Removed)).Style(s.Font(rs.opts.MonoFont), s.Height(19), s.NoShrink(true), s.FontSize(12), s.TextColor(theme.Text3))
					}
				})
			}
		})
	}
	in := ui.TextInputBase(rs.ShipCommitMsg).Placeholder("Commit message").OnSubmit(rs.runCommit)
	in.Style(s.Width(s.Fill), s.Height(34), s.Padding(0, 10), s.Radius(8), s.BorderWidth(1),
		s.Background(theme.Well), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.FontSize(13), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
		Label("Commit message").FocusRing(false)
	if p == nil || len(p.Files) == 0 {
		return
	}
	ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
		ui.ButtonBase().Style(rvSendBtn, s.Height(32), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
			Label("Confirm commit").OnClick(rs.runCommit).
			Children(func() { ui.Text("Confirm commit") })
	})
}

func (rs *ReviewScreen) shipOutboundBody(kind string) {
	if kind == "pr" {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
			in := ui.TextInputBase(rs.ShipPRTitle).Placeholder("Pull request title (optional)").OnSubmit(rs.previewPR)
			in.Style(s.Grow(1), s.MinWidth(0), s.Height(32), s.Padding(0, 10), s.Radius(8), s.BorderWidth(1),
				s.Background(theme.Well), s.BorderColor(theme.Line), s.Focused(s.BorderColor(s.Palette.Accent)), s.FontSize(13), s.TextColor(theme.Text), s.PlaceholderColor(theme.Text3)).
				Label("Pull request title").FocusRing(false)
			ui.ButtonBase().Style(rvActBtn, s.Height(32), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text2)).
				Label("Refresh pull request preview").OnClick(rs.previewPR).
				Children(func() { ui.Text("Preview") })
		})
	}
	if rs.ShipBusy.Get() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Spinner()
			ui.Text("Checking what will be sent…").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
		})
		return
	}
	prev := rs.ShipPreview.Get()
	if len(prev.Lines) > 0 {
		heading := "What push will do:"
		actionLabel := "Confirm push"
		run := rs.runPush
		if kind == "pr" {
			heading = "What pull request will do:"
			actionLabel = "Confirm pull request"
			run = rs.runPR
		}
		ui.Column().Style(s.Padding(10, 12), s.Gap(4), s.Radius(8), s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
			ui.Text(heading).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Text2))
			for _, ln := range prev.Lines {
				ui.Text(ln).Style(s.Font(rs.opts.MonoFont), s.FontSize(12), s.TextColor(theme.Text))
			}
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Justify(s.End), s.Width(s.Fill)).Children(func() {
			ui.ButtonBase().Style(rvSendBtn, s.Height(32), s.Background(theme.Accent), s.TextColor(theme.AccentInk)).
				Label(actionLabel).OnClick(run).
				Children(func() { ui.Text(actionLabel) })
		})
	}
}
