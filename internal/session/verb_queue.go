package session

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
)

func refuseForwardedPane(cs *connState, verb string) *verbError {
	if cs == nil || !cs.paneOnly {
		return nil
	}
	return verbErrDetail(ErrVerbForbidden, verb+" from a pane on another machine is refused", "Nothing changed. A pane that runs here for another machine queues through the machine that owns it.")
}

// ErrVerbQueueFull reports a pane whose delivery queue holds as many entries
// as [agents.queue] max allows. Nothing was queued.
const ErrVerbQueueFull = "queue_full"

const queueMaxText = 16 << 10

type queuePromptParams struct {
	ReplaceID   string      `json:"replace_id"`
	Original    string      `json:"original"`
	CheckImages bool        `json:"check_images"`
	Session     string      `json:"session"`
	Window      string      `json:"window"`
	Text        string      `json:"text"`
	HumanNonce  string      `json:"human_nonce"`
	From        string      `json:"from"`
	Parts       []queuePart `json:"parts"`
	Host        string      `json:"host"`
	ClientID    string      `json:"client_id"`

	Expect *paneExpect `json:"expect"`
}

func (d *Daemon) verbQueuePrompt(cs *connState, params json.RawMessage) (any, *verbError) {
	var p queuePromptParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.ReplaceID != "" || p.Original != "" {
		if p.ReplaceID == "" || p.Original == "" || p.Window == "" || p.HumanNonce == "" || p.ClientID != "" || p.Host != "" || p.CheckImages || p.Parts != nil {
			return nil, invalidParam("replace_id", "To edit a reply, specify its ID, original text, pane and human nonce. Use plain text.")
		}
	}
	if len(p.ClientID) > queueClientIDMax {
		return nil, invalidParam("client_id", "client_id is longer than "+strconv.Itoa(queueClientIDMax)+" bytes")
	}
	if verr := p.Expect.needsWindow(p.Window); verr != nil {
		return nil, verr
	}
	if p.CheckImages && (p.Host != "" || p.Text != "" || p.Parts != nil || p.ClientID != "") {
		return nil, invalidParam("check_images", "Check pictures separately from a message or a host.")
	}
	if p.Host != "" {
		if p.ClientID != "" {
			return nil, invalidParam("client_id", "client_id does not go with host: the far daemon may not know it")
		}
		return d.queuePromptToHost(cs, p)
	}
	text, size := p.Text, len(p.Text)
	if p.Parts != nil {
		var verr *verbError
		if text, size, verr = checkQueueParts(p.Parts); verr != nil {
			return nil, verr
		}
	} else if !p.CheckImages {
		if strings.TrimSpace(p.Text) == "" {
			return nil, invalidParam("text", "text is required: the message to type when the agent is at rest")
		}
		if len(p.Text) > queueMaxText {
			return nil, invalidParam("text", "text is longer than "+strconv.Itoa(queueMaxText)+" bytes")
		}
	}
	if cs != nil && cs.viaLink && (p.CheckImages || hasFileParts(p.Parts)) && !d.linkPolicy(cs).Allows(config.LinkAllowFiles) {
		cs.mu.Lock()
		peer := cs.linkPeer
		cs.mu.Unlock()
		return nil, linkFilesRefusal(peer)
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	target, verr := queueTarget(sess, state, p.Window)
	if verr != nil {
		if i, err := findWindowStateIndex(state.Windows, p.Window); err == nil && p.Expect != nil {
			if gone := d.expectRefusal(sess, state.Windows[i].ID, p.Expect); gone != nil {
				return nil, gone
			}
		}
		return nil, verr
	}
	if (p.CheckImages || hasImageParts(p.Parts)) && d.inputProfileFor(sess, target.ID).Images == harness.ImagesNone {
		return nil, noImagesError(target)
	}
	e, verr := d.newQueueEntry(cs, sess, state, text, p.From, p.HumanNonce)
	if verr != nil {
		return nil, verr
	}
	if p.CheckImages {
		return map[string]any{"images": true}, nil
	}
	e.parts, e.size, e.expect = p.Parts, size, p.Expect.agentOnly()
	queue := func() (queuedResult, *verbError) {
		if verr := d.expectRefusal(sess, target.ID, p.Expect); verr != nil {
			return queuedResult{}, verr
		}
		if p.ReplaceID != "" {
			return d.editReply(sess, target, p)
		}
		return d.queuePrompt(sess, target, e)
	}
	var (
		res    queuedResult
		repeat bool
	)
	if p.ClientID != "" {
		key := newQueueDedupKey(e.origin, target.ID, p.ClientID)
		e.client = key.client()
		res, repeat, verr = d.queueDedup.once(key, queueDedupNow(), queue)
	} else {
		res, verr = queue()
	}
	if verr != nil {
		return nil, verr
	}
	out := map[string]any{
		"type":       "prompt_queued",
		"id":         res.ID,
		"position":   res.Position,
		"queued":     res.Queued,
		"delivering": res.Delivering,
	}
	if repeat {
		out["duplicate"] = true
	}
	if p.Parts != nil {
		out["parts"] = len(p.Parts)
	}
	return out, nil
}

func queueTarget(sess *Session, state *SessionState, window string) (*WindowState, *verbError) {
	if window == AgentInboxHuman {
		return nil, verbErrParamCmd(ErrVerbNoKeyboard, "human has no pane to type into", "window", "tuios send-agent-message -w human '<your message>'", "human is the person at the attached client. Leave them mail with send-agent-message -w human.")
	}
	if window == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		window = id
	}
	idx, err := findWindowStateIndex(state.Windows, window)
	if err != nil {
		return nil, mapResolveErr(err, sess)
	}
	target := &state.Windows[idx]
	if !isAgentWindow(*target) {
		return nil, hintedVerbError(ErrVerbInvalidParams, "window "+shortWindowID(target.ID)+" runs no agent tuios knows of, so nothing would take a queued prompt", &VerbHint{
			Param:   "window",
			Verb:    "list-agents",
			Command: "tuios send-text -w " + shortWindowID(target.ID) + " '<text>'",
			Detail:  "Nothing was queued. A queue waits for an agent to come to rest. list-agents lists the panes with one; send-text types into a plain pane now.",
		})
	}
	return target, nil
}

