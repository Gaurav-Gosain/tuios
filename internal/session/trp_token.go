package session

import (
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/trpinfo"
	"github.com/Gaurav-Gosain/tuios/internal/trptoken"
)

func trpTokenVerbs() map[string]verbEntry {
	tokenReturns := []verbParam{
		{Name: "id", Type: "string"},
		{Name: "label", Type: "string"},
		{Name: "grants", Type: "[]string"},
		{Name: "streams", Type: "[]string"},
		{Name: "session", Type: "string"},
		{Name: "session_id", Type: "string"},
		{Name: "panes", Type: "[]string"},
		{Name: "ports", Type: "[]int"},
		{Name: "created", Type: "string"},
		{Name: "expires", Type: "string"},
	}
	return map[string]verbEntry{
		"trp-token-create": {
			scope: scopeDeny,
			link:  needRelay,
			params: []verbParam{
				{Name: "label", Type: "string"},
				{Name: "grants", Type: "[]string", Accepted: grantAccepted},
				{Name: "streams", Type: "[]string", Accepted: trptoken.StreamNames},
				sessionParam,
				{Name: "panes", Type: "[]string"},
				{Name: "ports", Type: "[]int"},
				{Name: "expires", Type: "string", Default: "1h"},
			},
			returns: append([]verbParam{
				{Name: "token", Type: "string"},
				{Name: "scopes", Type: "[]string"},
				{Name: "running", Type: "bool"},
				{Name: "pin", Type: "string"},
				{Name: "port", Type: "int"},
			}, tokenReturns...),
			handler: (*Daemon).verbTRPTokenCreate,
		},
		"trp-token-list": {
			scope: scopeDeny,
			link:  needRelay,
			returns: []verbParam{
				{Name: "tokens", Type: "[]object"},
			},
			handler: (*Daemon).verbTRPTokenList,
		},
		"restrict-to-grants": {
			scope: scopeOpen,
			link:  needNothing,
			params: []verbParam{
				{Name: "grants", Type: "[]string", Required: true, Accepted: grantAccepted},
				sessionParam,
				{Name: "panes", Type: "[]string"},
				{Name: "label", Type: "string"},
			},
			returns: []verbParam{
				{Name: "grants", Type: "[]string"},
				{Name: "session", Type: "string"},
				{Name: "panes", Type: "[]string"},
			},
			handler: (*Daemon).verbRestrictToGrants,
		},
		"trp-token-revoke": {
			scope: scopeDeny,
			link:  needRelay,
			params: []verbParam{
				{Name: "id", Type: "string", Required: true},
			},
			returns: []verbParam{
				{Name: "id", Type: "string"},
				{Name: "revoked", Type: "bool"},
			},
			handler: (*Daemon).verbTRPTokenRevoke,
		},
	}
}

func (d *Daemon) tokenCallerAllowed(cs *connState, verb string, want Grants) *verbError {
	if cs != nil && (cs.viaLink || cs.paneOnly) {
		return hintedVerbError(ErrVerbForbidden, verb+" is for the machine that runs the TRP server", &VerbHint{
			Detail: "Agent tokens are made, listed and revoked on the machine whose TRP server takes them, by the person there. Nothing was changed.",
		})
	}
	pa := d.paneAuthority(cs)
	if pa == nil && d.connFromPane(cs) {
		LogBasic("Client %s refused %s: it runs in a pane that tuios cannot place", cs.clientID, verb)
		return hintedVerbError(ErrVerbForbidden, verb+" is refused: the caller runs in a pane, and tuios cannot find which pane", &VerbHint{
			Detail: "A process that left its pane keeps the environment of the pane, so tuios does not take it for the person. Run the command in a terminal outside tuios, or in the pane itself. Nothing was changed.",
		})
	}
	if pa == nil {
		return nil
	}
	if pa.via == viaToken {
		return hintedVerbError(ErrVerbForbidden, verb+" is refused for an agent token", &VerbHint{
			Detail: "An agent token cannot make, list or revoke tokens, so it cannot outlive its own expiry or its revoke. Nothing was changed.",
		})
	}
	if pa.plugin != "" || !pa.grants.Has(GrantAdmin) || !pa.grants.Covers(want) {
		return hintedVerbError(ErrVerbForbidden, verb+" is refused: an agent token cannot give more than its maker holds", &VerbHint{
			Verb:   "pane-grants",
			Detail: "A pane makes or revokes an agent token only when it holds admin and every grant of the token. The person can do it from a terminal outside tuios, or in the settings. Nothing was changed.",
		})
	}
	return nil
}

