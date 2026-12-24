package editor

import (
	"encoding/json"
	"strconv"
	"strings"

	"tuios.dev/tml"
	"tuios.dev/tml/edit"
)

const rowBox = `row gap="2"`

func isBox(kind string) bool {
	switch kind {
	case "card", "bar", "line", "area", "pie", "gauge", "progress", "table", "list", "heatmap", "histogram", "input", "textarea":
		return true
	}
	return false
}

func fillWidth(d *edit.Doc, ptr string) error {
	n := d.Root().At(ptr)
	if n == nil || !isBox(n.Type) || n.AttrString("w") != "" {
		return nil
	}
	return d.Set(ptr, "w", "fill")
}

func open(d *edit.Doc, s slot) (string, error) {
	if s.wrap != "" {
		at, err := d.Wrap(s.parent, rowBox)
		if err != nil {
			return "", err
		}
		return at, fillWidth(d, childPtr(at, 0))
	}
	if s.cols > 0 {
		return s.parent, d.Set(s.parent, "cols", strconv.Itoa(s.cols))
	}
	return s.parent, nil
}

func settle(d *edit.Doc, ptr string) error {
	up, _ := parentOf(ptr)
	n := d.Root().At(up)
	if n == nil || n.Type != "row" && n.Type != "grid" {
		return nil
	}
	if gap := n.AttrString("gap"); elements(n) > 1 && (gap == "" || gap == "0") {
		if err := d.Set(up, "gap", "1"); err != nil {
			return err
		}
	}
	if n.Type == "grid" {
		return nil
	}
	return fillWidth(d, ptr)
}

func put(d *edit.Doc, p part, s slot) (string, error) {
	at := ""
	err := d.Group(func() error {
		parent, err := open(d, s)
		if err != nil {
			return err
		}
		text := p.tml
		if p.list != "" {
			key, err := newKept(d, p.list, json.RawMessage("[]"))
			if err != nil {
				return err
			}
			text = strings.ReplaceAll(text, p.list, key)
		}
		if at, err = d.Insert(parent, s.index, named(d.Root(), text)); err != nil {
			return err
		}
		return settle(d, at)
	})
	return at, err
}

func named(root *tml.Node, text string) string {
	used := map[string]bool{}
	root.Walk(func(n *tml.Node, _ string) bool {
		used[n.AttrString("name")] = true
		return true
	})
	name := "switch"
	for i := 2; used[name]; i++ {
		name = "switch" + strconv.Itoa(i)
	}
	text = strings.Replace(text, `id="sample-1"`, `id="`+freshSample(root)+`"`, 1)
	return strings.Replace(text, `name="switch"`, `name="`+name+`"`, 1)
}

func elements(n *tml.Node) int {
	k := 0
	for _, c := range n.Children {
		if !c.IsText() {
			k++
		}
	}
	return k
}

func leaveGrid(d *edit.Doc, ptr string) error {
	up, _ := parentOf(ptr)
	n := d.Root().At(up)
	if n == nil || n.Type != "grid" {
		return nil
	}
	if k := elements(n); k > 1 && n.AttrString("cols") == strconv.Itoa(k) {
		return d.Set(up, "cols", strconv.Itoa(k-1))
	}
	return nil
}

func sweep(d *edit.Doc, keep string) (string, error) {
	page := ""
	if kids := seen(d.Root()); len(kids) == 1 {
		page = childPtr("", kids[0])
	}
	for {
		found := ""
		d.Root().Walk(func(n *tml.Node, ptr string) bool {
			switch n.Type {
			case "row", "col", "grid":
				if found == "" && ptr != page && ptr != "" && ptr != keep && elements(n) == 0 && n.ID() == "" {
					found = ptr
				}
			}
			return true
		})
		if found == "" {
			return keep, nil
		}
		if err := d.Remove(found); err != nil {
			return keep, err
		}
		keep = shift(keep, found)
	}
}

