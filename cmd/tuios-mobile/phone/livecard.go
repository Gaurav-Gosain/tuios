package phone

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

// AgentKey names an agent that the person follows on this device.
type AgentKey struct {
	Machine string `json:"machine"`
	Session string `json:"session"`
	Window  string `json:"window"`
}

// LiveCard is the one notification about the agents that work while nobody
// looks at the app. It has no text that changes with the time alone, so that
// nothing must wake the device to count.
type LiveCard struct {
	Title, Body string
	// Short is Body for a locked screen that shows no work of an agent.
	Short string
	// Chip is the text in the status bar. Android shows six characters in
	// full.
	Chip string
	// Since is when the only agent began, unix nanoseconds. The system counts
	// from it. It is 0 for several agents.
	Since int64

	// Mood is the state that matters most of all: needs, lost, works, stopped
	// or ended.
	Mood string

	Working, Needs, Ended int
	// Quiet is when the agents at work said something last, unix nanoseconds,
	// when all of them are quiet. It is 0 when one of them has news.
	Quiet int64
	// Open is the agent that a touch opens. It has no window when the touch
	// opens the list.
	Open AgentKey
}

const cardStep = 80

// OpenFollowed opens the page of an agent over Home. Without a window, or when
// the agent is gone, it shows Home. It is safe on any goroutine.
func (a *App) OpenFollowed(k AgentKey) {
	a.later(func() {
		a.newOpen.Set(false)
		if m := a.machineOf(k.Machine); m != nil && k.Window != "" {
			for i := range m.State.Agents {
				if ag := m.State.Agents[i]; ag.Host == "" && ag.Session == k.Session && ag.Window == k.Window {
					a.start(TabHome, routeOf(Row{Machine: k.Machine, Agent: &ag, State: ag.State, Item: itemOf(m.State.Items, ag)}))
					return
				}
			}
		}
		a.tab.Set(TabHome)
		a.routers[TabHome].Reset("/")
		a.look()
	})
}

type followed struct {
	r     Row
	stale bool
}

// Follows reports whether an agent works, or waits for the person in the
// middle of its work.
func Follows(ag dc.Agent) bool {
	return ag.State == dc.AgentWorking || ag.State == dc.AgentNeedsInput
}

// LiveCardOf says what the agents in keys do. An agent that is not in the
// lists of its machine any more is left out. The card has a line for each of the
// first lines agents.
func LiveCardOf(ms []Machine, keys []AgentKey, lines int, loc *time.Location) LiveCard {
	var list []followed
	for _, m := range ms {
		for i := range m.State.Agents {
			ag := m.State.Agents[i]
			if ag.Host == "" && slices.Contains(keys, AgentKey{m.Name, ag.Session, ag.Window}) {
				r := Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt, Item: itemOf(m.State.Items, ag)}
				list = append(list, followed{r, !m.State.Up})
			}
		}
	}
	rank := func(f followed) int {
		switch {
		case f.needs():
			return 0
		case f.r.State == dc.AgentWorking:
			return 1
		case f.r.State == dc.AgentErrored:
			return 2
		case f.r.State == dc.AgentUnknown:
			return 3
		}
		return 4
	}
	slices.SortStableFunc(list, func(x, y followed) int {
		if d := rank(x) - rank(y); d != 0 {
			return d
		}
		return cmp64(x.r.Since, y.r.Since)
	})
	var c LiveCard
	lost, failed, unknown, quiet := 0, 0, 0, 0
	var full, short []string
	for i, f := range list {
		switch rank(f) {
		case 0:
			c.Needs++
		case 1:
			c.Working++
			if f.stale {
				lost++
			}
			if at := f.r.Agent.QuietSince; at != 0 {
				quiet++
				c.Quiet = max(c.Quiet, at)
			}
		default:
			c.Ended++
			if f.r.State == dc.AgentErrored {
				failed++
			}
			if f.r.State == dc.AgentUnknown {
				unknown++
			}
		}
		if i < lines {
			state := f.state(loc)
			short = append(short, f.r.Name()+": "+state)
			if step := f.step(); step != "" {
				state = step + ", " + strings.ToLower(state[:1]) + state[1:]
			}
			full = append(full, f.r.Name()+": "+state)
		}
	}
	if n := len(list) - lines; n > 0 {
		more := "And " + itoa(n) + " more."
		full, short = append(full, more), append(short, more)
	}
	if quiet < c.Working {
		c.Quiet = 0
	}
	c.Body, c.Short = strings.Join(full, "\n"), strings.Join(short, "\n")
	switch {
	case c.Needs > 0:
		c.Chip, c.Mood = "Asks", "needs"
	case c.Working > 0 && c.Working == lost:
		c.Chip, c.Mood = "Offline", "lost"
	case c.Working > 0:
		c.Chip, c.Mood = "At work", "works"
		switch {
		case c.Quiet != 0:
			c.Chip = "Quiet"
		case c.Working > 1:
			c.Chip = itoa(c.Working) + " work"
		}
	case failed > 0:
		c.Chip, c.Mood = "Stopped", "stopped"
	case unknown > 0:
		c.Chip, c.Mood = "Quiet", "lost"
	default:
		c.Chip, c.Mood = "Done", "ended"
	}
	if len(list) == 1 {
		c.one(list[0], loc)
		return c
	}
	c.Title = c.counts(lost, unknown)
	if c.Needs == 1 {
		c.Open = list[0].key()
	}
	return c
}

