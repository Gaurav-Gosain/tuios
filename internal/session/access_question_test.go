package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type questionFixture struct {
	*accessFixture
	link  *connState
	nonce string
}

func newQuestionFixture(t *testing.T) *questionFixture {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.toml")
	if err := os.WriteFile(path, []byte("[hosts.laptop]\nallow = [\"list\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := newAccessFixture(t, func(d *Daemon) { d.configPath = path })
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}})
	return &questionFixture{
		accessFixture: f,
		link:          &connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop"},
		nonce:         attachTUI(t, LinkHumanSocketPath(f.sp), "crew").HumanNonce(),
	}
}

func (f *questionFixture) press(access string) (request, id string) {
	f.t.Helper()
	res, verr := f.d.requestMachineAccess(f.link, access, f.nonce, "")
	if verr != nil {
		f.t.Fatal(verr)
	}
	m := res.(map[string]any)
	request, _ = m["request_id"].(string)
	id, _ = m["question_id"].(string)
	return request, id
}

func (f *questionFixture) show(id string) map[string]any {
	f.t.Helper()
	return f.accessFixture.person("access-question", map[string]any{"id": id, "here": "alpha"})
}

func (f *questionFixture) may(word string) bool {
	return config.LinkPolicyFor(*f.d.linkPolicies.Load(), "laptop").Allows(word)
}

// TestAnAccessQuestionIsShownOneTime: the id that a pressed answer made shows
// one question, one time, for two minutes, to a caller that is in no pane and
// on no link. To show it gives nothing.
//
// Negative control: with takeShownAccess keeping the id, the second use shows
// the question again. Without the time in it, the old id does.
func TestAnAccessQuestionIsShownOneTime(t *testing.T) {
	f := newQuestionFixture(t)
	refused := func(what, code string, resp map[string]any) {
		t.Helper()
		if got := errCode(t, resp); got != code {
			t.Errorf("%s answered %q, want %q", what, got, code)
		}
	}
	request, id := f.press(config.LinkAllowRespond)
	if id == "" || id == request {
		t.Fatalf("the press gave the id %q for the request %q", id, request)
	}
	refused("a pane", ErrVerbForbidden, f.as(f.window, "access-question", map[string]any{"id": id}))
	params, _ := json.Marshal(map[string]any{"id": id, "human_nonce": f.nonce})
	if res, verr := f.d.verbAccessQuestion(f.link, params); verr == nil {
		t.Errorf("a machine over a link got %v", res)
	}
	dismiss, _ := json.Marshal(map[string]any{"id": f.item(request).ID, "human_nonce": f.nonce})
	if res, verr := f.d.verbDismissAttention(f.link, dismiss); verr == nil || verr.Code != ErrVerbForbidden || f.item(request) == nil {
		t.Errorf("a machine with no respond dismissed a question: %v (%v)", res, verr)
	}
	refused("an empty id", ErrVerbInvalidParams, f.show(""))
	refused("the id of the request", ErrVerbInvalidParams, f.show(request))

	q := result(t, f.show(id))
	if q["request_id"] != request || q["question"] != "Let laptop answer agents here?" {
		t.Errorf("the question is %v", q)
	}
	refused("a used id", ErrVerbInvalidParams, f.show(id))
	if f.may(config.LinkAllowRespond) {
		t.Fatal("a question that was shown gave the access")
	}

	_, first := f.press(config.LinkAllowRespond)
	_, second := f.press(config.LinkAllowRespond)
	refused("the id of an earlier press", ErrVerbInvalidParams, f.show(first))
	accessNow = func() time.Time { return time.Now().Add(accessShowFor) }
	t.Cleanup(func() { accessNow = time.Now })
	refused("an id that is two minutes old", ErrVerbInvalidParams, f.show(second))
	accessNow = time.Now

	_, id = f.press(config.LinkAllowRespond)
	result(t, f.say(request, "No"))
	refused("the id of an ended request", ErrVerbInvalidParams, f.show(id))
	if _, id = f.press(config.LinkAllowRespond); id != "" {
		t.Errorf("a machine that the person refused got the id %q", id)
	}
	if _, id = f.press(config.LinkAllowFiles); id != "" {
		t.Errorf("a request for files got the id %q", id)
	}
}

