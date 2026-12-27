package app

import (
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type endedKey struct {
	id, host, window, conversation, lead string
	seq                                  uint64
	since, at                            int64
}

func endedIdentity(it session.AttentionItem) endedKey {
	return endedKey{it.ID, it.Host, it.Window, it.AgentSessionID, it.LeadRun, it.Seq, it.Since, it.EndedAt}
}

func isAgentResume(it session.AttentionItem) bool {
	return it.Kind == session.AttentionResume && (it.AgentSessionID != "" || it.AgentResume || it.Ended != "")
}

func agentRowText(it session.AttentionItem) string {
	if !isAgentResume(it) {
		return it.Summary
	}
	if s := strings.TrimSpace(printableTitle(it.LastActivity)); s != "" {
		return s
	}
	return "No recorded activity"
}

func endedClock(at int64, now time.Time) string {
	if at <= 0 {
		return ""
	}
	t := time.Unix(0, at).In(now.Location())
	if t.Year() != now.Year() || t.YearDay() != now.YearDay() {
		return t.Format("2 Jan 15:04")
	}
	return t.Format("15:04")
}

func (m *OS) hasResumeLead() bool {
	return slices.ContainsFunc(m.Inbox.Items, func(it session.AttentionItem) bool { return it.Kind == session.AttentionResume && it.LeadRun != "" })
}

func (m *OS) endedWithLead(it session.AttentionItem) bool {
	if it.Kind != session.AttentionResume || it.Ended == "" || it.LeadRun == "" || it.Window == "" || it.ID == "" ||
		m.DaemonClient == nil || !m.Inbox.Live || it.Stale || it.SnoozedUntil != 0 || m.resumeRowWords(it) != "" {
		return false
	}
	if it.Host == "" {
		if it.LeadMachine != "" || it.AgentSessionID == "" {
			return false
		}
	} else if !it.AgentResume || m.ckLinkDown(it.Host) {
		return false
	}
	_, live := m.DaemonClient.LiveAgentRun(it.LeadRun)
	return live
}

func (m *OS) endedLeadName() string {
	keys := m.Inbox.ck.ended
	if len(keys) == 0 || m.DaemonClient == nil {
		return ""
	}
	run := keys[0].lead
	for _, k := range keys[1:] {
		if k.lead != run {
			return ""
		}
	}
	title, _ := m.DaemonClient.LiveAgentRun(run)
	return session.AgentName(title, 20)
}

func (m *OS) refreshEnded() {
	st := &m.Inbox
	track := st.Live && m.hasResumeLead()
	if m.ShowInbox && track && !st.life.tracksLead {
		m.foreignSessionReplan = true
	}
	st.life.tracksLead = track
	if len(st.life.hiddenEnded) == 0 {
		return
	}
	keep := make(map[endedKey]bool)
	for _, it := range st.Items {
		if k := endedIdentity(it); st.life.hiddenEnded[k] {
			keep[k] = true
		}
	}
	st.life.hiddenEnded = keep
}

func (m *OS) canClearEnded() bool {
	st := &m.Inbox
	ck := &st.ck
	return m.ShowInbox && !ck.stripShown && !ck.board && !ck.mp.on && !ck.needsOnly && ck.chipKeeps(ckEnded) && len(ck.ended) > 0 &&
		m.CockpitTop() == CockpitBase && m.CockpitRegion() == ckRegionList && len(st.agents.marks) == 0 &&
		(!st.threads.open || m.GetRenderWidth() >= ckOneColumn)
}

func (m *OS) clearEnded() bool {
	if !m.canClearEnded() || m.refuseRemoteAnswer("Clearing ended agents") {
		return false
	}
	st := &m.Inbox
	shown := make(map[endedKey]bool, len(st.ck.ended))
	for _, k := range st.ck.ended {
		shown[k] = true
	}
	m.cockpitRows()
	current := make(map[endedKey]bool, len(st.ck.ended))
	for _, k := range st.ck.ended {
		current[k] = true
	}
	var keys []endedKey
	for _, it := range st.Items {
		k := endedIdentity(it)
		if shown[k] && m.endedWithLead(it) && current[k] {
			keys = append(keys, k)
		}
	}
	if len(keys) == 0 {
		return false
	}
	if st.life.hiddenEnded == nil {
		st.life.hiddenEnded = make(map[endedKey]bool)
	}
	for _, k := range keys {
		st.life.hiddenEnded[k] = true
	}
	m.pushInboxUndo(inboxUndoEntry{ended: keys})
	m.cockpitTouchRows()
	m.cockpitSync()
	m.showUndoOffer("Cleared ended agents. " + m.inboxKeyOr(config.ActionInboxUndo, "u") + " undoes.")
	return true
}
