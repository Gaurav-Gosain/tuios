//go:build linux || darwin

package session

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/config"
)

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