type tokenView struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	Grants    []string `json:"grants"`
	Streams   []string `json:"streams"`
	Session   string   `json:"session,omitempty"`
	SessionID string   `json:"session_id,omitempty"`
	Panes     []string `json:"panes,omitempty"`
	Ports     []int    `json:"ports,omitempty"`
	Created   string   `json:"created"`
	Expires   string   `json:"expires"`
}

func (d *Daemon) viewToken(r trptoken.Record) tokenView {
	v := tokenView{
		ID: r.ID, Label: r.Label, Grants: r.Grants, Streams: r.Streams,
		Session: r.Session, SessionID: r.SessionID, Panes: r.Panes, Ports: r.Ports,
		Created: r.Created.UTC().Format(time.RFC3339), Expires: r.Expires.UTC().Format(time.RFC3339),
	}
	if v.Grants == nil {
		v.Grants = []string{}
	}
	if v.Streams == nil {
		v.Streams = []string{}
	}
	if name := d.sessionNameByID(r.SessionID); name != "" {
		v.Session = name
	}
	return v
}

func (d *Daemon) verbTRPTokenCreate(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Label   string   `json:"label"`
		Grants  []string `json:"grants"`
		Streams []string `json:"streams"`
		Session string   `json:"session"`
		Panes   []string `json:"panes"`
		Ports   []int    `json:"ports"`
		Expires string   `json:"expires"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	ttl, err := trptoken.ParseTTL(p.Expires)
	if err != nil {
		return nil, invalidParam("expires", err.Error())
	}
	spec := trptoken.Spec{Label: p.Label, Grants: p.Grants, Streams: p.Streams, Ports: p.Ports, TTL: ttl}
	want, _ := config.CanonicalPaneGrants(p.Grants)
	if verr := d.tokenCallerAllowed(cs, "trp-token-create", grantsFromNames(want)); verr != nil {
		return nil, verr
	}
	if p.Session != "" {
		sess, verr := d.resolveVerbSession(cs, p.Session)
		if verr != nil {
			return nil, verr
		}
		spec.SessionID, spec.Session = sess.ID, sess.Name()
		st := sess.GetState()
		for _, ref := range p.Panes {
			i, err := findWindowStateIndex(st.Windows, ref)
			if err != nil {
				return nil, invalidParam("panes", "pane "+echoName(ref)+" is not in session "+echoName(sess.Name()))
			}
			if id := st.Windows[i].ID; !slices.Contains(spec.Panes, id) {
				spec.Panes = append(spec.Panes, id)
			}
		}
	} else if len(p.Panes) > 0 {
		return nil, invalidParam("panes", "panes must be in the session of the token: give the session too")
	}
	if _, err := trptoken.Validate(spec); err != nil {
		return nil, invalidParam("grants", err.Error())
	}
	tok, rec, err := trptoken.Open().Create(spec, time.Now())
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	LogBasic("TRP agent token %s (%s) made: %v", rec.ID, rec.Label, rec.Scopes())
	res := map[string]any{"type": "trp_token", "token": tok, "scopes": rec.Scopes(), "running": false}
	v := d.viewToken(rec)
	raw, _ := jsonx.Marshal(v)
	_ = jsonx.Unmarshal(raw, &res)
	if in, err := trpinfo.ReadInfo(); err == nil {
		res["running"], res["pin"], res["port"] = true, in.Pin, in.Port
	}
	return res, nil
}

func (d *Daemon) verbTRPTokenList(cs *connState, _ json.RawMessage) (any, *verbError) {
	if verr := d.tokenCallerAllowed(cs, "trp-token-list", 0); verr != nil {
		return nil, verr
	}
	recs, err := trptoken.Open().List(time.Now())
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	out := make([]tokenView, 0, len(recs))
	for _, r := range recs {
		out = append(out, d.viewToken(r))
	}
	return map[string]any{"type": "trp_tokens", "tokens": out}, nil
}

func (d *Daemon) verbTRPTokenRevoke(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		ID string `json:"id"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.ID == "" {
		return nil, invalidParam("id", "id is required: the id of the token, as trp-token-list gives it")
	}
	store := trptoken.Open()
	var want Grants
	if recs, err := store.List(time.Now()); err == nil {
		for _, r := range recs {
			if r.ID == p.ID {
				want = grantsFromNames(r.Grants)
			}
		}
	}
	if verr := d.tokenCallerAllowed(cs, "trp-token-revoke", want); verr != nil {
		return nil, verr
	}
	ok, err := store.Revoke(p.ID)
	if err != nil {
		return nil, newVerbError(ErrVerbInternal, err.Error())
	}
	if !ok {
		return nil, invalidParam("id", "no token has id "+echoName(p.ID)+": it expired, was revoked, or never existed")
	}
	LogBasic("TRP agent token %s revoked", p.ID)
	return map[string]any{"type": "trp_token_revoked", "id": p.ID, "revoked": true}, nil
}

