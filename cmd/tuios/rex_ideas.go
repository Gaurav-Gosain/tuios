package main

import (
	"bytes"
	"cmp"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"tuios.dev/cellstr"
)

func init() {
	rexPanels = append(rexPanels, rexPanelType{"ideas", "Ideas", "Send tasks from a Markdown checklist to an agent.", "file!", openIdeas})
	rexMoves = append(rexMoves, rexMove{"tick", "Tick an idea", "x"}, rexMove{"add", "Add an idea", "i"})
}

type rexAssignment struct{ ID, Label string }

type rexIdea struct {
	key, text string
	at        int
	tick      bool
}

type rexIdeas struct {
	rexRoster
	rows []rexIdea
}

func openIdeas(v *rexBlockView) rexPanel {
	a := &rexIdeas{}
	d := v.doc
	if !filepath.IsAbs(d.File) {
		d.problem = "Open the file with an absolute path."
		return a
	}
	if d.Assigned == nil {
		d.Assigned = map[string]rexAssignment{}
	}
	go v.watchDocument(d)
	a.start(v)
	return a
}

func (a *rexIdeas) load(d *rexDocument) {
	a.rows = nil
	counts := map[string]int{}
	for offset, line := 0, string(d.source); line != ""; {
		s, rest, _ := strings.Cut(line, "\n")
		item := strings.TrimLeft(s, " \t")
		if len(item) >= 7 && strings.ContainsAny(item[:1], "-*+") && item[1:3] == " [" && strings.ContainsAny(item[3:4], " xX") && item[4:6] == "] " {
			title := strings.TrimSpace(item[6:])
			counts[title]++
			a.rows = append(a.rows, rexIdea{strconv.Itoa(counts[title]) + "/" + title, plainLine(title), offset + len(s) - len(item) + 3, item[3] != ' '})
		}
		line = rest
		offset += len(s) + 1
	}
	d.Line = max(1, min(len(a.rows), d.Line))
}

func ideaFile(path string, src []byte, dst []byte) bool {
	fi, err := os.Lstat(path)
	if err != nil || !fi.Mode().IsRegular() {
		return false
	}
	got, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(got, src) {
		return false
	}
	return dst == nil || atomicfile.Write(path, dst, fi.Mode().Perm(), false) == nil
}

func (a *rexIdeas) write(v *rexBlockView, src, dst []byte) {
	d := v.doc
	if !ideaFile(d.File, src, dst) {
		v.note = "Cannot save. Check the file for edits."
		return
	}
	d.edits.Add(1)
	d.source = dst
	a.load(d)
}

func (v *rexBlockView) inputText(from rexCaller, title, button string, fn func(string)) {
	d := v.doc
	if from.Client != "" && v.prompt(from, map[string]any{"kind": "input", "title": plainLine(title), "confirm": button}) {
		d.asking = "input"
		d.reply = func(_ []string, text string) {
			if s := strings.TrimSpace(plainLine(text)); s != "" {
				fn(s)
			}
		}
	}
}

