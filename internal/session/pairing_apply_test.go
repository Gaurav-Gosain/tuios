package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

const pairedPhone = "[hosts.phone]\nallow = [\"list\", \"respond\"]\npair = \"PAIR1\"\n"

func pairedCall() map[string]any {
	return map[string]any{"device": "phone", "pair": "PAIR1", "allow": []string{"list", "respond"}}
}

func pairedPolicy(d *Daemon, device, pair string) config.LinkPolicy {
	return d.linkPolicy(&connState{viaLink: true, linkHuman: true, linkPeerSet: true, linkPeer: device, linkPinned: true, linkPair: pair})
}

func reloadConfig(t *testing.T, d *Daemon, body string) {
	t.Helper()
	if err := os.WriteFile(d.configPath, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.ParseUserConfig([]byte(body))
	if err != nil {
		t.Fatal(err)
	}
	d.onConfigReload(cfg, nil)
}

// TestAPairingAppliesOnlyItsOwnTable: the yes of the person in tuios pair
// gives the new device its table. Everything else in config.toml that gives
// more stays waiting: another machine, the default of all machines, a host to
// dial and the grants of panes.
//
// Negative control: with verbApplyPairing calling applyUserConfig by the
// person, the laptop may answer prompts after the call.
func TestAPairingAppliesOnlyItsOwnTable(t *testing.T) {
	t.Setenv("TUIOS_SSH", "/bin/false")
	d, sp, a1, _, _ := scopeFixture(t)
	setStrict(d, "read")
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	reloadConfig(t, d, "[agents.permissions]\nmode = \"open\"\n\n[hosts.build]\naddr = \"build.invalid\"\n\n"+
		"[hosts.\"*\"]\nallow = [\"list\", \"respond\"]\nfiles_roots = [\"/srv\"]\n\n"+
		"[hosts.laptop]\nallow = [\"list\", \"respond\"]\npair = \"PAIR2\"\n\n"+pairedPhone)
	if pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Fatal("a change of the file alone let the phone answer prompts")
	}

	got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", pairedCall()))
	if !pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Error("the paired phone may not answer prompts after the yes of the person")
	}
	if pol := pairedPolicy(d, "phone", "OLD"); len(pol.Allow) != 0 {
		t.Errorf("a key of another pairing may do %v", pol.Allow)
	}
	if roots := pairedPolicy(d, "phone", "PAIR1").FilesRoots; strings.Contains(strings.Join(roots, " "), "/srv") {
		t.Errorf("the phone got the folders that wait for all machines: %v", roots)
	}
	if pairedPolicy(d, "laptop", "PAIR2").Allows(config.LinkAllowRespond) {
		t.Error("the pairing of the phone applied the table of the laptop")
	}
	if d.linkPolicy(&connState{}).Allows(config.LinkAllowRespond) {
		t.Error("the pairing of the phone applied the default of all machines")
	}
	if _, err := d.federation.Table().Lookup("build"); err == nil {
		t.Error("the pairing of the phone added a host to dial")
	}
	if g, _ := d.manager.grants.effective(a1); g != GrantRead {
		t.Errorf("the pairing of the phone changed the grants of panes to %v", g)
	}
	if got["still_waiting"] != true || !d.configWaiting() {
		t.Errorf("the daemon does not say the other changes wait: %v", got)
	}

	reloadConfig(t, d, "[agents.permissions]\nmode = \"strict\"\ndefault = [\"read\"]\n\n[hosts.\"*\"]\nallow = [\"list\"]\nfiles_roots = []\n\n"+
		"[hosts.laptop]\nallow = [\"list\"]\npair = \"PAIR2\"\n\n"+pairedPhone)
	if !pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Error("the next reload of the file took the rights of the phone away")
	}
	if d.hostsWaiting.Load() {
		t.Error("a host change still waits when the file gives no machine more than it has")
	}
	reloadConfig(t, d, strings.Replace(pairedPhone, ", \"respond\"", "", 1))
	if pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Error("the file took respond away and the phone still has it")
	}
}

// TestAPairingWithNothingElseLeavesNothingWaiting: when the table of the
// device is the only change, nothing waits after the yes.
//
// Negative control: without the hostsWaiting store in verbApplyPairing, the
// change still waits.
func TestAPairingWithNothingElseLeavesNothingWaiting(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	reloadConfig(t, d, pairedPhone)
	if !d.configWaiting() {
		t.Fatal("the table of the phone does not wait before the yes")
	}
	got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", pairedCall()))
	if got["still_waiting"] != false || d.configWaiting() {
		t.Errorf("a change waits after the only one was applied: %v", got)
	}
}

