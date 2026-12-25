package appui

import (
	"slices"
	"sort"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Tier orders what needs the person: a blocked or failed agent first, then
// mail, then every other item.
type Tier int

// The tiers.
const (
	TierState Tier = iota
	TierMail
	TierItem
)

// Need is one thing that waits for the person: an agent, an Inbox item, or
// an agent with the item about it.
type Need struct {
	// Agent is the agent's index in the list Needs read, or -1 for an item
	// with no agent of this machine.
	Agent int
	Item  *dc.AttentionItem
	Tier  Tier
	// Since is when the wait started, in unix nanoseconds.
	Since int64
}

// NeedsItem reports whether an Inbox item waits for the person: it is not
// snoozed, a finished turn, a notice, mail waiting for its machine, or a
// question that the agent which started this one may still answer.
func NeedsItem(it *dc.AttentionItem) bool {
	return it.SnoozedUntil == 0 && it.WithParentUntil == 0 && !IsNotice(it) &&
		it.Kind != dc.AttentionFinished && it.Kind != dc.AttentionOutbox
}

// DraftHeld is what tuios says of a queued message that waits because the
// person has text in the prompt box.
const DraftHeld = "your draft is in the prompt box"

// IsNotice reports whether the item is about something that no agent waits
// for. A tuios from before the kind AttentionNotice sent a queued message that
// waits as a question, so those are known by their words.
func IsNotice(it *dc.AttentionItem) bool {
	if it.Kind != dc.AttentionQuestion || it.Queued != "" || it.RequestID != "" {
		return it.Kind == dc.AttentionNotice
	}
	return it.Summary == DraftHeld ||
		strings.HasPrefix(it.Summary, "Your queued message waits: ") ||
		strings.HasPrefix(it.Summary, "Your queued message was typed, but ")
}

// WithParent reports whether the agent that started ag may still answer its
// question. The person hears of the question only when that time ends.
func WithParent(ag dc.Agent, items []dc.AttentionItem) bool {
	return slices.ContainsFunc(items, func(it dc.AttentionItem) bool {
		return it.WithParentUntil != 0 && it.Host == ag.Host && it.Session == ag.Session && it.Window == ag.Window
	})
}

// Needs merges the agents that wait or failed with the open Inbox items. The
// first item about an agent of this machine joins that agent's need, mail
// last. Each other item is a need of its own. The list is in tier order, the
// longest wait first within a tier.
func Needs(agents []dc.Agent, items []dc.AttentionItem) []Need {
	byKey := make(map[string]int, len(agents))
	for i, ag := range agents {
		if ag.Host == "" {
			byKey[ag.Session+"\x00"+ag.Window] = i
		}
	}
	at := map[int]int{}
	var out []Need
	for i, ag := range agents {
		if ag.State == dc.AgentNeedsInput && !WithParent(ag, items) || ag.State == dc.AgentErrored {
			at[i] = len(out)
			out = append(out, Need{Agent: i, Tier: TierState, Since: ag.StateAt})
		}
	}
	order := make([]*dc.AttentionItem, 0, len(items))
	for _, mail := range []bool{false, true} {
		for i := range items {
			if it := &items[i]; NeedsItem(it) && (it.Kind == dc.AttentionMail) == mail {
				order = append(order, it)
			}
		}
	}
	for _, it := range order {
		tier := TierItem
		switch it.Kind {
		case dc.AttentionMail:
			tier = TierMail
		case dc.AttentionErrored:
			tier = TierState
		}
		idx := -1
		if it.Window != "" && it.Host == "" {
			if j, ok := byKey[it.Session+"\x00"+it.Window]; ok {
				idx = j
			}
		}
		if idx < 0 {
			out = append(out, Need{Agent: -1, Item: it, Tier: tier, Since: it.Since})
			continue
		}
		if k, ok := at[idx]; ok {
			n := &out[k]
			n.Item = it
			n.Tier = min(n.Tier, tier)
			if it.Since > 0 && (n.Since == 0 || it.Since < n.Since) {
				n.Since = it.Since
			}
			delete(at, idx)
			continue
		}
		out = append(out, Need{Agent: idx, Item: it, Tier: tier, Since: it.Since})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Tier != out[j].Tier {
			return out[i].Tier < out[j].Tier
		}
		return out[i].Since < out[j].Since
	})
	return out
}

