package session

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const accessShowFor = 2 * time.Minute

type accessShow struct {
	id   string
	till time.Time
}

func (d *Daemon) showMachineAccess(request, access, listed string) string {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil {
		return ""
	}
	if r.Listed != listed {
		r.Listed = listed
		d.refreshAccessLocked(r)
	}
	id, err := newHumanNonce()
	if err != nil || access != config.LinkAllowRespond {
		return ""
	}
	r.show = accessShow{id: id, till: accessNow().Add(accessShowFor)}
	return id
}

var accessNow = time.Now

func (d *Daemon) takeShownAccess(id string) (accessRecord, bool) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		if id == "" || r.show.id != id {
			continue
		}
		till := r.show.till
		r.show = accessShow{}
		return *r, r.State == AccessOpen && r.request != "" && accessNow().Before(till)
	}
	return accessRecord{}, false
}

func (d *Daemon) verbAccessQuestion(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID   string `json:"id"`
		Here string `json:"here"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink || !d.callerIsPerson(cs, "", "") {
		return nil, hintedVerbError(ErrVerbForbidden, "access-question is for the person: the caller runs inside a pane of this daemon or over a link", &VerbHint{
			Detail: "Nothing was shown. The person runs tuios access answer in a terminal outside tuios.",
		})
	}
	r, ok := d.takeShownAccess(strings.TrimSpace(p.ID))
	question, _, open := d.attention.askQuestion(r.request)
	if !ok || !open {
		return nil, invalidParam("id", "this id was used, or it is older than two minutes. Press the answer again")
	}
	here := d.hereName()
	if p.Here != "" && len(p.Here) <= 64 && linkPeerPattern().MatchString(p.Here) {
		here = p.Here
	}
	return map[string]any{
		"type": "access_question", "request_id": r.request, "question": question, "here": here,
		"item": d.accessItemAt(&r, here, "on "+here),
	}, nil
}

func (s *accessStore) machineAskLocked(want *accessRecord) *accessRecord {
	var found, refused *accessRecord
	for _, r := range s.records {
		if r.Kind != AccessMachine || r.Access != want.Access || !strings.EqualFold(r.Machine, want.Machine) {
			continue
		}
		if r.State == AccessRefused {
			if (r.Unsure == want.Unsure && r.Pair == want.Pair) || (!r.Unsure && r.Pair == "") {
				refused = r
			}
			continue
		}
		if r.Unsure == want.Unsure && r.Pair == want.Pair && (r.State == AccessAllowed || !r.Unsure || r.link == "" || r.link == want.link) {
			found = r
		}
	}
	if found == nil {
		return refused
	}
	found.link = want.link
	return found
}

func (d *Daemon) linkEnded(clientID string) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, r := range s.records {
		if r.link == clientID {
			r.link = ""
		}
	}
}

func givenLineForbidden(does string) *verbError {
	return hintedVerbError(ErrVerbForbidden, "this line tells the person here what another machine may do, so no other machine "+does+" it", &VerbHint{
		Detail: "Nothing was changed. The person does it on this machine.",
	})
}

func machineAllowedKey(g *AccessGiven) string { return "given\x00" + strings.ToLower(g.ID) }

func (d *Daemon) noteMachineAnswers(machine, access string, withKey bool) {
	if access != config.LinkAllowRespond {
		return
	}
	summary := machine + " may answer agents here since " + time.Now().Format("2 Jan 15:04") + "."
	if withKey {
		summary += " Only with its paired key."
	}
	a := d.attention
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{
		Kind: AttentionFinished, Name: machine, Summary: summary,
		Given: &AccessGiven{ID: machineAccessID(access, machine, withKey), Machine: machine, Access: access, WithKey: withKey},
	})
}

func (d *Daemon) dropGivenLines() {
	a := d.attention
	if a == nil {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, items := range []map[string]*AttentionItem{a.items, a.snoozed} {
		for _, it := range items {
			if it.Given != nil && !d.machineAllows(it.Given.Machine, it.Given.Access, it.Given.WithKey) {
				a.closeKeyLocked(machineAllowedKey(it.Given), AttentionClosedResolved)
			}
		}
	}
}