// TestTheInboxShowsAMachineThatMayAnswer: after Yes to a machine, one line says
// that it may answer agents, and since when. The entry that the line names
// takes the access back, for the person only, and the line goes with it.
//
// Negative control: without dropGivenLines in storeLinkPolicies, the line stays
// after the access is gone.
func TestTheInboxShowsAMachineThatMayAnswer(t *testing.T) {
	f := newQuestionFixture(t)
	line := f.line
	files, _ := f.press(config.LinkAllowFiles)
	result(t, f.say(files, "Yes"))
	if it := line(); it != nil {
		t.Errorf("a Yes to files shows %q", it.Summary)
	}
	request, _ := f.press(config.LinkAllowRespond)
	if line() != nil {
		t.Error("the line shows before the Yes")
	}
	result(t, f.say(request, "Yes"))
	it := line()
	if it == nil || !strings.HasPrefix(it.Summary, "laptop may answer agents here since ") {
		t.Fatalf("after Yes the line is %+v", it)
	}
	if !f.may(config.LinkAllowRespond) {
		t.Fatal("Yes did not give the access")
	}
	params, _ := json.Marshal(map[string]any{"id": it.ID, "human_nonce": f.nonce})
	if res, verr := f.d.verbDismissAttention(f.link, params); verr == nil || verr.Code != ErrVerbForbidden || line() == nil {
		t.Errorf("the machine hid the line about itself: %v (%v)", res, verr)
	}
	params, _ = json.Marshal(map[string]any{"id": it.ID, "action": "snooze", "for_ms": 60000, "human_nonce": f.nonce})
	if res, verr := f.d.verbMarkAttention(f.link, params); verr == nil || verr.Code != ErrVerbForbidden || line() == nil {
		t.Errorf("the machine snoozed the line about itself: %v (%v)", res, verr)
	}
	if code := errCode(t, f.as(f.window, "remove-access", map[string]any{"id": it.Given.ID})); code != ErrVerbForbidden {
		t.Errorf("a pane that takes the access back answered %q", code)
	}
	result(t, f.accessFixture.person("remove-access", map[string]any{"id": it.Given.ID}))
	if f.may(config.LinkAllowRespond) || !f.may("list") || !f.may(config.LinkAllowFiles) {
		t.Error("Undo did not take back respond only")
	}
	if it := line(); it != nil {
		t.Errorf("after Undo the line still shows %q", it.Summary)
	}
}

func (f *questionFixture) line() *AttentionItem {
	return givenLineIn(f.d.attention)
}

func givenLineIn(store *attentionStore) *AttentionItem {
	items, _, _ := store.list(attentionQuery{})
	for _, it := range items {
		if it.Given != nil {
			return &it
		}
	}
	return nil
}

func (f *questionFixture) allowed(name string) *AttentionItem {
	f.t.Helper()
	path := f.d.configPath
	if err := os.WriteFile(path, []byte("[hosts."+name+"]\nallow = [\"list\"]\n"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.d.SetLinkPolicies(map[string]config.HostConfig{name: {Allow: []string{"list"}}})
	request, _ := f.press(config.LinkAllowRespond)
	result(f.t, f.say(request, "Yes"))
	it := f.line()
	if it == nil || !f.may(config.LinkAllowRespond) {
		f.t.Fatalf("after Yes to %s the line is %+v", name, it)
	}
	return it
}

// TestUndoTakesAnyCaseOfTheName: a link sends its name in lower case, and
// config.toml can have it in another case. Undo takes the access back.
//
// Negative control: with an exact compare of the id in removeAccess, the right
// and the line stay.
func TestUndoTakesAnyCaseOfTheName(t *testing.T) {
	f := newQuestionFixture(t)
	it := f.allowed("Laptop")
	result(t, f.accessFixture.person("remove-access", map[string]any{"id": it.Given.ID}))
	hosts, err := config.HostsInFile(f.d.configPath)
	if err != nil || f.may(config.LinkAllowRespond) || config.LinkPolicyFor(hosts, "laptop").Allows(config.LinkAllowRespond) || f.line() != nil {
		t.Errorf("after Undo laptop may answer: %v, the file has %+v (%v), the line is %+v", f.may(config.LinkAllowRespond), hosts, err, f.line())
	}
}

// TestTheLineStaysAsLongAsTheRight: the line that says which machine may answer
// is there after a restart and after an upgrade. It goes when the person takes
// the right out of config.toml, with the daemon running or stopped.
//
// Negative control: with loadKeeping asking for a live pane, the line is gone
// after a load. Without dropGivenLines in storeLinkPolicies and loadStores, it
// stays when the right is gone.
func TestTheLineStaysAsLongAsTheRight(t *testing.T) {
	f := newQuestionFixture(t)
	want := f.allowed("laptop")
	f.d.attention.mu.Lock()
	saved := f.d.attention.encodeLocked()
	f.d.attention.mu.Unlock()
	path := filepath.Join(t.TempDir(), "attention.json")
	if err := os.WriteFile(path, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	load := func(inherited []byte) *AttentionItem {
		store := newAttentionStore(func(streamEvent) {}, nil)
		store.frozen = true
		restored := &Daemon{attention: store, manager: NewManager()}
		restored.SetLinkPolicies(f.d.linkPoliciesInForce())
		store.loadKeeping(path, f.d.attentionLive, f.d.attentionWaiting, inherited)
		restored.dropGivenLines()
		return givenLineIn(store)
	}
	for what, inherited := range map[string][]byte{"a restart": nil, "an upgrade": saved} {
		if it := load(inherited); it == nil || it.Summary != want.Summary || it.Given.ID != want.Given.ID {
			t.Errorf("after %s the line is %+v, want %+v", what, it, want)
		}
	}
	f.d.reloadLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}})
	if it := f.line(); it != nil {
		t.Errorf("the right is out of config.toml and the line says %q", it.Summary)
	}
	if it := load(nil); it != nil {
		t.Errorf("the right went while the daemon was stopped, and the line says %q", it.Summary)
	}
}

