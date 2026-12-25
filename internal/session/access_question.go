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

func (d *Daemon) noteListedAs(request, listed string) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil || r.Listed == listed {
		return
	}
	r.Listed = listed
	d.attention.updateAsk(r.request, d.accessItem(r))
}

func (d *Daemon) showMachineAccess(request, access string) string {
	if access != config.LinkAllowRespond {
		return ""
	}
	id, err := newHumanNonce()
	if err != nil {
		return ""
	}
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.requestLocked(request)
	if r == nil || r.Kind != AccessMachine {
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
		ID string `json:"id"`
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
	if !ok {
		return nil, invalidParam("id", "this id was used, or it is older than two minutes. Press the answer again")
	}
	question, options, open := d.attention.askQuestion(r.request)
	if !open || len(options) != 2 {
		return nil, invalidParam("id", "the request has ended. Press the answer again")
	}
	return map[string]any{
		"type": "access_question", "request_id": r.request, "question": question,
		"machine": r.Machine, "listed": r.Listed, "pinned": !r.Unsure,
	}, nil
}

func givenLineForbidden(does string) *verbError {
	return hintedVerbError(ErrVerbForbidden, "this line tells the person here what another machine may do, so no other machine "+does+" it", &VerbHint{
		Detail: "Nothing was changed. The person does it on this machine.",
	})
}

func machineAllowedKey(machine string) string { return "given\x00" + strings.ToLower(machine) }

func (d *Daemon) noteMachineAnswers(machine, access string) {
	if d.attention == nil || access != config.LinkAllowRespond {
		return
	}
	now := time.Now()
	a := d.attention
	a.mu.Lock()
	defer a.mu.Unlock()
	a.upsertLocked(AttentionItem{
		Kind: AttentionFinished, Name: attentionText(machine, attentionMaxSummary),
		Summary: attentionText(machine+" may answer agents here since "+now.Format("15:04")+".", attentionMaxSummary),
		Given:   &AccessGiven{ID: AccessMachine + ":" + access + ":" + machine, Machine: machine, Access: access},
	})
}

func (d *Daemon) dropMachineAnswers(machine, access string) {
	if d.attention == nil || access != config.LinkAllowRespond {
		return
	}
	a := d.attention
	a.mu.Lock()
	defer a.mu.Unlock()
	a.closeKeyLocked(machineAllowedKey(machine), AttentionClosedResolved)
}
