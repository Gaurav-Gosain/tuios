package loom

import (
	"bytes"
	"strings"

	"tuios.dev/tml"
)

type nodeDiff struct {
	ptr string
	old *tml.Node
	new *tml.Node
}

// replaceIncremental updates the retained box tree in place when doc has the
// same shape as s.doc and only non-structural, non-dependency attributes or
// plain text changed. It returns false when a full rebuild is needed.
func (s *Surface) replaceIncremental(doc *tml.Node) bool {
	var diffs []nodeDiff
	var pathBuf [36]int
	if !diffTrees(s.doc, doc, pathBuf[:0], &diffs) {
		return false
	}
	if len(diffs) == 0 {
		if !s.rebindTree(s.doc, doc) {
			return false
		}
		s.doc = doc
		return true
	}
	targets := make([]*box, len(diffs))
	for i, d := range diffs {
		bs := s.byPtr[d.ptr]
		if len(bs) != 1 {
			return false
		}
		b := bs[0]
		if b == s.root || b.kind == listItem || formOf(b) != nil || !held(b) {
			return false
		}
		targets[i] = b
	}
	if !s.rebindTree(s.doc, doc) {
		return false
	}
	for _, d := range diffs {
		delete(s.cache, d.new)
	}
	s.doc = doc
	s.frameVars = nil
	s.replaceDirty = append(s.replaceDirty, targets...)
	return true
}

const maxIncrementalDiffs = 32

func diffTrees(oldN, newN *tml.Node, path []int, diffs *[]nodeDiff) bool {
	if oldN.IsText() != newN.IsText() || oldN.Type != newN.Type || len(oldN.Children) != len(newN.Children) {
		return false
	}
	if oldN.IsText() {
		return true
	}
	changed := false
	if !attrsEqual(oldN.Attrs, newN.Attrs) {
		if !incrementalAttrs(oldN, newN) {
			return false
		}
		changed = true
	}
	for i, oc := range oldN.Children {
		nc := newN.Children[i]
		if oc.IsText() || nc.IsText() {
			if !oc.IsText() || !nc.IsText() {
				return false
			}
			if oc.Text != nc.Text {
				if strings.ContainsAny(oc.Text, "{}") || strings.ContainsAny(nc.Text, "{}") {
					return false
				}
				if !incrementalNodeType(oldN.Type) {
					return false
				}
				changed = true
			}
			continue
		}
		if !diffTrees(oc, nc, append(path, i), diffs) {
			return false
		}
	}
	if changed {
		if len(*diffs) >= maxIncrementalDiffs {
			return false
		}
		*diffs = append(*diffs, nodeDiff{ptr: formatPath(path), old: oldN, new: newN})
	}
	return true
}

func incrementalNodeType(typ string) bool {
	switch typ {
	case "tml", "form", "data", "tab", "tabs", "column", "item":
		return false
	}
	return true
}

func incrementalAttrs(oldN, newN *tml.Node) bool {
	if !incrementalNodeType(oldN.Type) {
		return false
	}
	for i := range oldN.Attrs {
		oa := &oldN.Attrs[i]
		nv, ok := newN.Attr(oa.Name)
		if !ok || !valueEqual(oa.Value, nv) {
			if !incrementalAttr(oa.Name, oa.Value, nv, ok) {
				return false
			}
		}
	}
	for i := range newN.Attrs {
		na := &newN.Attrs[i]
		if _, ok := oldN.Attr(na.Name); !ok {
			if !incrementalAttr(na.Name, tml.Value{}, na.Value, true) {
				return false
			}
		}
	}
	return true
}

func incrementalAttr(name string, oldV, newV tml.Value, hasNew bool) bool {
	switch name {
	case "state", "id", "key", "each", "as", "if", "show",
		"items", "rows", "data", "values", "bind", "name", "open",
		"enter", "exit", "stagger", "skeleton",
		"on-press", "on-select", "on-key", "on-change", "on-submit",
		"accent":
		return false
	}
	if oldV.Kind == tml.KindString && strings.ContainsAny(oldV.Str, "{}") {
		return false
	}
	if hasNew && newV.Kind == tml.KindString && strings.ContainsAny(newV.Str, "{}") {
		return false
	}
	return true
}

func attrsEqual(a, b []tml.Attr) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Name != b[i].Name || !valueEqual(a[i].Value, b[i].Value) {
			return false
		}
	}
	return true
}

func valueEqual(a, b tml.Value) bool {
	if a.Kind != b.Kind {
		return false
	}
	switch a.Kind {
	case tml.KindBool:
		return a.Bool == b.Bool
	case tml.KindArray, tml.KindObject:
		return bytes.Equal(a.Raw, b.Raw)
	default:
		return a.Str == b.Str
	}
}

// rebindTree updates box.src pointers and s.cache keys from the old tree to
// the new same-shape tree without mutating anything until verified.
func (s *Surface) rebindTree(oldRoot, newRoot *tml.Node) bool {
	if s.root.src != oldRoot {
		return false
	}
	target := s.root
	if oldRoot.Type != "tml" {
		if len(s.root.kids) != 1 {
			return false
		}
		target = s.root.kids[0]
	}
	if !verifyRebind(target, oldRoot) {
		return false
	}
	var newCache map[*tml.Node]*compiled
	if len(s.cache) > 0 {
		newCache = make(map[*tml.Node]*compiled, len(s.cache))
	}
	s.root.src = newRoot
	applyRebind(target, oldRoot, newRoot, s.cache, newCache)
	if newCache != nil {
		s.cache = newCache
	}
	return true
}

func verifyRebind(b *box, oldN *tml.Node) bool {
	if b.src != oldN {
		return false
	}
	if len(b.kids) == 0 {
		return true
	}
	// Fast path: 1-to-1 match with oldN.Children.
	if len(b.kids) == len(oldN.Children) {
		match := true
		for i, k := range b.kids {
			if k.src != oldN.Children[i] {
				match = false
				break
			}
		}
		if match {
			for i, k := range b.kids {
				if !verifyRebind(k, oldN.Children[i]) {
					return false
				}
			}
			return true
		}
	}
	// General path: kids may skip <data>, text, or if="false", or repeat via each.
	ci := 0
	for _, k := range b.kids {
		if k.kind == listItem {
			return false
		}
		for ci < len(oldN.Children) && oldN.Children[ci] != k.src {
			ci++
		}
		if ci >= len(oldN.Children) {
			return false
		}
		if !verifyRebind(k, oldN.Children[ci]) {
			return false
		}
	}
	return true
}

func applyRebind(b *box, oldN, newN *tml.Node, oldCache, newCache map[*tml.Node]*compiled) {
	b.src = newN
	if newCache != nil {
		if c, ok := oldCache[oldN]; ok {
			newCache[newN] = c
		}
	}
	if len(b.kids) == 0 {
		return
	}
	if len(b.kids) == len(oldN.Children) {
		match := true
		for i, k := range b.kids {
			if k.src != oldN.Children[i] {
				match = false
				break
			}
		}
		if match {
			for i, k := range b.kids {
				applyRebind(k, oldN.Children[i], newN.Children[i], oldCache, newCache)
			}
			return
		}
	}
	ci := 0
	for _, k := range b.kids {
		for oldN.Children[ci] != k.src {
			ci++
		}
		applyRebind(k, oldN.Children[ci], newN.Children[ci], oldCache, newCache)
	}
}
