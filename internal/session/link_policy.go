package session

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/netwatch"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

const linkPolicyVerb = "link-peer"

const capRelay = "*"

type linkNeed uint16

const (
	needDeclared linkNeed = 1 << iota
	needRelayBit
	needListBit
	needMailBit
	needOpenBit
	needWriteBit
	needRespondBit
	needFilesBit
	needTranscriptsBit
	needPreviewBit
)

const (
	needNothing     = needDeclared
	needRelay       = needDeclared | needRelayBit
	needList        = needDeclared | needListBit
	needMail        = needDeclared | needMailBit
	needOpen        = needDeclared | needOpenBit
	needWrite       = needDeclared | needWriteBit
	needRespond     = needDeclared | needRespondBit
	needFiles       = needDeclared | needFilesBit
	needTranscripts = needDeclared | needTranscriptsBit
	needPreview     = needDeclared | needPreviewBit
)

var linkNeedNames = [...]struct {
	bit  linkNeed
	name string
}{
	{needRelayBit, capRelay},
	{needListBit, config.LinkAllowList},
	{needMailBit, config.LinkAllowMail},
	{needOpenBit, config.LinkAllowOpen},
	{needWriteBit, config.LinkAllowWrite},
	{needRespondBit, config.LinkAllowRespond},
	{needFilesBit, config.LinkAllowFiles},
	{needTranscriptsBit, config.LinkAllowTranscripts},
	{needPreviewBit, config.LinkAllowPreview},
}

func (n linkNeed) list() []string {
	var out []string
	for _, b := range linkNeedNames {
		if n&b.bit != 0 {
			out = append(out, b.name)
		}
	}
	return out
}

type linkCaps [3]string

func (c linkCaps) list() []string {
	for i, name := range c {
		if name == "" {
			return c[:i]
		}
	}
	return c[:]
}

var msgCapabilities = map[MessageType]linkCaps{
	MsgHello:             {},
	MsgDetach:            {},
	MsgPing:              {},
	MsgList:              {config.LinkAllowList},
	MsgSubscribePTY:      {config.LinkAllowList},
	MsgUnsubscribePTY:    {config.LinkAllowList},
	MsgGetTerminalState:  {config.LinkAllowList},
	MsgReadHistory:       {config.LinkAllowList},
	MsgPTYLag:            {config.LinkAllowList},
	MsgPTYFrameDrawn:     {config.LinkAllowList},
	MsgPTYGraphicsTaken:  {config.LinkAllowList},
	MsgClientAway:        {config.LinkAllowList},
	MsgReadDir:           {config.LinkAllowList},
	MsgWatchDir:          {config.LinkAllowList},
	MsgGetLogs:           {config.LinkAllowList},
	MsgAttach:            {config.LinkAllowList, config.LinkAllowWrite},
	MsgInput:             {config.LinkAllowWrite},
	MsgResize:            {config.LinkAllowWrite},
	MsgClientFocus:       {config.LinkAllowWrite},
	MsgClientGraphics:    {config.LinkAllowWrite},
	MsgClientActivity:    {config.LinkAllowWrite},
	MsgTypeAtPrompt:      {config.LinkAllowWrite},
	MsgClosePTY:          {config.LinkAllowWrite},
	MsgUpdateState:       {config.LinkAllowWrite},
	MsgLayoutTree:        {config.LinkAllowWrite},
	MsgMasterLayout:      {config.LinkAllowWrite},
	MsgScrollColumns:     {config.LinkAllowWrite},
	MsgSidebarVisibility: {config.LinkAllowWrite},
	MsgSessionUsed:       {config.LinkAllowWrite},
	MsgClientTheme:       {config.LinkAllowWrite},
	MsgExecuteCommand:    {config.LinkAllowWrite},
	MsgCommandResult:     {config.LinkAllowWrite},
	MsgKill:              {config.LinkAllowWrite},
	MsgNew:               {config.LinkAllowOpen, config.LinkAllowList, config.LinkAllowWrite},
	MsgCreatePTY:         {config.LinkAllowOpen},
	MsgResurrect:         {config.LinkAllowOpen},
}

type linkPolicyTable = map[string]config.HostConfig

// SetLinkPolicies replaces the table link policies are resolved from. A call
// in flight keeps the policy it resolved; the next call reads the new one.
func (d *Daemon) SetLinkPolicies(hosts map[string]config.HostConfig) {
	d.storeLinkPolicies(hosts, hosts)
}

func (d *Daemon) storeLinkPolicies(policies, file map[string]config.HostConfig) {
	t := maps.Clone(policies)
	names := make(map[string]string, len(file))
	for k, h := range file {
		if k != config.LinkPolicyDefaultName {
			names[strings.ToLower(k)] = h.Pair
		}
	}
	d.putLinkPolicies(&t, &names)
}

