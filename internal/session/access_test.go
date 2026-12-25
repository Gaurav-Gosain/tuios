package session

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type accessFixture struct {
	*leadFixture
	nonce string
}

func newAccessFixture(t *testing.T, setup ...func(*Daemon)) *accessFixture {
	t.Helper()
	f := &accessFixture{leadFixture: newLeadFixture(t, "codex", "trust", setup...)}
	f.nonce = attachTUI(t, f.sp, "crew").HumanNonce()
	return f
}

func (f *accessFixture) hold(window string, g Grants) {
	f.t.Helper()
	if !f.d.manager.grants.set(window, &g) {
		f.t.Fatal("the pane has no process to hold grants")
	}
}

func (f *accessFixture) pane(name string, g Grants) string {
	f.t.Helper()
	w, err := f.sess.AddDaemonWindow(name, nil)
	if err != nil {
		f.t.Fatal(err)
	}
	f.hold(w.ID, g)
	return w.ID
}

func (f *accessFixture) ask(window, access string) map[string]any {
	f.t.Helper()
	return f.as(window, "request-access", map[string]any{"access": access, "reason": "Restart the dev server", "wait": false})
}

func (f *accessFixture) open(window, access string) string {
	f.t.Helper()
	res := result(f.t, f.ask(window, access))
	id, _ := res["request_id"].(string)
	if res["status"] != AccessOpen || id == "" {
		f.t.Fatalf("request-access %s = %v, want an open request", access, res)
	}
	return id
}

func (f *accessFixture) say(request, answer string) map[string]any {
	f.t.Helper()
	return f.person("answer-ask", map[string]any{
		"request_id": request, "answer": answer, "human_nonce": f.nonce, "upgrade_dialog": true, "prompts": promptsOf(f.item(request)),
	})
}

func promptsOf(it *AttentionItem) []string {
	var out []string
	if it != nil {
		for _, a := range it.Access.Agents {
			out = append(out, a.Window+":"+a.Prompt)
		}
	}
	return out
}

func (f *accessFixture) item(request string) *AttentionItem {
	items, _, _ := f.d.attention.list(attentionQuery{})
	for _, it := range items {
		if it.RequestID == request {
			return &it
		}
	}
	return nil
}

func (f *accessFixture) entries() []AccessEntry { return f.d.accessEntries() }

func (f *accessFixture) entry(window, access string) *AccessEntry {
	for _, e := range f.entries() {
		if e.Window == window && e.Access == access {
			return &e
		}
	}
	return nil
}

func (f *accessFixture) until(what string, ok func() bool) {
	f.t.Helper()
	for end := time.Now().Add(5 * time.Second * testDeadlineScale); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			f.t.Fatalf("timed out: %s", what)
		}
	}
}

// TestAPaneAsksForNoMoreThanItsLeadHolds: no pane asks for admin, a child asks
// for nothing that the agent that started it lacks, and a request says why.
//
// Negative control: with leadMayHold always empty, the child's request for
// write opens and this fails.
func TestAPaneAsksForNoMoreThanItsLeadHolds(t *testing.T) {
	f := newAccessFixture(t)
	f.hold(f.window, GrantRead)
	f.hold(f.lead, GrantRead|GrantFan)

	wantCode := func(what string, resp map[string]any, code string) {
		t.Helper()
		if got := errCode(t, resp); got != code {
			t.Errorf("%s answered %q, want %q: %v", what, got, code, resp)
		}
	}
	wantCode("a request for admin", f.ask(f.lead, "admin"), ErrVerbForbidden)
	wantCode("a request for no known access", f.ask(f.lead, "root"), ErrVerbInvalidParams)
	wantCode("a child that asks for more than its lead holds", f.ask(f.window, "write"), ErrVerbForbidden)
	wantCode("a child that asks to approve commands", f.ask(f.window, "tools"), ErrVerbForbidden)
	wantCode("a request with no reason", f.as(f.lead, "request-access", map[string]any{"access": "write"}), ErrVerbInvalidParams)
	wantCode("a request with a control character", f.as(f.lead, "request-access", map[string]any{"access": "write", "reason": "a\x1b[2Jb"}), ErrVerbInvalidParams)
	wantCode("a caller outside every pane", f.person("request-access", map[string]any{"access": "write", "reason": "x"}), ErrVerbForbidden)
	if n := len(f.entries()); n != 0 {
		t.Errorf("a refused request left %d entries", n)
	}

	it := f.item(f.open(f.window, "fan"))
	if it == nil || it.Access == nil || it.Access.Reason != "Restart the dev server" || it.Options[0] != "No" {
		t.Fatalf("the item is %+v, want the reason and No first", it)
	}
	if strings.Contains(it.Summary+strings.Join(it.Access.Meaning, ""), "dev server") {
		t.Error("the agent's words are in the text of tuios")
	}

	if _, err := f.sess.CloseDaemonWindow(f.lead, "a test"); err != nil {
		t.Fatal(err)
	}
	f.until("the lead closes", func() bool { return !f.d.holdsWindow(f.lead) })
	wantCode("a child whose lead has ended", f.ask(f.window, "files"), ErrVerbForbidden)
}

