package app

import (
	"cmp"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

type echoState uint8

const (
	echoSending echoState = iota
	echoQueued
	echoTyped
	echoFailed
)

const echoTypedFor = 2 * time.Minute

const echoPoll = 2 * time.Second

const echoMax = 64

type replyEcho struct {
	n                          uint64
	key                        string
	host, session, window, who string
	harness                    string
	id                         string
	text                       string
	preview                    bool
	parts                      []composer.Part
	at                         time.Time
	state                      echoState
	why                        string
	send                       uint64
	seen                       map[string]bool
	typedAt                    time.Time
	busy, stalled              bool
}

type threadEchoes struct {
	selected uint64
	list     []*replyEcho
	seq      uint64
	gen      uint64
	polling  bool
}

type echoTickMsg struct{}

type echoQueueMsg struct {
	gen                        uint64
	key                        string
	host, session, window, who string
	entries                    []echoQueueEntry
	err                        error
	restore                    bool
}

type echoQueueEntry struct {
	Complete bool   `json:"complete"`
	ID       string `json:"id"`
	By       string `json:"by"`
	From     string `json:"from"`
	Preview  string `json:"preview"`
	State    string `json:"state"`
	At       int64  `json:"at"`
}

type echoActionMsg struct {
	action, text string
	n            uint64
	err          error
}

func (m *OS) addEcho(host, sessionID, windowID, who, harness, text string, parts []composer.Part, send uint64) {
	ec := &m.Inbox.echoes
	ec.seq++
	key := host + "\x00" + sessionID + "\x00" + windowID
	e := &replyEcho{n: ec.seq, key: key, host: host, session: sessionID, window: windowID, who: who,
		harness: harness, text: text, parts: parts, at: time.Now(), state: echoSending, send: send, seen: map[string]bool{}}
	if t := m.Inbox.threads.byKey[key]; t != nil {
		for _, en := range t.entries {
			if ckPrompt(en) {
				e.seen[en.ID] = true
			}
		}
	}
	ec.list = append(ec.list, e)
	if len(ec.list) > echoMax {
		ec.list = ec.list[len(ec.list)-echoMax:]
	}
	m.echoChanged(key)
}

func (m *OS) echoChanged(key string) {
	m.Inbox.echoes.gen++
	if t := m.Inbox.threads.byKey[key]; t != nil {
		t.gen++
	}
	m.cockpitTouch()
}

func (m *OS) echoReplied(msg InboxRepliedMsg) tea.Cmd {
	if msg.Send == 0 {
		return nil
	}
	for _, e := range m.Inbox.echoes.list {
		if e.send != msg.Send || e.session != msg.Session || e.window != msg.Window {
			continue
		}
		e.send = 0
		switch {
		case msg.Err != nil && msg.Now && paneChanged(msg.Who, msg.Err) == "":
			e.state, e.typedAt, e.why = echoTyped, time.Now(), turnError(msg.Err)
		case msg.Err != nil:
			e.state, e.why = echoFailed, echoRefusal(msg.Err)
		case msg.Now:
			e.state, e.typedAt = echoTyped, time.Now()
		case msg.Delivering:
			e.id, e.state = msg.ID, echoSending
		default:
			e.id, e.state = msg.ID, echoQueued
		}
		m.echoChanged(e.key)
		return m.echoPollCmd()
	}
	return nil
}

func echoRefusal(err error) string {
	callErr, ok := errors.AsType[*session.VerbCallError](err)
	if !ok {
		return echoWhy(err.Error())
	}
	switch callErr.Code {
	case session.ErrVerbQueueFull:
		if strings.Contains(callErr.Message, "bytes") {
			return "the queue is full"
		}
		return "the queue already holds as many messages as [agents.queue] max allows"
	case session.ErrVerbUnknownVerb:
		return "this daemon cannot queue a reply"
	case session.ErrVerbInvalidParams:
		if strings.Contains(callErr.Message, "cannot take images") {
			return "this agent cannot take images"
		}
	}
	return echoWhy(callErr.Message)
}

func echoWhy(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, ". "); i > 0 {
		s = s[:i]
	}
	s = strings.TrimSuffix(s, ".")
	if utf8.RuneCountInString(s) > 120 {
		s = string([]rune(s)[:119]) + "…"
	}
	return s
}

