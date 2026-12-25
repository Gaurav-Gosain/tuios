package main

import (
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const (
	noteAllow         = "allow"
	noteDeny          = "deny"
	noteOpen          = "open"
	noteReply         = "reply"
	noteChoice        = "choice."
	noteIDPrefix      = "inbox/"
	noteSummaryPrefix = "inbox-summary/"
	noteMaxPerSession = 3
)

type noteState struct {
	known      map[string]uint64
	shown      map[string]*mygo.Notification
	shownAt    map[string]time.Time
	primed     bool
	quietUntil time.Time
	quietTimer *time.Timer
	held       map[string]bool
	pending    []pendingAction
}

type noteSpec struct {
	title, body string
	actions     []mygo.NotificationAction
	level       mygo.NotificationLevel
	silent      bool
}

func noteNeeds(kind string) bool {
	switch kind {
	case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion, daemonclient.AttentionAsk:
		return true
	}
	return false
}

type notePolicy struct {
	waiting, done, failed, sound bool
	cfg                          config.NotifyConfig
}

func (p notePolicy) on(kind string) bool {
	if !p.cfg.On() {
		return false
	}
	set := p.cfg.Triggers
	explicit := map[string]*bool{
		daemonclient.AttentionApproval: set.Approval, daemonclient.AttentionPlan: set.Plan,
		daemonclient.AttentionQuestion: set.Question, daemonclient.AttentionAsk: set.Ask,
		daemonclient.AttentionMail: set.Mail, daemonclient.AttentionErrored: set.Errored,
		daemonclient.AttentionFinished: set.Finished,
	}[kind]
	if explicit != nil && !*explicit {
		return false
	}
	switch kind {
	case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion, daemonclient.AttentionAsk:
		return p.waiting
	case daemonclient.AttentionFinished:
		return p.done
	case daemonclient.AttentionErrored:
		return p.failed
	case daemonclient.AttentionMail:
		return true
	}
	return false
}

func (p notePolicy) talkOnly(kind string) bool {
	switch kind {
	case daemonclient.AttentionFinished:
		return p.cfg.Triggers.Finished == nil
	case daemonclient.AttentionErrored:
		return p.cfg.Triggers.Errored == nil
	}
	return false
}

func noteAction(id, title string) mygo.NotificationAction {
	return mygo.NotificationAction{ID: id, Title: title}
}

func noteOpenAction() mygo.NotificationAction {
	return mygo.NotificationAction{ID: noteOpen, Title: locales.NoteOpen(), Foreground: true}
}

func noteReplyAction(placeholder string) mygo.NotificationAction {
	return mygo.NotificationAction{ID: noteReply, Title: locales.NoteReply(), Authenticate: true,
		Input: &mygo.NotificationInput{Placeholder: placeholder, Button: locales.NoteSend()}}
}

func noteFor(it daemonclient.AttentionItem, p notePolicy) (noteSpec, bool) {
	if it.WithParentUntil != 0 || !p.on(it.Kind) || !it.Talked && p.talkOnly(it.Kind) {
		return noteSpec{}, false
	}
	name := it.Name
	if name == "" {
		name = it.Session
	}
	summary := flat(it.Summary)
	if tool, target, ok := ckAsk(summary); ok && tool != "" && target != "" {
		summary = tool + ": " + target
	}
	n := noteSpec{body: summary, silent: !p.sound}
	held := it.RequestID != "" && it.Kind != daemonclient.AttentionAsk
	can := func(decision string) bool { return held && slices.Contains(it.Options, decision) }
	switch it.Kind {
	case daemonclient.AttentionApproval:
		n.level = mygo.NotificationTimeSensitive
		n.title = locales.NoteApprovalTitle(name)
		if len(it.Risk) > 0 {
			n.title = locales.NoteRiskyTitle(name)
			n.body = strings.TrimSpace(summary + "\n" + locales.NoteRiskyRule(strings.Join(it.Risk, ", ")))
		} else if can("once") {
			n.actions = append(n.actions, mygo.NotificationAction{ID: noteAllow, Title: locales.NoteAllow(), Authenticate: true})
		}
		if can("deny") {
			n.actions = append(n.actions, mygo.NotificationAction{ID: noteDeny, Title: locales.NoteDeny(), Destructive: true})
		}
		n.actions = append(n.actions, noteOpenAction())
	case daemonclient.AttentionPlan:
		n.level = mygo.NotificationTimeSensitive
		n.title = locales.NotePlanTitle(name)
		if first, _, _ := strings.Cut(strings.TrimSpace(it.Summary), "\n"); first != "" {
			n.body = flat(first)
		}
		if len(it.Risk) == 0 && can("once") {
			n.actions = append(n.actions, mygo.NotificationAction{ID: noteAllow, Title: locales.NoteApprove(), Authenticate: true})
		}
		if can("deny") {
			n.actions = append(n.actions, mygo.NotificationAction{ID: noteDeny, Title: locales.NoteDeny(), Destructive: true})
		}
		n.actions = append(n.actions, noteOpenAction())
	case daemonclient.AttentionAsk:
		n.level = mygo.NotificationTimeSensitive
		n.title, n.body = locales.NoteAskTitle(name), summary
		if it.RequestID != "" && !dialogAsk(it) {
			for i, o := range it.Options {
				if i == 3 {
					break
				}
				a := noteAction(noteChoice+itoa(i), o)
				a.Authenticate = true
				n.actions = append(n.actions, a)
			}
		}
		n.actions = append(n.actions, noteOpenAction())
	case daemonclient.AttentionQuestion:
		n.level = mygo.NotificationTimeSensitive
		n.title, n.body = locales.NoteAskTitle(name), summary
		n.actions = append(n.actions, noteReplyAction(locales.NoteAnswerPlaceholder()), noteOpenAction())
	case daemonclient.AttentionFinished:
		n.title = locales.NotifyDoneTitle(name)
		n.silent = true
		n.actions = append(n.actions, noteReplyAction(locales.NoteNextPlaceholder()), noteOpenAction())
	case daemonclient.AttentionErrored:
		n.title = locales.NoteErroredTitle(name)
		n.actions = append(n.actions, noteOpenAction())
	case daemonclient.AttentionMail:
		n.title = locales.NoteMailTitle(name)
		n.silent = true
		n.actions = append(n.actions, noteOpenAction())
	default:
		return noteSpec{}, false
	}
	if p.cfg.ContentLevel() == config.NotifyContentTitle {
		n.body = it.Session
	}
	if n.body == "" {
		n.body = it.Session
	}
	return n, true
}

func (a *App) notePolicy() notePolicy {
	return notePolicy{waiting: a.set.NotifyWaiting, done: a.set.NotifyDone, failed: a.set.NotifyFailed,
		sound: a.set.NotifySound, cfg: a.notifyCfg}
}

func (a *App) inboxNotifies() bool { return a.cockpitClient() != nil && a.ck.loaded }

func (a *App) syncNotes() {
	ns := &a.notes
	if ns.known == nil {
		ns.known, ns.shown, ns.held = map[string]uint64{}, map[string]*mygo.Notification{}, map[string]bool{}
	}
	open := map[string]daemonclient.AttentionItem{}
	perSession := map[string][]daemonclient.AttentionItem{}
	for _, it := range a.ck.items {
		if it.Host != "" || it.Kind == daemonclient.AttentionOutbox || it.Kind == daemonclient.AttentionResume || it.Kind == daemonclient.AttentionHeldMail {
			continue
		}
		open[it.ID] = it
	}
	for id := range ns.known {
		if _, ok := open[id]; !ok {
			delete(ns.known, id)
			delete(ns.held, id)
			a.closeNote(noteIDPrefix + id)
		}
	}
	supported := mygo.NotificationsSupported()
	policy := a.notePolicy()
	now := time.Now()
	quiet := now.Before(ns.quietUntil)
	for _, it := range open {
		seq, seen := ns.known[it.ID]
		ns.known[it.ID] = it.Seq
		changed := !seen || seq != it.Seq || ns.held[it.ID]
		if !ns.primed || !changed || !supported {
			continue
		}
		if a.watchingPane(it.Session, it.Window) {
			delete(ns.held, it.ID)
			continue
		}
		spec, ok := noteFor(it, policy)
		if !ok {
			delete(ns.held, it.ID)
			continue
		}
		if a.calm {
			if !ns.held[it.ID] {
				a.calmHeld++
			}
			ns.held[it.ID] = true
			continue
		}
		if quiet {
			ns.held[it.ID] = true
			continue
		}
		delete(ns.held, it.ID)
		perSession[it.Session] = append(perSession[it.Session], it)
		a.showNote(noteIDPrefix+it.ID, it.Session, spec)
	}
	for sess := range perSession {
		a.foldSession(sess, open)
	}
	for id := range ns.shown {
		if sess, ok := strings.CutPrefix(id, noteSummaryPrefix); ok {
			a.foldSession(sess, open)
		}
	}
	ns.primed = true
	if quiet && len(ns.held) > 0 {
		a.armQuiet(ns.quietUntil.Sub(now))
	}
	a.trayChanged()
}

func (a *App) foldSession(sess string, open map[string]daemonclient.AttentionItem) {
	var needs []daemonclient.AttentionItem
	for _, it := range open {
		if it.Session == sess && noteNeeds(it.Kind) {
			needs = append(needs, it)
		}
	}
	summary := noteSummaryPrefix + sess
	if len(needs) <= noteMaxPerSession {
		a.closeNote(summary)
		return
	}
	for _, it := range needs {
		a.closeNote(noteIDPrefix + it.ID)
	}
	a.showNote(summary, sess, noteSpec{
		title:   locales.NoteSummaryTitle(itoa(len(needs)), sess),
		body:    locales.NoteSummaryBody(),
		actions: []mygo.NotificationAction{noteOpenAction()},
		level:   mygo.NotificationTimeSensitive,
		silent:  !a.set.NotifySound,
	})
}

func (a *App) showNote(id, group string, spec noteSpec) {
	if !mygo.NotificationsSupported() {
		return
	}
	if at, ok := a.notes.shownAt[id]; ok && time.Since(at) < 3*time.Second {
		spec.silent = true
	}
	if a.notes.shownAt == nil {
		a.notes.shownAt = map[string]time.Time{}
	}
	a.notes.shownAt[id] = time.Now()
	n := mygo.NewNotification(mygo.NotificationOptions{ID: id, Group: group, Title: spec.title, Body: spec.body,
		Silent: spec.silent, Actions: spec.actions, Level: spec.level})
	a.notes.shown[id] = n
	go func() {
		if err := n.Show(); err != nil {
			log.Printf("guios: notification: %v", err)
		}
	}()
}

func (a *App) closeNote(id string) {
	delete(a.notes.shownAt, id)
	if n := a.notes.shown[id]; n != nil {
		delete(a.notes.shown, id)
		n.Close()
	}
}

func (a *App) armQuiet(d time.Duration) {
	ns := &a.notes
	if ns.quietTimer != nil {
		ns.quietTimer.Stop()
	}
	ns.quietTimer = time.AfterFunc(d+50*time.Millisecond, func() { a.update(a.refreshCockpit) })
}

func (a *App) releaseHeld() {
	if len(a.notes.held) > 0 {
		a.syncNotes()
	}
}

func (a *App) watchingPane(sessionName, window string) bool {
	s := a.session(a.selected)
	if s == nil || s != a.localSession(sessionName) || !a.watching(a.selected) {
		return false
	}
	if a.win == nil || !a.winOpen || !a.win.IsFocused() {
		return false
	}
	return window == "" || a.focusOf(s) == window
}

func (a *App) noteItem(noteID string) (daemonclient.AttentionItem, bool) {
	id, ok := strings.CutPrefix(noteID, noteIDPrefix)
	if !ok {
		return daemonclient.AttentionItem{}, false
	}
	for _, it := range a.ck.items {
		if it.ID == id {
			return it, true
		}
	}
	return daemonclient.AttentionItem{}, false
}

func (a *App) noteAgent(it daemonclient.AttentionItem) client.Agent {
	for _, ag := range a.ck.agents {
		if ag.Host == "" && ag.Session == it.Session && ag.Window == it.Window {
			return ag
		}
	}
	return client.Agent{Session: it.Session, Window: it.Window, Name: it.Name, Harness: it.Harness, Workspace: it.Workspace}
}

func (a *App) noteClicked(noteID string) {
	if sess, ok := strings.CutPrefix(noteID, noteSummaryPrefix); ok {
		a.showWindow()
		if !a.ck.open {
			a.toggleCockpit()
		}
		_ = sess
		return
	}
	it, ok := a.noteItem(noteID)
	if !ok {
		a.showWindow()
		return
	}
	a.showWindow()
	a.goToAgent(a.noteAgent(it))
}

func (a *App) noteAction(noteID, action, text string) {
	if !a.ck.loaded {
		if a.notes.pending == nil {
			a.refreshCockpit()
		}
		a.notes.pending = append(a.notes.pending, pendingAction{noteID, action, text})
		return
	}
	it, ok := a.noteItem(noteID)
	if action == noteOpen || !ok && !strings.HasPrefix(noteID, noteIDPrefix) {
		a.noteClicked(noteID)
		return
	}
	if !ok {
		a.toast(locales.NoteGone())
		return
	}
	ag := a.noteAgent(it)
	switch {
	case action == noteAllow:
		if len(it.Risk) > 0 || it.RequestID == "" {
			a.noteClicked(noteID)
			return
		}
		a.ckSend(it, ag, "once", "")
	case action == noteDeny:
		if it.RequestID == "" {
			a.noteClicked(noteID)
			return
		}
		a.ckSend(it, ag, "deny", "")
	case strings.HasPrefix(action, noteChoice):
		i, err := strconv.Atoi(strings.TrimPrefix(action, noteChoice))
		if err != nil || it.RequestID == "" || dialogAsk(it) || i < 0 || i >= len(it.Options) {
			a.noteClicked(noteID)
			return
		}
		a.noteVerb(ag.Name, "answer-ask", map[string]any{"request_id": it.RequestID, "answer": it.Options[i]}, func() { a.noteClicked(noteID) })
	case action == noteReply:
		text = strings.TrimSpace(text)
		if text == "" {
			a.noteClicked(noteID)
			return
		}
		switch it.Kind {
		case daemonclient.AttentionQuestion:
			a.noteVerb(ag.Name, "respond", map[string]any{"session": it.Session, "window": it.Window, "action": "text", "value": text, "timeout": 3000},
				func() {
					a.showWindow()
					a.goToAgent(ag)
					a.draftFor(ag).text = text
				})
		case daemonclient.AttentionFinished:
			a.sendReply(ag, &ckDraft{text: text}, false)
		default:
			a.noteClicked(noteID)
		}
	default:
		a.noteClicked(noteID)
	}
}

type pendingAction struct{ id, action, text string }

var errNotTaken = errors.New("the prompt did not take the answer")

func (a *App) runPendingActions() {
	pending := a.notes.pending
	a.notes.pending = nil
	for _, p := range pending {
		a.noteAction(p.id, p.action, p.text)
	}
}

func (a *App) noteVerb(name, verb string, p map[string]any, failed func()) {
	cl := a.cockpitClient()
	if cl == nil {
		a.toast(locales.NoteNoLink())
		failed()
		return
	}
	go func() {
		raw, err := cl.Verb(verb, p, true)
		if err == nil && verb == "respond" {
			var out struct {
				SettledBy string `json:"settled_by"`
			}
			if jsonUnmarshal(raw, &out) == nil && out.SettledBy != "state" && out.SettledBy != "prompt" {
				err = errNotTaken
			}
		}
		a.update(func() {
			if err != nil {
				if err != errNotTaken {
					a.toast(ckAnswerError(err))
				}
				failed()
			} else {
				a.toast(locales.NoteSent(name))
			}
			a.refreshCockpit()
		})
	}()
}
