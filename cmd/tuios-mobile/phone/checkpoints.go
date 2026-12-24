//go:build mygo0

package phone

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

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
					st.err = refusedWords(r.Machine, "list", err)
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
					s.press(row)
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
					if i < len(st.list)-1 {
						s.Hairline(c, 22)
					}
				}
			})
		})
	})
}

func (a *App) restoreSheet(c *ui.Context, s *Style, ask restoreAsk) {
	r := ask.r
	cancel := func() { a.restore = nil }
	a.sheetFrame(c, s, sheetSpec{key: "restore", width: askWidth, pad: 24, gap: 14, close: cancel}, func(float32) {
		s.Txt(c, "Restore checkpoint "+itoa(r.N)+"?", fontAskT, s.Text).LetterSpacing(-0.3).Wrap()
		s.Txt(c, "The files of "+r.Title+" go back to this checkpoint. tuios saves the files as they are now in a new checkpoint first, so you can undo the restore.", s.Type.RowLine, s.Text2).Wrap()
		if s.choices(c, "restore", "Restore", false, cancel) {
			a.restore = nil
			a.restoreCheckpoint(r)
		}
	})
}

func (a *App) restoreCheckpoint(r Route) {
	if !a.may(r.Machine, "write") {
		return
	}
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
				go a.fail(r.Machine, "Not restored", err)
				return
			}
			a.Toast("Restored checkpoint " + itoa(r.N) + ". Checkpoint " + itoa(out.Safety.N) + " holds the files from before.")
			if t := a.top(); t != nil && t.Kind == routeCheckpoint {
				a.leavePage()
			}
		}
		a.redraw()
	}()
}
