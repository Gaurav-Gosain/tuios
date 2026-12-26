package client

import (
	"log"
	"strconv"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

type reap struct {
	session string
	windows []exitedWindow
	end     bool
}

type exitedWindow struct {
	id, pty      string
	code, signal int
}

func exitedIn(wins []windowRow, shown int) (gone []exitedWindow, hide, end bool) {
	stays, staysShown := 0, false
	for _, w := range wins {
		if w.Exited && !w.KeepOpen && w.PTY != "" {
			gone = append(gone, exitedWindow{id: w.ID, pty: w.PTY, code: w.ExitCode, signal: w.Signal})
			continue
		}
		if w.Rail != "" {
			continue
		}
		stays++
		if w.Workspace == shown && !w.Scratch && w.Rail == "" && !w.Minimized {
			staysShown = true
		}
	}
	return gone, len(gone) > 0 && staysShown, len(gone) > 0 && stays == 0
}

func goneIDs(gone []exitedWindow) []string {
	out := make([]string, len(gone))
	for i, g := range gone {
		out[i] = g.id
	}
	return out
}

func (k *stateKeeper) forgetExits(live map[string]string) {
	for id := range k.closing {
		if _, ok := live[id]; !ok {
			delete(k.closing, id)
		}
	}
}

func (k *stateKeeper) reap(jobs []reap) {
	k.mu.Lock()
	jobs = sortx.DeleteFunc(jobs, func(j reap) bool {
		fresh := false
		for _, w := range j.windows {
			if !k.closing[w.id] {
				k.closing[w.id] = true
				fresh = true
			}
		}
		return !fresh
	})
	k.mu.Unlock()
	for _, j := range jobs {
		go func() {
			sure := k.stillExited(j.session, j.windows)
			if j.end && len(sure) == len(j.windows) {
				log.Printf("guios: ending session %s%s: its last panes exited (%s)", j.session, k.c.hostLabel(), exitList(j.windows))
				_, _ = k.c.verb("kill-session", map[string]any{"session": j.session})
				return
			}
			for _, w := range sure {
				log.Printf("guios: closing window %s (PTY %s) of session %s%s: its program %s", short(w.id), short(w.pty), j.session, k.c.hostLabel(), exitHow(w))
				_, _ = k.c.verb("close-window", map[string]any{"session": j.session, "window": w.id})
			}
		}()
	}
}

func (k *stateKeeper) stillExited(session string, want []exitedWindow) []exitedWindow {
	keep := func(w exitedWindow, why string) {
		log.Printf("guios: not closing window %s (PTY %s) of session %s%s: %s", short(w.id), short(w.pty), session, k.c.hostLabel(), why)
		k.mu.Lock()
		delete(k.closing, w.id)
		k.mu.Unlock()
	}
	raw, err := k.c.verb("list-windows", map[string]any{"session": session})
	if err != nil {
		for _, w := range want {
			keep(w, "list-windows failed: "+err.Error())
		}
		return nil
	}
	var wl struct {
		Windows []windowRow `json:"windows"`
	}
	_ = jsonx.Unmarshal(raw, &wl)
	var sure []exitedWindow
	for _, w := range want {
		i := -1
		for idx, r := range wl.Windows {
			if r.ID == w.id {
				i = idx
				break
			}
		}
		switch {
		case i < 0:
			k.mu.Lock()
			delete(k.closing, w.id)
			k.mu.Unlock()
		case wl.Windows[i].PTY != w.pty:
			keep(w, "its PTY is now "+short(wl.Windows[i].PTY))
		case !wl.Windows[i].Exited:
			keep(w, "the daemon no longer reports it exited")
		case wl.Windows[i].KeepOpen:
			keep(w, "it stays open after its program")
		default:
			sure = append(sure, w)
		}
	}
	return sure
}

func exitHow(w exitedWindow) string {
	if w.signal > 0 {
		return "was ended by signal " + strconv.Itoa(w.signal)
	}
	return "exited with code " + strconv.Itoa(w.code)
}

func exitList(ws []exitedWindow) string {
	s := ""
	for i, w := range ws {
		if i > 0 {
			s += ", "
		}
		s += short(w.id) + " " + exitHow(w)
	}
	return s
}

func (c *Client) hostLabel() string {
	if c.host == "" {
		return ""
	}
	return " on " + c.host
}

func short(id string) string {
	if len(id) > 8 {
		return id[:8]
	}
	return id
}