// TestARequestBelongsToItsConnection: a machine with no checked key never gets
// the request of a paired one, nor the one of another connection that is open.
// Its question has the warning, and theirs does not. A Yes to the paired one
// closes only that one. A Yes to the name closes them all.
//
// Negative control: with findLocked for a machine in askAccess, the second
// press shows the first request. With one limit for all that use the name, the
// three machines keep the paired one out.
func TestARequestBelongsToItsConnection(t *testing.T) {
	f := newQuestionFixture(t)
	f.pairs()
	open := map[string]bool{}
	ask := func(id string, pinned bool) string {
		t.Helper()
		f.link = &connState{clientID: id, viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: pinned, linkPair: "pair"}
		request, _ := f.press(config.LinkAllowRespond)
		access := f.item(request).Access
		warns := slices.Contains(access.NameWarnings, "Each machine that calls itself laptop gets this.") && access.Warning == "Say Yes only if you just pressed an answer on that machine."
		if warns == pinned {
			t.Errorf("the request of %s has the warnings %q and %q", id, access.NameWarnings, access.Warning)
		}
		open[request] = true
		return request
	}
	first := ask("first", false)
	ask("second", false)
	ask("more", false)
	paired := ask("paired", true)
	if len(open) != 4 {
		t.Fatalf("four connections have %d requests", len(open))
	}
	if again := ask("paired-again", true); again != paired {
		t.Errorf("the paired machine connected again and got %s, want its own %s", again, paired)
	}
	if again := ask("first", false); again != first {
		t.Errorf("the same connection got %s, want %s", again, first)
	}
	f.d.linkEnded("first")
	if again := ask("third", false); again != first {
		t.Errorf("the request of a connection that ended is %s, and the next one got %s", first, again)
	}
	result(t, f.say(paired, "Yes"))
	for request := range open {
		if (f.item(request) == nil) != (request == paired) {
			t.Errorf("after the Yes to the paired machine, the request %s of %s is not as it was", request, paired)
		}
	}
	result(t, f.say(first, "Yes"))
	for request := range open {
		if f.item(request) != nil {
			t.Errorf("the request %s is open after the Yes to the name", request)
		}
	}
}

func (f *questionFixture) pairs() (paired, unchecked *connState) {
	f.t.Helper()
	if err := os.WriteFile(f.d.configPath, []byte("[hosts.laptop]\nallow = [\"list\"]\npair = \"pair\"\n"), 0o600); err != nil {
		f.t.Fatal(err)
	}
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}, Pair: "pair"}})
	conn := func(id string, pinned bool) *connState {
		return &connState{clientID: id, viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: pinned, linkPair: "pair"}
	}
	return conn("paired", true), conn("unchecked", false)
}

func (f *questionFixture) lines() (out []string) {
	items, _, _ := f.d.attention.list(attentionQuery{})
	for _, it := range items {
		if it.Given != nil {
			out = append(out, it.Given.ID)
		}
	}
	slices.Sort(out)
	return out
}