// TestTheFirstPairingApplies: a daemon that started with no config file has
// no link policy at all, and the first pairing applies there, also before the
// daemon saw the file change.
//
// Negative control: with the table taken by maps.Clone, the verb writes to a
// nil map and the connection ends.
func TestTheFirstPairingApplies(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	d.SetLinkPolicies(nil)
	if err := os.WriteFile(d.configPath, []byte(pairedPhone), 0o600); err != nil {
		t.Fatal(err)
	}
	got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", pairedCall()))
	if got["still_waiting"] != false || !pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Errorf("the first pairing did not apply: %v", got)
	}
}

// TestAPairingAppliesOnlyWhatThePersonAccepted: a program can change the
// table between the question and the call. The daemon then applies nothing.
//
// Negative control: with pairedTable reporting true, each case lets the phone
// answer prompts.
func TestAPairingAppliesOnlyWhatThePersonAccepted(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		call map[string]any
	}{
		"another pairing":  {pairedPhone, map[string]any{"device": "phone", "pair": "PAIR2", "allow": []string{"list", "respond"}}},
		"no pairing id":    {strings.Replace(pairedPhone, "pair = \"PAIR1\"\n", "", 1), map[string]any{"device": "phone", "pair": "", "allow": []string{"list", "respond"}}},
		"more in the file": {pairedPhone, map[string]any{"device": "phone", "pair": "PAIR1", "allow": []string{"list"}}},
		"no such table":    {"[hosts.tablet]\nallow = [\"respond\"]\n", pairedCall()},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TUIOS_SSH", "/bin/false")
			d, sp := startTestDaemon(t)
			d.configPath = filepath.Join(t.TempDir(), "config.toml")
			reloadConfig(t, d, tc.body)
			resp := callP(dialVerb(t, sp), t, "apply-pairing", tc.call)
			if resp["error"] == nil {
				t.Errorf("the daemon applied it: %v", resp)
			}
			if pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) || pairedPolicy(d, "phone", "").Allows(config.LinkAllowRespond) {
				t.Error("the phone may answer prompts")
			}
			if !d.configWaiting() {
				t.Error("the change does not wait")
			}
		})
	}
}

// TestOnlyThePersonAppliesAPairing: a pane and a link are refused, also the
// link of a device that acts as the person, and nothing is applied.
//
// Negative control: without the viaLink check in verbApplyPairing, the link
// of the device is let through.
func TestOnlyThePersonAppliesAPairing(t *testing.T) {
	skipWithoutPeerPID(t)
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	reloadConfig(t, d, pairedPhone)
	params, err := json.Marshal(pairedCall())
	if err != nil {
		t.Fatal(err)
	}
	for name, cs := range map[string]*connState{
		"a link":               {viaLink: true},
		"a link of the person": {viaLink: true, linkHuman: true},
	} {
		if _, verr := d.verbApplyPairing(cs, params); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("%s applied a pairing: %v", name, verr)
		}
	}
	sess, _, b := twoWindowSession(t, d, "pairing")
	out := filepath.Join(t.TempDir(), "out")
	runInPane(t, d, sess, b, helperCommand(t, sp, out, "send", `{"id":1,"verb":"apply-pairing","params":`+string(params)+`}`))
	var resp map[string]any
	if raw := waitHelper(t, out); json.Unmarshal([]byte(raw), &resp) != nil {
		t.Fatalf("helper said %q", raw)
	}
	if e, _ := resp["error"].(map[string]any); e == nil || e["code"] != ErrVerbForbidden {
		t.Errorf("a pane applied a pairing: %v", resp)
	}
	if pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Error("the phone may answer prompts with no yes of the person")
	}
}

// TestAPairingAppliesNoAddedKey: a program adds a key to the table between the
// question and the call. The device gets the allow list of the question. The
// added key waits for tuios config apply, and the answer says so.
//
// Negative control: with the table of the file stored as it is, the phone may
// write in every folder.
func TestAPairingAppliesNoAddedKey(t *testing.T) {
	for _, added := range []string{"files_roots = [\"/\"]", "files_min_free = \"0\"", "files_max_entries = 0", "hosted_grace = \"200h\"", "addr = \"evil.invalid\""} {
		t.Run(added, func(t *testing.T) {
			t.Setenv("TUIOS_SSH", "/bin/false")
			d, sp := startTestDaemon(t)
			d.configPath = filepath.Join(t.TempDir(), "config.toml")
			before := config.LinkPolicyFor(d.linkPoliciesInForce(), "phone")
			reloadConfig(t, d, pairedPhone+added+"\n")
			got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", pairedCall()))
			after := pairedPolicy(d, "phone", "PAIR1")
			if !after.Allows(config.LinkAllowRespond) {
				t.Error("the phone did not get the allow list of the question")
			}
			if slices.Contains(after.FilesRoots, "/") || after.FilesMinFree < before.FilesMinFree || after.HostedGrace > before.HostedGrace || after.FilesMaxEntries == 0 {
				t.Errorf("the added key applied: %+v", after)
			}
			if _, err := d.federation.Table().Lookup("phone"); err == nil {
				t.Error("the added address is a host to dial")
			}
			if got["waits"] != true || got["still_waiting"] != true || !d.configWaiting() {
				t.Errorf("the answer does not say the key waits: %v", got)
			}
		})
	}
}

