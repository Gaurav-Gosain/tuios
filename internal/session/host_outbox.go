package session

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/google/uuid"
)

const (
	outboxMaxPerHost    = 64
	outboxMaxTotal      = 256
	outboxMaxFailures   = 8
	outboxDeliverBudget = 10 * time.Second
	outboxRetryMin      = time.Second
	outboxRetryMax      = 30 * time.Second
)

type outboxEntry struct {
	legacyNews    bool
	saveRequested bool
	ReportAt      int64           `json:"report_at,omitempty"`
	News          *newsRelay      `json:"news,omitempty"`
	ID            uint64          `json:"id"`
	Host          string          `json:"host"`
	Session       string          `json:"session"`
	To            string          `json:"to,omitempty"`
	Params        json.RawMessage `json:"params"`
	Fails         int             `json:"fails,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	tries         int
	retryAt       time.Time
	QueuedAt      int64    `json:"queued_at"`
	Sender        string   `json:"sender,omitempty"`
	Pane          string   `json:"pane,omitempty"`
	Copies        []string `json:"copies,omitempty"`
}

type outboxFailure struct {
	Session string `json:"session"`
	To      string `json:"to,omitempty"`
	Reason  string `json:"reason"`
	At      int64  `json:"at"`
}

type outboxFile struct {
	Version  int                        `json:"version"`
	NextID   uint64                     `json:"next_id"`
	Entries  []outboxEntry              `json:"entries"`
	Failures map[string][]outboxFailure `json:"failures,omitempty"`
}

type hostOutbox struct {
	d *Daemon

	mu       sync.Mutex
	path     string
	file     fileSaver
	files    *stashStore
	nextID   uint64
	entries  []outboxEntry
	failures map[string][]outboxFailure
	paused   bool
	flushing map[string]bool
	retry    map[string]*time.Timer
	backoff  map[string]time.Duration
	failCall func(params json.RawMessage) error
	upCall   func(host string) bool

	uploads     context.Context
	stopUploads context.CancelFunc
}

func newHostOutbox(d *Daemon) *hostOutbox {
	o := &hostOutbox{
		d:        d,
		files:    newStashStore(func() string { return "" }),
		failures: map[string][]outboxFailure{},
		flushing: map[string]bool{},
		retry:    map[string]*time.Timer{},
		backoff:  map[string]time.Duration{},
	}
	o.uploads, o.stopUploads = context.WithCancel(d.ctx)
	return o
}

func (o *hostOutbox) call(host, pane string, params json.RawMessage) (json.RawMessage, error) {
	o.mu.Lock()
	fail := o.failCall
	o.mu.Unlock()
	if fail != nil {
		if err := fail(params); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(o.d.ctx, outboxDeliverBudget)
	defer cancel()
	send := func(params json.RawMessage) (json.RawMessage, error) {
		if pane != "" && o.d.holdsWindow(pane) {
			return o.d.callHostAsPane(ctx, host, pane, false, "send-agent-message", params, outboxDeliverBudget)
		}
		return o.d.federation.Call(ctx, host, "send-agent-message", params)
	}
	raw, err := send(params)
	var remote *federation.RemoteError
	if errors.As(err, &remote) {
		if tryLater(remote.Code) {
			return nil, errors.New(remote.Message)
		}
		if remote.Code == ErrVerbInvalidParams && remote.Message == "verb send-agent-message has no parameter delivery_id" {
			var fields map[string]json.RawMessage
			if jsonx.Unmarshal(params, &fields) == nil && fields["delivery_id"] != nil {
				delete(fields, "delivery_id")
				raw, err := send(mustJSON(fields))
				if err != nil && !errors.As(err, &remote) {
					return nil, &federation.RemoteError{Code: ErrVerbConditionFailed, Message: "The older host did not confirm the message. Check its Inbox before sending again."}
				}
				return raw, err
			}
		}
	}
	return raw, err
}

func (o *hostOutbox) hostUp(host string) bool {
	o.mu.Lock()
	up := o.upCall
	o.mu.Unlock()
	if up != nil {
		return up(host)
	}
	if o.d.federation == nil {
		return false
	}
	r, ok := o.d.federation.Report(host)
	return ok && r.Status == federation.StatusUp
}

func (o *hostOutbox) busy(host string) bool {
	if o == nil {
		return false
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.flushing[host] || o.hasLocked(host)
}

func outboxPath() string {
	return filepath.Join(getResurrectionDir(), "outbox", "mail.json")
}

func (o *hostOutbox) load(path string) {
	var f outboxFile
	if data, err := os.ReadFile(path); err == nil {
		if err := jsonx.Unmarshal(data, &f); err != nil || f.Version != 1 {
			LogError("Discarding the saved outbox, it could not be read: %v", err)
			f = outboxFile{}
		}
	}
	o.mu.Lock()
	o.path = path
	o.nextID = max(o.nextID, f.NextID)
	for _, e := range f.Entries {
		o.entries = append(o.entries, e.withDeliveryID())
	}
	for host, fails := range f.Failures {
		o.failures[host] = append(o.failures[host], fails...)
	}
	o.openFiles(path)
	hosts := o.hostsLocked()
	o.mu.Unlock()
	for _, h := range hosts {
		o.noteAttention(h)
	}
}

func (o *hostOutbox) hostsLocked() []string {
	seen := map[string]bool{}
	var out []string
	for _, e := range o.entries {
		if !seen[e.Host] {
			seen[e.Host] = true
			out = append(out, e.Host)
		}
	}
	for h := range o.failures {
		if !seen[h] {
			seen[h] = true
			out = append(out, h)
		}
	}
	return out
}

func (o *hostOutbox) saveLocked() bool {
	if o.path == "" {
		return false
	}
	f := outboxFile{Version: 1, NextID: o.nextID, Entries: o.entries, Failures: o.failures}
	data, err := jsonx.Marshal(f)
	if err != nil {
		return false
	}
	o.file.save(o.path, data)
	return true
}

func (o *hostOutbox) enqueue(e outboxEntry) (outboxEntry, int, *verbError) {
	host := e.Host
	o.mu.Lock()
	waiting := 0
	for _, queued := range o.entries {
		if queued.Host == host {
			waiting++
		}
	}
	if waiting >= outboxMaxPerHost || len(o.entries) >= outboxMaxTotal {
		o.mu.Unlock()
		return outboxEntry{}, waiting, verbErrCmd(ErrVerbRateLimited, strconv.Itoa(waiting)+" messages already wait for "+host+", which is the cap", "tuios hosts", "Nothing was queued. A machine whose link is down holds at most 64 messages here, 256 for every machine. Wait for the link, or dismiss the outbox item in the Inbox to discard what waits.")
	}
	o.nextID++
	e.ID, e.QueuedAt = o.nextID, time.Now().UnixNano()
	e = e.withDeliveryID()
	if e.News != nil {
		relay := *e.News
		relay.Unsent = true
		e.News = &relay
	}
	o.entries = append(o.entries, e)
	e.saveRequested = o.saveLocked()
	o.mu.Unlock()
	o.noteAttention(host)
	o.pushHost(host)
	return e, waiting + 1, nil
}

func (o *hostOutbox) pushHost(host string) {
	if o.d.fleet != nil {
		o.d.fleet.schedulePush(host)
	}
}

func (o *hostOutbox) count(host string) int {
	if o == nil {
		return 0
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	n := 0
	for _, e := range o.entries {
		if e.Host == host {
			n++
		}
	}
	return n
}

func (o *hostOutbox) discard(host string) int {
	o.mu.Lock()
	kept := o.entries[:0]
	dropped := 0
	var copies []string
	for _, e := range o.entries {
		if e.Host == host {
			dropped++
			copies = append(copies, e.Copies...)
			continue
		}
		kept = append(kept, e)
	}
	o.entries = kept
	delete(o.failures, host)
	if t := o.retry[host]; t != nil {
		t.Stop()
		delete(o.retry, host)
	}
	delete(o.backoff, host)
	o.saveLocked()
	o.mu.Unlock()
	if len(copies) > 0 {
		o.dropSaved(copies, outboxRetryMin)
	}
	if dropped > 0 {
		LogBasic("Discarded %s waiting for %s", plural.Count(dropped, "message"), host)
	}
	o.pushHost(host)
	return dropped
}

func (o *hostOutbox) kick(host string) {
	if o == nil {
		return
	}
	o.mu.Lock()
	if t := o.retry[host]; t != nil {
		t.Stop()
		delete(o.retry, host)
	}
	if o.paused || o.flushing[host] || !o.hasLocked(host) {
		o.mu.Unlock()
		return
	}
	o.flushing[host] = true
	o.mu.Unlock()
	go o.flush(host)
}

func (o *hostOutbox) hasLocked(host string) bool {
	for _, e := range o.entries {
		if e.Host == host {
			return true
		}
	}
	return false
}

func (o *hostOutbox) flush(host string) {
	defer func() {
		o.noteAttention(host)
		o.pushHost(host)
	}()
	for {
		o.mu.Lock()
		next, wait := o.nextLocked(host)
		if next == nil || o.paused || o.d.federation == nil || o.d.ctx.Err() != nil {
			delete(o.flushing, host)
			delete(o.backoff, host)
			if wait > 0 && o.retry[host] == nil {
				o.retry[host] = time.AfterFunc(wait, func() { o.kick(host) })
			}
			o.mu.Unlock()
			return
		}
		uploads := o.uploads
		o.mu.Unlock()
		drops := o.linkDrops(host)
		_, err := o.send(uploads, *next)
		if up, ok := errors.AsType[*uploadError](err); ok && uploads.Err() == nil {
			refused := o.setAside(*next, up, o.linkHeld(host, drops, up))
			if refused == nil && o.hostUp(host) {
				continue
			}
			err = cmp.Or(refused, err)
		}
		var remote *federation.RemoteError
		switch {
		case errors.Is(err, errNewsWaiting):
			o.mu.Lock()
			if e := o.newsEntryLocked(next.ID); e != nil {
				e.retryAt = time.Now().Add(newsGather)
			}
			o.mu.Unlock()
		case err == nil:
			LogBasic("Delivered queued message %d to %s", next.ID, host)
			o.remove(next.ID, nil)
		case errors.As(err, &remote), errors.Is(err, federation.ErrUnknownHost):
			LogBasic("Queued message %d to %s was refused there: %v", next.ID, host, err)
			if o.remove(next.ID, &outboxFailure{Session: next.Session, To: next.To, Reason: err.Error(), At: time.Now().UnixNano()}) {
				o.d.mailRefused(*next, err.Error())
			}
		default:
			o.mu.Lock()
			delete(o.flushing, host)
			o.mu.Unlock()
			up := o.hostUp(host)
			o.mu.Lock()
			if up && !o.flushing[host] && o.hasLocked(host) && o.retry[host] == nil && o.d.ctx.Err() == nil {
				wait := o.backoff[host]
				if wait == 0 {
					wait = outboxRetryMin
				}
				o.backoff[host] = min(2*wait, outboxRetryMax)
				LogBasic("Delivery of queued message %d to %s failed with the link up, trying again in %s: %v", next.ID, host, wait, err)
				o.retry[host] = time.AfterFunc(wait, func() { o.kick(host) })
			}
			o.mu.Unlock()
			return
		}
	}
}

func (o *hostOutbox) remove(id uint64, failed *outboxFailure) (found bool) {
	o.mu.Lock()
	var copies []string
	for i, e := range o.entries {
		if e.ID != id {
			continue
		}
		found, copies = true, e.Copies
		if rest := e.remainingNews(); rest != nil {
			o.nextID++
			rest.ID = o.nextID
			o.entries[i] = *rest
		} else {
			o.entries = append(o.entries[:i], o.entries[i+1:]...)
		}
		if failed != nil {
			fails := append(o.failures[e.Host], *failed)
			if len(fails) > outboxMaxFailures {
				fails = fails[len(fails)-outboxMaxFailures:]
			}
			o.failures[e.Host] = fails
		}
		break
	}
	requested := o.saveLocked()
	o.mu.Unlock()
	if !requested || !o.file.savedBy(time.Now().Add(saveReplyWait)) {
		LogError("The outbox still has an unsaved removal for message %d. Check the disk.", id)
	}
	if len(copies) > 0 {
		o.dropSaved(copies, outboxRetryMin)
	}
	return found
}

func (o *hostOutbox) waitReason(host string) string {
	if o.d.federation == nil {
		return ""
	}
	r, ok := o.d.federation.Report(host)
	if !ok || r.Status == federation.StatusUp {
		return ""
	}
	if r.Status == federation.StatusApproval {
		return federation.SignInSentence
	}
	return r.Reason
}

func (o *hostOutbox) noteAttention(host string) {
	o.mu.Lock()
	waiting := 0
	var since int64
	reason := ""
	for _, e := range o.entries {
		if e.Host == host {
			waiting++
			reason = cmp.Or(reason, e.Reason)
			if since == 0 {
				since = e.QueuedAt
			}
		}
	}
	fails := append([]outboxFailure(nil), o.failures[host]...)
	o.mu.Unlock()
	o.d.attention.noteOutbox(host, waiting, fails, since, cmp.Or(o.waitReason(host), reason))
}

func (d *Daemon) sendAgentMessageToHost(cs *connState, host, sessionName, to, from string, params json.RawMessage, news *newsRelay) (any, *verbError) {
	if cs != nil && (cs.viaLink || cs.paneOnly) {
		return nil, verbErrParam(ErrVerbForbidden, "send-agent-message with host is for a caller on this machine", "host", "It sends as this machine to another one. Nothing was sent.")
	}
	if host == federation.LocalHostName {
		return nil, invalidParam("host", "host local is this machine: send without host")
	}
	if verr := d.checkHostParam(host); verr != nil {
		return nil, verr
	}
	if sessionName == "" {
		return nil, invalidParam("session", "a message for another machine names the session there: the far machine's most recent session is not known here")
	}
	if from == AgentInboxHuman && !d.mayActAsHuman(cs) {
		return nil, humanForbiddenError("send-agent-message")
	}
	var fields map[string]json.RawMessage
	if err := jsonx.Unmarshal(params, &fields); err != nil {
		return nil, newVerbError(ErrVerbInvalidParams, "params: "+err.Error())
	}
	var deliveryID string
	if raw := fields["delivery_id"]; raw != nil && (jsonx.Unmarshal(raw, &deliveryID) != nil || len(deliveryID) > 80) {
		return nil, invalidParam("delivery_id", "Use a delivery ID of at most 80 bytes.")
	}
	if deliveryID == "" {
		fields["delivery_id"] = mustJSON(uuid.NewString())
	}
	delete(fields, "host")
	delete(fields, "human_nonce")
	if self := linkSelfName(d.hostedPaneHostName()); self != "" {
		fields["from_host"] = mustJSON(self)
	}
	out, err := jsonx.Marshal(fields)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, "could not encode the message")
	}

	var attachments []string
	if raw := fields["attachments"]; raw != nil {
		if err := jsonx.Unmarshal(raw, &attachments); err != nil {
			return nil, newVerbError(ErrVerbInvalidParams, "params: "+err.Error())
		}
	}
	e := outboxEntry{Host: host, Session: sessionName, To: to, Params: out, News: news}
	if ref := d.callerPaneRef(cs); ref != nil {
		e.Sender = ref.Window
		if to != "" && to != AgentInboxHuman && (from == "" || from == ref.Window) {
			e.ReportAt = time.Now().UnixNano()
		}
	}
	copies, verr := d.copyAttachments(cs, attachments)
	if verr != nil {
		return nil, verr
	}
	e.Copies = copies
	e.Pane, _ = d.statedPane(cs)

	if news != nil {
		if _, _, verr := d.outbox.enqueue(e); verr != nil {
			return nil, verr
		}
		if d.outbox.hostUp(host) {
			d.outbox.kick(host)
		}
		return nil, nil
	}
	if d.outbox.busy(host) {
		return d.queueForHost(e, "earlier mail waits")
	}

	raw, err := d.outbox.sendNow(e)
	var remote *federation.RemoteError
	switch {
	case err == nil:
		d.outbox.dropCopies(copies)
		var res map[string]any
		if jsonx.Unmarshal(raw, &res) != nil {
			res = map[string]any{"type": "agent_message_sent"}
		}
		res["host"] = host
		res["queued"] = false
		return res, nil
	case errors.As(err, &remote):
		d.outbox.dropCopies(copies)
		return nil, newVerbError(remote.Code, remote.Message)
	case errors.Is(err, federation.ErrUnknownHost):
		d.outbox.dropCopies(copies)
		message, code := federationErrorText(err)
		return nil, newVerbError(code, message)
	}
	return d.queueForHost(e, err.Error())
}

func (d *Daemon) queueForHost(e outboxEntry, why string) (any, *verbError) {
	host := e.Host
	copiesSaved := syncCopies(e.Copies)
	copies := e.Copies
	e, waiting, verr := d.outbox.enqueue(e)
	if verr != nil {
		d.outbox.dropCopies(copies)
		return nil, verr
	}
	LogBasic("Queued message %d for %s: %s", e.ID, host, why)
	saved := e.saveRequested && d.outbox.file.savedBy(time.Now().Add(saveReplyWait)) && copiesSaved
	if d.outbox.hostUp(host) {
		d.outbox.kick(host)
	}
	res := map[string]any{
		"saved":    saved,
		"type":     "agent_message_queued",
		"host":     host,
		"session":  e.Session,
		"to":       e.To,
		"queued":   true,
		"queue_id": e.ID,
		"waiting":  waiting,
	}
	if !saved {
		res["warning"] = "TUIOS cannot confirm the save. A crash can lose the message. Keep a copy. Check with the recipient before you send it again."
	}
	return res, nil
}

func outboxSummary(host string, waiting int, fails []outboxFailure, why string) string {
	var s string
	switch {
	case waiting == 1:
		s = "1 message waits for " + host
	case waiting > 1:
		s = strconv.Itoa(waiting) + " messages wait for " + host
	}
	if s != "" && why != "" {
		s += ". " + why
	}
	if len(fails) > 0 {
		last := fails[len(fails)-1]
		refused := strconv.Itoa(len(fails)) + " refused by " + host + ": " + last.Reason
		if s == "" {
			s = refused
		} else {
			s += "; " + refused
		}
	}
	return s
}

func (o *hostOutbox) pause() bool {
	o.mu.Lock()
	o.paused = true
	o.stopUploads()
	o.mu.Unlock()
	for by := time.Now().Add(outboxPauseWait); ; time.Sleep(10 * time.Millisecond) {
		o.mu.Lock()
		idle := len(o.flushing) == 0
		o.mu.Unlock()
		if idle {
			return true
		}
		if time.Now().After(by) {
			o.resume()
			return false
		}
	}
}

func (o *hostOutbox) resume() {
	o.mu.Lock()
	o.paused = false
	o.uploads, o.stopUploads = context.WithCancel(o.d.ctx)
	hosts := o.hostsLocked()
	o.mu.Unlock()
	for _, h := range hosts {
		if o.hostUp(h) {
			o.kick(h)
		}
	}
}

func (e outboxEntry) withDeliveryID() outboxEntry {
	var fields map[string]json.RawMessage
	if jsonx.Unmarshal(e.Params, &fields) != nil || fields == nil {
		return e
	}
	changed := false
	if e.News == nil && e.Sender == "" && string(fields["from"]) == `"`+taskByDaemon+`"` {
		var body string
		if jsonx.Unmarshal(fields["text"], &body) == nil && strings.HasPrefix(body, "[tuios: News of your agents.") {
			when := time.Unix(0, e.QueuedAt).UTC().Format(time.RFC3339)
			fields["subject"] = mustJSON("Agent news from " + when)
			fields["text"] = mustJSON(cutUTF8("This news waited since "+when+". The state may have changed.\n"+body, agentMsgMaxText))
			changed = true
		}
	}
	if fields["delivery_id"] == nil {
		fields["delivery_id"] = mustJSON("legacy-" + strconv.FormatInt(e.QueuedAt, 10) + "-" + strconv.FormatUint(e.ID, 10))
		changed = true
	}
	if changed {
		e.Params = mustJSON(fields)
	}
	return e
}
