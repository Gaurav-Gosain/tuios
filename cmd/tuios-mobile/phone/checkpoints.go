package phone

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

type checkpoint struct {
	N     int    `json:"n"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
	State string `json:"state"`
	At    int64  `json:"at"`
	Turn  int    `json:"turn"`
}

func (k checkpoint) title() string {
	switch {
	case k.Label != "":
		return k.Label
	case k.Kind == "safety":
		return "Before a restore"
	}
	return "Turn " + itoa(k.Turn)
}

type checkpointList struct {
	list   []checkpoint
	err    string
	loaded bool
	at     time.Time
}

type restoreAsk struct {
	r Route
}

func ckParams(r Route) map[string]any {
	return map[string]any{"session": r.Session, "window": r.Window}
}

func (a *App) checkpointsScreen(c *ui.Context, s *Style, r Route, alone bool) {
	a.header(c, s, "Checkpoints", r.Title+" · "+meta(r.Session, r.Machine), alone, nil)
	body := ui.Column(c.Key("cps-" + r.key())).Grow(1).Basis(0)
	st := ui.Local(body, "cps", func() checkpointList { return checkpointList{} })
	if !st.loaded || a.now().Sub(st.at) > 5*time.Second {
		st.loaded, st.at = true, a.now()
		go func() {
			var out struct {
				Checkpoints []checkpoint `json:"checkpoints"`
			}
			err := a.B.Call(r.Machine, "list-checkpoints", ckParams(r), &out)
			a.pending <- func() {
				st.err = ""
				if err != nil {
					st.err = err.Error()
					return
				}
				st.list = out.Checkpoints
				slices.Reverse(st.list)
			}
			a.redraw()
		}()
	}
	body.Children(func() {
		ui.Scroll(c.Key("cps")).Grow(1).Basis(0).Children(func() {
			ui.Column(c).Padding(8, appui.PhoneMargin, 16, appui.PhoneMargin).Children(func() {
				if st.err != "" {
					s.Txt(c, st.err, s.Type.Meta, s.Need).Wrap()
					return
				}
				if len(st.list) == 0 {
					s.Txt(c, "No checkpoints yet. tuios takes one when the agent ends a turn in a git repository.", s.Type.RowLine, s.Text2).Wrap()
					return
				}
				for i, k := range st.list {
					row := ui.ButtonBase(c.Key(k.N)).Row().Gap(14).Padding(12, 0).AlignItems(ui.Start).Label(k.title())
					if row.Clicked() {
						a.Open(Route{Kind: routeCheckpoint, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness, N: k.N, Label: k.title()}, false)
					}
					row.Children(func() {
						dot := s.Text3
						if i == 0 {
							dot = s.Accent
						}
						ui.Box(c).Size(8, 8).Radius(4).Background(dot).Margin(7, 0, 0, 0).Shrink(0)
						ui.Column(c).Gap(2).Grow(1).Basis(0).Children(func() {
							s.Txt(c, k.title(), s.Type.RowName, s.Text).MaxLines(2).Ellipsis("...")
							parts := []string{"Checkpoint " + itoa(k.N)}
							if age := Age(a.now(), k.At, false); age != "" {
								parts = append(parts, age)
							}
							s.Txt(c, strings.Join(parts, " · "), s.Type.Meta, s.Text3).FontFeatures("tnum")
						})
					})
					s.Hairline(c, 22)
				}
			})
		})
	})
}

func (a *App) restoreSheet(c *ui.Context, s *Style, ask restoreAsk) {
	r := ask.r
	ui.Overlay(c, func() {
		w, h := c.Size()
		if ui.Box(c.Key("scrim")).Absolute().Left(0).Top(0).Size(w, h).Background(s.Scrim).Clicked() {
			a.restore = nil
		}
		sw := min(w, 560)
		_, _, bottom, _ := c.SafeArea()
		sheet := ui.Column(c.Key("restore-sheet")).Absolute().Left((w-sw)/2).Bottom(0).Width(sw).MaxHeight(h-48).
			Padding(10, 24, 24+bottom, 24).Gap(16).Background(s.Sheet).Radius(appui.SheetRadius, appui.SheetRadius, 0, 0)
		if !s.Dark {
			sheet.Shadow(0, -8, 40, -8, ui.RGBA(20, 20, 30, 0.18))
		} else {
			sheet.Border(1, s.Line)
		}
		sheet.Children(func() {
			ui.Row(c).Justify(ui.Center).Children(func() {
				ui.Box(c).Size(36, 5).Radius(2.5).Background(s.Line2)
			})
			s.Txt(c, "Restore checkpoint "+itoa(r.N)+"?", fontSheetT, s.Text).LetterSpacing(-0.5).Wrap()
			s.Txt(c, "The files of "+r.Title+" go back to this checkpoint. tuios saves the files as they are now in a new checkpoint first, so you can undo the restore.", appui.Font{Size: 16, Line: 22, Weight: 400}, s.Text2).Wrap()
			ui.Column(c).Gap(12).Children(func() {
				if s.Pill(c.Key("restore-yes"), "Restore", btnPrimary, 52).Clicked() {
					a.restore = nil
					a.restoreCheckpoint(r)
				}
				if s.Pill(c.Key("restore-no"), "Cancel", btnSecondary, 48).Clicked() {
					a.restore = nil
				}
			})
		})
	})
}

func (a *App) restoreCheckpoint(r Route) {
	go func() {
		var out struct {
			Safety struct {
				N int `json:"n"`
			} `json:"safety"`
		}
		p := ckParams(r)
		p["n"] = r.N
		err := a.B.Call(r.Machine, "restore-checkpoint", p, &out)
		a.pending <- func() {
			if err != nil {
				a.Toast("Not restored: " + err.Error())
				return
			}
			a.Toast("Restored checkpoint " + itoa(r.N) + ". Checkpoint " + itoa(out.Safety.N) + " holds the files from before.")
			if t := a.top(); t != nil && t.Kind == routeCheckpoint {
				a.Back()
			}
		}
		a.redraw()
	}()
}