// TestAYesToAPairedMachineCountsOnlyWithItsKey: after Yes to a paired machine,
// a connection that gives only its name gets nothing and asks for itself. The
// config, the list of accesses and the Inbox line say that the key is needed.
// A Yes to the name gives both, and each of the two is taken back alone.
//
// Negative control: with linkPolicy calling WithKey for every connection, the
// unchecked one gets respond. With writeMachineAllow writing allow, it does too.
func TestAYesToAPairedMachineCountsOnlyWithItsKey(t *testing.T) {
	f := newQuestionFixture(t)
	paired, unchecked := f.pairs()
	may := func(cs *connState) bool { return f.d.linkPolicy(cs).Allows(config.LinkAllowRespond) }
	rights := func(when string, key, name bool) {
		t.Helper()
		if may(paired) != key || may(unchecked) != name {
			t.Errorf("%s: the paired machine may answer: %v, the unchecked one: %v", when, may(paired), may(unchecked))
		}
	}
	f.link = paired
	request, _ := f.press(config.LinkAllowRespond)
	result(t, f.say(request, "Yes"))
	rights("after the Yes to the paired machine", true, false)
	data, _ := os.ReadFile(f.d.configPath)
	if !strings.Contains(string(data), "allow_with_key = [\"respond\"]\nallow = [\"list\"]\n") {
		t.Errorf("the config is\n%s", data)
	}
	verr := f.d.checkLinkCaps(unchecked, "answer-ask", []string{config.LinkAllowRespond})
	if verr == nil || verr.Hint == nil || !strings.Contains(verr.Hint.Detail, "laptop has this only with its paired key") {
		t.Errorf("the refusal of the unchecked machine is %+v", verr)
	}
	entries := f.d.accessEntries()
	if len(entries) != 1 || !entries[0].WithKey || entries[0].ID != "machine+key:respond:laptop" || entries[0].Since == 0 {
		t.Errorf("the list of accesses has %+v", entries)
	}
	if it := f.line(); it == nil || !strings.HasSuffix(it.Summary, ". Only with its paired key.") || it.Given.ID != "machine+key:respond:laptop" {
		t.Errorf("the line is %+v", it)
	}

	f.link = unchecked
	own, id := f.press(config.LinkAllowRespond)
	if own == request || own == "" || id == "" {
		t.Fatalf("the unchecked machine asked and got the request %q with the question %q", own, id)
	}
	result(t, f.say(own, "Yes"))
	rights("after the Yes to the name", true, true)
	if got := f.lines(); !slices.Equal(got, []string{"machine+key:respond:laptop", "machine:respond:laptop"}) {
		t.Errorf("the lines are %q", got)
	}
	result(t, f.accessFixture.person("remove-access", map[string]any{"id": "machine:respond:laptop"}))
	rights("after Undo for the name", true, false)
	if got := f.lines(); !slices.Equal(got, []string{"machine+key:respond:laptop"}) {
		t.Errorf("after Undo for the name the lines are %q", got)
	}
	result(t, f.accessFixture.person("remove-access", map[string]any{"id": "machine+key:respond:laptop"}))
	rights("after Undo for the key", false, false)
	if len(f.lines()) != 0 || len(f.d.accessEntries()) != 0 {
		t.Errorf("after both Undo the lines are %q and the list is %+v", f.lines(), f.d.accessEntries())
	}
}

