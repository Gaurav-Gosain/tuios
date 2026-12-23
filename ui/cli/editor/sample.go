package editor

import (
	"strconv"
	"strings"

	"tuios.dev/cell"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
)

const (
	sampleID    = "sample-"
	sampleKey   = "_sample"
	sampleMeans = "Sample means: made up, until you change it"
)

func isSample(n *tml.Node) bool { return strings.HasPrefix(n.AttrString("id"), sampleID) }

func rowsAttr(n *tml.Node) string {
	switch n.Type {
	case "table":
		return "rows"
	case "list":
		return "items"
	case "bar", "line", "area", "pie":
		return "data"
	}
	return ""
}

func samplesIn(root, n *tml.Node) (made, all int) {
	n.Walk(func(c *tml.Node, _ string) bool {
		if c.IsText() {
			return true
		}
		switch c.Type {
		case "image":
			if all++; isSample(c) {
				made++
			}
		case "stat", "gauge", "progress":
			if _, _, _, ok := linkIn(c.AttrString("value")); ok {
				return true
			}
			if all++; isSample(c) {
				made++
			}
		}
		if rows, ok := rowsIn(root, c); ok {
			for _, r := range rows {
				if all++; r.sample() {
					made++
				}
			}
		}
		return true
	})
	return made, all
}

func (r *record) sample() bool { return string(r.vals[sampleKey]) == "true" }

func (r *record) mine() {
	if _, ok := r.vals[sampleKey]; !ok {
		return
	}
	delete(r.vals, sampleKey)
	keys := make([]string, 0, len(r.keys))
	for _, k := range r.keys {
		if k != sampleKey {
			keys = append(keys, k)
		}
	}
	r.keys = keys
}

func freshSample(root *tml.Node) string {
	used := map[string]bool{}
	root.Walk(func(n *tml.Node, _ string) bool {
		used[n.AttrString("id")] = true
		return true
	})
	for i := 1; ; i++ {
		if id := sampleID + strconv.Itoa(i); !used[id] {
			return id
		}
	}
}

func copySamples(d *edit.Doc, from, to string) error {
	var todo []string
	d.Root().At(from).Walk(func(n *tml.Node, rel string) bool {
		if isSample(n) {
			todo = append(todo, rel)
		}
		return true
	})
	for _, rel := range todo {
		if err := d.Set(to+rel, "id", freshSample(d.Root())); err != nil {
			return err
		}
	}
	return nil
}

func sampleWords(made, all, room int) string {
	if made == 0 {
		return ""
	}
	list := []string{"Sample"}
	if made < all {
		list = []string{strconv.Itoa(made) + " of " + strconv.Itoa(all) + " are samples", strconv.Itoa(made) + " samples", "Sample"}
	}
	for _, s := range list {
		if ui.Width(s) <= room {
			return s
		}
	}
	return ""
}

func (e *Editor) drawSamples() {
	m := marks{p: &e.p, sc: e.sc, root: e.doc.Root(), at: e.canvas, view: e.view, now: e.now(), why: e.why, pick: e.canOpen(), hit: e.markHit}
	if e.mode == trying {
		m.root = live(m.root, e.surf)
		m.sc = newScene(m.root, e.surf, e.canvas.W, e.canvas.H)
	} else if e.pasting() {
		m.skip = e.sel
	}
	m.draw()
}

func (e *Editor) drawSampleMeans(r cell.Rect) {
	if x := r.X + r.W - 3 - ui.Width(sampleMeans); e.sc.made > 0 && x > r.X+12 {
		e.p.text(x-1, r.Y, " "+sampleMeans+" ", e.p.h.dim, false)
	}
}