// TestAPairingKeepsEveryLimitInForce: the question shows the allow list only,
// so the yes changes nothing else of the device. The file lost every limit.
// The test goes over all fields of LinkPolicy, so a later key is covered: it
// fails until the key has a value here.
//
// Negative control: with an empty table in place of the one in force in
// withPairing, the limits are gone.
func TestAPairingKeepsEveryLimitInForce(t *testing.T) {
	hold, entries := true, int64(5)
	limits := config.HostConfig{
		Allow: []string{"list"}, Pair: "OLD", HoldMail: &hold, HostedGrace: "7s", FilesRoots: []string{"/srv/shared"},
		FilesReadRoots: []string{"/srv/shared"}, FilesMinFree: "50GiB", FilesMaxEntries: &entries,
	}
	for _, name := range []string{"phone", "Phone", "tablet"} {
		for _, reload := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s reload %v", name, reload), func(t *testing.T) {
				d, sp := startTestDaemon(t)
				d.configPath = filepath.Join(t.TempDir(), "config.toml")
				d.SetLinkPolicies(map[string]config.HostConfig{name: limits})
				before := pairedPolicy(d, name, "OLD")
				if reload {
					reloadConfig(t, d, pairedPhone)
				} else if err := os.WriteFile(d.configPath, []byte(pairedPhone), 0o600); err != nil {
					t.Fatal(err)
				}
				call := pairedCall()
				call["replaces"] = []string{name}
				got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", call))
				after := pairedPolicy(d, "phone", "PAIR1")
				if !after.Allows(config.LinkAllowRespond) || got["waits"] != true || got["still_waiting"] != true {
					t.Errorf("allow %v, answer %v", after.Allow, got)
				}
				was, is, def := reflect.ValueOf(before), reflect.ValueOf(after), reflect.ValueOf(config.DefaultLinkPolicy())
				for i := range was.NumField() {
					field := was.Type().Field(i).Name
					switch field {
					case "Peer", "Allow", "Source", "AllowSource":
						continue
					}
					if reflect.DeepEqual(was.Field(i).Interface(), def.Field(i).Interface()) {
						t.Errorf("%s has no limit in this test. Add one", field)
					}
					if field == "FilesRoots" && len(after.FilesRoots) == 0 && after.FilesRoots != nil {
						continue
					}
					if !reflect.DeepEqual(was.Field(i).Interface(), is.Field(i).Interface()) {
						t.Errorf("%s was %v and is %v after the yes", field, was.Field(i), is.Field(i))
					}
				}
			})
		}
	}
}

// TestAnOldPairingNeverHasTheNewRights: a link of the pairing that is replaced
// has no rights of the new one at any moment of the call.
//
// Negative control: with the policies stored before the pairing ids, or with
// an extra store of the policies alone, a poll sees the new rights.
func TestAnOldPairingNeverHasTheNewRights(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	c := dialVerb(t, sp)
	if err := os.WriteFile(d.configPath, []byte(pairedPhone), 0o600); err != nil {
		t.Fatal(err)
	}
	var stop atomic.Bool
	var seen, round, polls atomic.Int64
	done := make(chan struct{})
	go func() {
		defer close(done)
		for !stop.Load() {
			at := round.Load()
			allowed := pairedPolicy(d, "phone", "OLD").Allows(config.LinkAllowRespond)
			if at%2 == 0 || round.Load() != at {
				continue
			}
			polls.Add(1)
			if allowed {
				seen.Add(1)
			}
		}
	}()
	for range 1000 {
		d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}, Pair: "OLD"}})
		round.Add(1)
		result(t, callP(c, t, "apply-pairing", pairedCall()))
		round.Add(1)
	}
	stop.Store(true)
	<-done
	if n := seen.Load(); n > 0 {
		t.Errorf("a link of the old pairing had the new rights %d times", n)
	}
	if polls.Load() == 0 {
		t.Error("no poll ran during a call")
	}
}