func (d *Daemon) newQueueEntry(cs *connState, sess *Session, state *SessionState, text, from, nonce string) (*queueEntry, *verbError) {
	if verr := refuseForwardedPane(cs, "queue-prompt"); verr != nil {
		return nil, verr
	}
	e := &queueEntry{text: text}
	_, human := d.humanNonceFor(nonce, sess.ID, cs)
	if nonce != "" && !human {
		return nil, verbErrParam(ErrVerbNotHuman, "human_nonce does not belong to a client attached right now", "human_nonce", "Nothing was queued. Only the person's attached client holds a nonce, and a process inside a pane cannot use one. Leave human_nonce out to queue as yourself.")
	}
	switch {
	case cs != nil && cs.viaLink:
		cs.mu.Lock()
		peer, keyed := cs.linkPeer, cs.linkPinned
		cs.mu.Unlock()
		e.origin = queueOrigin{kind: "link", peer: peer, keyed: keyed, conn: cs.clientID}
		e.by = queueByLinkPrefix + firstNonEmpty(peer, "*")
		if human {
			e.by = queueByHuman
		}
		e.from = printableClaim(from, agentMsgMaxSubject)
		return e, nil
	case human:
		e.origin = queueOrigin{kind: queueByHuman}
		e.by = queueByHuman
	default:
		if pa := d.paneAuthority(cs); pa != nil {
			if pa.hosted {
				e.origin = queueOrigin{kind: "pane", window: pa.window, hosted: true}
			} else {
				e.origin = queueOrigin{kind: "pane", window: pa.window, session: pa.session, outside: pa.outsideWithAdmin()}
			}
			e.by = pa.window
			if from != "" && from != pa.window {
				if fid, _, err := d.resolveSender(cs, sess, from, true); err != nil || fid != pa.window {
					return nil, verbErrParam(ErrVerbForbidden, "queue-prompt from "+echoName(from)+" is refused: a pane queues only as itself", "from", "Nothing was queued. Leave from out, or pass $TUIOS_PANE_ID.")
				}
			}
			e.from = pa.window
			return e, nil
		}
		e.origin = queueOrigin{kind: queueByShell}
		e.by = queueByShell
	}
	if from != "" {
		fid, _, err := d.resolveSender(cs, sess, from, true)
		if err != nil {
			return nil, senderNotFound(err, sess)
		}
		if fid == AgentInboxHuman && !human {
			return nil, humanForbiddenError("queue-prompt")
		}
		e.from = fid
	}
	return e, nil
}

type listQueuedParams struct {
	Session string `json:"session"`
	Window  string `json:"window"`
	Host    string `json:"host"`
}