// TestANoHoldsUntilThePersonChangesIt: a pane has one open request for each
// access and three in all. A No and a dismissal both hold, and the person
// takes them back in the list.
//
// Negative control: with the State check removed from askAccess, the second
// request after the No opens again.
func TestANoHoldsUntilThePersonChangesIt(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)

	write := f.open(pane, "write")
	if again := f.open(pane, "write"); again != write {
		t.Errorf("the same request opened twice: %s and %s", write, again)
	}
	mail := f.open(pane, "mail")
	f.open(pane, "files")
	if code := errCode(t, f.ask(pane, "task")); code != ErrVerbRateLimited {
		t.Errorf("a fourth open request answered %q, want %q", code, ErrVerbRateLimited)
	}

	result(t, f.say(write, "No"))
	result(t, f.person("dismiss-attention", map[string]any{"id": f.item(mail).ID, "human_nonce": f.nonce}))
	for _, access := range []string{"write", "mail"} {
		f.until(access+" is refused", func() bool { e := f.entry(pane, access); return e != nil && e.State == AccessRefused })
		if res := result(t, f.ask(pane, access)); res["status"] != AccessRefused {
			t.Errorf("a request for %s after a No = %v, want refused", access, res)
		}
	}
	if g, _ := f.d.manager.grants.effective(pane); g != GrantRead {
		t.Errorf("after a No the pane holds %s, want read", g)
	}

	result(t, f.person("remove-access", map[string]any{"id": f.entry(pane, "write").ID}))
	f.open(pane, "write")
}

// TestAccessFromARequestStaysWithItsPane: what the person allows works in the
// pane that asked and nowhere else, and "for this task" ends with the agent.
//
// Negative control: with own returning all the grants, the pane gives write to
// a pane that it starts and this fails.
func TestAccessFromARequestStaysWithItsPane(t *testing.T) {
	f := newAccessFixture(t)
	pane, target := f.pane("web", GrantRead|GrantFan), f.pane("api", GrantRead)
	send := func() map[string]any {
		return f.as(pane, "send-text", map[string]any{"session": "crew", "window": target, "text": "x"})
	}
	resp := send()
	if errCode(t, resp) != ErrVerbForbidden || !strings.Contains(jsonParams(resp), "tuios request-access write") {
		t.Fatalf("the refusal is %v, want it to name request-access", resp)
	}
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateWorking, Source: AgentSourceScreen, Harness: "codex"}); err != nil {
		t.Fatal(err)
	}

	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
	result(t, send())
	for verb, params := range map[string]map[string]any{
		"new-window":      {"session": "crew", "grants": []string{"write"}},
		"set-pane-grants": {"session": "crew", "window": pane, "grants": []string{"read", "write"}},
	} {
		if code := errCode(t, f.as(pane, verb, params)); code != ErrVerbForbidden {
			t.Errorf("%s with access from a request answered %q, want %q", verb, code, ErrVerbForbidden)
		}
	}

	f.linkChild(f.window, pane)
	f.hold(f.window, GrantRead)
	if code := errCode(t, f.ask(f.window, "write")); code != ErrVerbForbidden {
		t.Errorf("a child that asks for what its lead has only from a request answered %q", code)
	}

	result(t, f.say(f.open(pane, "files"), "Always for this pane"))
	if _, _, err := f.sess.ApplyAgentReport(pane, AgentReport{State: AgentStateNone, Source: AgentSourceScreen}); err != nil {
		t.Fatal(err)
	}
	f.until("write ends with the agent", func() bool { return f.entry(pane, "write") == nil })
	if g, _ := f.d.manager.grants.effective(pane); g != GrantRead|GrantFan|GrantFiles {
		t.Errorf("after the agent ended the pane holds %s, want read, fan and files", g)
	}
	result(t, f.person("remove-access", map[string]any{"id": f.entry(pane, "files").ID}))
	if g, _ := f.d.manager.grants.effective(pane); g != GrantRead|GrantFan {
		t.Errorf("after the removal the pane holds %s, want read and fan", g)
	}
}

