package app

import (
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"tuios.dev/cellstr"
)

const endedShown = 9

func (r ckRow) itemOrBatch() bool {
	return r.hasItem || r.kind == ckRowBatch
}

func (r ckRow) resumeBatchID() string {
	if !r.hasItem || r.agent >= 0 || r.item.Kind != session.AttentionResume || r.item.Host != "" || len(r.item.LeftOut) != 0 {
		return ""
	}
	return r.item.Batch
}

func groupEnded(rows []ckRow) []ckRow {
	groups := map[string][]ckRow{}
	for _, r := range rows {
		if id := r.resumeBatchID(); id != "" {
			groups[id] = append(groups[id], r)
		}
	}
	if len(groups) == 0 {
		return rows
	}
	out := make([]ckRow, 0, len(rows)+len(groups))
	for _, r := range rows {
		id := r.resumeBatchID()
		if id == "" {
			out = append(out, r)
			continue
		}
		members := groups[id]
		if len(members) == 0 {
			continue
		}
		delete(groups, id)
		if len(members) == 1 {
			out = append(out, r)
			continue
		}
		sortx.SortFunc(members, func(a, b ckRow) int {
			if risky := len(a.item.RiskyFlags) > 0; risky != (len(b.item.RiskyFlags) > 0) {
				if risky {
					return -1
				}
				return 1
			}
			return strings.Compare(inboxWho(a.item), inboxWho(b.item))
		})
		batch := make([]session.AttentionItem, len(members))
		for i, member := range members {
			batch[i] = member.item
		}
		out = append(out, ckRow{kind: ckRowBatch, group: r.group, agent: -1, key: "b:" + id, item: batch[0], batch: batch})
		out = append(out, members...)
	}
	return out
}

func (m *OS) selectedBatch() []session.AttentionItem {
	if r, ok := m.cockpitSelected(); ok {
		return r.batch
	}
	return nil
}

func endedTitle(batch []session.AttentionItem) string {
	return strconv.Itoa(len(batch)) + " agents ended"
}

func (m *OS) endedWhere(batch []session.AttentionItem, harness, place string) (string, string) {
	places := map[string]bool{}
	for _, it := range batch {
		if ckHarness(it.Harness) != harness {
			harness = ""
		}
		places[m.inboxWhere(it)] = true
	}
	if len(places) > 1 {
		place = strconv.Itoa(len(places)) + " sessions"
	}
	return harness, place
}

func (m *OS) batchVerb(batch []session.AttentionItem) string {
	if len(m.resumable(batch)) > 0 {
		return "Resume"
	}
	if slices.ContainsFunc(batch, func(it session.AttentionItem) bool { return it.WaitsFor == "memory" }) {
		return resumeWaitWords("memory")
	}
	return "Resuming"
}

func endedNames(batch []session.AttentionItem) string {
	names := make([]string, len(batch))
	for i, it := range batch {
		names[i] = inboxWho(it)
	}
	return strings.Join(names, ", ")
}

func resumeWaitWords(waits string) string {
	switch waits {
	case "":
		return ""
	case "memory":
		return "Waits for memory"
	}
	return "Waits for its turn"
}

func endedShort(why string) string {
	why = printableTitle(why)
	if strings.HasSuffix(why, "memory ran out") {
		return "Memory ran out"
	}
	for _, lead := range []string{"it was ", "it ended with ", "it "} {
		if rest, ok := strings.CutPrefix(why, lead); ok {
			return capitalize(rest)
		}
	}
	return capitalize(why)
}

func (m *OS) resumeRowWords(it session.AttentionItem) string {
	if w := resumeWaitWords(it.WaitsFor); w != "" {
		return w
	}
	if m.Inbox.agents.resuming[it.ID] {
		return "Resuming"
	}
	return ""
}

func (m *OS) endedDetail(batch []session.AttentionItem, width int) []string {
	shown := batch[:min(len(batch), endedShown)]
	var reasons [endedShown]string
	wide, reasonWidth := 0, 0
	for i, it := range shown {
		words := m.resumeRowWords(it)
		if words == "" {
			words = "The daemon stopped"
			if it.Ended != "" {
				words = endedShort(it.Ended)
			}
			if len(it.RiskyFlags) > 0 {
				words += ". Approvals off"
			}
			if it.NewPane {
				words += ". New pane"
			}
		}
		reasons[i] = words
		reasonWidth = max(reasonWidth, ckWidth(ckSeg{t: words}))
		wide = max(wide, ckWidth(ckSeg{t: inboxWho(it)}))
	}
	wide = min(wide, 20, max(6, width-5-reasonWidth))
	var out []string
	for i, it := range shown {
		name := cellstr.CutMiddle(inboxWho(it), wide, chromekit.Ellipsis())
		out = append(out, "  "+ckTrunc(strconv.Itoa(i+1)+"  "+ckPad(name, wide)+"  "+reasons[i], width))
	}
	if n := len(batch) - endedShown; n > 0 {
		out = append(out, "     "+strconv.Itoa(n)+" more"+chromekit.Ellipsis())
	}
	if slices.ContainsFunc(batch, func(it session.AttentionItem) bool { return it.WaitsFor == "memory" }) {
		out = append(out, "")
		for _, l := range wrapPlain("Memory is low. tuios resumes them when memory is free.", width) {
			out = append(out, "  "+l)
		}
	}
	return out
}

const resumeNewPaneWords = "The prompt of this pane can hold text. The resume opens a new pane beside it."

func (m *OS) endedOneDetail(it session.AttentionItem, width int) []string {
	var out []string
	add := func(text string) {
		for _, l := range wrapPlain(text, width) {
			out = append(out, "  "+l)
		}
	}
	switch rest, failed := strings.CutPrefix(it.Ended, "it did not start"); {
	case failed:
		add(printableTitle("The agent did not start"+rest) + ". Its pane shows why.")
	case it.Ended != "":
		reason := printableTitle(it.Ended)
		if rest, ok := strings.CutPrefix(reason, "it "); ok {
			add("The agent " + rest + ".")
		} else {
			add(capitalize(reason) + ".")
		}
	}
	if len(it.LeftOut) > 0 {
		which := "one option"
		if len(it.LeftOut) > 1 {
			which = "these options"
		}
		add("tuios cannot restore " + which + " of its first start: " + printableTitle(strings.Join(it.LeftOut, ", ")) + ".")
	}
	if it.NewPane {
		add(resumeNewPaneWords)
	}
	if it.WaitsFor == "memory" {
		add("Memory is low. tuios resumes it when memory is free.")
	}
	return out
}

func (m *OS) resumable(items []session.AttentionItem) []session.AttentionItem {
	return sortx.DeleteFunc(slices.Clone(items), func(it session.AttentionItem) bool { return m.resumeRowWords(it) != "" })
}

func (m *OS) resumeBatch(items []session.AttentionItem) tea.Cmd {
	if m.AttachedHost != "" || m.DaemonClient == nil {
		m.ShowNotification("These panes are on another machine. Attach there to resume them", "info", m.Settings.NotificationDuration)
		return nil
	}
	offers := m.resumable(items)
	if len(offers) == 0 {
		return nil
	}
	return m.resumeOffers(offers)
}

func (m *OS) dismissBatch(batch []session.AttentionItem) tea.Cmd {
	var cmds []tea.Cmd
	for _, it := range batch {
		if cmd := m.inboxDismissCmd(it.ID, len(cmds) > 0); cmd != nil {
			cmds = append(cmds, cmd)
		}
	}
	return tea.Batch(cmds...)
}
