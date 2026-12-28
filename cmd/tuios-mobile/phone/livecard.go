package phone

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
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
	Mood livecard.State

	// Agents are the first of them, as the looks of the card draw them, and
	// More is how many are left out. Keys names the same agents. Side is the text beside Title when there
	// are several agents.
	Agents []livecard.Agent
	Keys   []AgentKey
	More   int
	Side   string
	// Known is false while the app has not read yet what an agent did.
	Known bool

	first      *LiveCard
	step, tail string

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

// CardFacts are what the lists of the machines do not say. Each may be nil.
type CardFacts struct {
	// Work is what the conversation of an agent says.
	Work func(AgentKey) Work
	// Ask is the question of an agent, or what came of its answer.
	Ask func(Row) *livecard.Ask
}

// Follows reports whether an agent works, or waits for the person in the
// middle of its work.
func Follows(ag dc.Agent) bool {
	return ag.State == dc.AgentWorking || ag.State == dc.AgentNeedsInput
}

// LiveCardOf says what the agents in keys do. An agent that is not in the
// lists of its machine any more is left out. The card has a line for each of the
// first lines agents.
func LiveCardOf(ms []Machine, keys []AgentKey, lines int, loc *time.Location, facts CardFacts) LiveCard {
	var list []followed
	for _, m := range ms {
		for i := range m.State.Agents {
			ag := m.State.Agents[i]
			if ag.Host == "" && slices.Contains(keys, AgentKey{m.Name, ag.Session, ag.Window}) {
				f := followed{Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt, Item: itemOf(m.State.Items, ag), Daemon: m.State.Daemon}, !m.State.Up}
				if ag.State == dc.AgentNeedsInput && appui.WithParent(ag, m.State.Items) {
					f.r.State = dc.AgentWorking
				}
				if f.needs() && f.r.Item != nil && f.r.Item.Since > 0 {
					f.r.Since = f.r.Item.Since
				}
				list = append(list, f)
			}
		}
	}
	slices.SortStableFunc(list, func(x, y followed) int {
		return cmp.Or(slices.Index(cardOrder, x.is())-slices.Index(cardOrder, y.is()), cmp.Compare(x.r.Since, y.r.Since))
	})
	c := LiveCard{Known: true, Mood: livecard.Ended}
	n := map[livecard.State]int{}
	quiet, silent := 0, 0
	var full, short, places []string
	for i, f := range list {
		is := f.is()
		n[is]++
		if i == 0 {
			c.Mood = is
		}
		switch {
		case is == livecard.Needs:
			c.Needs++
		case f.r.State == dc.AgentWorking:
			c.Working++
			if at := f.r.Agent.QuietSince; at != 0 {
				quiet++
				c.Quiet = max(c.Quiet, at)
			}
			if f.silent() != 0 {
				silent++
			}
		default:
			c.Ended++
		}
		if !slices.Contains(places, f.r.Machine) {
			places = append(places, f.r.Machine)
		}
		if i < livecard.MostAgents {
			a, known := f.agent(facts, loc)
			c.Agents, c.Keys, c.Known = append(c.Agents, a), append(c.Keys, f.key()), c.Known && known
		} else {
			c.More++
		}
		if i < lines {
			state := f.state(loc)
			short = append(short, f.r.Name()+": "+state)
			if step := f.step(); step != "" {
				state = step + ", " + strings.TrimPrefix(strings.ToLower(state[:1])+state[1:], "at work ")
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
	c.Chip = chips[c.Mood]
	if c.Working > 0 && silent == c.Working && c.Mood == livecard.Works || c.Mood == livecard.Lost && c.Working == 0 {
		c.Chip = "No news"
	}
	if len(list) == 0 {
		return c
	}
	if len(list) == 1 {
		c.one(list[0], loc)
		return c
	}
	c.first = &LiveCard{}
	c.first.one(list[0], loc)
	c.Title, c.Side = heads(n, len(list), places)
	if c.Needs == 1 {
		c.Open = list[0].key()
	}
	return c
}

var cardOrder = []livecard.State{livecard.Needs, livecard.Works, livecard.Lost, livecard.Stopped, livecard.Ended}

var chips = map[livecard.State]string{livecard.Needs: "Asks", livecard.Works: "At work", livecard.Lost: "Offline", livecard.Stopped: "Stopped", livecard.Ended: "Done"}

var restWords = map[livecard.State]string{livecard.Needs: "asking", livecard.Works: "at work", livecard.Lost: "without news", livecard.Stopped: "stopped", livecard.Ended: "done"}

func heads(n map[livecard.State]int, all int, places []string) (title, side string) {
	count := func(order ...livecard.State) string {
		var parts []string
		for _, s := range order {
			switch n[s] {
			case 0:
			case all:
				return itoa(all) + " agents " + restWords[s]
			default:
				parts = append(parts, itoa(n[s])+" "+restWords[s])
			}
		}
		return strings.Join(parts, ", ")
	}
	where := strings.Join(places, ", ")
	switch asks := n[livecard.Needs]; {
	case asks == all:
		return itoa(asks) + " need you", where
	case asks > 0:
		return plural(asks, "needs you", "need you"), count(livecard.Works, livecard.Lost, livecard.Stopped, livecard.Ended)
	}
	return count(livecard.Stopped, livecard.Ended, livecard.Works, livecard.Lost), where
}

func (f followed) is() livecard.State {
	switch {
	case f.needs():
		return livecard.Needs
	case f.r.State == dc.AgentWorking && !f.stale:
		return livecard.Works
	case f.r.State == dc.AgentWorking, f.r.State == dc.AgentUnknown:
		return livecard.Lost
	case f.r.State == dc.AgentErrored:
		return livecard.Stopped
	}
	return livecard.Ended
}

func (f followed) agent(facts CardFacts, loc *time.Location) (a livecard.Agent, known bool) {
	w := Work{Known: true}
	if facts.Work != nil {
		w = facts.Work(f.key())
	}
	a = livecard.Agent{Name: f.r.Name(), Where: onWord(f.r.Session(), f.r.Machine), State: f.is(), Since: f.r.Since / int64(time.Millisecond),
		Step: stepOf(f, w), Plan: w.Plan, Changes: w.Changes, Say: w.Say}
	if at := f.silent(); at != 0 && a.State == livecard.Works {
		a.Step = &livecard.Step{Kind: livecard.Other, Text: quietWords(at, loc)}
	}
	if a.State == livecard.Works && w.Start > 0 && w.Start < a.Since {
		a.Since = w.Start
	}
	if (a.State == livecard.Ended || a.State == livecard.Stopped) && w.Start > 0 && a.Since > w.Start {
		a.Took = a.Since - w.Start
	}
	if a.State == livecard.Lost {
		a.Since = 0
	}
	if facts.Ask != nil {
		a.Ask = facts.Ask(f.r)
	}
	if f.stale && a.Ask != nil {
		a.Ask.May = nil
	}
	return a, w.Known
}

// Card is c in a look, for a system that lets the lock screen show what rule
// says.
func (c LiveCard) Card(look livecard.Look, rule LockRule, grey bool) livecard.Card {
	full := rule.Show == LockFull
	if c.first != nil && look != livecard.List {
		c.Title, c.Since, c.Side = c.first.Title, c.first.Since, c.others()
		c.Body, c.Short = c.first.words(look, c.Agents[0]), c.first.shortWords(c.Agents[0])
	} else if len(c.Agents) == 1 && c.More == 0 {
		c.Body, c.Short = c.words(look, c.Agents[0]), c.shortWords(c.Agents[0])
	}
	if look == livecard.List && c.Needs == 1 && len(c.Agents) > 1 && c.Agents[0].Ask != nil {
		a := c.Agents[0]
		_, rest, _ := strings.Cut(c.Body, "\n")
		c.Body = a.Name + ": " + cmp.Or(a.Ask.Note, a.Ask.Command, a.Ask.Part, a.Ask.Words) + "\n" + rest
	}
	if c.Since > 0 && len(c.Agents) > 0 && c.Agents[0].State == livecard.Works {
		c.Since = c.Agents[0].Since * int64(time.Millisecond)
	}
	out := livecard.Card{Look: look, Agents: c.Agents, More: c.More, Full: full, Grey: grey, Hidden: rule.Show == LockNothing,
		Title: c.Title, Side: c.Side, Body: c.Body, Short: c.Short, Chip: c.chip(look, full), Mood: c.Mood, Since: c.Since / int64(time.Millisecond)}
	if full {
		out.Short = c.Body
	}
	return out.Fit()
}

func (c LiveCard) words(look livecard.Look, a livecard.Agent) string {
	var out []string
	add := func(s string) {
		if s != "" {
			out = append(out, s)
		}
	}
	over := a.State == livecard.Ended || a.State == livecard.Stopped
	switch {
	case a.Ask != nil:
		add(a.Ask.Words)
		cmd := cmp.Or(a.Ask.Command, a.Ask.Part)
		if a.Ask.Shell && cmd != "" {
			cmd = "$ " + cmd
		}
		add(cmd)
		add(a.Ask.Note)
	case over || look == livecard.Tilly:
		add(a.Say)
	}
	if a.Ask == nil || a.State == livecard.Works {
		step := c.step
		if a.Step != nil && a.Step.Word != "" {
			step = strings.TrimSpace(a.Step.Word + " " + a.Step.Text)
		}
		if !over {
			add(step)
		}
		if p := a.Plan; p != nil && look != livecard.Tilly {
			add(planWords(p, over))
		}
		if d := a.Changes; d != nil {
			add(plural(d.Files, "file", "files") + ", +" + itoa(d.Added) + " −" + itoa(d.Removed))
		}
	}
	add(c.tail)
	return joinLines(out...)
}

func (c LiveCard) shortWords(a livecard.Agent) string {
	if a.Ask == nil || a.Ask.Short == "" || a.State != livecard.Needs {
		return c.tail
	}
	return joinLines(strings.ToUpper(a.Ask.Short[:1])+a.Ask.Short[1:], c.tail)
}

func joinLines(list ...string) string {
	return strings.Join(slices.DeleteFunc(list, func(s string) bool { return s == "" }), "\n")
}

func planWords(p *livecard.Plan, over bool) string {
	if p.At == 0 || over {
		return itoa(p.Done) + " of " + itoa(p.Total) + " steps done"
	}
	out := "Step " + itoa(p.At) + " of " + itoa(p.Total)
	if p.Now != "" {
		out += ", " + p.Now
	}
	return out
}

func (c LiveCard) others() string {
	n := len(c.Agents) + c.More - 1
	if n == c.Working && c.Mood != livecard.Works || n == c.Working-1 && c.Mood == livecard.Works {
		return itoa(n) + " more at work"
	}
	return "And " + itoa(n) + " more"
}

const chipName = 10

func (c LiveCard) chip(look livecard.Look, full bool) string {
	n := len(c.Agents) + c.More
	switch {
	case n == 0:
	case look == livecard.List && c.Mood == livecard.Needs && n > 1:
		return plural(c.Needs, "asks", "ask")
	case look == livecard.List && c.Mood == livecard.Works && n > 1:
		return itoa(c.Working)
	case c.Mood != livecard.Works || c.Chip != chips[livecard.Works]:
	case look == livecard.Task && c.Agents[0].Plan != nil:
		p := c.Agents[0].Plan
		return itoa(max(p.At, p.Done)) + "/" + itoa(p.Total)
	case look == livecard.Tilly && full && c.Agents[0].Step != nil:
		if s := c.Agents[0].Step; s.Kind == livecard.Edit && s.Text != "" && len(s.Text) <= chipName {
			return s.Text
		}
	}
	return c.Chip
}

func (c *LiveCard) one(f followed, loc *time.Location) {
	name := f.r.Name()
	c.Open, c.step = f.key(), f.step()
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
	var tail []string
	if at := f.silent(); at != 0 && !f.needs() && !f.stale {
		tail = append(tail, quietWords(at, loc))
	}
	if f.stale && (f.needs() || f.r.State == dc.AgentWorking) {
		tail = append(tail, f.r.Machine+" is not connected. This is what it said last.")
	}
	c.tail = joinLines(tail...)
	c.Body, c.Short = joinLines(c.step, c.tail), c.tail
}

func quietWords(at int64, loc *time.Location) string {
	return "No news since " + time.Unix(0, at).In(loc).Format("15:04")
}

// silent is when the agent said something last, or 0 while there is news of it.
// An agent whose helpers work is silent itself, and that is no news to tell.
func (f followed) silent() int64 {
	if runningHelpers(f.r.Agent) > 0 {
		return 0
	}
	return f.r.Agent.QuietSince
}

// runningHelpers is how many helpers work inside the agent.
func runningHelpers(ag *dc.Agent) int {
	n := 0
	for _, h := range ag.SubagentList {
		if h.State == "running" {
			n++
		}
	}
	return n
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
	case f.silent() != 0:
		return quietWords(f.silent(), loc)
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
