//go:build unix

package main

import (
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
)

func serveOldDaemon(t *testing.T, version string, verbs ...string) {
	t.Helper()
	serveDaemonVersion(t, version, 0, verbs...)
}

func serveDaemonVersion(t *testing.T, version string, handoff int, verbs ...string) {
	t.Helper()
	serveDaemonForTargets(t, version, handoff, nil, verbs...)
}

func serveDaemonForTargets(t *testing.T, version string, handoff int, check func(string, string, string), verbs ...string) {
	t.Helper()
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Setenv("TUIOS_SERVER", "")
	sock, err := session.GetSocketPath()
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	has := map[string]bool{"hello": true, "list-verbs": true}
	for _, v := range verbs {
		has[v] = true
	}
	answer := func(verb, asked string) (map[string]any, string) {
		switch {
		case !has[verb]:
			return nil, "unknown verb " + verb
		case verb == "hello":
			hello := map[string]any{"type": "hello", "protocol": 1, "min_protocol": 1, "daemon_version": version, "pid": 4242, "instance": "old"}
			if handoff > 0 {
				hello["handoff"] = handoff
			}
			return hello, ""
		case verb == "list-verbs" && !has[asked]:
			return nil, "unknown verb " + asked
		}
		return map[string]any{"type": "verb_list"}, ""
	}
	go func() {
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go func() {
				defer func() { _ = conn.Close() }()
				in, out := json.NewDecoder(conn), json.NewEncoder(conn)
				for {
					var req struct {
						ID     json.RawMessage `json:"id"`
						Verb   string          `json:"verb"`
						Params struct {
							Verb    string `json:"verb"`
							Session string `json:"session"`
							Window  string `json:"window"`
						} `json:"params"`
					}
					if in.Decode(&req) != nil {
						return
					}
					if check != nil {
						check(req.Verb, req.Params.Session, req.Params.Window)
					}
					resp := map[string]any{"id": req.ID}
					if res, refused := answer(req.Verb, req.Params.Verb); refused != "" {
						resp["error"] = map[string]any{"code": session.ErrVerbUnknownVerb, "message": refused}
					} else {
						resp["result"] = res
					}
					if out.Encode(resp) != nil {
						return
					}
				}
			}()
		}
	}()
}

func tuiosReading(t *testing.T, handoff string) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "tuios")
	script := "#!/bin/sh\n[ \"$1 $2\" = 'daemon handoff-accepts' ] || exit 1\n" +
		`echo '{"handoff":` + handoff + `,"backend":"pure","version":"v0.14.0"}'` + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestUpgradeCheckOfADaemonThatReportsNoHandoff(t *testing.T) {
	rows := []struct {
		name    string
		daemon  string
		verbs   []string
		handoff string
		live    bool
		reason  string
	}{
		{"a release with live upgrades", "0.13.3", []string{"daemon-upgrade"}, "[2,4]", true, ""},
		{"a binary that no longer reads its state", "0.13.3", []string{"daemon-upgrade"}, "[4,5]", false, "it reads handoff v4 to v5, and this daemon writes v3"},
		{"a binary too old for its state", "0.13.3", []string{"daemon-upgrade"}, "[2,2]", false, "it reads handoff v2 to v2, and this daemon writes v3"},
		{"a release without live upgrades", "0.12.1", nil, "[2,4]", false, "the daemon predates live upgrades"},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			serveOldDaemon(t, r.daemon, r.verbs...)
			bin := tuiosReading(t, r.handoff)
			c, err := checkDaemonUpgrade(bin)
			if err != nil {
				t.Fatalf("checkDaemonUpgrade: %v", err)
			}
			if c.Live != r.live || c.Checked || c.From != r.daemon {
				t.Errorf("live=%v checked=%v from=%q, want live=%v checked=false from=%q (reason %q)", c.Live, c.Checked, c.From, r.live, r.daemon, c.Reason)
			}
			if c.To != "v0.14.0" {
				t.Errorf("to = %q, want the version the binary reports", c.To)
			}
			if !strings.HasSuffix(c.Reason, r.reason) || r.reason == "" && c.Reason != "" {
				t.Errorf("reason = %q, want it to end with %q", c.Reason, r.reason)
			}
		})
	}
}

func TestUpgradeAndItsCheckRefuseTheSameOldDaemon(t *testing.T) {
	serveOldDaemon(t, "0.12.1")
	bin := tuiosReading(t, "[2,4]")
	c, err := checkDaemonUpgrade(bin)
	if err != nil {
		t.Fatalf("checkDaemonUpgrade: %v", err)
	}
	_, err = upgradeLive(func(string, ...any) {}, bin)
	refused, ok := errors.AsType[*notLiveError](err)
	if !ok {
		t.Fatalf("upgradeLive: %v, want a refusal", err)
	}
	if c.Live || !strings.Contains(c.Reason, "predates live upgrades") || !strings.Contains(refused.reason, "predates live upgrades") {
		t.Fatalf("check: live=%v %q; upgrade: %q", c.Live, c.Reason, refused.reason)
	}
}

func TestRollbackExplainsIncompatibleVersion(t *testing.T) {
	serveDaemonVersion(t, "0.14.0", 5, "daemon-upgrade")
	bin := tuiosReading(t, "[2,3]")
	_, err := upgradeLive(func(string, ...any) {}, bin)
	if err == nil || !strings.Contains(err.Error(), "cannot read the state") || strings.Contains(err.Error(), "before live upgrades") {
		t.Fatalf("wrong rollback advice: %v", err)
	}
}

func TestUpgradeCheckWarnsAboutOldScrollbackLimit(t *testing.T) {
	serveOldDaemon(t, "0.13.3", "daemon-upgrade")
	bin := tuiosReading(t, "[2,5]")
	var out strings.Builder
	if err := runDaemonUpgradeCheck(&out, bin, false); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "1,000 scrollback rows per pane") {
		t.Fatalf("missing scrollback warning: %s", out.String())
	}
}

func TestPaneCommandsUseTheLiveSession(t *testing.T) {
	t.Setenv("TUIOS_SOCKET", "")
	t.Setenv("TUIOS_SESSION", "old")
	targets := make(chan [2]string, 3)
	serveDaemonForTargets(t, "0.14.0", 0, func(verb, session, window string) {
		if verb == "time-marks" || verb == "clear-history" {
			targets <- [2]string{session, window}
		}
	}, "time-marks", "clear-history")
	if err := runClearHistory("", "build", false, false); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-targets:
		if got != [2]string{"", "build"} {
			t.Errorf("The clear-history target is %q.", got)
		}
	default:
		t.Fatal("The daemon received no request to clear the history.")
	}
	for _, tc := range []struct{ session, window, want string }{
		{"", "build", ""},
		{"old", "build", "old"},
		{"", "local:work:build", "work"},
	} {
		if err := runTimeMarks(tc.session, tc.window, false); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-targets:
			if got != [2]string{tc.want, "build"} {
				t.Errorf("For %+v the command sent %q.", tc, got)
			}
		default:
			t.Fatal("The daemon received no request for time marks.")
		}
	}
}

func TestUpgradeMissingBinaryKeepsPrograms(t *testing.T) {
	serveDaemonVersion(t, "v0.14.0", 5)
	bin := filepath.Join(t.TempDir(), "missing")
	_, err := upgradeLive(func(string, ...any) {}, bin)
	if err == nil || !strings.Contains(err.Error(), bin) || !strings.Contains(err.Error(), "still running") || strings.Contains(err.Error(), "\n") {
		t.Fatalf("want one line naming the missing file and the outcome, got %v", err)
	}
}