func shift(ptr, removed string) string {
	up, i := parentOf(removed)
	rest, ok := strings.CutPrefix(ptr, up+"/children/")
	if !ok {
		return ptr
	}
	num, tail, _ := strings.Cut(rest, "/")
	k, err := strconv.Atoi(num)
	if err != nil || k <= i {
		return ptr
	}
	if tail != "" {
		tail = "/" + tail
	}
	return childPtr(up, k-1) + tail
}

func lonely(d *edit.Doc, ptr string) bool {
	up, _ := parentOf(ptr)
	n := d.Root().At(up)
	return n != nil && elements(n) == 1
}

func move(d *edit.Doc, ptr string, s slot) (string, error) {
	at := ptr
	err := d.Group(func() error {
		alone := lonely(d, ptr)
		if up, _ := parentOf(ptr); up != s.parent || s.wrap != "" {
			if err := leaveGrid(d, ptr); err != nil {
				return err
			}
		} else {
			s.cols = 0
		}
		parent, err := open(d, s)
		if err != nil {
			return err
		}
		if at, err = d.Move(ptr, parent, s.index); err != nil {
			return err
		}
		if err = settle(d, at); err != nil || !alone {
			return err
		}
		at, err = sweep(d, at)
		return err
	})
	return at, err
}

func drop(d *edit.Doc, ptr string) error {
	return d.Group(func() error {
		alone := lonely(d, ptr)
		if err := leaveGrid(d, ptr); err != nil {
			return err
		}
		if err := d.Remove(ptr); err != nil || !alone {
			return err
		}
		_, err := sweep(d, "")
		return err
	})
}

func double(d *edit.Doc, ptr string) (string, error) {
	at := ""
	err := d.Group(func() error {
		up, _ := parentOf(ptr)
		if n := d.Root().At(up); n != nil && n.Type == "grid" {
			if k := elements(n); k < 6 && n.AttrString("cols") == strconv.Itoa(k) {
				if err := d.Set(up, "cols", strconv.Itoa(k+1)); err != nil {
					return err
				}
			}
		}
		var err error
		if at, err = d.Duplicate(ptr); err != nil {
			return err
		}
		if err := settle(d, at); err != nil {
			return err
		}
		if err := ownKept(d, at); err != nil {
			return err
		}
		if err := ownRows(d, at); err != nil {
			return err
		}
		return copySamples(d, ptr, at)
	})
	return at, err
}

func takesRole(n *tml.Node) bool {
	if n == nil || n.IsText() || n.Type == "c" {
		return false
	}
	t, ok := tml.AttrTypeOf(n.Type, "role")
	return ok && t == tml.TRole
}

func colorable(n *tml.Node) bool {
	found := false
	n.Walk(func(c *tml.Node, _ string) bool {
		found = found || takesRole(c)
		return !found
	})
	return found
}

func recolor(d *edit.Doc, ptr, in, role string) error {
	return d.Group(func() error {
		olds := map[string]bool{}
		for _, p := range []string{ptr, in} {
			if r := d.Root().At(p).AttrString("role"); r != "" {
				olds[r] = true
			}
		}
		type change struct{ ptr, role string }
		var todo []change
		d.Root().At(ptr).Walk(func(n *tml.Node, rel string) bool {
			if !takesRole(n) {
				return true
			}
			has := n.AttrString("role")
			switch base, tint := strings.CutSuffix(has, "-tint"); {
			case ptr+rel == ptr || ptr+rel == in || olds[has]:
				todo = append(todo, change{ptr + rel, role})
			case tint && olds[base]:
				next := role + "-tint"
				if strings.HasPrefix(role, "series") {
					next = role
				}
				todo = append(todo, change{ptr + rel, next})
			}
			return true
		})
		for _, c := range todo {
			if err := d.Set(c.ptr, "role", c.role); err != nil {
				return err
			}
		}
		return nil
	})
}

func turnInto(d *edit.Doc, in string, l looks) error {
	inner, err := d.Inner(in)
	if err != nil {
		return err
	}
	n := d.Root().At(in)
	return d.Replace(in, l.make(n, seriesOf(n), inner))
}