const viaToken = "agent-token"

type tokenAuthority struct {
	label     string
	grants    Grants
	sessionID string
	panes     []string
}

func (d *Daemon) tokenPaneAuth(ta *tokenAuthority) *paneAuth {
	return &paneAuth{
		window:    "token:" + ta.label,
		session:   d.sessionNameByID(ta.sessionID),
		sessionID: ta.sessionID,
		via:       viaToken,
		grants:    ta.grants,
		explicit:  true,
		panes:     ta.panes,
	}
}

func (d *Daemon) verbRestrictToGrants(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Grants  *[]string `json:"grants"`
		Session string    `json:"session"`
		Panes   []string  `json:"panes"`
		Label   string    `json:"label"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if p.Grants == nil {
		return nil, invalidParam("grants", "grants is required: the grants to hold the connection to, or none", grantAccepted...)
	}
	g, verr := parseGrantsParam(*p.Grants)
	if verr != nil {
		return nil, verr
	}
	if cs == nil || cs.viaLink || cs.paneOnly {
		return nil, scopeWidenError("grants", "a connection over a link is held to its link policy")
	}
	if cs.tokenBound.Load() != nil || cs.scope.Load() != nil {
		return nil, scopeWidenError("grants", "this connection is already restricted, and a restriction cannot be changed")
	}
	if pa := d.paneAuthority(cs); pa != nil {
		return nil, scopeWidenError("grants", "the caller runs in a pane or a plugin, which holds grants of its own")
	}
	ta := &tokenAuthority{label: p.Label, grants: g}
	if ta.label == "" {
		ta.label = cs.clientID
	}
	if p.Session != "" {
		sess := d.manager.GetSessionByID(p.Session)
		if sess == nil {
			var verr *verbError
			if sess, verr = d.resolveVerbSession(cs, p.Session); verr != nil {
				return nil, verr
			}
		}
		ta.sessionID = sess.ID
		st := sess.GetState()
		for _, ref := range p.Panes {
			i, err := findWindowStateIndex(st.Windows, ref)
			if err != nil {
				return nil, invalidParam("panes", "pane "+echoName(ref)+" is not in session "+echoName(sess.Name()))
			}
			ta.panes = append(ta.panes, st.Windows[i].ID)
		}
	} else if len(p.Panes) > 0 {
		return nil, invalidParam("panes", "panes must be in the session: give the session too")
	}
	if len(*p.Grants) > 0 && g == 0 && !strings.EqualFold(strings.TrimSpace((*p.Grants)[0]), grantNone) {
		return nil, invalidParam("grants", "no valid grant", grantAccepted...)
	}
	cs.tokenBound.Store(ta)
	cs.paneView.Store(d.tokenPaneAuth(ta))
	LogBasic("Client %s held to grants %s, session %q, panes %v, for %s", cs.clientID, g.String(), d.sessionNameByID(ta.sessionID), ta.panes, ta.label)
	return map[string]any{
		"type":    "connection_restricted",
		"grants":  g.Names(),
		"session": d.sessionNameByID(ta.sessionID),
		"panes":   ta.panes,
	}, nil
}

func (d *Daemon) holdTokenTarget(verb string, pa *paneAuth, params json.RawMessage) *verbError {
	deny := func(why string) *verbError { return grantForbidden(verb, pa, why) }
	kind := grantKind(verb)
	if kind == scopeSelf {
		return deny("it writes the record of a pane, and a token is no pane")
	}
	if len(pa.panes) == 0 {
		return nil
	}
	switch kind {
	case scopeWrite, scopeMail, scopeLaunch, scopeTask, scopeBufferWrite:
	default:
		return nil
	}
	if !typingVerbs[verb] && verb != "respond" {
		return deny("the token types only into its panes, and " + verb + " does more than type into a pane")
	}
	var m map[string]json.RawMessage
	_ = jsonx.Unmarshal(params, &m)
	str := func(name string) string {
		var s string
		if raw, ok := m[name]; ok {
			_ = jsonx.Unmarshal(raw, &s)
		}
		return s
	}
	window := str("window")
	if window == "" {
		return deny("name the pane with window: the token types only into its panes")
	}
	name := str("session")
	if name == "" {
		name = pa.session
	}
	sess, _ := d.manager.ResolveSession(name)
	if sess == nil || sess.ID != pa.sessionID {
		return deny("the token types only into its panes, in session " + echoName(pa.session))
	}
	st := sess.GetState()
	i, err := findWindowStateIndex(st.Windows, window)
	if err != nil || !slices.Contains(pa.panes, st.Windows[i].ID) {
		return deny("pane " + echoName(window) + " is not one of the panes of the token")
	}
	return nil
}
