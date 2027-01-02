package main

import (
	"cmp"
	"path/filepath"
	"strconv"
	"strings"

	"tuios.dev/cellstr"
)

func init() {
	rexPanels = append(rexPanels, rexPanelType{"agents", "Agents", "Follow agent activity and send a message.", "", openAgents})
}

type rexAgents struct {
	rexRoster
	cols int
}

func openAgents(v *rexBlockView) rexPanel {
	a := &rexAgents{}
	a.start(v)
	return a
}

func (a *rexAgents) move(v *rexBlockView, m string, from rexCaller) {
	d := v.doc
	switch m {
	case "forward":
		m = "next"
	case "back":
		m = "previous"
	case "previous":
		d.Line -= a.cols - 1
	case "next":
		d.Line += a.cols - 1
	case "refresh":
		v.refresh()
	}
	v.navigate(m, len(a.targets))
	if m != "answer" || len(a.targets) == 0 {
		return
	}
	t := a.targets[d.Line-1]
	if t.state == "blocked" || t.state == "needs_input" {
		v.note = "Answer this agent in Inbox."
		return
	}
	v.inputText(from, "Message for "+t.label()+" / "+t.source, "Send", func(text string) { v.sendTarget(t, text, nil) })
}

func (a *rexAgents) draw(v *rexBlockView, w, h int) {
	d := v.doc
	count := strconv.Itoa(len(a.targets)) + " agents"
	if len(a.targets) == 1 {
		count = "1 agent"
	}
	v.chrome("Agents", count, 0)
	a.cols = 1
	if w >= 80 {
		a.cols = 2
	}
	step := 7
	if w < 55 || w >= 80 && w < 114 {
		step = 8
	}
	v.page = max(1, (h-8)/step) * a.cols
	width := (w-2)/a.cols - 2
	if len(a.targets) == 0 {
		v.text(2, 4, w-4, "No agents yet. Start an agent.", v.dim)
	}
	v.navigate("", len(a.targets))
	start := max(0, min((len(a.targets)+a.cols-1)/a.cols-v.page/a.cols, (d.Line-1)/a.cols-v.page/a.cols/2)) * a.cols
	for i := start; i < min(len(a.targets), start+v.page); i++ {
		t := a.targets[i]
		x, y := 2+i%a.cols*(width+2), 4+(i-start)/a.cols*step
		v.fill(x, y, width, step-1, v.panel)
		v.row(x, y, width, step-1, i+1)
		age := (&rexQuestion{since: t.since}).age()
		state := strings.ReplaceAll(t.state, "_", " ")
		st := v.code
		if t.state == "blocked" || t.state == "needs_input" {
			st = v.literal
		}
		if t.state == "done" {
			st = v.good
		}
		if t.state == "error" || t.state == "errored" {
			st = v.bad
		}
		title := v.code
		if i+1 == d.Line {
			title = v.key
		}
		v.text(x+2, y+1, width-5-len(age), t.label(), title)
		v.text(x+width-2-len(age), y+1, len(age), age, v.muted)
		v.text(x+2, y+2, width-4, "● "+state+"  ·  "+t.source, st)
		lines := cellstr.Wrap(t.task, width-4, cellstr.WrapOptions{})
		for j := 0; j < min(len(lines), step-6); j++ {
			line := lines[j]
			if j == step-7 && j+1 < len(lines) {
				line += "…"
			}
			v.text(x+2, y+3+j, width-4, line, v.panel)
		}
		dir := t.folder
		if dir != "" {
			dir = filepath.Base(dir)
		}
		if t.branch != "" && t.branch != dir {
			dir = cmp.Or(dir, "Repository") + " / " + t.branch
		}
		delta := cellstr.Width(t.delta)
		v.text(x+2, y+step-3, width-5-delta, dir, v.muted)
		v.text(x+width-2-delta, y+step-3, delta, t.delta, v.code)
	}
	if d.Line > 0 && d.Line <= len(a.targets) {
		t := a.targets[d.Line-1]
		v.status(w, h, t.name+"  ·  "+cmp.Or(t.branch, t.source)+"  ·  "+strconv.Itoa(d.Line)+" of "+strconv.Itoa(len(a.targets)))
	}
	z := v.action(2, "Enter", "Message", "answer")
	z = v.action(z, "r", "Refresh", "refresh")
	if w >= 56 {
		z = v.action(z, "←", "Previous", "back")
		v.action(z, "→", "Next", "forward")
	}
}