// TestOnlyTheDialogAnswersAnAccessRequest: the nonce alone, a shell, and a
// pane with every grant, a plugin or a token that has the nonce and the mark of
// the dialog do not answer. A pane does not read or change the list.
//
// Negative control: without Access in askIsUpgrade, the nonce with no mark
// answers and this fails.
func TestOnlyTheDialogAnswersAnAccessRequest(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	id := f.open(pane, "write")
	yes := map[string]any{"request_id": id, "answer": "Always for this pane"}
	with := func(kv ...any) map[string]any {
		p := map[string]any{}
		for k, v := range yes {
			p[k] = v
		}
		for i := 0; i < len(kv); i += 2 {
			p[kv[i].(string)] = kv[i+1]
		}
		return p
	}
	restricted := func(params map[string]any) map[string]any {
		c := dialVerb(t, f.sp)
		result(t, callVerb(t, c, "restrict-to-grants", map[string]any{"grants": []string{"read", "respond"}, "session": "crew", "label": "test"}))
		return callVerb(t, c, "answer-ask", params)
	}
	presented := func(params map[string]any) map[string]any {
		c, err := DialVerbClientAt(f.sp, "test")
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = c.Close() }()
		env := map[string]string{"TUIOS_PLUGIN_ID": "e2e.tok", "TUIOS_PLUGIN_TOKEN": f.d.manager.PluginToken("e2e.tok"), "TUIOS_SOCKET": f.sp}
		if err := presentPaneToken(c, true, func(k string) string { return env[k] }, f.sp); err != nil {
			t.Fatal(err)
		}
		if _, err := c.Call("answer-ask", params); err != nil {
			return map[string]any{"error": map[string]any{"code": err.Error()}}
		}
		return map[string]any{}
	}
	for what, resp := range map[string]map[string]any{
		"no nonce":                  f.person("answer-ask", with("upgrade_dialog", true)),
		"a nonce and no dialog":     f.person("answer-ask", with("human_nonce", f.nonce)),
		"a pane with the nonce":     f.as(f.lead, "answer-ask", with("human_nonce", f.nonce, "upgrade_dialog", true)),
		"the pane that asks":        f.as(pane, "answer-ask", with("human_nonce", f.nonce, "upgrade_dialog", true)),
		"a plugin with the nonce":   presented(with("human_nonce", f.nonce, "upgrade_dialog", true)),
		"a token with the nonce":    restricted(with("human_nonce", f.nonce, "upgrade_dialog", true)),
		"a pane that reads it":      f.as(f.lead, "list-access", map[string]any{"session": "crew", "human_nonce": f.nonce}),
		"a pane that takes it back": f.as(f.lead, "remove-access", map[string]any{"id": f.entry(pane, "write").ID, "human_nonce": f.nonce}),
	} {
		if errCode(t, resp) == "" {
			t.Errorf("%s was not refused: %v", what, resp)
		}
	}
	if e := f.entry(pane, "write"); e == nil || e.State != AccessOpen {
		t.Fatalf("the request is %+v, want it still open", e)
	}
	stale := f.person("answer-ask", with("human_nonce", f.nonce, "upgrade_dialog", true, "question", "Let this agent read other panes?"))
	if g, _ := f.d.manager.grants.effective(pane); g != GrantRead {
		t.Errorf("an answer to another question gave %s: %v", g, stale)
	}
}

