package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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
		"another pairing":   {pairedPhone, map[string]any{"device": "phone", "pair": "PAIR2", "allow": []string{"list", "respond"}}},
		"no pairing id":     {strings.Replace(pairedPhone, "pair = \"PAIR1\"\n", "", 1), map[string]any{"device": "phone", "pair": "", "allow": []string{"list", "respond"}}},
		"more in the file":  {pairedPhone, map[string]any{"device": "phone", "pair": "PAIR1", "allow": []string{"list"}}},
		"a key was added":   {pairedPhone + "files_roots = [\"/\"]\n", pairedCall()},
		"an address to run": {pairedPhone + "addr = \"evil.invalid\"\n", pairedCall()},
		"no such table":     {"[hosts.tablet]\nallow = [\"respond\"]\n", pairedCall()},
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
