package session

import (
	"strings"
	"time"
)

type heldTold struct {
	token uint64
	until time.Time
}

func (e *thingHold) checkouts(f func(path string, i int) bool) bool {
	for i, thing := range e.Things {
		if kind, path, _ := strings.Cut(thing, ":"); kind == "checkout" && f(path, i) {
			return true
		}
	}
	return false
}

func (e *thingHold) tells(window string, reset bool) bool {
	was, told := e.told[window]
	return e.Number != 0 && e.Window != window && (reset || !told || !was.until.IsZero() && time.Now().After(was.until)) &&
		e.checkouts(func(string, int) bool { return true })
}

func (d *Daemon) heldNotice(window string, folder func() string, reset, lease bool, token uint64) (string, uint64) {
	h := &d.holds
	h.mu.Lock()
	idle := true
	for _, e := range h.things.list {
		idle = idle && !e.tells(window, reset)
	}
	h.mu.Unlock()
	if idle {
		return "", token
	}
	dir, verr := expandPath(folder())
	if verr != nil {
		return "", token
	}
	dir = realPath(dir)
	at := &thingHold{}
	at.add("file:" + dir)
	who := ""
	d.changeThings(func(int64) {
		for _, e := range h.things.list {
			if !e.tells(window, reset) || !e.checkouts(func(path string, i int) bool { return pathUnder(dir, path) || dirIn(e.dirs[i], at.dirs[0]) }) {
				continue
			}
			told := heldTold{}
			if lease {
				if token == 0 {
					token = e.Number
				}
				told = heldTold{token, time.Now().Add(noticeLease)}
			}
			if e.told == nil {
				e.told = map[string]heldTold{}
			}
			e.told[window], who = told, e.Label
			return
		}
	})
	if who == "" {
		return "", token
	}
	return "This checkout is held by " + plainLabel(who) + ". Do not commit or write in it now. To read why, run: tuios hold ls. To wait in line, run: tuios hold run checkout:. --reason TEXT -- COMMAND", token
}

func (d *Daemon) commitHeldNotice(window string, token uint64) (ok bool) {
	h := &d.holds
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.things.list {
		if t, told := e.told[window]; told && t.token == token {
			e.told[window], ok = heldTold{}, true
		}
	}
	return ok
}

func plainLabel(label string) string {
	n := 0
	return strings.Map(func(r rune) rune {
		if n++; n > 100 || !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(" ._-:@()", r)) {
			return -1
		}
		return r
	}, label)
}
