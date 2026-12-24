//go:build linux

package atspi

import (
	"slices"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/a11y"
)

const (
	claimWait   = 150 * time.Millisecond
	readerWait  = 500 * time.Millisecond
	releaseWait = 250 * time.Millisecond
)

func (b *Bridge) claim(cur *a11y.Tree) {
	if !cur.Own {
		return
	}
	b.tried = true
	host, ok := b.findHost()
	if !ok {
		return
	}
	b.host = host
	b.moveFocus(cur)
}

func (b *Bridge) moveFocus(cur *a11y.Tree) {
	if b.held != "" && b.held != cur.Focus {
		b.emit(b.held, "Object", "StateChanged", "focused", 0, nil)
	}
	b.held = cur.Focus
	b.emit(b.held, "Object", "StateChanged", "focused", 1, nil)
}

func (b *Bridge) release(cur *a11y.Tree) bool {
	if b.held == "" {
		return false
	}
	if _, _, ok := cur.Find(b.held); !ok {
		b.moveFocus(cur)
	}
	b.emit(b.held, "Object", "ActiveDescendantChanged", "", 0, b.host)
	b.held = ""
	return true
}

func (b *Bridge) emitText(old, cur *a11y.Tree) {
	n, _, ok := cur.Find(cur.Focus)
	was, _, had := old.Find(cur.Focus)
	if !ok || !had || n.Role != a11y.RoleTerminal || n.Text == "" || was.Text == "" {
		return
	}
	if n.Text != was.Text && len(cur.Output)+cur.More == 0 {
		at, del, ins := textChange(was, n)
		if len(del) > 0 {
			b.emit2(n.ID, "Object", "TextChanged", "delete", int32(at), int32(len(del)), string(del))
		}
		if len(ins) > 0 {
			b.emit2(n.ID, "Object", "TextChanged", "insert", int32(at), int32(len(ins)), string(ins))
		}
	}
	if n.Caret != was.Caret {
		b.emit(n.ID, "Object", "TextCaretMoved", "", int32(n.Caret), nil)
	}
}

func textChange(was, now *a11y.Node) (at int, del, ins []rune) {
	old, cur := []rune(was.Text), []rune(now.Text)
	if was.Top < 0 && now.Top >= 0 {
		lo, hi := min(now.Caret, len(cur)), min(now.Caret, len(cur))
		for lo > 0 && cur[lo-1] != '\n' {
			lo--
		}
		for hi < len(cur) && cur[hi] != '\n' {
			hi++
		}
		return lo, nil, cur[lo:hi]
	}
	if was.Top >= 0 {
		for n := now.Top - was.Top; n > 0; n-- {
			i := slices.Index(old, '\n')
			if i < 0 {
				return 0, nil, nil
			}
			old = old[i+1:]
		}
	}
	for at < len(old) && at < len(cur) && old[at] == cur[at] {
		at++
	}
	i, j := len(old), len(cur)
	for i > at && j > at && old[i-1] == cur[j-1] {
		i, j = i-1, j-1
	}
	return at, old[at:i], cur[at:j]
}