func (c *LiveCard) one(f followed, loc *time.Location) {
	name := f.r.Name()
	where := onWord(f.r.Session(), f.r.Machine)
	c.Open, c.Body, c.Short = f.key(), where, where
	switch {
	case f.needs():
		c.Title = name + " needs you"
	case f.r.State == dc.AgentWorking && f.stale:
		c.Title = name + " was at work"
	case f.r.State == dc.AgentWorking:
		c.Title, c.Since = name+" is at work", f.r.Since
	case f.r.State == dc.AgentErrored:
		c.Title = name + " stopped with an error"
	case f.r.State == dc.AgentUnknown:
		c.Title = "No news from " + name
	default:
		c.Title = name + " finished"
	}
	if step := f.step(); step != "" {
		c.Body = step + "\n" + where
	}
	if at := f.r.Agent.QuietSince; at != 0 && !f.needs() && !f.stale {
		words := quietWords(at, loc)
		c.Body, c.Short = c.Body+"\n"+words, c.Short+"\n"+words
	}
	if f.stale && (f.needs() || f.r.State == dc.AgentWorking) {
		lost := f.r.Machine + " is not connected. This is what it said last."
		c.Body, c.Short = c.Body+"\n"+lost, c.Short+"\n"+lost
	}
}

func quietWords(at int64, loc *time.Location) string {
	return "Quiet since " + time.Unix(0, at).In(loc).Format("15:04")
}

func (c *LiveCard) counts(lost, unknown int) string {
	var parts []string
	say := func(n int, one, many string) {
		if n == 0 {
			return
		}
		words := itoa(n) + " " + many
		if n == 1 {
			words = "1 " + one
		}
		if len(parts) == 0 {
			noun := " agents "
			if n == 1 {
				noun = " agent "
			}
			words = strings.Replace(words, " ", noun, 1)
		}
		parts = append(parts, words)
	}
	say(c.Needs, "needs you", "need you")
	say(c.Working-lost, "is at work", "are at work")
	say(lost, "was at work", "were at work")
	if len(parts) == 0 {
		say(c.Ended-unknown, "stopped", "stopped")
		say(unknown, "is quiet", "are quiet")
	}
	return strings.Join(parts, ", ")
}

func (f followed) key() AgentKey {
	return AgentKey{f.r.Machine, f.r.Session(), f.r.Window()}
}

func (f followed) needs() bool {
	return f.r.State == dc.AgentNeedsInput || f.r.Item != nil && appui.NeedsItem(f.r.Item)
}

func (f followed) step() string {
	if f.needs() || f.r.State != dc.AgentWorking {
		return ""
	}
	step, _, _ := strings.Cut(strings.TrimSpace(f.r.Agent.Message), "\n")
	step = strings.TrimSuffix(step, ".")
	if now, _ := f.r.Agent.Meta[appui.MetaNow].(string); now != "" {
		tool, target, _ := strings.Cut(now, ": ")
		step = transcriptview.ActivityRow(tool, target)
	}
	if r := []rune(step); len(r) > cardStep {
		step = strings.TrimSpace(string(r[:cardStep])) + "..."
	}
	return step
}

func (f followed) state(loc *time.Location) string {
	at := ""
	if f.r.Since > 0 {
		at = " " + time.Unix(0, f.r.Since).In(loc).Format("15:04")
	}
	switch {
	case f.stale && Follows(*f.r.Agent):
		return "Not connected"
	case f.needs():
		return "Needs you"
	case f.r.Agent.QuietSince != 0:
		return quietWords(f.r.Agent.QuietSince, loc)
	case f.r.State == dc.AgentUnknown:
		return "No news"
	case f.r.State == dc.AgentWorking && at == "":
		return "At work"
	case f.r.State == dc.AgentWorking:
		return "At work since" + at
	case f.r.State == dc.AgentErrored:
		return "Stopped with an error" + strings.Replace(at, " ", " at ", 1)
	}
	return "Finished" + strings.Replace(at, " ", " at ", 1)
}