func (a *rexIdeas) move(v *rexBlockView, m string, from rexCaller) {
	d := v.doc
	v.navigate(m, len(a.rows))
	if m == "refresh" {
		v.refresh()
	}
	src := d.source
	if d.problem != "" || src == nil {
		return
	}
	if m == "add" {
		v.inputText(from, "Add an idea", "Add", func(text string) {
			end := "\n"
			if bytes.Contains(src, []byte("\r\n")) {
				end = "\r\n"
			}
			dst := bytes.Clone(src)
			if len(src) > 0 && src[len(src)-1] != '\n' {
				dst = append(dst, end...)
			}
			a.write(v, src, append(dst, "- [ ] "+text+end...))
			d.Line = max(1, len(a.rows))
		})
		return
	}
	if len(a.rows) == 0 {
		return
	}
	row := a.rows[d.Line-1]
	switch m {
	case "tick":
		if from.Client == "" {
			return
		}
		dst := bytes.Clone(src)
		dst[row.at] = 'x'
		if row.tick {
			dst[row.at] = ' '
		}
		a.write(v, src, dst)
	case "answer":
		var chosen []rexIdea
		for _, r := range a.rows {
			if r.tick {
				chosen = append(chosen, r)
			}
		}
		if len(chosen) == 0 {
			chosen = []rexIdea{row}
		}
		var labels []string
		var targets []rexTarget
		for _, t := range a.targets {
			if t.state == "blocked" {
				continue
			}
			targets = append(targets, t)
			labels = append(labels, t.label()+" / "+t.source)
		}
		if len(labels) == 0 {
			v.note = "No agent is ready. Check Inbox."
			return
		}
		v.pick(from, "Send "+strconv.Itoa(len(chosen))+" to which agent?", labels, func(i int) {
			if !ideaFile(d.File, src, nil) {
				v.note = "The list changed. Select again."
				return
			}
			text := "Please work on these tasks."
			for _, r := range chosen {
				text += "\n- " + r.text
			}
			t := targets[i]
			v.sendTarget(t, text, func() {
				for _, r := range chosen {
					d.Assigned[r.key] = rexAssignment{t.id, t.label()}
				}
			})
		})
	}
}

func (v *rexBlockView) sendTarget(t rexTarget, text string, sent func()) {
	v.sending = true
	go func() {
		ok := t.send(text)
		v.feed <- func() {
			if v.views[v.id] != v {
				return
			}
			v.sending = false
			v.note = "Cannot send. Check the agent."
			if ok {
				if sent != nil {
					sent()
				}
				v.note = "Sent to " + t.label() + "."
			}
			v.doc.request()
			v.draw()
		}
	}()
}

func (a *rexIdeas) draw(v *rexBlockView, w, h int) {
	d := v.doc
	checked := 0
	for _, r := range a.rows {
		if r.tick {
			checked++
		}
	}
	v.chrome("Ideas", strconv.Itoa(checked)+" of "+strconv.Itoa(len(a.rows))+" ticked", 0)
	v.text(2, 4, w-4, plainLine(filepath.Base(d.File)), v.bold)
	if len(a.rows) == 0 {
		v.text(2, 6, w-4, cmp.Or(d.problem, "Add an idea to start the list."), v.dim)
	}
	split := 0
	if w >= 110 {
		split = w / 2
		v.text(split, 4, w-split-2, "Current step", v.bold)
	}
	v.page = max(1, (h-10)/3)
	start := max(0, min(len(a.rows)-v.page, d.Line-1-v.page/2))
	for i := start; i < min(len(a.rows), start+v.page); i++ {
		r := a.rows[i]
		y := 6 + (i-start)*3
		st, dim := v.row(1, y, w-2, 2, i+1)
		mark := "[ ]"
		if r.tick {
			mark = "[x]"
		}
		v.text(2, y, 3, mark, st)
		room := w - 9
		if split > 0 {
			room = split - 9
		}
		v.text(7, y, room, r.text, st)
		info := "Unassigned"
		delta := ""
		if dest, ok := d.Assigned[r.key]; ok {
			info = dest.Label + " · Sent"
			for _, t := range a.targets {
				if t.id == dest.ID {
					info = t.label() + " · " + t.state
					if w < 54 {
						info = t.name + " · " + t.state
					}
					if split > 0 {
						v.text(split, y, w-split-3, t.task, dim)
						v.text(split, y+1, w-split-20, t.source, dim)
					}
					delta = t.delta
					break
				}
			}
		}
		v.text(7, y+1, room-cellstr.Width(delta)-1, info, dim)
		v.text(w-2-cellstr.Width(delta), y+1, cellstr.Width(delta), delta, dim)
	}
	v.status(w, h, "Counts show the agent's worktree.")
	x := v.action(2, "x", "Tick", "tick")
	x = v.action(x, "i", "Add", "add")
	x = v.action(x, "Enter", "Send", "answer")
	if w >= 60 {
		v.action(x, "r", "Refresh", "refresh")
	}
}