func (d *Daemon) putLinkPolicies(policies *linkPolicyTable, names *map[string]string) {
	defer d.dropGivenLines()
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	d.linkTableNames.Store(names)
	d.linkPolicies.Store(policies)
	defer d.rightsChanged()
	if cuts := d.settleLocked(); len(cuts) > 0 {
		logPrintf("[FEDERATION] %s", linkCutLine(cuts))
		d.linkCuts = append(d.linkCuts, cuts...)
		d.linkCuts = d.linkCuts[max(0, len(d.linkCuts)-200):]
	}
}

func (d *Daemon) takeLinkCuts() string {
	d.birthMu.Lock()
	defer d.birthMu.Unlock()
	cuts := d.linkCuts
	d.linkCuts = nil
	if len(cuts) == 0 {
		return ""
	}
	return linkCutLine(cuts)
}

func linkCutLine(cuts []rightsCut) string {
	const most = 20
	names := make([]string, 0, most+1)
	for i, c := range cuts {
		if i == most {
			names = append(names, "and "+plural.CountAs(len(cuts)-most, "more", "more"))
			break
		}
		names = append(names, c.String())
	}
	return "A narrower link policy took grants from " + plural.CountAs(len(cuts), "pane", "panes") + ": " + strings.Join(names, ", ") + "."
}

type pinRefusal int

const (
	pinOK pinRefusal = iota
	pinNoTable
	pinOtherPairing
)

func (d *Daemon) pinnedRefusal(cs *connState) (string, pinRefusal) {
	if cs == nil {
		return "", pinOK
	}
	cs.mu.Lock()
	peer, pinned, pair := cs.linkPeer, cs.linkPinned, cs.linkPair
	cs.mu.Unlock()
	if !pinned || peer == "" {
		return "", pinOK
	}
	return peer, d.pinCheck(peer, func(want string) bool { return subtle.ConstantTimeCompare([]byte(want), []byte(pair)) == 1 })
}

func (d *Daemon) pinCheck(peer string, same func(pair string) bool) pinRefusal {
	t := d.linkTableNames.Load()
	if t == nil {
		return pinNoTable
	}
	switch want, ok := (*t)[strings.ToLower(peer)]; {
	case !ok:
		return pinNoTable
	case !same(want):
		return pinOtherPairing
	}
	return pinOK
}

//go:noinline
func (d *Daemon) linkPolicy(cs *connState) config.LinkPolicy {
	hosts := d.linkPoliciesInForce()
	peer, keyed := "", false
	if cs != nil {
		cs.mu.Lock()
		peer, keyed = cs.linkPeer, cs.linkPinned || cs.linkKeyed
		cs.mu.Unlock()
	}
	if p, refused := d.pinnedRefusal(cs); refused != pinOK {
		return config.LinkPolicy{Peer: p, Allow: []string{}, FilesRoots: []string{}}
	}
	return keyedPolicy(hosts, peer, keyed)
}

func (d *Daemon) linkPolicyOf(peer string, keyed bool) config.LinkPolicy {
	return keyedPolicy(d.linkPoliciesInForce(), peer, keyed)
}

func keyedPolicy(hosts linkPolicyTable, peer string, keyed bool) config.LinkPolicy {
	p := config.LinkPolicyFor(hosts, peer)
	if keyed {
		p = p.WithKey()
	}
	return p
}

type linkPolicyPointer = atomic.Pointer[linkPolicyTable]

type linkTableNamesPointer = atomic.Pointer[map[string]string]

func (d *Daemon) checkLinkVerb(cs *connState, verb string) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	if verr := d.linkFromPane(cs); verr != nil {
		return verr
	}
	caps, known := verbLinkCaps(verb)
	if !known {
		return linkForbidden(d, cs, verb, nil, "this verb has no link policy, so it is refused over a link")
	}
	return d.checkLinkCaps(cs, verb, caps.list())
}

func (d *Daemon) checkLinkMessage(cs *connState, t MessageType) *verbError {
	if cs == nil || !cs.viaLink {
		return nil
	}
	if verr := d.linkFromPane(cs); verr != nil {
		return verr
	}
	caps, known := msgCapabilities[t]
	if !known {
		return linkForbidden(d, cs, fmt.Sprintf("message %d", t), nil, "this message has no link policy, so it is refused over a link")
	}
	return d.checkLinkCaps(cs, fmt.Sprintf("message %d", t), caps.list())
}

func (d *Daemon) linkFromPane(cs *connState) *verbError {
	if !d.connFromPane(cs) {
		return nil
	}
	return verbErrCmdVerb(ErrVerbForbidden, "the link socket is for the link proxy, and this caller runs inside a pane of this daemon", "tuios pane-grants", "pane-grants", "Nothing was done. Use the daemon's own socket, where the pane's grants apply.")
}

