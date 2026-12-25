package session

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/shquote"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
)

// AccessNames is what request-access takes from a pane: the pane grants a
// person may give on request, and the two kinds of prompt a lead answers.
// admin is not one of them, because it lets a pane give access to others.
var AccessNames = append(sortx.DeleteFunc(slices.Clone(config.PaneGrantNames), func(n string) bool {
	return n == config.PaneGrantAdmin
}), LeadAnswerNames...)

var requestAccessAccepted = append(slices.Clone(AccessNames), config.LinkCapabilities...)

func (d *Daemon) verbRequestAccess(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Access     string `json:"access"`
		Reason     string `json:"reason"`
		Wait       *bool  `json:"wait"`
		Timeout    int    `json:"timeout"`
		HumanNonce string `json:"human_nonce"`
		Instance   string `json:"instance"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	p.Access = strings.ToLower(strings.TrimSpace(p.Access))
	if p.Timeout < 0 {
		return nil, invalidParam("timeout", "timeout is milliseconds and cannot be negative")
	}
	if cs != nil && cs.viaLink {
		return d.requestMachineAccess(cs, p.Access, p.HumanNonce, p.Instance)
	}
	pa := d.paneAuthority(cs)
	if pa.provenPane() == "" {
		return nil, verbErrDetail(ErrVerbForbidden, "request-access is for an agent in a pane of this machine", "Nothing was asked. Run it in the agent's own pane.")
	}
	if p.Access == config.PaneGrantAdmin {
		return nil, hintedVerbError(ErrVerbForbidden, "no request can ask for admin: it lets a pane give access to others", &VerbHint{
			Param: "access", Accepted: AccessNames,
			Detail: "Nothing was asked. Ask for the one access that you need.",
		})
	}
	if !slices.Contains(AccessNames, p.Access) {
		return nil, invalidParam("access", echoName(p.Access)+" is not an access that a pane can ask for", AccessNames...)
	}
	kind, want := AccessPane, grantByName[p.Access]
	lead, _ := leadKindsFrom([]string{p.Access})
	if lead != 0 {
		kind, want = AccessLead, 0
	}
	if (kind == AccessPane && pa.grants.Has(want)) || (kind == AccessLead && d.manager.grants.leadOf(pa.window)&lead != 0) {
		return accessResult(p.Access, AccessAllowed, "", "You have this access already."), nil
	}
	if !askLineShown(p.Reason, attentionMaxSummary) {
		return nil, invalidParam("reason", "reason is required: one line of printable text, at most 160 bytes, that says what you need the access for")
	}
	sess := d.sessionHoldingWindow(pa.window)
	if sess == nil {
		return nil, newVerbError(ErrVerbPTYNotFound, "the pane that asks has closed")
	}
	w, ok := findWindowStatePtr(sess.GetState(), pa.window)
	if !ok {
		w = &WindowState{}
	}
	if why := d.leadMayHold(w, lead, want); why != "" {
		return nil, verbErrDetail(ErrVerbForbidden, why, "Nothing was asked. Tell the agent that started you, or the person, what you need.")
	}
	ask := accessRecord{Kind: kind, Access: p.Access, Window: pa.window, Reason: attentionText(p.Reason, attentionMaxSummary)}
	d.markAccess(cs, sess, w, &ask)
	r, verr := d.askAccess(ask)
	if verr != nil {
		return nil, verr
	}
	if r.State != AccessOpen {
		return accessResult(p.Access, r.State, "", accessNote(r.State)), nil
	}
	if p.Wait != nil && !*p.Wait {
		return accessResult(p.Access, AccessOpen, r.request, accessNote(AccessOpen)), nil
	}
	timeout := d.askWait
	if p.Timeout > 0 {
		timeout = min(time.Duration(p.Timeout)*time.Millisecond, MaxAskWait)
	}
	hold, out, settled, err := d.attention.joinAsk(r.request)
	switch {
	case errors.Is(err, errAskBusy):
		return accessResult(p.Access, AccessOpen, r.request, accessNote(AccessOpen)), nil
	case err != nil:
		return accessResult(p.Access, d.accessState(kind, p.Access, pa.window), r.request, ""), nil
	case !settled:
		res := d.awaitAsk(cs, hold, timeout, true)
		if status, _ := res["status"].(string); status == AskPending {
			return accessResult(p.Access, AccessOpen, r.request, accessNote(AccessOpen)), nil
		} else if status != AskAnswered {
			out.Reason = status
		}
	}
	state := d.accessState(kind, p.Access, pa.window)
	if state == "" {
		return accessResult(p.Access, AccessRefused, r.request, "The request ended with no answer ("+strings.ReplaceAll(out.Reason, "_", " ")+")."), nil
	}
	return accessResult(p.Access, state, r.request, accessNote(state)), nil
}

func accessNote(state string) string {
	switch state {
	case AccessAllowed:
		return "The person allowed it."
	case AccessRefused:
		return "The person said no. Do not ask again, and do not do it another way. The person can change it in Settings, Daemon, Access."
	}
	return "The request waits for the person, and stays open. Go on with other work. The answer also comes as a message."
}

func accessResult(access, status, request, note string) map[string]any {
	out := map[string]any{"type": "access_request", "access": access, "status": status, "note": note}
	if request != "" {
		out["request_id"] = request
	}
	return out
}

func (d *Daemon) accessState(kind, access, window string) string {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.findLocked(kind, access, window, ""); r != nil {
		return r.State
	}
	return ""
}

func (d *Daemon) askAccess(want accessRecord) (accessRecord, *verbError) {
	s := &d.access
	s.mu.Lock()
	defer s.mu.Unlock()
	d.endAccessLocked(func(r *accessRecord) bool { return want.Window != "" && r.Window == want.Window && !d.accessStands(r) })
	r := s.findLocked(want.Kind, want.Access, want.Window, want.Machine)
	if want.Kind == AccessMachine {
		r = s.machineAskLocked(&want)
	}
	if r != nil {
		if r.State != AccessAllowed {
			return *r, nil
		}
		s.dropLocked(func(o *accessRecord) bool { return o == r })
	}
	want.ID, want.At = newApprovalID(), time.Now().UnixNano()
	if verr := d.openAccessLocked(&want); verr != nil {
		return want, verr
	}
	LogBasic("Access %s asked for by %s%s", want.Access, shortWindowID(want.Window), want.Machine)
	return want, nil
}

func (d *Daemon) listedAs(peer, instance string) string {
	if instance == "" || d.federation == nil {
		return ""
	}
	listed := ""
	for _, name := range d.federation.Table().Names() {
		r, ok := d.federation.Report(name)
		if !ok || r.Status != federation.StatusUp || r.Instance != instance {
			continue
		}
		if listed != "" || strings.EqualFold(name, peer) {
			return ""
		}
		listed = name
	}
	return listed
}

func (d *Daemon) requestMachineAccess(cs *connState, access, nonce, instance string) (any, *verbError) {
	refuse := func(why string) (any, *verbError) {
		LogBasic("Link %s refused request-access: %s", cs.clientID, why)
		return nil, verbErrDetail(ErrVerbForbidden, why, "Nothing was asked.")
	}
	if !d.humanNonceHeld(nonce, cs) {
		return refuse("a machine asks for access only when the person uses it at an attached client")
	}
	if !slices.Contains(config.LinkCapabilities, access) {
		return nil, invalidParam("access", echoName(access)+" is not an access that a machine can ask for", config.LinkCapabilities...)
	}
	if peer, refused := d.pinnedRefusal(cs); refused != pinOK {
		return refuse("the ssh key of " + peer + " is not the one that this machine let in. Pair the machine again with tuios pair")
	}
	cs.mu.Lock()
	peer, pinned, pair := cs.linkPeer, cs.linkPinned, ""
	if pinned {
		pair = cs.linkPair
	}
	cs.mu.Unlock()
	if peer == "" {
		return refuse("the machine that asks gave no name")
	}
	if d.linkPolicy(cs).Allows(access) {
		return accessResult(access, AccessAllowed, "", "This machine has the access already."), nil
	}
	listed := d.listedAs(peer, instance)
	r, verr := d.askAccess(accessRecord{Kind: AccessMachine, Access: access, Machine: peer, Listed: listed, Unsure: !pinned, Pair: pair, link: cs.clientID})
	if verr != nil {
		return nil, verr
	}
	res := accessResult(access, r.State, r.request, "")
	if id := d.showMachineAccess(r.request, access, listed); id != "" {
		res["question_id"] = id
	}
	return res, nil
}

func (d *Daemon) accessPerson(cs *connState, verb, nonce, sessionName string) *verbError {
	if d.callerIsPerson(cs, nonce, d.sessionIDOf(sessionName)) {
		return nil
	}
	return verbErrDetail(ErrVerbForbidden, verb+" is for the person: the caller runs inside a pane of this daemon or over a link", "Nothing was changed, and no access allows it. The person uses Settings, Daemon, Access, or runs tuios access in a terminal outside tuios.")
}

func (d *Daemon) verbListAccess(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session    string `json:"session"`
		HumanNonce string `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := d.accessPerson(cs, "list-access", p.HumanNonce, p.Session); verr != nil {
		return nil, verr
	}
	return map[string]any{"type": "access_list", "entries": d.accessEntries()}, nil
}

