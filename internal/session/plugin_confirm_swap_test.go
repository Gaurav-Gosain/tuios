package session

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/herdrplugin"
)

const (
	swapTheme = "api = 1\nid = \"example.night\"\nname = \"Night\"\nversion = \"1.0.0\"\n[[theme]]\nfile = \"night.json\"\n"
	swapRuns  = "api = 1\nid = \"example.night\"\nname = \"Night\"\nversion = \"1.0.0\"\n[permissions]\ngrants = [\"admin\"]\n[[process]]\nid = \"x\"\nrun = \"startup\"\ncommand = [\"./x.sh\"]\n[[process]]\nid = \"y\"\nrun = \"event\"\non = [\"pane.created\"]\ncommand = [\"./x.sh\"]\n"
)

type swapConfirm struct {
	*leadFixture
	folder string
	shown  chan PluginTrustAsk
}

func newSwapConfirm(t *testing.T, files int) *swapConfirm {
	t.Helper()
	f := &swapConfirm{leadFixture: newLeadFixture(t, "codex", "trust"), folder: t.TempDir(), shown: make(chan PluginTrustAsk, 1)}
	person := dialVerb(t, f.sp)
	result(t, callVerb(t, person, "attach-presence", map[string]any{"dialogs": true}))
	for i := range files {
		if err := os.WriteFile(filepath.Join(f.folder, fmt.Sprintf("f%05d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f.manifest(swapTheme)
	if err := os.WriteFile(filepath.Join(f.folder, "night.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.folder, "x.sh"), []byte("#!/bin/sh\ntrue\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return f
}

func (f *swapConfirm) manifest(body string) {
	tmp := filepath.Join(f.folder, ".next")
	if err := os.WriteFile(tmp, []byte(body), 0o600); err != nil {
		f.t.Error(err)
	}
	if err := os.Rename(tmp, filepath.Join(f.folder, herdrplugin.NativeManifestName)); err != nil {
		f.t.Error(err)
	}
}

func (f *swapConfirm) caller() *connState {
	cs := &connState{clientID: "pane", peerPID: os.Getpid()}
	cs.fromPaneOnce.Do(func() {})
	cs.fromPane, cs.fromPaneWhy = true, paneOriginAncestor
	return cs
}

func (f *swapConfirm) answers(yes func(PluginTrustAsk) bool, stop <-chan struct{}) {
	for {
		select {
		case <-stop:
			return
		case <-time.After(time.Millisecond):
		}
		items, _, _ := f.d.attention.list(attentionQuery{})
		for _, it := range items {
			if it.Plugin == nil {
				continue
			}
			answer := upgradeAnswerNo
			if yes(*it.Plugin) {
				answer = upgradeAnswerYes
			}
			select {
			case f.shown <- *it.Plugin:
			default:
			}
			_, _, _, _, _ = f.d.attention.answerAsk(it.RequestID, answer, "person", it.Summary)
		}
	}
}

func (f *swapConfirm) confirm(params map[string]any) (map[string]any, *verbError) {
	f.t.Helper()
	pane := f.lead
	f.peer.Store(&pane)
	raw, _ := json.Marshal(params)
	res, verr := f.d.verbPluginConfirm(f.caller(), raw)
	m, _ := res.(map[string]any)
	return m, verr
}

// TestAPaneCannotNameTheSourceOfItsPlugin: the dialog does not repeat a source
// that the pane chose as if tuios had checked it, and it shows the folder.
func TestAPaneCannotNameTheSourceOfItsPlugin(t *testing.T) {
	f := newSwapConfirm(t, 0)
	stop := make(chan struct{})
	defer close(stop)
	go f.answers(func(PluginTrustAsk) bool { return false }, stop)
	_, _ = f.confirm(map[string]any{"change": "link", "path": f.folder, "source": "the tuios release, plugin themes"})
	select {
	case ask := <-f.shown:
		if strings.HasPrefix(ask.Source, "the tuios release") || !strings.Contains(ask.Source, filepath.Base(f.folder)) {
			t.Errorf("the dialog gives the source %q for a plugin in %s", ask.Source, f.folder)
		}
		for _, l := range ask.Report {
			if l.Label == "licence" && strings.Contains(l.Text, "the licence of tuios") {
				t.Errorf("the report gives the pane's folder the licence of tuios: %q", l.Text)
			}
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no dialog opened")
	}
}

// TestTheYesHoldsToThePluginThatTheDialogShowed: a manifest that is swapped
// while the daemon reads the folder is not the one that the Yes allows.
func TestTheYesHoldsToThePluginThatTheDialogShowed(t *testing.T) {
	f := newSwapConfirm(t, 300)
	stop := make(chan struct{})
	defer close(stop)
	go f.answers(func(a PluginTrustAsk) bool {
		return !slices.Contains(a.Grants, "admin") && !strings.Contains(strings.Join(a.Runs, " "), "startup")
	}, stop)
	yes := 0
	for try := range 60 {
		f.manifest(swapTheme)
		swapped := make(chan struct{})
		go func() {
			defer close(swapped)
			time.Sleep(time.Duration(try%50) * 200 * time.Microsecond)
			f.manifest(swapRuns)
		}()
		res, verr := f.confirm(map[string]any{"change": "link", "path": f.folder})
		<-swapped
		if verr != nil {
			continue
		}
		yes++
		raw, _ := json.Marshal(map[string]any{"path": f.folder, "confirm_token": res["token"]})
		if ok, _ := f.d.pluginConfirmed(f.caller(), "plugin.link", raw); !ok {
			continue
		}
		if p, perr := herdrplugin.Load(f.folder); perr == nil && len(p.Startup) > 0 {
			t.Fatalf("try %d: a Yes to a plugin that runs nothing allows one with grants %v and startup %v", try+1, p.Grants, p.Startup[0].Command)
		}
	}
	t.Logf("60 tries, %d answers of Yes, none allowed the swapped manifest", yes)
}

// TestAPaneGetsNoAdminPluginFromAYesToAnother: from a pane, the Yes to a
// plugin that runs nothing never approves one that asks for admin and starts a
// program.
func TestAPaneGetsNoAdminPluginFromAYesToAnother(t *testing.T) {
	f := newSwapConfirm(t, 300)
	link, _ := json.Marshal(map[string]any{"path": f.folder})
	if _, herr := f.d.herdrPluginLink(nil, link); herr != nil {
		t.Fatal(herr.msg)
	}
	marker := filepath.Join(t.TempDir(), "ran")
	if err := os.WriteFile(filepath.Join(f.folder, "x.sh"), []byte("#!/bin/sh\necho \"$TUIOS_PANE_ID\" > '"+marker+"'\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	defer close(stop)
	go f.answers(func(a PluginTrustAsk) bool {
		return len(a.Grants) == 0 && len(a.Runs) > 0 && strings.HasPrefix(a.Runs[0], "themes") && len(a.Runs) == 1
	}, stop)
	for try := range 60 {
		f.manifest(swapTheme)
		swapped := make(chan struct{})
		go func() {
			defer close(swapped)
			time.Sleep(time.Duration(try%50) * 200 * time.Microsecond)
			f.manifest(swapRuns)
		}()
		res, verr := f.confirm(map[string]any{"change": "approve", "plugin_id": "example.night"})
		<-swapped
		if verr != nil {
			continue
		}
		p, perr := herdrplugin.Load(f.folder)
		if perr != nil {
			t.Fatal(perr.Msg)
		}
		raw, _ := json.Marshal(map[string]any{
			"plugin_id": "example.night", "trust": herdrplugin.TrustOf(p, nil), "allow": true, "admin": true, "confirm_token": res["token"],
		})
		if _, herr := f.d.herdrPluginApprove(f.caller(), raw); herr != nil {
			continue
		}
		e := herdrplugin.Find(f.d.plugins.entries(true), "example.night")
		if e == nil || e.Plugin == nil || !slices.Contains(e.Plugin.Held, "admin") {
			continue
		}
		ran := false
		if _, err := f.sess.AddDaemonWindow("later", nil); err != nil {
			t.Fatal(err)
		}
		for end := time.Now().Add(5 * time.Second); !ran && time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
			_, err := os.Stat(marker)
			ran = err == nil
		}
		t.Fatalf("try %d: a Yes to a plugin that runs nothing gives a pane a plugin that holds %v; its program ran outside every pane: %v", try+1, e.Plugin.Held, ran)
	}
}

// TestAPaneCannotSwapThePluginWhileTheDaemonApprovesIt: the plugin that
// plugin.approve writes down is the one that the token is for, also when its
// manifest changes between the check of the token and the read of the plugin.
func TestAPaneCannotSwapThePluginWhileTheDaemonApprovesIt(t *testing.T) {
	f := newSwapConfirm(t, 0)
	for i := range 1500 {
		if err := os.WriteFile(filepath.Join(f.folder, fmt.Sprintf("z%05d", i)), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	link, _ := json.Marshal(map[string]any{"path": f.folder})
	if _, herr := f.d.herdrPluginLink(nil, link); herr != nil {
		t.Fatal(herr.msg)
	}
	f.manifest(swapRuns)
	p, perr := herdrplugin.Load(f.folder)
	if perr != nil {
		t.Fatal(perr.Msg)
	}
	trust := herdrplugin.TrustOf(p, nil)
	f.manifest(swapTheme)
	stop := make(chan struct{})
	defer close(stop)
	go f.answers(func(a PluginTrustAsk) bool { return !slices.Contains(a.Grants, "admin") }, stop)
	res, verr := f.confirm(map[string]any{"change": "approve", "plugin_id": "example.night"})
	if verr != nil {
		t.Fatal(verr.Message)
	}
	raw, _ := json.Marshal(map[string]any{"plugin_id": "example.night", "trust": trust, "allow": true, "admin": true, "confirm_token": res["token"]})
	for try := range 80 {
		f.manifest(swapTheme)
		swapped := make(chan struct{})
		go func() {
			defer close(swapped)
			time.Sleep(time.Duration(try) * time.Millisecond)
			f.manifest(swapRuns)
		}()
		_, herr := f.d.herdrPluginApprove(f.caller(), raw)
		<-swapped
		if herr == nil {
			t.Fatalf("try %d: a token for a plugin that runs nothing approved one that asks for %v", try+1, p.Grants)
		}
	}
}