func (m *OS) echoDropped(sessionID, windowID, id string) {
	if id == "" {
		return
	}
	ec := &m.Inbox.echoes
	for i, e := range ec.list {
		if e.id == id && e.session == sessionID && e.window == windowID {
			ec.list = append(ec.list[:i], ec.list[i+1:]...)
			m.echoChanged(e.key)
			return
		}
	}
}

func (m *OS) echoTake(t *agentThread) {
	ec := &m.Inbox.echoes
	if t == nil || len(ec.list) == 0 {
		return
	}
	taken := map[string]bool{}
	kept := ec.list[:0]
	changed := false
	for _, e := range ec.list {
		if e.key != t.key || e.busy || e.state == echoQueued || e.state == echoFailed || !m.echoFound(t, e, taken) {
			kept = append(kept, e)
			continue
		}
		changed = true
	}
	ec.list = kept
	if changed {
		m.echoChanged(t.key)
	}
}

func (m *OS) echoFound(t *agentThread, e *replyEcho, taken map[string]bool) bool {
	want := echoNorm(e.text)
	for _, en := range t.entries {
		if !ckPrompt(en) || e.seen[en.ID] || taken[en.ID] {
			continue
		}
		if en.At > 0 && time.UnixMilli(en.At).Before(e.at.Add(-5*time.Second)) && !e.preview {
			continue
		}
		got := echoNorm(en.Text)
		if got == want || e.preview && strings.HasPrefix(got, strings.TrimSuffix(want, "…")) || want != "" && strings.HasPrefix(got, want) {
			taken[en.ID] = true
			return true
		}
	}
	return false
}

func echoNorm(s string) string { return strings.Join(strings.Fields(s), " ") }

func (m *OS) echoPollCmd() tea.Cmd {
	ec := &m.Inbox.echoes
	if ec.polling || !m.echoWaiting() {
		return nil
	}
	ec.polling = true
	return tea.Tick(echoPoll, func(time.Time) tea.Msg { return echoTickMsg{} })
}

func (m *OS) echoWaiting() bool {
	for _, e := range m.Inbox.echoes.list {
		if e.state == echoQueued || e.state == echoTyped || e.state == echoSending && e.id != "" {
			return true
		}
	}
	return false
}

func (m *OS) applyEchoTick() tea.Cmd {
	ec := &m.Inbox.echoes
	ec.polling = false
	now := time.Now()
	kept := ec.list[:0]
	asked := map[string]bool{}
	var cmds []tea.Cmd
	for _, e := range ec.list {
		if e.state == echoTyped && now.Sub(e.typedAt) > echoTypedFor {
			m.echoChanged(e.key)
			continue
		}
		kept = append(kept, e)
		if (e.stalled || e.state == echoQueued || e.state == echoSending && e.id != "") && !asked[e.key] {
			asked[e.key] = true
			cmds = append(cmds, m.echoQueueCmd(e.host, e.session, e.window, e.who, false))
		}
	}
	ec.list = kept
	cmds = append(cmds, m.echoPollCmd())
	return batchCmds(cmds...)
}

func (m *OS) echoQueueCmd(host, sessionID, windowID, who string, restore bool) tea.Cmd {
	gen := m.Inbox.echoes.gen
	call := m.queueCaller(host)
	if call == nil {
		return nil
	}
	key := host + "\x00" + sessionID + "\x00" + windowID
	params := map[string]any{"session": sessionID, "window": windowID}
	if host != "" {
		params["host"] = host
	}
	return func() tea.Msg {
		msg := echoQueueMsg{gen: gen, key: key, host: host, session: sessionID, window: windowID, who: who, restore: restore}
		raw, err := call("list-queued", params, inboxReplyTimeout)
		if err != nil {
			msg.err = err
			return msg
		}
		var list struct {
			Entries []echoQueueEntry `json:"entries"`
		}
		if err := jsonx.Unmarshal(raw, &list); err != nil {
			msg.err = err
			return msg
		}
		msg.entries = list.Entries
		return msg
	}
}