func (d *Daemon) checkLinkCaps(cs *connState, what string, caps []string) *verbError {
	if len(caps) == 0 {
		return nil
	}
	policy := d.linkPolicy(cs)
	need := expandRelay(caps)
	var missing []string
	for _, c := range need {
		if !policy.Allows(c) {
			missing = append(missing, c)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	return linkForbidden(d, cs, what, missing, "")
}

func expandRelay(caps []string) []string {
	if !slices.Contains(caps, capRelay) {
		return caps
	}
	out := make([]string, 0, len(caps)+len(config.LinkRelayCapabilities))
	for _, c := range caps {
		if c == capRelay {
			for _, r := range config.LinkRelayCapabilities {
				if !slices.Contains(out, r) {
					out = append(out, r)
				}
			}
		} else if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out
}

func linkTable(policy config.LinkPolicy) string {
	switch {
	case policy.AllowSource != "":
		return policy.AllowSource
	case policy.Peer != "":
		return "[hosts." + policy.Peer + "]"
	}
	return `[hosts."*"]`
}

func allowedOnLink(policy config.LinkPolicy) []string {
	out := []string{}
	for _, b := range linkNeedNames {
		if b.name != capRelay && policy.Allows(b.name) {
			out = append(out, b.name)
		}
	}
	return out
}

func linkForbidden(d *Daemon, cs *connState, what string, missing []string, reason string) *verbError {
	policy := d.linkPolicy(cs)
	here := d.hostedPaneHostName()
	if here == "" {
		here = "this machine"
	}
	peer := policy.Peer
	table := linkTable(policy)
	from := "a machine that gave no name"
	if peer != "" {
		from = peer
	}
	switch p, refused := d.pinnedRefusal(cs); refused {
	case pinOtherPairing:
		LogBasic("Link %s (peer %q, pinned) refused %s: the key's pair id is not the one in [hosts.%s]", cs.clientID, p, what, p)
		return verbErrDetail(ErrVerbForbidden, what+" is refused: the ssh key of "+p+" belongs to another pairing than the [hosts."+p+"] table on "+here, "Nothing was done. To let this device in, pair it again with 'tuios pair' on "+here+". To remove the key, run 'tuios hosts remove "+p+"' there.")
	case pinNoTable:
		LogBasic("Link %s (peer %q, pinned) refused %s: the config has no [hosts.%s] table", cs.clientID, p, what, p)
		return verbErrDetail(ErrVerbForbidden, what+" is refused: the ssh key of "+p+" is pinned to a name that has no [hosts."+p+"] table on "+here, "Nothing was done. To allow it, add a [hosts."+p+"] table to the config on "+here+". To remove the key, run 'tuios hosts remove "+p+"' there.")
	}
	if reason == "" {
		words := make([]string, 0, len(missing))
		for _, m := range missing {
			words = append(words, config.LinkCapabilityWords(m)+" ("+m+")")
		}
		reason = from + " may not " + strings.Join(words, " or ") + " on " + here
	}
	LogBasic("Link %s (peer %q) refused %s: missing %s", cs.clientID, peer, what, strings.Join(missing, ","))
	detail := "Nothing was done."
	if len(missing) > 0 {
		quoted := make([]string, 0, len(missing))
		for _, m := range missing {
			quoted = append(quoted, `"`+m+`"`)
		}
		detail = "Nothing was done. To allow it, add " + strings.Join(quoted, ", ") + " to allow in " + table + " in the config on " + here + "."
		if slices.ContainsFunc(missing, func(m string) bool { return slices.Contains(policy.AllowWithKey, m) }) {
			detail += " " + peer + " has this only with its paired key, and this connection did not use that key."
		}
	}
	hint := &VerbHint{Detail: detail}
	if len(missing) > 0 {
		hint.Missing = slices.Clone(missing)
		hint.Table = table
	}
	return hintedVerbError(ErrVerbForbidden, what+" is refused: "+reason, hint)
}

func (d *Daemon) verbLinkPeer(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Peer        string `json:"peer"`
		Pinned      bool   `json:"pinned"`
		Pair        string `json:"pair"`
		Link        string `json:"link"`
		SSHAuthSock string `json:"ssh_auth_sock"`
		Closes      string `json:"closes"`
		X11Display  string `json:"x11_display"`
		X11Auth     string `json:"x11_authority"`
		X11Hold     bool   `json:"x11_hold"`
		Pane        string `json:"pane"`
		PaneAgent   bool   `json:"pane_agent"`
		Key         string `json:"key"`
	}
	if verr := decodeParams(params, &p); verr != nil {
		return nil, verr
	}
	if cs == nil || !cs.viaLink {
		return nil, newVerbError(ErrVerbForbidden, "link-peer is only for a connection that arrived over a link")
	}
	if p.Closes != "" {
		d.noteLinkClosedOnPurpose(p.Closes)
	}
	peer := strings.TrimSpace(p.Peer)
	if peer != "" && (len(peer) > 64 || !linkPeerPattern().MatchString(peer)) {
		return nil, invalidParam("peer", "a peer name accepts only letters, digits, dot, dash and underscore")
	}
	if len(p.Link) > 64 {
		return nil, invalidParam("link", "a link id has at most 64 bytes")
	}
	if p.Pane != "" && !validLinkPane(p.Pane) {
		return nil, invalidParam("pane", "a pane is a window id: at most 64 letters, digits, dots, dashes and underscores")
	}
	if p.Key != "" && !validLinkKey(p.Key) {
		return nil, invalidParam("key", "a link key is 64 hex digits")
	}
	cs.mu.Lock()
	if cs.linkPeerSet || cs.linkServed {
		cs.mu.Unlock()
		return nil, newVerbError(ErrVerbForbidden, "this connection has already named its peer or been used, and a link connection names it once, first")
	}
	cs.linkPeerSet = true
	cs.linkPeer = peer
	cs.linkPinned = p.Pinned
	cs.linkPair = p.Pair
	cs.linkID = p.Link
	cs.linkPane, cs.linkPaneAgent = p.Pane, p.Pane != "" && p.PaneAgent
	if !p.Pinned {
		cs.linkKey = linkKeyDigest(p.Key)
	}
	cs.linkAgentSock = p.SSHAuthSock
	cs.linkCloseToken = rand.Text()
	cs.takeover = func(br *bufio.Reader) { d.serveConnection(cs, br) }
	token := cs.linkCloseToken
	cs.mu.Unlock()
	x11 := d.linkPolicy(cs).Allows(config.LinkAllowX11)
	if x11 && validX11Env(p.X11Display, p.X11Auth) {
		cs.mu.Lock()
		cs.linkX11Display, cs.linkX11Auth = p.X11Display, p.X11Auth
		cs.mu.Unlock()
	}
	LogBasic("Link %s names its peer %q (pinned %v)", cs.clientID, peer, p.Pinned)
	d.dialPeerBack(peer)
	out := map[string]any{"type": "link_peer", "peer": peer, "close_token": token, "x11": x11}
	if x11 && p.X11Hold {
		key := LinkX11AuthPath(d.manager.SocketPath(), peer)
		number, gen, err := d.takeX11Hold(key)
		if err != nil {
			LogBasic("Link %s: could not keep an X display: %v", cs.clientID, err)
			return out, nil
		}
		grace := d.linkPolicy(cs).HostedGrace
		out["x11_number"] = number
		cs.mu.Lock()
		cs.takeover = func(br *bufio.Reader) { d.serveX11Hold(cs, br, key, gen, grace) }
		cs.abandon = func() { d.releaseX11Hold(key, gen, grace) }
		cs.mu.Unlock()
	}
	return out, nil
}

func (d *Daemon) dialPeerBack(peer string) {
	if peer == "" || d.federation == nil {
		return
	}
	for _, name := range d.federation.Table().Names() {
		if strings.EqualFold(name, peer) {
			d.federation.PeerCame(name)
		}
	}
}

func (d *Daemon) noteLinkClosedOnPurpose(token string) {
	d.clientsMu.Lock()
	defer d.clientsMu.Unlock()
	for _, c := range d.clients {
		c.mu.Lock()
		if c.viaLink && c.linkCloseToken != "" && subtle.ConstantTimeCompare([]byte(c.linkCloseToken), []byte(token)) == 1 {
			c.linkClosedOnPurpose = true
		}
		c.mu.Unlock()
	}
}

func (cs *connState) linkClosedOnPurposeNow() bool {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return cs.linkClosedOnPurpose
}

var linkPeerPattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

func linkSelfName(host string) string {
	name, _, _ := strings.Cut(strings.TrimSpace(host), ".")
	name = strings.ToLower(name)
	if name == "" || len(name) > 64 || !linkPeerPattern().MatchString(name) {
		return ""
	}
	return name
}

func markLinkServed(cs *connState) {
	if cs == nil || !cs.viaLink {
		return
	}
	cs.mu.Lock()
	cs.linkServed = true
	cs.mu.Unlock()
}

func verbLinkCaps(verb string) (need linkNeed, known bool) {
	e, ok := verbRegistry()[verb]
	if !ok || e.link&needDeclared == 0 {
		return 0, false
	}
	return e.link, true
}

func (d *Daemon) watchNetwork() func(context.Context, func()) {
	if d.hostDial != nil || d.hostDialStreams != nil {
		return nil
	}
	return netwatch.Watch
}
