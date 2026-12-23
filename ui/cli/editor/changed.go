package editor

import (
	"bytes"
	"slices"

	"tuios.dev/tml"
)

const (
	restyled = iota + 1
	removed
	altered
	added
)

type difference struct {
	ptr  string
	rank int
}

func sameNode(a, b *tml.Node) bool {
	return a.Type == b.Type && a.Text == b.Text && sameAttrs(a, b) && slices.EqualFunc(a.Children, b.Children, sameNode)
}

func sameAttrs(a, b *tml.Node) bool {
	return slices.EqualFunc(a.Attrs, b.Attrs, func(x, y tml.Attr) bool { return x.Name == y.Name && x.Value.Text() == y.Value.Text() })
}

func differences(was, now *tml.Node, ptr string) []difference {
	if was.Type != now.Type || was.Text != now.Text {
		return []difference{{ptr, altered}}
	}
	var out []difference
	if ptr != "" && !sameAttrs(was, now) {
		rank := altered
		if isLayout(now.Type) {
			rank = restyled
		}
		out = append(out, difference{ptr, rank})
	}
	a, b := was.Children, now.Children
	from := 0
	for from < min(len(a), len(b)) && sameNode(a[from], b[from]) {
		from++
	}
	enda, endb := len(a), len(b)
	for enda > from && endb > from && sameNode(a[enda-1], b[endb-1]) {
		enda, endb = enda-1, endb-1
	}
	switch gone, come := enda-from, endb-from; {
	case gone == 0 && come == 0:
	case gone == 0:
		out = append(out, difference{childPtr(ptr, from), added})
	case come == 0:
		out = append(out, difference{childPtr(ptr, max(min(from, len(b)-1), 0)), removed})
	case gone == come && gone > 1 && sameNode(a[from], b[endb-1]):
		out = append(out, difference{childPtr(ptr, endb-1), added})
	case gone == come && gone > 1 && sameNode(a[enda-1], b[from]):
		out = append(out, difference{childPtr(ptr, from), added})
	default:
		for i := range come {
			if i < gone && a[from+i].Type == b[from+i].Type {
				out = append(out, differences(a[from+i], b[from+i], childPtr(ptr, from+i))...)
				continue
			}
			at, rank := childPtr(ptr, from+i), altered
			for k, c := range b[from+i].Children {
				if isLayout(b[from+i].Type) && i < gone && c.Type != a[from+i].Type {
					at, rank = childPtr(at, k), added
					break
				}
			}
			out = append(out, difference{at, rank})
		}
	}
	return out
}

func changedPart(was, now *tml.Node) string {
	best := difference{}
	for _, d := range differences(was, now, "") {
		if d.rank > best.rank && partOn(now, d.ptr) != "" {
			best = d
		}
	}
	if best.rank > removed {
		return partOn(now, best.ptr)
	}
	old, vals := stateOf(was).vals, stateOf(now).vals
	for _, key := range stateOf(now).keys {
		if v, ok := old[key]; ok && bytes.Equal(v, vals[key]) {
			continue
		}
		if in, _ := usesKey(now, key); len(in) > 0 {
			return partOn(now, in[0])
		}
	}
	return partOn(now, best.ptr)
}

func partOn(root *tml.Node, ptr string) string {
	n := root.At(ptr)
	if n == nil {
		return ""
	}
	at := ""
	for p := ptr; p != ""; p, _ = parentOf(p) {
		c := root.At(p)
		if c.IsText() || c.Type == "spacer" || c.Type == "data" || isLayout(c.Type) {
			continue
		}
		if at == "" || content(root, p) != p || c.Type == "list" || c.Type != "tabs" && tml.ContentOf(c.Type) != tml.ContentBlocks {
			at = p
		}
	}
	if at != "" || !isLayout(n.Type) && n.Type != "spacer" {
		return at
	}
	for _, i := range seen(n) {
		if in := partOn(root, childPtr(ptr, i)); in != "" {
			return in
		}
	}
	if up, i := parentOf(ptr); n.Type == "spacer" {
		for k := i - 1; k >= 0; k-- {
			if c := root.At(up).Children[k]; !c.IsText() && c.Type != "spacer" && c.Type != "data" {
				return partOn(root, childPtr(up, k))
			}
		}
	}
	return ""
}