func (m *OS) applyEchoQueue(msg echoQueueMsg) tea.Cmd {
	if msg.err != nil {
		return nil
	}
	if msg.gen != m.Inbox.echoes.gen {
		if msg.restore {
			return m.echoQueueCmd(msg.host, msg.session, msg.window, msg.who, true)
		}
		return m.echoPollCmd()
	}
	inQueue := map[string]echoQueueEntry{}
	for _, q := range msg.entries {
		inQueue[q.ID] = q
	}
	changed := false
	known := map[string]bool{}
	for _, e := range m.Inbox.echoes.list {
		if e.key != msg.key || e.id == "" {
			continue
		}
		known[e.id] = true
		q, ok := inQueue[e.id]
		stalled := ok && (q.State == "stalled" || q.State == "asks")
		if e.stalled && !stalled {
			e.stalled, e.why, changed = false, "", true
		} else if e.state == echoTyped {
			continue
		}
		if e.busy || e.state == echoTyped && !ok {
			continue
		}
		next := e.state
		switch {
		case !ok && (e.state == echoQueued || e.state == echoSending):
			next = echoTyped
			e.typedAt = time.Now()
		case ok && q.State == "delivering":
			next = echoSending
		case stalled:
			e.stalled, e.why = true, "Check the pane before you send this message again."
			next = echoTyped
			if e.typedAt.IsZero() {
				e.typedAt = time.Now()
			}
		case ok:
			if q.Complete && e.text != q.Preview {
				e.text = q.Preview
				changed = true
			}
			next = echoQueued
		}
		if next != e.state {
			e.state, changed = next, true
		}
	}
	if msg.restore {
		for _, q := range msg.entries {
			if known[q.ID] || !echoMine(msg.host, q) {
				continue
			}
			m.addEcho(msg.host, msg.session, msg.window, msg.who, "", q.Preview, nil, 0)
			e := m.Inbox.echoes.list[len(m.Inbox.echoes.list)-1]
			e.id, e.preview, e.state = q.ID, !q.Complete, echoQueued
			if q.At > 0 {
				e.at = time.Unix(0, q.At)
			}
			switch q.State {
			case "delivering":
				e.state = echoSending
			case "stalled", "asks":
				e.stalled, e.why = true, "Check the pane before you send this message again."
				e.state, e.typedAt = echoTyped, time.Now()
			}
			changed = true
		}
	}
	if changed {
		m.echoChanged(msg.key)
		if t := m.Inbox.threads.byKey[msg.key]; t != nil {
			m.echoTake(t)
		}
	}
	return m.echoPollCmd()
}

func echoMine(host string, q echoQueueEntry) bool {
	if host == "" {
		return q.By == "human"
	}
	return strings.HasPrefix(q.By, "link:") && strings.HasPrefix(q.From, "the person on ")
}

func (m *OS) echoAction(action string) (tea.Cmd, bool) {
	what, rest, ok := strings.Cut(strings.TrimPrefix(action, "echo:"), ":")
	if !ok || !strings.HasPrefix(action, "echo:") {
		return nil, false
	}
	n, err := strconv.ParseUint(rest, 10, 64)
	if err != nil {
		return nil, true
	}
	var e *replyEcho
	for _, x := range m.Inbox.echoes.list {
		if x.n == n {
			e = x
		}
	}
	if e == nil {
		return nil, true
	}
	if m.ProcessingRemoteKeys {
		m.ShowNotification(inboxRemoteQueueRefusal, "error", m.Settings.NotificationDuration)
		return nil, true
	}
	nonce := m.inboxNonce()
	if nonce == "" {
		m.ShowNotification(m.noNonceText(), "error", m.Settings.NotificationDuration*2)
		return nil, true
	}
	switch what {
	case "cancel", "now", "edit":
		return m.changeEcho(e, what, nonce, ""), true
	case "retry":
		if e.state != echoFailed || e.preview {
			return nil, true
		}
		st := &m.Inbox.reply
		st.sendSeq++
		e.state, e.why, e.stalled, e.send, e.at = echoSending, "", false, st.sendSeq, time.Now()
		m.echoChanged(e.key)
		text := e.text
		if e.parts != nil {
			text = ""
			images := false
			for _, p := range e.parts {
				images = images || p.Image != nil
			}
			if !images && len(e.text) <= inboxReplyMax {
				text = e.text
			}
		}
		return m.inboxQueueCmdOn(e.host, e.session, e.window, e.who, e.harness, text, nonce, false, e.send, e.parts), true
	}
	return nil, true
}

