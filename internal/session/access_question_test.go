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
	items, _, _ := f.d.attention.list(attentionQuery{})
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
		f.d.attention = newAttentionStore(f.d.events.publish, f.d.events.currentSeq)
		f.d.attention.loadKeeping(path, f.d.attentionLive, f.d.attentionWaiting, inherited)
		f.d.dropGivenLines()
		return f.line()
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
// Its question has the warning, and theirs does not. A Yes closes them all,
// because the name has the right.
//
// Negative control: with findLocked for a machine in askAccess, the second
// press shows the first request. With one limit for all that use the name, the
// three machines keep the paired one out.
func TestARequestBelongsToItsConnection(t *testing.T) {
	f := newQuestionFixture(t)
	f.d.linkTableNames.Store(&map[string]string{"laptop": "pair"})
	open := map[string]bool{}
	ask := func(id string, pinned bool) string {
		t.Helper()
		f.link = &connState{clientID: id, viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: "laptop", linkPinned: pinned, linkPair: "pair"}
		request, _ := f.press(config.LinkAllowRespond)
		access := f.item(request).Access
		warns := slices.Contains(access.NameWarnings, "Each machine that calls itself laptop gets this.") && access.Warning == "Say Yes only if you just pressed an answer on laptop."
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
		if f.item(request) != nil {
			t.Errorf("the request %s is open after the Yes", request)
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
