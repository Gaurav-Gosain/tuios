//go:build linux || darwin

package session

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
)

func linkLeadAsk(d *Daemon) *AttentionItem {
	items, _, _ := d.attention.list(attentionQuery{})
	for _, it := range items {
		if it.Access != nil && it.Access.Kind == AccessLinkLead {
			return &it
		}
	}
	return nil
}

func (r *leadLinkRig) wantAsk(t *testing.T) *AttentionItem {
	t.Helper()
	it := linkLeadAsk(r.far)
	if it == nil {
		t.Fatal("ASSERTION: the person was not asked to let the machine lead agents")
	}
	return it
}

func (r *leadLinkRig) wantNoAsk(t *testing.T, why string) {
	t.Helper()
	if it := linkLeadAsk(r.far); it != nil {
		t.Fatalf("ASSERTION: the person was asked %q %s", it.Summary, why)
	}
}

func (r *leadLinkRig) say(t *testing.T, answer string) {
	t.Helper()
	if a, verr := r.far.answerAccess(r.wantAsk(t).RequestID, answer, "", "a test", nil); verr != nil || a == nil || !a.applied {
		t.Fatalf("%s gave %+v (%v)", answer, a, verr)
	}
}

func (r *leadLinkRig) sendWithKey(t *testing.T, text, key string) {
	t.Helper()
	c := r.stated(t, federation.StreamOpen{From: "laptop", Pane: r.lead, PaneAgent: true, Key: key}, "", "")
	result(t, sendJSON(t, c, 1, r.mail(text)))
}

func (r *leadLinkRig) startWithKey(t *testing.T, key string) {
	t.Helper()
	c := r.stated(t, federation.StreamOpen{From: "laptop", Pane: r.lead, PaneAgent: true, Key: key}, "", "")
	res := result(t, callVerb(t, c, "start-agent", map[string]any{"session": "crew", "agent": "sleep 600", "no_wait": true}))
	r.worker, _ = res["window_id"].(string)
}

// TestThePersonLetsAMachineLead: the first agent that a machine starts over a
// link with no pin asks the person here. Mail is news until Yes. Yes covers the
// worker that runs already, and taking it back makes new mail news again. No
// caller over the link and no pane here gives the answer.
func TestThePersonLetsAMachineLead(t *testing.T) {
	r := startLeadLinkRig(t, "", "")
	r.startWorker(t, r.lead)
	it := r.wantAsk(t)
	if it.Summary != "Let agents on laptop lead agents here?" || len(it.Options) != 2 || it.Options[0] != "No" || it.Options[1] != "Yes" || it.Access.Warning == "" {
		t.Errorf("ASSERTION: the question is %q with %v and the warning %q", it.Summary, it.Options, it.Access.Warning)
	}
	yes := map[string]any{"request_id": it.RequestID, "answer": "Yes", "upgrade_dialog": true}
	mustRefuse(t, r.fromPane(t, r.lead, "answer-ask", yes), ErrVerbForbidden, "the lead that answers for the person")
	sess := r.far.manager.GetSession("crew")
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, r.far, sess, sess.GetState().Windows[0].ID, helperCommand(t, r.farSocket, out, "send", hostVerb("answer-ask", yes)))
	if raw := waitHelper(t, out); !strings.Contains(raw, ErrVerbNotHuman) && !strings.Contains(raw, ErrVerbForbidden) {
		t.Errorf("ASSERTION: a pane here answered for the person: %s", raw)
	}
	result(t, r.fromPane(t, r.lead, "send-agent-message", r.mail("before yes")))
	r.wantMark(t, "before yes", LeadLinkUnpinned)

	r.say(t, "Yes")
	result(t, r.fromPane(t, r.lead, "send-agent-message", r.mail("after yes")))
	r.wantMark(t, "after yes", LeadLinkPinned)
	r.wantMark(t, "before yes", LeadLinkUnpinned)
	result(t, r.fromPane(t, r.other, "send-agent-message", r.mail("another pane after yes")))
	r.wantMark(t, "another pane after yes", "")

	r.startWorker(t, r.lead)
	r.wantNoAsk(t, "again after yes")

	var id string
	for _, e := range r.far.accessEntries() {
		if e.Kind == AccessLinkLead && e.State == AccessAllowed && e.Who == "laptop" {
			id = e.ID
		}
	}
	if _, verr := r.far.removeAccess(id); verr != nil {
		t.Fatalf("remove the access: %v", verr)
	}
	result(t, r.fromPane(t, r.lead, "send-agent-message", r.mail("after the removal")))
	r.wantMark(t, "after the removal", LeadLinkUnpinned)
}