func (m *OS) threadEchoLines(key string, width int, stateAt int64) ([]string, []string) {
	var mine []*replyEcho
	for _, e := range m.Inbox.echoes.list {
		if e.key == key {
			mine = append(mine, e)
		}
	}
	if len(mine) == 0 {
		return nil, nil
	}
	l := m.cockpitLook()
	pal := l.pal
	var out, hits []string
	var c *ckCanvas
	add := func(ln ckLine) {
		c = c.reset(width, 1, l.canvas)
		out = append(out, ckRender(c, width, ln))
		hits = append(hits, ln.hit)
	}
	for _, e := range mine {
		if e.state == echoQueued && e.id != "" {
			add(m.echoHeading(l, e, width))
			rows, _ := threadWrapMore(e.text, max(width-6, 8))
			for _, s := range rows {
				add(ckLine{bg: l.panel, bar: "▎", barInk: pal.FgMute, indent: 3, segs: []ckSeg{{t: s, fg: pal.Fg}}})
			}
			add(m.echoButtons(l, e, width))
			continue
		}
		add(ckLine{label: true, segs: []ckSeg{{t: "You", fg: pal.AccentBright, attrs: ckBold}, {t: "  " + e.at.Format("15:04"), fg: pal.FgMute}}})
		add(ckLine{bg: l.panel, bar: "▎", barInk: pal.FgMute})
		rows, _ := threadWrapMore(e.text, max(width-6, 8))
		for _, s := range rows {
			add(ckLine{bg: l.panel, bar: "▎", barInk: pal.FgMute, indent: 3, segs: []ckSeg{{t: s, fg: pal.FgDim}}})
		}
		add(ckLine{bg: l.panel, bar: "▎", barInk: pal.FgMute})
		add(m.echoStateLine(l, e, stateAt, width))
	}
	return out, hits
}

func (m *OS) echoStateLine(l ckLook, e *replyEcho, stateAt int64, width int) ckLine {
	pal := l.pal
	mark, what, ink := "◌", "Sending", pal.Info
	act, verb := "", ""
	switch e.state {
	case echoQueued:
		mark, what, ink = "◷", "Waits until the agent stops work", pal.FgDim
	case echoTyped:
		mark, what, ink = "◌", "Sent, waiting for "+cmp.Or(e.who, "the agent"), pal.FgDim
		if e.why != "" {
			mark, what, ink = "!", e.why, pal.Warn
		} else if echoTakenBy(e, stateAt) {
			mark, what = "✓", "Sent to "+cmp.Or(e.who, "the agent")
		}
	case echoFailed:
		mark, what, ink = "✕", "Not sent: "+e.why, pal.Warn
		if !e.preview {
			act, verb = "echo:retry:"+strconv.FormatUint(e.n, 10), "retry"
		}
	}
	if l.ascii {
		mark = map[string]string{"◌": "..", "◷": "..", "✕": "x", "✓": "+"}[mark]
	}
	segs := []ckSeg{{t: mark + " " + what, fg: chromekit.Readable(ink, l.canvas)}}
	if verb != "" {
		segs = append(segs, ckSeg{t: "   " + verb, fg: pal.AccentBright, attrs: ckBold})
	}
	return ckLine{indent: 3, segs: segs, hit: act}
}

func echoTakenBy(e *replyEcho, stateAt int64) bool {
	return e.state == echoTyped && !e.typedAt.IsZero() && stateAt > e.typedAt.UnixNano()
}

func (m *OS) echoesBefore(key string, stateAt int64) bool {
	found := false
	for _, e := range m.Inbox.echoes.list {
		if e.key != key {
			continue
		}
		if stateAt <= e.at.UnixNano() {
			return false
		}
		found = true
	}
	return found
}