func (d *Daemon) verbListQueued(cs *connState, params json.RawMessage) (any, *verbError) {
	var p listQueuedParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Host != "" {
		return d.listQueuedOnHost(cs, p)
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	state := sess.GetState()
	var windows []WindowState
	if p.Window != "" {
		idx, err := findWindowStateIndex(state.Windows, p.Window)
		if err != nil {
			return nil, mapResolveErr(err, sess)
		}
		windows = []WindowState{state.Windows[idx]}
	} else {
		windows = state.Windows
	}
	entries := []map[string]any{}
	whole := d.paneAuthority(cs) == nil && (cs == nil || !cs.viaLink)
	q := &d.queue
	q.mu.Lock()
	for _, w := range windows {
		pq := q.panes[w.ID]
		if pq == nil {
			continue
		}
		for _, e := range pq.entries {
			row := map[string]any{
				"id":      e.id,
				"session": sess.Name(),
				"window":  w.ID,
				"name":    windowLabelOf(&w),
				"at":      e.at,
				"by":      e.by,
				"preview": queuePreview(e.text),
				"state":   e.state,
			}
			if e.parts == nil && row["preview"] == e.text {
				row["complete"] = true
			}
			if e.from != "" {
				row["from"] = e.from
			}
			if e.waits != "" && (e.state == queueWaiting || e.legacyStalled()) {
				row["waits"] = e.waits
				if e.legacyStalled() {
					row["name"] = uncertainLabel(windowLabelOf(&w), w.ID)
				}
			}
			if e.state == queueAsks {
				row["waits"] = asksWords(e.asks) + ", so it asks you in the Inbox"
				if whole {
					row["text"] = e.text
				}
			}
			entries = append(entries, row)
		}
	}
	q.mu.Unlock()
	out := map[string]any{
		"type":    "queued_prompts",
		"session": sess.Name(),
		"entries": entries,
	}
	var window string
	if p.Window != "" {
		window = windows[0].ID
	}
	if warnings := d.attention.queueWarnings(sess.Name(), window); len(warnings) > 0 {
		out["warnings"] = warnings
	}
	return out, nil
}

type cancelQueuedParams struct {
	Session    string `json:"session"`
	Window     string `json:"window"`
	ID         string `json:"id"`
	All        bool   `json:"all"`
	HumanNonce string `json:"human_nonce"`
	Host       string `json:"host"`

	IfNoQuestion bool `json:"if_no_question"`

	Expect *paneExpect `json:"expect"`
}

func (d *Daemon) verbCancelQueued(cs *connState, params json.RawMessage) (any, *verbError) {
	var p cancelQueuedParams
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Host != "" {
		return d.cancelQueuedOnHost(cs, p)
	}
	if verr := refuseForwardedPane(cs, "cancel-queued"); verr != nil {
		return nil, verr
	}
	if p.ID == "" && !p.All {
		return nil, invalidParam("id", "name the entry to drop with id, or pass all")
	}
	if p.ID != "" && p.All {
		return nil, invalidParam("all", "pass id or all, not both")
	}
	if verr := p.Expect.needsWindow(p.Window); verr != nil {
		return nil, verr
	}
	if p.IfNoQuestion && p.Window == "" {
		return nil, invalidParam("if_no_question", "name the pane with window: if_no_question looks at one pane")
	}
	if p.HumanNonce != "" && !d.humanNonceHeld(p.HumanNonce, cs) {
		return nil, newVerbError(ErrVerbNotHuman, "human_nonce does not belong to a client attached right now. Nothing was dropped")
	}
	sess, verr := d.resolveVerbSession(cs, p.Session)
	if verr != nil {
		return nil, verr
	}
	human := false
	if p.HumanNonce != "" {
		if _, human = d.humanNonceFor(p.HumanNonce, sess.ID, cs); !human {
			return nil, nonceScopeError("cancel-queued")
		}
	}
	state := sess.GetState()

	var mayDrop func(e *queueEntry) bool
	switch {
	case human:
		mayDrop = func(*queueEntry) bool { return true }
	case cs != nil && cs.viaLink:
		cs.mu.Lock()
		peer := cs.linkPeer
		cs.mu.Unlock()
		conn := cs.clientID
		mayDrop = func(e *queueEntry) bool {
			if e.origin.kind != "link" || e.by == queueByHuman || e.origin.peer != peer {
				return false
			}
			return peer != "" || e.origin.conn == conn
		}
	default:
		if pa := d.paneAuthority(cs); pa != nil {
			mayDrop = func(e *queueEntry) bool { return e.origin.kind == "pane" && e.origin.window == pa.window }
		} else {
			mayDrop = func(e *queueEntry) bool { return e.by != queueByHuman }
		}
	}

	var windows []string
	if p.Window != "" || p.All {
		target, verr := resolveQueueWindow(sess, state, p.Window)
		if verr != nil {
			return nil, verr
		}
		windows = []string{target}
	} else {
		for _, w := range state.Windows {
			windows = append(windows, w.ID)
		}
	}

	q := &d.queue
	var cancelled []string
	var wakes []*queueEntry
	var stalledIn []string
	var found, refused, uncertain bool
	holder := ""
	if len(windows) == 1 {
		holder = windows[0]
	}
	queued, asks := 0, false
	drop := func() {
		q.mu.Lock()
		defer q.mu.Unlock()
		for _, window := range windows {
			pq := q.panes[window]
			if pq == nil {
				continue
			}
			gone := q.removeLocked(window, pq, func(e *queueEntry) bool {
				if !p.All && e.id != p.ID {
					return false
				}
				found = true
				holder = window
				if e.state == queueDelivering || !mayDrop(e) {
					refused = true
					return false
				}
				if !e.mailWake && e.repeatWarning() && (e.delivery != nil || d.paneProtocol(window) == agentproto.ProtocolCodex) {
					uncertain = true
					return false
				}
				return true
			})
			for _, e := range gone {
				q.sent.dropped(e.id, "someone cancelled it")
				cancelled = append(cancelled, e.id)
				if e.state == queueStalled {
					stalledIn = append(stalledIn, window)
				}
				if e.mailWake && e.done != nil {
					e.state = wakeCancelled
					wakes = append(wakes, e)
				}
			}
			if len(gone) > 0 {
				if len(pq.entries) > 0 && !pq.delivering && pq.entries[0].state == queueWaiting {
					q.armLocked(d, window, pq, q.restFor())
				}
			}
		}
		if pq := q.panes[holder]; pq != nil {
			queued = len(pq.entries)
		}
	}
	if p.IfNoQuestion || p.Expect != nil {
		if verr := d.expectRefusal(sess, windows[0], p.Expect); verr != nil {
			return nil, verr
		}
		var changed *verbError
		sess.withWindowState(windows[0], func(w WindowState, found bool) {
			asks = p.IfNoQuestion && found && w.AgentState == AgentStateNeedsInput
			changed = d.expectLocked(sess, p.Expect, w, found)
			if !asks && changed == nil {
				drop()
			}
		})
		if changed != nil && !asks {
			return nil, changed
		}
	} else {
		drop()
	}
	if asks {
		return nil, conditionFailed("if_no_question", "the agent asks a question now", "The entry stays in the queue. peek-prompt gives the question.")
	}

	if !p.All && !found {
		return nil, hintedVerbError(ErrVerbInvalidParams, "no queued entry "+echoName(p.ID)+" in session "+echoName(sess.Name()), &VerbHint{
			Param:   "id",
			Verb:    "list-queued",
			Command: "tuios queue ls",
			Detail:  "Nothing was dropped. The entry may have been typed already, or dropped when its pane or agent went away.",
		})
	}
	if !p.All && refused {
		return nil, verbErrDetail(ErrVerbForbidden, "cancel-queued of "+echoName(p.ID)+" is refused: it is being typed now, or it was queued by someone the caller may not speak for", "Nothing was dropped. A pane drops only what it queued, and the person's own entries need the attached client's nonce. An entry being typed cannot be taken back.")
	}
	if !p.All && uncertain {
		return nil, verbErrDetail(ErrVerbForbidden, "Codex may still start this prompt.", "The prompt stays in the queue. Check the pane before you send it again.")
	}
	for _, e := range wakes {
		e.done(wakeCancelled)
	}
	if len(cancelled) > 0 {
		LogBasic("Cancelled queued %s in session %s", strings.Join(cancelled, ","), sess.Name())
		for _, window := range stalledIn {
			if w, ok := findWindowStatePtr(state, window); ok {
				d.attention.closeNotice(sess.Name(), window, attentionText(queueStalledSummary(w), attentionMaxSummary))
			}
		}
		d.publishQueued(holder)
	}
	if cancelled == nil {
		cancelled = []string{}
	}
	return map[string]any{
		"type":      "queue_cancelled",
		"cancelled": cancelled,
		"queued":    queued,
	}, nil
}

func resolveQueueWindow(sess *Session, state *SessionState, window string) (string, *verbError) {
	if window == "" {
		id, err := focusedWindowID(state)
		if err != nil {
			return "", mapResolveErr(err, sess)
		}
		return id, nil
	}
	idx, err := findWindowStateIndex(state.Windows, window)
	if err != nil {
		return "", mapResolveErr(err, sess)
	}
	return state.Windows[idx].ID, nil
}