// TestAnotherKeyAsksAgain: what the person allowed belongs to the key. A
// machine that claims the same name with another key, or with none, gets the
// news mark and a new question that says so. Yes to it ends the old key.
func TestAnotherKeyAsksAgain(t *testing.T) {
	r := startLeadLinkRig(t, "", "")
	old, now := strings.Repeat("ab", 32), strings.Repeat("cd", 32)
	r.startWithKey(t, old)
	r.say(t, "Yes")
	r.sendWithKey(t, "the allowed key", old)
	r.wantMark(t, "the allowed key", LeadLinkPinned)
	r.sendWithKey(t, "another key", now)
	r.wantMark(t, "another key", LeadLinkUnpinned)
	r.sendWithKey(t, "no key", "")
	r.wantMark(t, "no key", LeadLinkUnpinned)
	r.wantNoAsk(t, "for mail to an agent that another key started")

	first := r.worker
	r.startWithKey(t, now)
	if w := r.wantAsk(t).Access.Warning; !strings.Contains(w, "Another key") {
		t.Errorf("ASSERTION: the question for a changed key warns %q", w)
	}
	second := r.worker
	r.sendWithKey(t, "the new key, no answer", now)
	r.wantMark(t, "the new key, no answer", LeadLinkUnpinned)
	r.worker = first
	r.sendWithKey(t, "the old key, no answer", old)
	r.wantMark(t, "the old key, no answer", LeadLinkPinned)

	r.say(t, "Yes")
	r.sendWithKey(t, "the old key after yes to the new", old)
	r.wantMark(t, "the old key after yes to the new", LeadLinkUnpinned)
	r.sendWithKey(t, "the new key to an agent of the old one", now)
	r.wantMark(t, "the new key to an agent of the old one", LeadLinkUnpinned)
	r.worker = second
	r.sendWithKey(t, "the new key", now)
	r.wantMark(t, "the new key", LeadLinkPinned)
}

// TestNoToALeadMachineHolds: No is not asked again for the same key, and a
// machine that changes its key to ask again is stopped after three.
func TestNoToALeadMachineHolds(t *testing.T) {
	r := startLeadLinkRig(t, "", "")
	keys := []string{"01", "02", "03", "04"}
	for i, k := range keys {
		key := strings.Repeat(k, 32)
		r.startWithKey(t, key)
		if i == accessMaxLeadRefused {
			break
		}
		r.say(t, "No")
		r.sendWithKey(t, "after no "+k, key)
		r.wantMark(t, "after no "+k, LeadLinkUnpinned)
		r.wantNoAsk(t, "again after no")
	}
	r.wantNoAsk(t, "after three refused keys of one name")
}

// TestAPinnedLinkAsksNothing: a link that is pinned with --as needs no
// question, and its key is not kept.
func TestAPinnedLinkAsksNothing(t *testing.T) {
	r := startLeadLinkRig(t, "laptop", "PAIRING")
	r.startWorker(t, r.lead)
	r.wantNoAsk(t, "for a pinned link")
	if w, _ := r.far.windowOf(r.worker); w.LinkLead == nil || !w.LinkLead.Pinned || w.LinkLead.Key != "" {
		t.Errorf("ASSERTION: the lead over a pinned link is %+v", w.LinkLead)
	}
}

// TestTheLeadAnswerSurvivesARestart: Yes is read back from the access file for
// the same key only.
func TestTheLeadAnswerSurvivesARestart(t *testing.T) {
	r := startLeadLinkRig(t, "", "")
	key := strings.Repeat("ab", 32)
	r.startWithKey(t, key)
	r.say(t, "Yes")
	r.far.waitSaves()
	d := NewDaemon(&DaemonConfig{})
	d.readAccess(false)
	if !d.linkMayLead("laptop", linkKeyDigest(key)) || d.linkMayLead("laptop", linkKeyDigest(strings.Repeat("cd", 32))) || d.linkMayLead("phone", linkKeyDigest(key)) {
		t.Error("ASSERTION: the saved answer does not hold for exactly that machine and key")
	}
	if data, _ := os.ReadFile(accessPath()); strings.Contains(string(data), key) {
		t.Error("ASSERTION: the access file holds the key itself")
	}
}

// TestALinkKeyIsOfOneAddress: the key stays the same over a restart, and a host
// at another address gets another one, so no machine learns the key of the link
// to another.
func TestALinkKeyIsOfOneAddress(t *testing.T) {
	t.Cleanup(useResurrectionDir(t.TempDir()))
	keyAt := func(addr string) string {
		table, _ := federation.NewTable([]federation.Host{{Name: "build", Addr: addr}})
		d := NewDaemon(&DaemonConfig{})
		d.federation = federation.New(table, federation.Options{})
		return d.linkKeyFor("build")
	}
	a := keyAt("one")
	if !validLinkKey(a) || a != keyAt("one") || a == keyAt("two") {
		t.Errorf("ASSERTION: the keys are %q, %q and %q for another address", a, keyAt("one"), keyAt("two"))
	}
	if fi, err := os.Stat(linkKeyPath()); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("ASSERTION: the key file is %v (%v), want mode 0600", fi, err)
	}
}