func (d *Daemon) verbRemoveAccess(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID         string `json:"id"`
		Session    string `json:"session"`
		HumanNonce string `json:"human_nonce"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if verr := d.accessPerson(cs, "remove-access", p.HumanNonce, p.Session); verr != nil {
		return nil, verr
	}
	if cs != nil && cs.viaLink {
		return nil, verbErrDetail(ErrVerbForbidden, "access on this machine is changed only at a client attached on this machine", "Nothing was changed. The person uses Settings, Daemon, Access on this machine.")
	}
	e, verr := d.removeAccess(p.ID)
	if verr != nil {
		return nil, verr
	}
	res := map[string]any{"type": "access_removed", "removed": e, "entries": d.accessEntries()}
	if e.State == AccessAllowed && e.Kind != AccessMachine {
		if warning := d.takenAwayWarning(d.sessionHoldingWindow(e.Window)); warning != "" {
			res["warning"] = warning
		}
	} else if cut := d.takeLinkCuts(); cut != "" {
		res["warning"] = cut
	}
	return res, nil
}

func neededAccess(why string) string {
	if !strings.Contains(why, "need") {
		return ""
	}
	for _, n := range AccessNames {
		if strings.Contains(why, "the "+n+" grant") {
			return n
		}
	}
	return ""
}

func requestAccessCommand(access string) string {
	return "tuios request-access " + access + " --reason " + shquote.Word("<why you need it>")
}