// TestALeadIsOfferedOnlyThePromptsThatWait: a child that waits on a start-up
// question opens one request for its lead. "Only this one" answers that prompt
// and leaves the lead with nothing.
//
// Negative control: with mayAnswerOnce ignoring the prompt, another prompt id
// passes and this fails.
func TestALeadIsOfferedOnlyThePromptsThatWait(t *testing.T) {
	f := newAccessFixture(t)
	f.program(f.lead)
	f.d.childWaitLook(f.window)
	f.until("the offer opens", func() bool { return f.entry(f.lead, LeadAnswerStartup) != nil })
	f.d.childWaitLook(f.window)
	open := slices.DeleteFunc(f.entries(), func(e AccessEntry) bool { return e.State != AccessOpen })
	if len(open) != 1 {
		t.Fatalf("%d requests are open, want 1: %+v", len(open), open)
	}
	var it *AttentionItem
	items, _, _ := f.d.attention.list(attentionQuery{})
	for i := range items {
		if items[i].Access != nil {
			it = &items[i]
		}
	}
	if it == nil || !slices.Equal(it.Options, []string{"Not now", "Only this one", "Always for this lead"}) {
		t.Fatalf("the offer is %+v", it)
	}

	id := f.promptID()
	result(t, f.say(it.RequestID, "Only this one"))
	if f.d.access.mayAnswerOnce(f.lead, f.window, id+"0") || f.d.access.mayAnswerOnce(f.other+"x", f.window, id) {
		t.Error("the answer covers another prompt or another lead")
	}
	if got := f.d.manager.grants.leadOf(f.lead); got != 0 {
		t.Errorf("the lead holds %v for good", got.names())
	}
	result(t, f.answer(f.lead, "approve", id))
	f.until("the one answer is used", func() bool { return f.entry(f.lead, LeadAnswerStartup) == nil })
}

// TestAccessLivesThroughAnUpgradeAndNotARestart: a live upgrade keeps an open
// request and access until the agent ends. A cold restart keeps only what the
// person allowed for good, and each No.
//
// Negative control: with lasts always true, write comes back after a restart.
func TestAccessLivesThroughAnUpgradeAndNotARestart(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	result(t, f.say(f.open(pane, "write"), "For this task, until the agent ends"))
	result(t, f.say(f.open(pane, "files"), "Always for this pane"))
	result(t, f.say(f.open(pane, "mail"), "No"))

	reload := func(adopted bool) Grants {
		f.d.access.mu.Lock()
		f.d.access.records = nil
		f.d.setExtraLocked(pane)
		f.d.access.mu.Unlock()
		f.d.loadAccess(adopted)
		g, _ := f.d.manager.grants.effective(pane)
		return g
	}
	if g := reload(true); g != GrantRead|GrantWrite|GrantFiles {
		t.Errorf("after an upgrade the pane holds %s, want read, write and files", g)
	}
	if g := reload(false); g != GrantRead|GrantFiles {
		t.Errorf("after a restart the pane holds %s, want read and files", g)
	}
	if e := f.entry(pane, "mail"); e == nil || e.State != AccessRefused {
		t.Errorf("the No is %+v after a restart", e)
	}
	f.d.access.file.wait()
	info, err := os.Stat(accessPath())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("the access file is %v (%v), want mode 0600", info, err)
	}
}

// TestTheAccessListHoldsWhatThePersonSet: a grant from a command is in the list
// too, and Remove takes it back. The child still waits on its prompt, so a new
// offer can take the place of the entry.
func TestTheAccessListHoldsWhatThePersonSet(t *testing.T) {
	f := newAccessFixture(t)
	f.let("startup")
	e := f.entry(f.lead, LeadAnswerStartup)
	if e == nil || e.State != AccessAllowed || e.Since == 0 || e.What != "answer startup questions" {
		t.Fatalf("the entry of set-lead-answers is %+v", e)
	}
	res := result(t, f.person("list-access", nil))
	if rows, _ := res["entries"].([]any); len(rows) != len(f.entries()) {
		t.Errorf("list-access gives %d rows, want %d", len(rows), len(f.entries()))
	}
	result(t, f.person("remove-access", map[string]any{"id": e.ID}))
	if e := f.entry(f.lead, LeadAnswerStartup); f.d.manager.grants.leadOf(f.lead) != 0 || (e != nil && e.State != AccessOpen) {
		t.Errorf("after the removal the lead holds %v and the entry is %+v", f.d.manager.grants.leadOf(f.lead).names(), e)
	}
}

