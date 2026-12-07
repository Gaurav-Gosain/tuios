package main

import (
	"fmt"
	"slices"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/internal/guios/cli"
)

const (
	tourW      = 340
	tourMargin = 14
)

type tourStep struct {
	actions     []string
	title, body func() string
}

var tourSteps = []tourStep{
	{[]string{"palette.open"}, locales.TourPaletteTitle, locales.TourPaletteBody},
	{[]string{"pane.split.right", "pane.split.down"}, locales.TourSplitTitle, locales.TourSplitBody},
	{[]string{"pane.next", "pane.previous", "pane.left", "pane.right", "pane.up", "pane.down"}, locales.TourMoveTitle, locales.TourMoveBody},
	{[]string{"pane.zoom"}, locales.TourZoomTitle, locales.TourZoomBody},
	{[]string{"find.open"}, locales.TourFindTitle, locales.TourFindBody},
	{[]string{"agents.toggle"}, locales.TourAgentsTitle, locales.TourAgentsBody},
}

type tourState struct {
	open bool
	step int
}

func (a *App) startTour() {
	a.tour = tourState{open: true}
	a.invalidate()
}

func (a *App) tourSaw(id string) {
	t := &a.tour
	if !t.open || t.step >= len(tourSteps) || !slices.Contains(tourSteps[t.step].actions, id) {
		return
	}
	t.step++
	a.invalidate()
}

func (a *App) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *App) openTutor() {
	s := a.workSession()
	if s == nil {
		a.toast(locales.ScratchNoSession())
		return
	}
	bin := "tuios"
	if !a.hostOf(s.ID).remote() && cli.Tuios != "" {
		bin = cli.Tuios
	}
	a.tour.open = false
	a.verbOn(s.ID, "popup", map[string]any{"name": locales.TutorTitle(), "command": []string{bin, "tutor"}, "width": "90%", "height": "90%"}, nil)
}

func (a *App) tourView(c *ui.Context, pal *palette) {
	t := &a.tour
	if !t.open || !a.loaded {
		return
	}
	done := t.step >= len(tourSteps)
	title, body := locales.TourDoneTitle(), locales.TourDoneBody()
	var keys string
	if !done {
		st := tourSteps[t.step]
		title, body = st.title(), st.body()
		for _, id := range st.actions {
			if keys = glyphs(a.actionKeys(id)); keys != "" {
				break
			}
		}
	}
	card := floating(ui.Column(c.Key("tour")).Absolute().Right(tourMargin).Bottom(tourMargin).Width(tourW).
		Radius(rPane).Background(pal.popover).Padding(14, 16, 14, 16).Gap(10).AlignItems(ui.Stretch).Label(locales.TourLabel(title)), pal)
	card.Keyframes("in", enterKeys)
	card.Children(func() {
		ui.Row(c.Key("tour-head")).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, locales.TourHeader()).FontSize(fsCaption).FontWeight(wSemibold).TextColor(pal.accentText).SingleLine()
			ui.Spacer(c)
			if !done {
				ui.Text(c, locales.TourStep(t.step+1, len(tourSteps))).FontSize(fsCaption).TextColor(pal.textFaint).SingleLine()
			}
			iconButton(c, "tour-close", closeIcon, locales.TourClose(), pal, func() { t.open = false })
		})
		ui.Text(c, title).FontSize(fsBody).FontWeight(wSemibold).TextColor(pal.text)
		ui.Text(c, body).FontSize(fsSmall).TextColor(pal.textMuted)
		if !done {
			ui.Row(c.Key("tour-keys")).AlignItems(ui.Center).Gap(8).Children(func() {
				if keys != "" {
					kbd(c, pal, keys)
				} else {
					ui.Text(c, locales.TourNoKey()).FontSize(fsSmall).TextColor(pal.textFaint)
				}
			})
		}
		ui.Row(c.Key("tour-dots")).AlignItems(ui.Center).Gap(5).Children(func() {
			for i := range tourSteps {
				col := pal.divider
				if i < t.step {
					col = pal.accent
				}
				ui.Box(c.Key(fmt.Sprint("tour-dot", i))).Size(6, 6).Radius(3).Background(col)
			}
			ui.Spacer(c)
			if done {
				if button(c, "tour-tutor", locales.ActionLearnTutor(), glyphs(a.actionKeys("learn.tutor")), true, pal) {
					a.openTutor()
				}
			} else if button(c, "tour-skip", locales.TourSkip(), "", false, pal) {
				t.step++
			}
		})
	})
}
