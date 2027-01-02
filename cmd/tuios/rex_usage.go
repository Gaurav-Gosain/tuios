package main

import (
	"cmp"
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/quota"
)

func init() {
	rexPanels = append(rexPanels, rexPanelType{"usage", "Usage", "Check your plans and when each limit resets.", "host", openUsage})
}

type rexUsage struct {
	list []quota.Reading
	at   time.Time
}

func openUsage(v *rexBlockView) rexPanel {
	u := &rexUsage{}
	d := v.doc
	host := d.Host
	v.runPanel(func() func() {
		var rows []quota.Reading
		msg := ""
		if host == "" {
			var local quota.Cache
			rows, _ = local.Plans(context.Background())
		} else {
			r := quota.Fetch([]quota.Request{{Host: host, Read: func() (json.RawMessage, error) {
				c, err := rexPaneClient(host)
				if err != nil {
					return nil, err
				}
				defer c.Close()
				return c.Call("pane-usage", map[string]any{"plans": true})
			}}})[0]
			rows = r.Quota
			if r.Err != nil {
				msg = "Cannot read plans. Check the link."
			}
		}
		return func() {
			d.problem = msg
			u.at = time.Now()
			u.list = rows
			v.navigate("", len(rows))
		}
	})
	return u
}

func (*rexUsage) agents() bool { return false }

func (*rexUsage) changed(*rexBlockView) {}

func (u *rexUsage) move(v *rexBlockView, m string, _ rexCaller) { v.navigate(m, len(u.list)) }

func rexReset(r quota.Reading, q *quota.Window) (string, time.Time) {
	reset := quota.LimitResetAt(q.Reset, r.At)
	if reset.IsZero() {
		return cmp.Or(plainLine(q.Reset), "Unknown"), reset
	}
	layout := "Jan 2 15:04"
	if reset.Local().Format("2006-01-02") == r.At.Local().Format("2006-01-02") {
		layout = "15:04"
	}
	return reset.Local().Format(layout), reset
}

func rexForecast(r quota.Reading, q *quota.Window, reset time.Time) string {
	if r.Stale {
		return "Old reading"
	}
	if r.Unverified {
		return "Unverified"
	}
	if q.Used >= 100 {
		return "Limit reached"
	}
	until, err := time.Parse(time.RFC3339, q.LastsUntil)
	if err != nil {
		return "Pace unknown"
	}
	if !reset.IsZero() && !until.Before(reset) {
		return "Lasts to reset"
	}
	return "Until " + until.Local().Format("Jan 2 15:04")
}

func (u *rexUsage) draw(v *rexBlockView, w, h int) {
	d := v.doc
	count := strconv.Itoa(len(u.list)) + " plans"
	if len(u.list) == 1 {
		count = "1 plan"
	}
	v.chrome("Usage", count, 0)
	if len(u.list) == 0 {
		msg := "Reading plans…"
		if !u.at.IsZero() {
			msg = cmp.Or(d.problem, "No readings. Sign in and refresh.")
		}
		v.text(2, 4, w-4, msg, v.dim)
	}
	height := 6
	if w < 72 {
		height = 8
	}
	v.page = max(1, (h-8)/height)
	start := max(0, min(len(u.list)-v.page, d.Line-1-v.page/2))
	now := time.Now()
	for i := start; i < min(len(u.list), start+v.page); i++ {
		r := u.list[i].Current(now)
		y := 4 + (i-start)*height
		title, sub := v.row(1, y, w-2, height-1, i+1)
		barStyle, track := v.accent, v.line
		if i+1 == d.Line {
			barStyle = v.key
			tab := v.frame.Buf.Tab
			style := tab.StyleOf(v.line)
			style.Bg = tab.StyleOf(v.panel).Bg
			track = tab.Style(style)
		}
		nameWidth := w - 6
		if w >= 72 {
			nameWidth = w - 40
			v.text(w-35, y, 13, "Resets", sub)
			v.text(w-20, y, 18, "At this pace", sub)
		}
		v.text(3, y, nameWidth, strings.TrimSpace(quota.Name(r.Harness)+"  "+plainLine(r.Model)), title)
		if r.Top() == nil {
			v.text(3, y+2, w-6, "No current reading. Refresh.", sub)
			continue
		}
		y += 2
		for _, q := range []*quota.Window{r.Short, r.Week} {
			if q == nil {
				continue
			}
			period := q.Period()
			if period == "the week" {
				period = "Week"
			}
			left := max(0, min(100, int(100-q.Used+0.5)))
			bar := w - 56
			if w < 72 {
				bar = w - 21
			}
			filled := bar * left / 100
			v.text(3, y, 5, period, sub)
			v.text(9, y, filled, strings.Repeat("━", max(0, filled)), barStyle)
			v.text(9+filled, y, bar-filled, strings.Repeat("━", max(0, bar-filled)), track)
			v.text(10+bar, y, 9, strconv.Itoa(left)+"% left", title)
			x := 21 + bar
			if w < 72 {
				x = 3
				y++
			}
			reset, at := rexReset(r, q)
			gap, end := 15, w-2
			if w < 72 && w >= 40 {
				reset = "Reset " + reset
				gap = 19
				if w < 42 {
					x, end = 2, w-1
				}
			}
			v.text(x, y, gap-1, reset, sub)
			v.text(x+gap, y, end-x-gap, rexForecast(r, q, at), sub)
			y += 2
		}
	}
	if !u.at.IsZero() && len(u.list) > 0 {
		v.status(w, h, cmp.Or(plainLine(d.Host), "Local")+"  ·  Updated "+u.at.Format("15:04"))
	}
	x := v.action(2, "r", "Refresh", "refresh")
	if len(u.list) > v.page {
		v.action(x, "↓", "Next", "next")
	}
}
