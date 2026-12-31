package session

import (
	"cmp"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

const mailNoticeMaxSenders = 3

const mailNoticeMaxName = 24

type noticeClaim struct {
	id     uint64
	unread int
}

type noticeMark struct {
	claim      *noticeClaim
	id         uint64
	sid        string
	lease      uint64
	leaseTo    uint64
	leaseUntil time.Time
}

const noticeLease = 3 * time.Second

func (m noticeMark) effective(now time.Time) uint64 {
	id := m.id
	if m.claim != nil {
		id = max(id, m.claim.id)
	}
	if m.lease != 0 && now.Before(m.leaseUntil) {
		id = max(id, m.leaseTo)
	}
	return id
}

type mailSummary struct {
	mark       uint64
	firstNewAt int64
	unread     int
	pending    int
	senders    []string
	more       int
	newest     uint64
}

func (b *agentBus) unreadSummaryLocked(sid, inbox string) mailSummary {
	s := mailSummary{mark: b.noticed[inbox].effective(time.Now())}
	seen := map[string]bool{}
	var names []string
	msgs := b.box(sid).msgs
	for i := len(msgs) - 1; i >= 0; i-- {
		m := msgs[i]
		if m.Kind != agentMsgDirect || m.To != inbox || m.ReadAt != 0 {
			continue
		}
		s.unread++
		if m.ID > s.mark {
			s.pending++
		}
		s.newest = max(s.newest, m.ID)
		if m.ID > s.mark && (s.firstNewAt == 0 || m.SentAt < s.firstNewAt) {
			s.firstNewAt = m.SentAt
		}
		name := mailSenderName(*m)
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(names) > mailNoticeMaxSenders {
		s.more = len(names) - mailNoticeMaxSenders
		names = names[:mailNoticeMaxSenders]
	}
	s.senders = names
	return s
}

func (b *agentBus) takeNotice(sid, inbox string, reset, lease bool) (mailSummary, bool, uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.unreadSummaryLocked(sid, inbox)
	if s.unread == 0 {
		return s, false, 0
	}
	now := time.Now()
	m := b.noticed[inbox]
	if !reset && s.newest <= s.mark {
		return s, false, 0
	}
	m.sid = sid
	if !lease {
		m.id = max(m.id, s.newest)
		b.noteLocked(inbox, m)
		return s, true, 0
	}
	b.leaseSeq++
	m.lease, m.leaseTo, m.leaseUntil = b.leaseSeq, s.newest, now.Add(noticeLease)
	b.noteLocked(inbox, m)
	return s, true, m.lease
}

func (b *agentBus) commitNotice(inbox string, token uint64) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	m, ok := b.noticed[inbox]
	if !ok || token == 0 || m.lease != token {
		return false
	}
	m.id = max(m.id, m.leaseTo)
	m.lease, m.leaseTo, m.leaseUntil = 0, 0, time.Time{}
	b.noteLocked(inbox, m)
	return true
}

func (b *agentBus) forgetNotices(sid, window string) {
	if b == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if window != "" {
		delete(b.noticed, window)
		return
	}
	for w, m := range b.noticed {
		if m.sid == sid {
			delete(b.noticed, w)
		}
	}
}

func mailSenderName(m AgentMessage) string {
	name := safeNoticeName(m.FromLabel)
	if name == "" {
		name = safeNoticeName(shortWindowID(m.From))
	}
	if name == "" {
		name = "an unnamed sender"
	} else {
		name = `"` + name + `"`
	}
	if m.Origin == AgentOriginLink {
		host := safeNoticeName(m.OriginHost)
		if host == "" {
			host = "another machine"
		}
		name += " on " + host
	}
	return name
}

func safeNoticeName(s string) string {
	var b strings.Builder
	n := 0
	space := false
	for _, r := range s {
		if n == mailNoticeMaxName {
			break
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9',
			r == '.', r == '_', r == '-', r == ':', r == '@':
		case r == ' ' || r == '\t':
			space = b.Len() > 0
			continue
		default:
			continue
		}
		if space {
			b.WriteByte(' ')
			n++
			space = false
			if n == mailNoticeMaxName {
				break
			}
		}
		b.WriteRune(r)
		n++
	}
	return strings.TrimSpace(b.String())
}

func shellSafeSession(name string) bool {
	if name == "" || len(name) > 64 || strings.HasPrefix(name, "-") {
		return false
	}
	for i := range len(name) {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func mailReadCommand(session, window string) string {
	s := `"$TUIOS_SESSION"`
	if shellSafeSession(session) {
		s = session
	}
	return "tuios read-agent-messages -s " + s + " -w " + shortWindowID(window) + " --unread"
}

func mailNoticeText(s mailSummary, session, window string) string {
	if s.unread == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("You have ")
	b.WriteString(strconv.Itoa(s.unread))
	if s.unread == 1 {
		b.WriteString(" unread tuios message")
	} else {
		b.WriteString(" unread tuios messages")
	}
	names := s.senders
	if s.more > 0 {
		names = append(names[:len(names):len(names)], strconv.Itoa(s.more)+" more")
	}
	if len(names) > 0 {
		b.WriteString(" from ")
		for i, n := range names {
			switch {
			case i == 0:
			case i == len(names)-1:
				b.WriteString(" and ")
			default:
				b.WriteString(", ")
			}
			b.WriteString(n)
		}
	}
	if s.unread == 1 {
		b.WriteString(". Read it with: ")
	} else {
		b.WriteString(". Read them with: ")
	}
	b.WriteString(mailReadCommand(session, window))
	return b.String()
}

func (d *Daemon) verbAgentMailNotice(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session        string `json:"session"`
		Window         string `json:"window"`
		Reset          bool   `json:"reset"`
		Lease          bool   `json:"lease"`
		Commit         uint64 `json:"commit"`
		Harness        string `json:"harness"`
		AgentSessionID string `json:"agent_session_id"`
		HarnessPID     int    `json:"harness_pid"`
		Cwd            string `json:"cwd"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Window == "" {
		return nil, invalidParam("window", "window is required: name the pane whose mail to announce, normally $TUIOS_PANE_ID")
	}
	sess, target, verr := d.reportTarget(cs, p.Session, p.Window)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	idx, err := findWindowStateIndex(state.Windows, target)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	windowID := state.Windows[idx].ID
	out := map[string]any{
		"type":      "agent_mail_notice",
		"session":   sess.Name(),
		"window_id": windowID,
	}
	if p.Commit != 0 {
		mail, held := d.agents.commitNotice(windowID, p.Commit), d.commitHeldNotice(windowID, p.Commit)
		out["committed"] = mail || held
		return out, nil
	}
	if p.Harness != "" {
		_, _, reason, err := sess.activityReportGuard(windowID, AgentReport{
			Harness:      p.Harness,
			SessionID:    p.AgentSessionID,
			HarnessPID:   p.HarnessPID,
			SharedServer: d.agentMatcher.registry.SharedServer(p.Harness),
			foreignPane:  d.harnessOutsidePane(cs, sess, windowID, p.HarnessPID, p.AgentSessionID),
		})
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		if reason != "" {
			out["notice"], out["reason"] = "", reason
			return out, nil
		}
	}
	sum, fresh, token := d.agents.takeNotice(sess.ID, windowID, p.Reset, p.Lease)
	notice := ""
	if fresh {
		notice = mailNoticeText(sum, sess.Name(), windowID)
	}
	if state.Windows[idx].Host == "" && (cs == nil || !cs.viaLink) {
		folder := func() string { return cmp.Or(p.Cwd, sess.windowCwd(windowID)) }
		var held string
		held, token = d.heldNotice(windowID, folder, p.Reset, p.Lease, token)
		notice = strings.TrimSpace(notice + "\n" + held)
	}
	out["unread"] = sum.unread
	out["notice"] = notice
	if token != 0 {
		out["lease"] = token
	}
	return out, nil
}

func (b *agentBus) unreadNotice(sid, inbox string) (mailSummary, noticeMark) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.unreadSummaryLocked(sid, inbox), b.noticed[inbox]
}

func (b *agentBus) unannounced(sid, inbox string) (mailSummary, uint64) {
	sum, _ := b.unreadNotice(sid, inbox)
	return sum, sum.mark
}

func (b *agentBus) claimNotice(sid, inbox string, was uint64) (mailSummary, *noticeClaim) {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.noticed[inbox]
	sum := b.unreadSummaryLocked(sid, inbox)
	if m.claim != nil || sum.mark != was || sum.newest <= was {
		return mailSummary{}, nil
	}
	m.sid = sid
	m.claim = &noticeClaim{id: sum.newest, unread: sum.unread}
	b.noteLocked(inbox, m)
	return sum, m.claim
}

func (b *agentBus) finishNotice(inbox string, claim *noticeClaim, sent bool) {
	if claim == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.noticed[inbox]
	if m.claim != claim {
		return
	}
	m.claim = nil
	if sent {
		m.id = max(m.id, claim.id)
	}
	b.noteLocked(inbox, m)
}

func (b *agentBus) stillUnread(sid, inbox string, claim *noticeClaim) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	m := b.noticed[inbox]
	if m.claim != claim || m.sid != sid || m.id >= claim.id {
		return false
	}
	unread := 0
	for _, msg := range b.box(sid).msgs {
		if msg.ID <= claim.id && msg.To == inbox && waitsToBeRead(msg) {
			unread++
		}
	}
	return unread == claim.unread
}
