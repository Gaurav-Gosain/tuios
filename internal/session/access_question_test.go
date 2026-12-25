package session

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	return f.accessFixture.person("access-question", map[string]any{"id": id})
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
	if q["request_id"] != request || q["machine"] != "laptop" || q["pinned"] != false || q["question"] == "" {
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
// Negative control: without dropMachineAnswers in removeAccess, the line stays
// after the access is gone.
func TestTheInboxShowsAMachineThatMayAnswer(t *testing.T) {
	f := newQuestionFixture(t)
	line := func() *AttentionItem {
		items, _, _ := f.d.attention.list(attentionQuery{})
		for _, it := range items {
			if it.Given != nil {
				return &it
			}
		}
		return nil
	}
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