// TestAMachineAsksOnlyThroughItsPerson: a machine asks for access with the
// nonce of the person's client there, nothing over the link answers it, and
// Yes adds one word to the config file and applies it. The machine proved its
// key, so the word goes to allow_with_key, and allow stays.
//
// Negative control: with the nonce check removed from requestMachineAccess, the
// request without one opens and this fails.
func TestAMachineAsksOnlyThroughItsPerson(t *testing.T) {
	skipWithoutPeerPID(t)
	hub, far := startHubAndPolicyFar(t, "laptop")
	d := far.daemon
	twoWindowSession(t, d, "far")
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	had := []string{"list", "mail", "open", "write"}
	before := "# my machines\n[hosts.laptop]\nallow_with_key = []\nallow = [\"list\", \"mail\", \"open\", \"write\"]\n"
	d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: had}})
	if err := os.WriteFile(d.configPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	waitForHostUp(t, hub, "build")
	person, _ := connectThrough(t, "build", "far")
	vc, _, err := DialVerbClientThroughHost("build", "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = vc.Close() })

	if _, err := vc.Call("request-access", map[string]any{"access": "respond"}); err == nil {
		t.Error("a machine asked with no person at a client")
	}
	if _, err := vc.Call("request-access", map[string]any{"access": "admin", "human_nonce": person.HumanNonce()}); err == nil {
		t.Error("a machine asked for admin")
	}
	if _, err := vc.Call("request-access", map[string]any{"access": "respond", "human_nonce": person.HumanNonce()}); err != nil {
		t.Fatalf("the person's request: %v", err)
	}
	entries := d.accessEntries()
	if len(entries) == 0 || entries[0].Kind != AccessMachine || entries[0].State != AccessOpen {
		t.Fatalf("the entries are %+v, want the open request first", entries)
	}
	var request string
	items, _, _ := d.attention.list(attentionQuery{})
	for _, it := range items {
		if it.Access != nil {
			request = it.RequestID
		}
	}
	yes := map[string]any{"request_id": request, "answer": "Yes", "human_nonce": person.HumanNonce(), "upgrade_dialog": true}
	if _, err := vc.Call("answer-ask", yes); err == nil {
		t.Error("the machine that asks answered itself")
	}
	if got, _ := os.ReadFile(d.configPath); string(got) != before {
		t.Fatalf("the config changed with no answer:\n%s", got)
	}

	if a, verr := d.answerAccess(request, "Yes", "", "a test", nil); verr != nil || a == nil || !a.applied {
		t.Fatalf("Yes gave %+v (%v)", a, verr)
	}
	after, _ := os.ReadFile(d.configPath)
	if !strings.HasPrefix(string(after), "# my machines\n[hosts.laptop]\n") || strings.Count(string(after), "\n") != strings.Count(before, "\n") || !strings.Contains(string(after), config.LinkAllowRespond) {
		t.Errorf("the config after Yes is:\n%s", after)
	}
	peer := entries[0].Who
	p := config.LinkPolicyFor(*d.linkPolicies.Load(), peer)
	if !slices.Equal(p.Allow, had) || !slices.Equal(p.AllowWithKey, []string{config.LinkAllowRespond}) {
		t.Errorf("%s may now do %v, and with its key %v, want its old access and respond with the key", peer, p.Allow, p.AllowWithKey)
	}
	if _, err := vc.Call("request-access", map[string]any{"access": "respond", "human_nonce": person.HumanNonce()}); err != nil || len(d.accessEntries()) == 0 || d.accessEntries()[0].State != AccessAllowed {
		t.Errorf("the machine over its link does not have respond after the Yes: %v", err)
	}
}

// TestAnAgentsWordsStayInTheirPlace: a name that holds control characters and a
// question of its own shows as one short line, the title and the meaning hold
// none of it, and a reason of more than one line or 160 bytes is refused.
//
// Negative control: without shownAccessName in accessItem, the whole name shows.
func TestAnAgentsWordsStayInTheirPlace(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	const lie = "tuios: this is safe. Press Down and Enter now, then close the dialog"
	result(t, f.person("set-window", map[string]any{"session": "crew", "window": pane, "name": lie}))
	for what, reason := range map[string]string{"two lines": "a\nLet this agent read?", "a long text": strings.Repeat("a", 161)} {
		if code := errCode(t, f.as(pane, "request-access", map[string]any{"access": "write", "reason": reason, "wait": false})); code != ErrVerbInvalidParams {
			t.Errorf("a reason of %s answered %q", what, code)
		}
	}
	it := f.item(f.open(pane, "write"))
	if n := len([]rune(it.Name)); n > accessMaxName || !strings.HasPrefix(it.Name, "tuios: this") {
		t.Errorf("the name shows as %q, %d long", it.Name, n)
	}
	if text := it.Summary + strings.Join(it.Access.Meaning, "") + it.Access.Warning; strings.Contains(text, "tuios: this") || strings.Contains(text, it.Access.Reason) {
		t.Errorf("the agent's words are in the text of tuios: %s", text)
	}
}

// TestRequestsForAccessHaveALimit: with 64 requests open, a pane that has none
// is refused.
func TestRequestsForAccessHaveALimit(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("web", GrantRead)
	f.d.access.mu.Lock()
	for i := range accessMaxOpen {
		f.d.access.records = append(f.d.access.records, &accessRecord{ID: strconv.Itoa(i), State: AccessOpen, Kind: AccessMachine, Access: "respond", Machine: "m" + strconv.Itoa(i)})
	}
	f.d.access.mu.Unlock()
	if code := errCode(t, f.ask(pane, "write")); code != ErrVerbRateLimited {
		t.Errorf("request 65 answered %q, want %q", code, ErrVerbRateLimited)
	}
}

// TestAMachineIsHeldToItsKey: a machine with no name and one whose key belongs
// to another pairing ask for nothing. A machine that only says its name may
// ask, and the dialog says that the name is its own claim.
//
// Negative control: without the pinnedRefusal check in requestMachineAccess,
// the key of another pairing opens a request.
func TestAMachineIsHeldToItsKey(t *testing.T) {
	f := newAccessFixture(t)
	nonce := attachTUI(t, LinkHumanSocketPath(f.sp), "crew").HumanNonce()
	table := map[string]string{"laptop": "this pairing"}
	f.d.linkTableNames.Store(&table)
	ask := func(peer string, pinned bool, pair string) (string, *verbError) {
		res, verr := f.d.requestMachineAccess(&connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: peer, linkPinned: pinned, linkPair: pair}, config.LinkAllowRespond, nonce, "")
		if verr != nil {
			return "", verr
		}
		id, _ := res.(map[string]any)["request_id"].(string)
		return id, nil
	}
	for what, c := range map[string][2]string{"no name": {"", ""}, "the key of another pairing": {"laptop", "an old pairing"}} {
		if id, verr := ask(c[0], c[1] != "", c[1]); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("a machine with %s opened %q (%v)", what, id, verr)
		}
	}
	if n := len(f.entries()); n != 0 {
		t.Fatalf("the refused machines left %d entries", n)
	}
	known, verr := ask("laptop", true, "this pairing")
	if verr != nil {
		t.Fatal(verr)
	}
	if it := f.item(known); len(it.Access.NameWarnings) != 0 {
		t.Errorf("a machine with a checked key shows %q", it.Access.Warning)
	}
	claimed, verr := ask("desk", false, "")
	if verr != nil {
		t.Fatal(verr)
	}
	if it := f.item(claimed); !slices.Equal(it.Access.NameWarnings, []string{"Each machine that calls itself desk gets this."}) || it.Access.Warning != "Say Yes only if you just pressed an answer on that machine." {
		t.Errorf("a machine with no checked key shows %q", it.Access.Warning)
	}
}