// TestANoRefusesOnlyWhomItWasAskedFor: a No to the paired machine does not
// refuse the unchecked one with its name, and the other way round. The open
// request of the other one stays open. The one that got the No does not ask
// again, also on a new connection, until the person removes the entry or pairs
// the machine again. A refused entry that an older tuios saved says nothing of
// a key, and it refuses both, as before.
//
// Negative control: with each refused record of the name in machineAskLocked,
// the other machine is refused too. Without the check of the pairing for a
// refused record in accessStands, the list keeps the No to the old key.
func TestANoRefusesOnlyWhomItWasAskedFor(t *testing.T) {
	for _, pairedFirst := range []bool{true, false} {
		f := newQuestionFixture(t)
		no, other := f.pairs()
		if !pairedFirst {
			no, other = other, no
		}
		f.link = other
		waits, _ := f.press(config.LinkAllowRespond)
		f.link = no
		request, _ := f.press(config.LinkAllowRespond)
		result(t, f.say(request, "No"))
		f.link = &connState{clientID: "again", viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: no.linkPinned, linkPair: no.linkPair}
		if got, id := f.press(config.LinkAllowRespond); got != "" || id != "" {
			t.Errorf("paired %v: the refused machine asked again with %q %q", pairedFirst, got, id)
		}
		f.link = other
		if got, id := f.press(config.LinkAllowRespond); got != waits || id == "" {
			t.Errorf("paired %v: after the No to the first machine the other one got %q %q, want its own %q", pairedFirst, got, id, waits)
		}
		for _, e := range f.d.accessEntries() {
			if e.State == AccessRefused && e.WithKey != pairedFirst {
				t.Errorf("paired %v: the refused entry is %+v", pairedFirst, e)
			}
		}
		result(t, f.say(waits, "Yes"))
		if !f.d.linkPolicy(other).Allows(config.LinkAllowRespond) || (pairedFirst != f.d.linkPolicy(no).Allows(config.LinkAllowRespond)) {
			t.Errorf("paired %v: the Yes to the other machine gives the wrong one the access", pairedFirst)
		}
	}

	f := newQuestionFixture(t)
	paired, unchecked := f.pairs()
	f.link = paired
	request, _ := f.press(config.LinkAllowRespond)
	result(t, f.say(request, "No"))
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}, Pair: "new"}})
	fresh := &connState{clientID: "new", viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: true, linkPair: "new"}
	f.link = fresh
	if got, _ := f.press(config.LinkAllowRespond); got == "" {
		t.Error("the No to the old key refuses the new one")
	}
	for _, e := range f.d.accessEntries() {
		if e.State == AccessRefused {
			t.Errorf("after the new pairing the list still has the No to the old key: %+v", e)
		}
	}

	f.d.access.mu.Lock()
	f.d.access.records = []*accessRecord{{ID: "old", State: AccessRefused, Kind: AccessMachine, Access: config.LinkAllowRespond, Machine: "laptop"}}
	f.d.access.mu.Unlock()
	for _, cs := range []*connState{fresh, unchecked} {
		f.link = cs
		if got, _ := f.press(config.LinkAllowRespond); got != "" {
			t.Errorf("an old No does not refuse the machine with the key %v", cs.linkPinned)
		}
	}
}

// TestAYesDoesNotGoToANewKey: a paired machine asks, and then the name is
// paired again with another key. The old request ends, and the new key asks for
// itself.
//
// Negative control: without Pair in accessStands, the Yes to the old request
// gives respond to the new key.
func TestAYesDoesNotGoToANewKey(t *testing.T) {
	f := newQuestionFixture(t)
	paired, _ := f.pairs()
	f.link = paired
	old, _ := f.press(config.LinkAllowRespond)
	const table = "[hosts.laptop]\nallow = [\"list\"]\npair = \"new\"\n"
	if err := os.WriteFile(f.d.configPath, []byte(table), 0o600); err != nil {
		t.Fatal(err)
	}
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}, Pair: "new"}})
	fresh := &connState{clientID: "new", viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: true, linkPair: "new"}
	f.link = fresh
	own, _ := f.press(config.LinkAllowRespond)
	if own == old {
		t.Error("the new key got the request of the old one")
	}
	f.say(old, "Yes")
	if f.d.linkPolicy(fresh).Allows(config.LinkAllowRespond) || f.item(old) != nil {
		t.Error("the Yes to the old key counts for the new one, or its request is still open")
	}
	if data, _ := os.ReadFile(f.d.configPath); strings.Contains(string(data), "respond") {
		t.Errorf("the config is\n%s", data)
	}
	result(t, f.say(own, "Yes"))
	if !f.d.linkPolicy(fresh).Allows(config.LinkAllowRespond) {
		t.Error("the Yes to the new key gives it nothing")
	}
}

