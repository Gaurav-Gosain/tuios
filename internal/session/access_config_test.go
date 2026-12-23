package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

type heldConfig struct {
	*accessFixture
	path    string
	link    string
	started chan string
	goOn    chan struct{}
}

func newHeldConfig(t *testing.T) *heldConfig {
	t.Helper()
	h := &heldConfig{path: filepath.Join(t.TempDir(), "config.toml"), started: make(chan string, 8), goOn: make(chan struct{}, 8)}
	h.accessFixture = newAccessFixture(t, func(d *Daemon) {
		d.configPath = h.path
		d.setLinkAllow = func(path, name, word string, on bool) (map[string]config.HostConfig, config.WriteNote, error) {
			h.started <- name
			<-h.goOn
			return config.SetLinkAllowInFile(path, name, word, on)
		}
	})
	t.Cleanup(func() { close(h.goOn) })
	h.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}, "desk": {Allow: []string{"list"}}})
	if err := os.WriteFile(h.path, []byte("[hosts.laptop]\nallow = [\"list\"]\n\n[hosts.desk]\nallow = [\"list\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	h.link = attachTUI(t, LinkHumanSocketPath(h.sp), "crew").HumanNonce()
	return h
}

func (h *heldConfig) asks(machine string) string {
	h.t.Helper()
	res, verr := h.d.requestMachineAccess(&connState{clientID: machine, viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: machine}, config.LinkAllowRespond, h.link)
	if verr != nil {
		h.t.Fatal(verr)
	}
	return res.(map[string]any)["request_id"].(string)
}

func (h *heldConfig) says(request, answer string) <-chan bool {
	done := make(chan bool, 1)
	go func() {
		a, verr := h.d.answerAccess(request, answer, "", "a test", nil)
		done <- verr == nil && a != nil && a.applied
	}()
	return done
}

func (h *heldConfig) writes() {
	h.t.Helper()
	select {
	case <-h.started:
	case <-time.After(5 * time.Second):
		h.t.Fatal("config.toml is not being written")
	}
}

func (h *heldConfig) in(what string, done <-chan bool) bool {
	h.t.Helper()
	select {
	case ok := <-done:
		return ok
	case <-time.After(5 * time.Second):
		h.t.Fatal(what + " got no answer")
	}
	return false
}

func (h *heldConfig) may(machine string) (live, saved bool) {
	h.t.Helper()
	hosts, err := config.HostsInFile(h.path)
	if err != nil {
		h.t.Fatal(err)
	}
	return h.d.machineAllows(machine, config.LinkAllowRespond), config.LinkPolicyFor(hosts, machine).Allows(config.LinkAllowRespond)
}

func (h *heldConfig) want(machine string, allowed bool) {
	h.t.Helper()
	if live, saved := h.may(machine); live != allowed || saved != allowed {
		h.t.Errorf("%s has respond now: %v, and in config.toml: %v, want %v", machine, live, saved, allowed)
	}
}

// TestASlowConfigFileDoesNotHoldTheAccessList: while config.toml is written
// for a Yes and for a revoke, list-agents answers, a pane can ask and get an
// answer, and the machine gets nothing before the write is done.
func TestASlowConfigFileDoesNotHoldTheAccessList(t *testing.T) {
	h := newHeldConfig(t)
	others := func(pane string) {
		t.Helper()
		result(t, h.person("list-agents", map[string]any{"session": "crew"}))
		if a, verr := h.d.answerAccess(h.open(pane, "write"), "Always for this pane", "", "a test", nil); verr != nil || a == nil || !a.applied {
			t.Errorf("the answer for a pane was not taken: %+v, %v", a, verr)
		}
	}
	yes := h.says(h.asks("laptop"), "Yes")
	h.writes()
	others(h.pane("web", GrantRead))
	h.want("laptop", false)
	h.goOn <- struct{}{}
	if !h.in("the Yes", yes) {
		t.Error("the Yes was not taken")
	}
	h.want("laptop", true)

	gone := make(chan bool, 1)
	go func() {
		_, verr := h.d.removeAccess(AccessMachine + ":" + config.LinkAllowRespond + ":laptop")
		gone <- verr == nil
	}()
	h.writes()
	others(h.pane("api", GrantRead))
	h.goOn <- struct{}{}
	if !h.in("the revoke", gone) {
		t.Error("the revoke failed")
	}
	h.want("laptop", false)
}

// TestTwoAnswersAtTheSameTimeBothCount: two machines get a Yes together, and
// each has its access. Then one request gets a Yes and a No together, and only
// the first counts.
func TestTwoAnswersAtTheSameTimeBothCount(t *testing.T) {
	h := newHeldConfig(t)
	laptop, desk := h.asks("laptop"), h.asks("desk")
	one, two := h.says(laptop, "Yes"), h.says(desk, "Yes")
	h.writes()
	h.goOn <- struct{}{}
	h.writes()
	h.goOn <- struct{}{}
	if !h.in("the first Yes", one) || !h.in("the second Yes", two) {
		t.Error("a Yes was not taken")
	}
	h.want("laptop", true)
	h.want("desk", true)

	h.d.SetLinkPolicies(map[string]config.HostConfig{"laptop": {Allow: []string{"list"}}})
	again := h.asks("laptop")
	yes := h.says(again, "Yes")
	h.writes()
	no := h.says(again, "No")
	h.goOn <- struct{}{}
	if !h.in("the Yes", yes) || h.in("the No", no) {
		t.Error("the No was taken after the Yes")
	}
	h.want("laptop", true)
}

// TestAYesForAnEndedRequestIsTakenBack: the person dismisses the request at
// another client while config.toml is written for the Yes. The machine gets
// nothing, and the file does not keep the word.
func TestAYesForAnEndedRequestIsTakenBack(t *testing.T) {
	h := newHeldConfig(t)
	id := h.asks("laptop")
	yes := h.says(id, "Yes")
	h.writes()
	result(t, h.person("dismiss-attention", map[string]any{"id": h.item(id).ID, "human_nonce": h.nonce}))
	h.goOn <- struct{}{}
	h.writes()
	if live, _ := h.may("laptop"); live {
		t.Error("the machine has the access although the request had ended")
	}
	h.goOn <- struct{}{}
	if h.in("the Yes", yes) {
		t.Error("a Yes was taken for a request that had ended")
	}
	h.want("laptop", false)
}
