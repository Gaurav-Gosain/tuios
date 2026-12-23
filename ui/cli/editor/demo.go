package editor

import (
	"bytes"
	"slices"
	"strings"

	"tuios.dev/loom"
	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

var neverReleased = map[string]string{"card": "border", "stat": "big", "bar": "axis"}

// tidy cleans a file of the first demo of the editor. It wrote attributes
// and a role that no released tuios knows. Any other file comes back as it is.
func tidy(src []byte) []byte {
	l := tml.PersonLimits()
	root, err := tml.ParseXML(src, &tml.ParseOptions{Limits: &l})
	if err != nil {
		return src
	}
	type span struct{ from, to int }
	var cut []span
	tint := false
	root.Walk(func(n *tml.Node, _ string) bool {
		for _, a := range n.Attrs {
			if neverReleased[n.Type] == a.Name {
				if from, to, ok := attrAt(src, a.Pos.Offset, a.Name); ok {
					cut = append(cut, span{from, to})
				}
			}
			tint = tint || a.Name == "role" && n.AttrString("role") == "info-tint"
		}
		return true
	})
	if len(cut) == 0 && !tint {
		return src
	}
	slices.SortFunc(cut, func(a, b span) int { return b.from - a.from })
	out := bytes.Clone(src)
	for _, c := range cut {
		out = slices.Delete(out, c.from, c.to)
	}
	out = bytes.ReplaceAll(out, []byte(`role="info-tint"`), []byte(`role="info"`))
	d, err := edit.Open(out)
	if err != nil || d.Root().AttrString("id") == "" && d.Set("", "id", loom.AppID) != nil {
		return src
	}
	return d.Source()
}

func attrAt(src []byte, at int, name string) (from, to int, ok bool) {
	if at < 0 || at >= len(src) || !bytes.HasPrefix(src[at:], []byte(name)) {
		return 0, 0, false
	}
	open := bytes.IndexAny(src[at:], `"'`)
	if open < 0 || strings.Trim(string(src[at+len(name):at+open]), " \t\r\n") != "=" {
		return 0, 0, false
	}
	open += at
	end := bytes.IndexByte(src[open+1:], src[open])
	if end < 0 {
		return 0, 0, false
	}
	for at > 0 && strings.IndexByte(" \t\r\n", src[at-1]) >= 0 {
		at--
	}
	return at, open + end + 2, true
}