// TestAnEntryWithNoKeyFieldKeepsItsMeaning: allow counts for a paired machine
// and for an unchecked one of the same name, as before allow_with_key. A
// hand edit that adds allow_with_key waits for the person, one that moves a
// right from allow to it applies at once, and one that moves it back waits.
//
// Negative control: without allow_with_key in narrowedLinkPolicies, the hand
// edit gives files at once.
func TestAnEntryWithNoKeyFieldKeepsItsMeaning(t *testing.T) {
	f := newQuestionFixture(t)
	paired, unchecked := f.pairs()
	table := func(allow, withKey []string) map[string]config.HostConfig {
		return map[string]config.HostConfig{"laptop": {Allow: allow, AllowWithKey: withKey, Pair: "pair"}}
	}
	f.d.SetLinkPolicies(table([]string{"list", "respond"}, nil))
	for _, c := range []struct {
		when           string
		allow, withKey []string
		word           string
		key, name      bool
		waits          bool
	}{
		{"an old entry", []string{"list", "respond"}, nil, "respond", true, true, false},
		{"files by hand", []string{"list", "respond"}, []string{"files"}, "files", false, false, true},
		{"respond moved to the key", []string{"list"}, []string{"respond"}, "respond", true, false, false},
		{"respond moved back", []string{"list", "respond"}, nil, "respond", true, false, true},
		{"respond taken out", []string{"list"}, nil, "respond", false, false, false},
	} {
		waits := f.d.reloadLinkPolicies(table(c.allow, c.withKey))
		if key, name := f.d.linkPolicy(paired).Allows(c.word), f.d.linkPolicy(unchecked).Allows(c.word); key != c.key || name != c.name || waits != c.waits {
			t.Errorf("%s: with the key %v, with the name %v, waits %v", c.when, key, name, waits)
		}
	}
}

// TestTheKeyCountsAfterTheConnection: a queued message, a review note, a copy
// and the news of an agent are checked again when the connection is not there.
// What a paired machine may do with its key counts for its own, and not for
// those of an unchecked machine of the same name.
//
// Negative control: with keyed always false in linkPolicyOf, the message of
// the paired machine is refused. With keyed always true, the other one goes.
func TestTheKeyCountsAfterTheConnection(t *testing.T) {
	f := newQuestionFixture(t)
	paired, unchecked := f.pairs()
	f.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{}, AllowWithKey: slices.Clone(config.LinkCapabilities), Pair: "pair"}})
	sess := f.d.manager.GetSession("crew")
	w := sess.GetState().Windows[0]
	for _, cs := range []*connState{paired, unchecked} {
		origin, _ := f.d.mailOriginOf(cs, false)
		author, verr := f.d.reviewAuthorOf(cs, "", "", "review-note")
		if verr != nil {
			t.Fatal(verr)
		}
		job := &transferJob{id: "copy", opts: transferOptions{Link: f.d.transferLinkOf(cs)}}
		for what, may := range map[string]bool{
			"queued message": f.d.queueOriginRefusal(&queueEntry{origin: origin}, sess, &w) == "",
			"queued message after an upgrade": func() bool {
				var q agentQueues
				q.restorePaneLocked(&handoffQueuePane{Window: "w", Entries: []handoffQueueEntry{(&queueEntry{origin: origin}).handoffRecord()}})
				return f.d.queueOriginRefusal(q.panes["w"].entries[0], sess, &w) == ""
			}(),
			"review note": f.d.reviewNoteAuthorRefusal(author.by, author.keyed, sess, &w) == "",
			"copy":        f.d.checkLinkCaps(job.gate(), "transfer-start", []string{config.LinkAllowFiles}) == nil,
			"news":        f.d.leadMayRead(newsLead{host: "laptop", keyed: cs.linkPinned}, "crew"),
		} {
			if may != cs.linkPinned {
				t.Errorf("%s of the %s machine is allowed: %v", what, cs.clientID, may)
			}
		}
	}
}

// TestTheQuestionSaysAllThatYesGives: the question names every thing that the
// access lets a machine do, with the names of both machines, and says that it
// stays. A name that is not a machine name is not shown.
func TestTheQuestionSaysAllThatYesGives(t *testing.T) {
	f := newQuestionFixture(t)
	_, id := f.press(config.LinkAllowRespond)
	q := result(t, f.show(id))
	item := q["item"].(map[string]any)
	access := item["access"].(map[string]any)
	var lines []string
	for _, l := range access["meaning"].([]any) {
		lines = append(lines, l.(string))
	}
	want := []string{
		"You, and the agents on laptop, can then do this on alpha:", "- Answer questions.", "- Approve commands.", "- Read what the agents wrote.",
		"This stays until you take it back.",
	}
	if item["summary"] != "Let laptop answer agents on alpha?" || q["here"] != "alpha" || !slices.Equal(lines, want) {
		t.Errorf("the question is %q with %q", item["summary"], lines)
	}
	_, id = f.press(config.LinkAllowRespond)
	q = result(t, f.accessFixture.person("access-question", map[string]any{"id": id, "here": "alpha? Press y"}))
	if q["here"] != f.d.hereName() {
		t.Errorf("the question says that this machine is %q", q["here"])
	}
}