// TestAPairingInAnotherCaseLeavesNothingWaiting: the device was Phone and is
// phone now. Nothing waits after the yes, also after the next reload.
//
// Negative control: with the entry of the old name kept in withPairing, a
// change that nobody can see waits.
func TestAPairingInAnotherCaseLeavesNothingWaiting(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	d.SetLinkPolicies(map[string]config.HostConfig{"Phone": {Allow: []string{"list"}, Pair: "OLD"}})
	reloadConfig(t, d, "")
	reloadConfig(t, d, pairedPhone)
	got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", pairedCall()))
	if got["waits"] != false || got["still_waiting"] != false || d.configWaiting() {
		t.Errorf("something waits: %v", got)
	}
	reloadConfig(t, d, pairedPhone)
	if d.configWaiting() || !pairedPolicy(d, "phone", "PAIR1").Allows(config.LinkAllowRespond) {
		t.Error("the next reload changed the pairing")
	}
}

// TestAPairingUnderANewNameLeavesNothingWaiting: the phone pairs again as
// tablet. Its limits stay, the old name is gone, and nothing waits. The old
// name stays while config.toml still has a table for it.
//
// Negative control: with the entry of the old name kept in withPairing, a
// change of a machine that is gone waits.
func TestAPairingUnderANewNameLeavesNothingWaiting(t *testing.T) {
	const tablet = "[hosts.tablet]\nallow = [\"list\", \"respond\"]\nhold_mail = true\npair = \"NEW\"\n"
	for name, tc := range map[string]struct {
		more  string
		stays bool
	}{
		"the old table is gone": {"", false},
		"the old table stays":   {"\n[hosts.phone]\nallow = [\"list\", \"mail\"]\nhold_mail = true\npair = \"OLD\"\n", true},
	} {
		t.Run(name, func(t *testing.T) {
			d, sp := startTestDaemon(t)
			d.configPath = filepath.Join(t.TempDir(), "config.toml")
			hold := true
			d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}, Pair: "OLD", HoldMail: &hold}})
			reloadConfig(t, d, tablet+tc.more)
			got := result(t, callP(dialVerb(t, sp), t, "apply-pairing", map[string]any{"device": "tablet", "pair": "NEW", "allow": []string{"list", "respond"}, "replaces": []string{"phone"}}))
			if pol := pairedPolicy(d, "tablet", "NEW"); !pol.HoldMail || !pol.Allows(config.LinkAllowRespond) {
				t.Errorf("the tablet has %+v", pol)
			}
			if got["waits"] != false || got["still_waiting"] != tc.stays || d.configWaiting() != tc.stays {
				t.Errorf("want still_waiting %v: %v", tc.stays, got)
			}
			if pol := pairedPolicy(d, "phone", "OLD"); pol.Allows(config.LinkAllowMail) || (!tc.stays && len(pol.Allow) > 0) {
				t.Errorf("a link of the old name may do %v", pol.Allow)
			}
		})
	}
}

// TestACheckOfAPairingGivesNoRight: check says if a part of the table waits
// against the rights in force, and that part stays out. The new key of the
// device works at once with the rights the device has. A device whose name was
// removed has less in force than the default, so its table waits.
//
// Negative controls: with check ignored, the phone may send mail. With the
// table in force left as it was, the new key is refused after the check.
func TestACheckOfAPairingGivesNoRight(t *testing.T) {
	d, sp := startTestDaemon(t)
	d.configPath = filepath.Join(t.TempDir(), "config.toml")
	d.SetLinkPolicies(map[string]config.HostConfig{"phone": {Allow: []string{"list"}, Pair: "OLD"}})
	reloadConfig(t, d, "")
	call := map[string]any{"device": "phone", "pair": "PAIR1", "allow": []string{"list", "mail"}, "check": true}
	if err := os.WriteFile(d.configPath, []byte("[hosts.phone]\nallow = [\"list\", \"mail\"]\npair = \"PAIR1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := dialVerb(t, sp)
	if got := result(t, callP(c, t, "apply-pairing", call)); got["waits"] != true {
		t.Errorf("mail is more than the phone has, and the check says %v", got)
	}
	if pol := d.linkPoliciesInForce()["phone"]; slices.Contains(pol.Allow, "mail") || pol.Pair != "PAIR1" {
		t.Errorf("after the check the phone has %+v", pol)
	}
	call["allow"] = []string{"list"}
	if err := os.WriteFile(d.configPath, []byte("[hosts.phone]\nallow = [\"list\"]\npair = \"PAIR1\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := result(t, callP(c, t, "apply-pairing", call)); got["waits"] != false {
		t.Errorf("the phone gets no more than it has, and the check says %v", got)
	}
	for name, cs := range map[string]*connState{"a link": {viaLink: true}, "a link of the person": {viaLink: true, linkHuman: true}} {
		params, err := json.Marshal(call)
		if err != nil {
			t.Fatal(err)
		}
		if _, verr := d.verbApplyPairing(cs, params); verr == nil || verr.Code != ErrVerbForbidden {
			t.Errorf("%s checked a pairing: %v", name, verr)
		}
	}
}