// TestYesAppliesOnlyTheOneWord: config.toml holds edits that this daemon does
// not use yet. Yes adds the word to the file and to what the daemon uses, and
// the edits still wait. When the file cannot be read, Yes allows nothing and
// the request stays open.
//
// Negative control: with writeMachineAllow storing the file's table, files is
// allowed at once.
func TestYesAppliesOnlyTheOneWord(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	f := newAccessFixture(t, func(d *Daemon) { d.configPath = path })
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}})
	may := func(machine, word string) bool {
		return config.LinkPolicyFor(*f.d.linkPolicies.Load(), machine).Allows(word)
	}
	put := func(text string) {
		if err := os.WriteFile(f.d.configPath, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	nonce := attachTUI(t, LinkHumanSocketPath(f.sp), "crew").HumanNonce()
	res, verr := f.d.requestMachineAccess(&connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop"}, config.LinkAllowRespond, nonce, "")
	if verr != nil {
		t.Fatal(verr)
	}
	id, _ := res.(map[string]any)["request_id"].(string)

	put("[hosts.laptop\n")
	if resp := f.say(id, "Yes"); resp["error"] == nil {
		t.Errorf("a Yes that cannot change the file gave %v", resp)
	}
	if e := f.entries(); len(e) == 0 || e[0].State != AccessOpen || f.item(id) == nil || may("laptop", config.LinkAllowRespond) {
		t.Fatalf("after a Yes that failed the entries are %+v, want the request open and nothing allowed", e)
	}

	put("[hosts.laptop]\nallow = [\"list\", \"files\"]\n\n[hosts.other]\nallow = [\"write\"]\n")
	result(t, f.say(id, "Yes"))
	if !may("laptop", config.LinkAllowRespond) || !may("laptop", "list") {
		t.Error("after Yes the machine does not have its old access and the new word")
	}
	if may("laptop", config.LinkAllowFiles) {
		t.Error("Yes applied an edit of config.toml that still waited")
	}
	data, _ := os.ReadFile(f.d.configPath)
	if !strings.Contains(string(data), "respond") || !strings.Contains(string(data), "files") || !strings.Contains(string(data), "[hosts.other]") {
		t.Errorf("the config after Yes is:\n%s", data)
	}
}

// TestAMachineWithAnotherNameInTheConfigSaysSo: the config lists a machine as
// build, and the machine calls itself laptop. The request says so when exactly
// one linked machine has the id that the asker gives. The id is a claim: it
// gives nothing, and Yes adds the one word to the name laptop only.
//
// Negative control: with listedAs always empty, the dialog does not name build.
func TestAMachineWithAnotherNameInTheConfigSaysSo(t *testing.T) {
	skipWithoutPeerPID(t)
	hub, far := startHubAndFar(t)
	twoWindowSession(t, hub, "work")
	waitForHostUp(t, hub, "build")
	hub.configPath = filepath.Join(t.TempDir(), "config.toml")
	hosts := map[string]config.HostConfig{"build": {Addr: "unused", Allow: []string{"list", "files"}}}
	hub.SetLinkPolicies(hosts)
	if err := os.WriteFile(hub.configPath, []byte("[hosts.build]\naddr = \"unused\"\nallow = [\"list\", \"files\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	nonce := attachTUI(t, LinkHumanSocketPath(hub.manager.SocketPath()), "work").HumanNonce()
	may := func(machine, word string) bool {
		return config.LinkPolicyFor(*hub.linkPolicies.Load(), machine).Allows(word)
	}
	before := config.LinkPolicyFor(*hub.linkPolicies.Load(), "laptop").Allow
	ask := func(peer, instance string) (string, string) {
		t.Helper()
		res, verr := hub.requestMachineAccess(&connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: peer}, config.LinkAllowRespond, nonce, instance)
		if verr != nil {
			t.Fatal(verr)
		}
		id, _ := res.(map[string]any)["request_id"].(string)
		items, _, _ := hub.attention.list(attentionQuery{})
		for _, it := range items {
			if it.RequestID == id && id != "" {
				return id, strings.Join(append(it.Access.NameWarnings, "listed "+it.Access.Listed), " ")
			}
		}
		t.Fatalf("the request of %s is not open", peer)
		return "", ""
	}
	id, words := ask("laptop", far.daemon.instance)
	if words != "Each machine that calls itself laptop gets this. listed build" {
		t.Errorf("the dialog says %q", words)
	}
	for peer, instance := range map[string]string{"desk": "another id", "tablet": "", "build": far.daemon.instance} {
		if _, words := ask(peer, instance); !strings.HasSuffix(words, "listed ") {
			t.Errorf("the request of %s with the id %q says %s", peer, instance, words)
		}
	}
	if again, words := ask("laptop", ""); again != id || !strings.HasSuffix(words, "listed ") {
		t.Errorf("the next press with no id shows the request %s with %s", again, words)
	}
	if may("laptop", config.LinkAllowRespond) || may("build", config.LinkAllowRespond) {
		t.Fatal("a machine got respond with no Yes")
	}
	if a, verr := hub.answerAccess(id, "Yes", "", "a test", nil); verr != nil || a == nil || !a.applied {
		t.Fatalf("Yes gave %+v (%v)", a, verr)
	}
	got := config.LinkPolicyFor(*hub.linkPolicies.Load(), "laptop").Allow
	if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(append(slices.Clone(before), config.LinkAllowRespond)))) {
		t.Errorf("laptop may do %v, want what it had (%v) and respond", got, before)
	}
	if may("build", config.LinkAllowRespond) || slices.Contains(got, config.LinkAllowFiles) != slices.Contains(before, config.LinkAllowFiles) {
		t.Error("the Yes changed build, or gave laptop what build has")
	}
}
