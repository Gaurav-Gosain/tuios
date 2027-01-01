package main

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/adrg/xdg"
)

func startDaemonWithSilentHost(t *testing.T) {
	t.Helper()
	t.Cleanup(xdg.Reload)
	t.Setenv("XDG_RUNTIME_DIR", testutil.RuntimeDir(t))
	t.Setenv("XDG_STATE_HOME", t.TempDir())
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	xdg.Reload()

	d := session.NewDaemon(&session.DaemonConfig{
		Version: "test", DisableAutoRestore: true, SharedProcess: true,
		Hosts: []federation.Host{{Name: "gone", Addr: "unused"}},
		HostDial: func(ctx context.Context, _ federation.Host) (federation.Transport, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	})
	if err := d.Start(); err != nil {
		t.Fatalf("daemon Start: %v", err)
	}
	t.Cleanup(d.Stop)
}

// TestAListingOfAllHostsNamesASilentHost covers the three listings with a host
// that never answers: each one ends at the time limit, keeps a line for the
// host and exits with the status that means "no answer yet".
func TestAListingOfAllHostsNamesASilentHost(t *testing.T) {
	startDaemonWithSilentHost(t)
	const wait = 300 * time.Millisecond
	listings := map[string]func(asJSON bool) error{
		"ls":           func(asJSON bool) error { return runListSessionsAllHosts("", wait, asJSON) },
		"list-windows": func(asJSON bool) error { return runListAllWindows("", false, true, false, 0, wait, asJSON) },
		"list-agents": func(asJSON bool) error {
			return runListAgentsAllHosts("", wait, false, "", asJSON, agentFields{})
		},
	}
	for name, list := range listings {
		for _, asJSON := range []bool{false, true} {
			t.Run(name+map[bool]string{true: " --json"}[asJSON], func(t *testing.T) {
				var err error
				start := time.Now()
				out := captureStdout(t, func() { err = list(asJSON) })
				if took := time.Since(start); took > 3*time.Second {
					t.Errorf("the listing took %s with a limit of %s", took, wait)
				}
				if status, ok := errors.AsType[*statusError](err); !ok || status.code != noAnswerStatus {
					t.Errorf("the listing ended with %v, want status %d", err, noAnswerStatus)
				}
				if !asJSON {
					if !strings.Contains(out, "gone: no answer yet\n") {
						t.Errorf("the listing does not name the silent host:\n%s", out)
					}
					return
				}
				if !json.Valid([]byte(out)) || !strings.Contains(strings.ReplaceAll(out, " ", ""), `"no_answer":true`) {
					t.Errorf("the JSON does not mark the silent host:\n%s", out)
				}
			})
		}
	}
}

type oldHostCaller struct{ calls int }

func (c *oldHostCaller) CallWithTimeout(verb string, params any, _ time.Duration) (json.RawMessage, error) {
	c.calls++
	if p, _ := params.(map[string]any); p["wait_ms"] != nil {
		return nil, &session.VerbCallError{
			Code:    session.ErrVerbInvalidParams,
			Message: "verb " + verb + " has no parameter wait_ms",
			Hint:    &session.VerbHint{Param: "wait_ms"},
		}
	}
	return json.RawMessage(`{"hosts":[]}`), nil
}

// TestAnOlderDaemonStillListsTheHosts covers a new client beside a daemon that
// was not restarted yet and does not know the time limit.
func TestAnOlderDaemonStillListsTheHosts(t *testing.T) {
	c := &oldHostCaller{}
	raw, err := callHosts(c, "list-host-sessions", map[string]any{}, time.Second)
	if err != nil || string(raw) != `{"hosts":[]}` || c.calls != 2 {
		t.Errorf("got %s, %v after %d calls", raw, err, c.calls)
	}
}