// Group is a section of the Agents list.
type Group int

// The groups, in the order the list shows them.
const (
	// GroupNeeds are the agents that wait for the person or failed.
	GroupNeeds Group = iota
	// GroupWorking are the agents at work.
	GroupWorking
	// GroupDone are the agents that finished a turn the person has not
	// seen.
	GroupDone
	// GroupQuiet are the rest: at rest and seen, or put away.
	GroupQuiet
)

const agentDone = "done"

// GroupOf is the group of an agent with the open item about it, or nil.
// Every agent has one. A snoozed item, which NeedsItem leaves out, takes a
// waiting agent out of GroupNeeds as it does out of the Inbox.
func GroupOf(ag dc.Agent, it *dc.AttentionItem) Group {
	waits := ag.State == dc.AgentNeedsInput || ag.State == dc.AgentErrored
	if it != nil && it.Kind != dc.AttentionMail {
		if NeedsItem(it) {
			return GroupNeeds
		}
		waits = waits && it.SnoozedUntil == 0
	}
	switch {
	case waits:
		return GroupNeeds
	case ag.State == dc.AgentWorking:
		return GroupWorking
	case ag.Settled:
		return GroupQuiet
	case ag.State == agentDone || ag.FinishedUnread && ag.State != dc.AgentUnknown:
		return GroupDone
	}
	return GroupQuiet
}

// Snoozable reports whether the person can snooze the item: not an
// approval, plan or question a hook holds for an answer, not mail that
// waits for its machine, and not an item of a machine that cannot be
// reached. The computer refuses the rest with the same reasons.
func Snoozable(it *dc.AttentionItem) bool {
	if it == nil || it.SnoozedUntil != 0 || it.Stale {
		return false
	}
	switch it.Kind {
	case dc.AttentionPlan, dc.AttentionAsk, dc.AttentionOutbox, dc.AttentionHeldMail:
		return false
	case dc.AttentionApproval:
		return it.RequestID == ""
	}
	return true
}

// Answerable reports whether the person can answer the item from a
// decision card: an approval a hook holds, which names no edit or plan the
// card does not show.
func Answerable(it *dc.AttentionItem) bool {
	return it != nil && it.Kind == dc.AttentionApproval && it.RequestID != "" && !it.HeldEdit && it.PlanSHA == ""
}

// Inbox is the phone's Inbox screen in its order.
type Inbox struct {
	// Decision is the oldest approval the card can answer, or nil.
	Decision *Need
	// Waiting are the other needs that wait for the person.
	Waiting []Need
	// Working are the indexes of the agents at work, the longest first.
	Working []int
	// Failed are the needs of failed agents and errored items.
	Failed []Need
}

// Count is how many things wait for the person, as the Inbox badge shows.
func (b Inbox) Count() int {
	n := len(b.Waiting) + len(b.Failed)
	if b.Decision != nil {
		n++
	}
	return n
}

// BuildInbox sorts the agents and items into the Inbox sections.
func BuildInbox(agents []dc.Agent, items []dc.AttentionItem) Inbox {
	var b Inbox
	needs := Needs(agents, items)
	in := map[int]bool{}
	pick := -1
	for i, n := range needs {
		if n.Agent >= 0 {
			in[n.Agent] = true
		}
		if Answerable(n.Item) && (pick < 0 || n.Item.Since < needs[pick].Item.Since) {
			pick = i
		}
	}
	for i := range needs {
		n := needs[i]
		switch {
		case i == pick:
			b.Decision = &n
		case failed(agents, n):
			b.Failed = append(b.Failed, n)
		default:
			b.Waiting = append(b.Waiting, n)
		}
	}
	for i, ag := range agents {
		if (ag.State == dc.AgentWorking || ag.State == dc.AgentNeedsInput && WithParent(ag, items)) && !in[i] {
			b.Working = append(b.Working, i)
		}
	}
	sort.SliceStable(b.Working, func(i, j int) bool { return agents[b.Working[i]].StateAt < agents[b.Working[j]].StateAt })
	return b
}

func failed(agents []dc.Agent, n Need) bool {
	if n.Agent >= 0 && n.Tier == TierState && agents[n.Agent].State == dc.AgentErrored {
		return true
	}
	return n.Item != nil && n.Item.Kind == dc.AttentionErrored
}
