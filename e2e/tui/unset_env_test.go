package tuie2e

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// TestUnsetEnvKeepsAKeyFromEveryProgram starts a daemon whose environment has
// a paid key, and puts the name of the key in [daemon] unset_env. After tuios
// config apply, a new pane, an agent of start-agent, a command of tuios exec
// and a hook must start without the key. After a live upgrade they must still
// start without it, and the daemon process must not have it.
//
// How this could pass wrongly: the key could be missing for another reason.
// Each program must get the key before the name is in the file, and must get a
// second variable, whose name is not in the file, all the time. A pane could
// get the key from the person's request: the test sets the key for every
// tuios command it runs, and only --env may carry it.
//
// Negative control: without the call of unsetEnv in applyUserConfig, the
// programs get the key after config apply.
func TestUnsetEnvKeepsAKeyFromEveryProgram(t *testing.T) {
	requireReal(t, "reads the environment of real processes")
	t.Setenv("E2E_PAID_KEY", "paid-secret")
	t.Setenv("E2E_OTHER", "stays")
	base := t.TempDir()
	const sess = "e2e-unset"
	dir := t.TempDir()
	hookOut := filepath.Join(dir, "hook")
	hooks := "[hooks]\nafter-new-window = \"env > " + hookOut + ".tmp && mv " + hookOut + ".tmp " + hookOut + "\"\n"
	writeConfig(t, base, hooks)
	startHandoffDaemon(t, base)
	newCommandWindow(t, base, sess, "anchor", false, "sleep", "600")

	read := func(path string) string {
		t.Helper()
		var data []byte
		waitUntil(t, "the environment in "+filepath.Base(path), 20*time.Second, func() (bool, string) {
			var err error
			data, err = os.ReadFile(path)
			return err == nil && len(data) > 0, "no file"
		})
		return string(data)
	}
	check := func(when string, wantKey bool) {
		t.Helper()
		_ = os.Remove(hookOut)
		dump := func(name string) (path, script string) {
			path = filepath.Join(dir, strings.ReplaceAll(when, " ", "-")+"-"+name)
			script = path + ".sh"
			body := "#!/bin/sh\nenv > " + path + ".tmp\nmv " + path + ".tmp " + path + "\nexec sleep 600\n"
			if err := os.WriteFile(script, []byte(body), 0o755); err != nil { //nolint:gosec // a pane runs it
				t.Fatal(err)
			}
			return path, script
		}
		pane, script := dump("pane")
		newCommandWindow(t, base, sess, "pane", false, script)
		got := map[string]string{"a pane": read(pane), "a hook": read(hookOut)}
		agent, script := dump("agent")
		mustCLI(t, base, "start-agent", script, "-s", sess, "--no-wait")
		got["an agent"] = read(agent)
		stdout, _ := mustCall(t, base, "exec", map[string]any{"line": "env"})["stdout"].(string)
		ran, _ := base64.StdEncoding.DecodeString(stdout)
		got["a command of exec"] = string(ran)
		for what, env := range got {
			if !strings.Contains(env, "E2E_OTHER=stays") {
				t.Errorf("ASSERTION: %s: %s lost a variable that is not in the list", when, what)
			}
			if has := strings.Contains(env, "paid-secret"); has != wantKey {
				t.Errorf("ASSERTION: %s: %s has the key: %v, want %v", when, what, has, wantKey)
			}
		}
	}

	check("before", true)
	writeConfig(t, base, "[daemon]\nunset_env = [\"E2E_PAID_KEY\"]\n"+hooks)
	mustCLI(t, base, "config", "apply")
	check("after config apply", false)

	asked := filepath.Join(dir, "asked")
	mustCLI(t, base, "start-agent", "sh -c 'env > "+asked+"; exec sleep 600'", "-s", sess, "--no-wait", "--env", "E2E_PAID_KEY")
	if !strings.Contains(read(asked), "paid-secret") {
		t.Error("ASSERTION: --env E2E_PAID_KEY does not give the agent the key")
	}

	if _, out, err := daemonUpgrade(t, base, copyTuios(t)); err != nil {
		t.Fatalf("tuios daemon upgrade: %v\n%s", err, out)
	}
	check("after the upgrade", false)
	if runtime.GOOS == "linux" {
		env, err := os.ReadFile("/proc/" + strconv.Itoa(helloImage(t, base).PID) + "/environ")
		if err != nil || strings.Contains(string(env), "paid-secret") || !strings.Contains(string(env), "E2E_OTHER=stays") {
			t.Errorf("ASSERTION: the daemon after the upgrade still has the key, or lost the other variable (%v)", err)
		}
	}
}
