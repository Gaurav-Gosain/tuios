package main

import (
	"cmp"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/dirwatch"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"tuios.dev/cellstr"
	"tuios.dev/ui/hit"
)

type rexPanel interface {
	draw(*rexBlockView, int, int)
	move(*rexBlockView, string, rexCaller)
	agents() bool
	changed(*rexBlockView)
}

type rexPanelType struct {
	name, title, desc, options string
	open                       func(*rexBlockView) rexPanel
}

var rexPanels []rexPanelType

func (p rexPanelType) flavor() map[string]any {
	props := map[string]any{}
	var required []string
	for k := range strings.FieldsSeq(p.options) {
		name := strings.TrimSuffix(k, "!")
		props[name] = map[string]any{"type": "string"}
		if k != name {
			required = append(required, name)
		}
	}
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return map[string]any{"name": p.name, "title": p.title, "description": p.desc, "ui": []string{"terminal"}, "bound_actions": true, "options_schema": schema}
}

func (d *rexDocument) request() { dirwatch.Nudge(d.reload) }

func (v *rexBlockView) runPanel(read func() func()) {
	d := v.doc
	go func() {
		for {
			select {
			case <-d.stop:
				return
			case <-d.reload:
			}
			apply := read()
			if apply == nil {
				return
			}
			select {
			case <-d.stop:
				return
			case v.feed <- func() {
				if v.views[v.id] == v {
					apply()
					v.draw()
				}
			}:
			}
		}
	}()
	d.request()
}

func (o rexFileOptions) call(method string, args map[string]any, out any) bool {
	c, err := rexPaneClient(o.Host)
	if err != nil {
		return false
	}
	defer c.Close()
	if o.Window != "" {
		args["window"] = o.Window
	}
	if o.Session != "" {
		args["session"] = o.Session
	}
	raw, err := c.Call(method, args)
	return err == nil && (out == nil || jsonx.Unmarshal(raw, out) == nil)
}

func (v *rexBlockView) pick(from rexCaller, title string, labels []string, ok func(int)) {
	if from.Client == "" || v.doc.asking != "" || v.sending {
		return
	}
	var items []map[string]any
	for i, l := range labels {
		items = append(items, map[string]any{"id": strconv.Itoa(i + 1), "title": plainLine(l)})
	}
	if v.prompt(from, map[string]any{"kind": "pick", "title": plainLine(title), "items": items}) {
		v.doc.asking = "pick"
		v.doc.reply = func(ids []string, _ string) {
			if len(ids) != 1 {
				return
			}
			n, err := strconv.Atoi(ids[0])
			if err == nil && n >= 1 && n <= len(labels) {
				ok(n - 1)
			}
		}
	}
}

func (v *rexBlockView) action(x int, key, label, method string) int {
	for i, m := range rexMoves {
		if method == m.method {
			return v.hint(x, v.frame.Buf.H-2, i, key, " "+label)
		}
	}
	return x
}

func (v *rexBlockView) status(w, h int, s string) {
	v.text(2, h-4, w-4, cmp.Or(v.note, v.doc.problem, s), v.dim)
}

func (v *rexBlockView) navigate(method string, n int) {
	d := v.doc
	switch method {
	case "next":
		d.Line++
	case "previous":
		d.Line--
	case "more":
		d.Line += max(1, v.page)
	case "less":
		d.Line -= max(1, v.page)
	case "refresh":
		d.request()
	}
	d.Line = max(1, min(n, d.Line))
}

func (v *rexBlockView) row(x, y, w, h, n int) (uint16, uint16) {
	v.region(x, y, w, h, hit.Row, n)
	if n == v.doc.Line {
		v.fill(x, y, w, h, v.panel)
		v.text(x, y, 1, "▎", v.key)
		return v.key, v.muted
	}
	return v.bold, v.dim
}

func rexAlignedDelta(delta string, width int) string {
	added, removed, ok := strings.Cut(delta, "  ")
	if !ok {
		return delta
	}
	return added + "  " + strings.Repeat(" ", max(0, width-len(removed))) + removed
}

func (v *rexBlockView) fileDelta(end, y int, added, removed, total int, style uint16) int {
	delta := rexAlignedDelta(rexDelta(added, removed), len("−")+len(strconv.Itoa(total)))
	width := cellstr.Width(delta)
	v.text(end-width, y, width, delta, style)
	return end - width
}

func rexDelta(added, removed int) string {
	return "+" + strconv.Itoa(added) + "  −" + strconv.Itoa(removed)
}
