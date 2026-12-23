package tuie2e

import (
	"slices"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestSwitchSessionFromAHostAsks is #3204: a client of this machine shows the
// session far on alpha, and a program on alpha runs tuios switch-session
// beta:main. The client asks. It stays on alpha after a cancel, after a target
// that is gone and after keys that alpha sends, and it goes to the named pane
// on beta after a yes. From beta, local:home goes back to this machine.
//
// How it could pass wrongly, written down first:
//   - The client could move and come back. Each no is read from the daemons:
//     alpha says that far has a client, and beta has none.
//   - beta:main could be found through alpha's own hosts. alpha's config has
//     no beta, so only this machine can resolve the name.
//   - The yes could land on the pane that has the focus already. The focus on
//     beta is read before, and it is another pane.
//
// Negative control: with the ProcessingRemoteKeys check cut from JumpAskKey,
// the test fails at "keys from alpha answered the question". On the release
// before, the first command fails with "refused: switch_session came from
// host alpha".
func TestSwitchSessionFromAHostAsks(t *testing.T) {
	f := startGlobalFleetWith(t, map[string]string{"here": "someone@herebox"})
	far := func(base string, args ...string) string {
		t.Helper()
		out, err := tuiosCLIEnv(t, base, f.env, args...)
		if err != nil {
			t.Fatalf("ASSERTION: tuios %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return out
	}
	far(f.beta, "new", "main", "--detach")
	far(f.alpha, "new", "spare", "--detach")
	far(f.beta, "new-window", "build log", "-s", "main", "--no-focus")
	logs := windowIDByName(t, f.beta, "main", "build log")
	if focusedIn(t, f.beta, "main") == logs {
		t.Fatal("the build log pane has the focus before the test starts")
	}
	term := startIn(t, f.here, startOpts{args: []string{"attach", "--host", "alpha", "far"}, cols: 120, rows: 34, env: f.env})
	waitWindowCount(t, term, 1, "far on alpha")
	dir := artifactDir(t)

	stayed := func(what string) {
		t.Helper()
		waitGone(t, term, "the question", "Go to main on beta?")
		if !slices.Contains(attachedSessions(f.alpha), "far") || slices.Contains(attachedSessions(f.beta), "main") {
			t.Fatalf("ASSERTION: %s moved the client: alpha %v, beta %v\n%s", what, attachedSessions(f.alpha), attachedSessions(f.beta), term.Snapshot())
		}
	}
	askFrom := func(base, on string, args ...string) {
		t.Helper()
		args = append([]string{"switch-session", "-s", on}, args...)
		waitUntil(t, "the client took no question", uiTimeout, func() (bool, string) {
			out, err := tuiosCLIEnv(t, base, f.env, args...)
			if err != nil && !strings.Contains(out, "a moment ago") {
				t.Fatalf("ASSERTION: tuios %s: %v\n%s", strings.Join(args, " "), err, out)
			}
			return strings.Contains(out, "Answer on its screen"), out
		})
	}
	ask := func(args ...string) {
		t.Helper()
		askFrom(f.alpha, "far", args...)
	}
	read := func() {
		t.Helper()
		pause(t, "the question takes no key in the moment after it opens", answerSettle)
	}

	ask("beta:main")
	waitScreen(t, term, "the client asked nothing", "Go to main on beta?", "A program on alpha asks", "Stay here")
	read()
	saveArtifact(t, term, dir, "ask")
	if out, err := tuiosCLIEnv(t, f.alpha, f.env, "switch-session", "-s", "far", "beta:far"); err == nil {
		t.Errorf("a second question opened over the first one:\n%s", out)
	}
	_, _ = tuiosCLIEnv(t, f.alpha, f.env, "send-keys", "-s", "far", "Down Enter")
	if !strings.Contains(term.Snapshot(), "Go to main on beta?") {
		t.Fatalf("ASSERTION: keys from alpha answered the question\n%s", term.Snapshot())
	}
	sendKeys(t, term, tuitest.Enter)
	stayed("enter on the first row")

	ask("beta:main")
	waitScreen(t, term, "the client asked nothing", "Go to main on beta?")
	read()
	sendKeys(t, term, tuitest.Down, tuitest.Esc)
	stayed("esc")

	ask("spare")
	waitScreen(t, term, "a bare name did not name the machine of the program", "Go to spare on alpha?")
	read()
	saveArtifact(t, term, dir, "ask-bare-name")
	sendKeys(t, term, tuitest.Esc)
	waitGone(t, term, "the question", "Go to spare on alpha?")
	stayed("esc on a bare name")

	for _, c := range []struct {
		args []string
		note string
	}{
		{[]string{"beta:gone"}, "There is no session gone on beta."},
		{[]string{"-w", "nope", "beta:main"}, "There is no pane nope in session main on beta."},
		{[]string{"gamma:main"}, "This machine has no host named gamma."},
	} {
		ask(c.args...)
		waitScreen(t, term, "a stale target got no note", c.note)
		stayed("a stale target")
	}

	waitUntil(t, "the popup's question never opened", uiTimeout, func() (bool, string) {
		out, err := tuiosCLIEnv(t, f.alpha, f.env, "popup", "-s", "far", "--", tuiosBin, "switch-session", "-w", "build log", "beta:main")
		if err != nil {
			t.Fatalf("popup on alpha: %v\n%s", err, out)
		}
		_ = term.WaitStable(uiTimeout)
		return strings.Contains(term.Snapshot(), "Go to main on beta?"), term.Snapshot()
	})
	waitScreen(t, term, "the question does not name the pane", "pane build log")
	read()
	saveArtifact(t, term, dir, "ask-pane")
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	waitUntil(t, "a yes did not go to main on beta", uiTimeout, func() (bool, string) {
		return slices.Contains(attachedSessions(f.beta), "main") && !slices.Contains(attachedSessions(f.alpha), "far"), term.Snapshot()
	})
	waitUntil(t, "a yes did not go to the build log pane", uiTimeout, func() (bool, string) {
		got := focusedIn(t, f.beta, "main")
		return got == logs, got
	})
	alive(t, term, "after the jump to beta")

	askFrom(f.beta, "main", "local:home")
	waitScreen(t, term, "local did not name this machine", "Go to home on this machine?")
	read()
	sendKeys(t, term, tuitest.Down, tuitest.Enter)
	waitUntil(t, "a yes did not come back to this machine", uiTimeout, func() (bool, string) {
		return slices.Contains(attachedSessions(f.here), "home") && !slices.Contains(attachedSessions(f.beta), "main"), term.Snapshot()
	})
	alive(t, term, "after the way back")
}

// TestSwitchSessionGoesToAPane switches a client of this machine to one pane
// of another session with -w. A pane that does not exist changes nothing.
//
// Negative control: with the focus call cut from remoteSwitchSessionMsg, the
// test fails at "did not go to the tests pane".
func TestSwitchSessionGoesToAPane(t *testing.T) {
	base, term := homeAndAPI(t)
	if out, err := tuiosCLI(t, base, "switch-session", "-s", "home", "-w", "nope", "api"); err == nil {
		t.Fatalf("ASSERTION: a pane that does not exist was taken:\n%s", out)
	}
	if got := attachedSessions(base); !slices.Contains(got, "home") {
		t.Fatalf("ASSERTION: a refused switch moved the client: %v", got)
	}
	want := windowIDByName(t, base, "api", "tests")
	if focusedIn(t, base, "api") == want {
		t.Fatal("tests has the focus before the switch")
	}
	if out, err := tuiosCLI(t, base, "switch-session", "-s", "home", "-w", "tests", "api"); err != nil {
		t.Fatalf("ASSERTION: switch-session -w tests api: %v\n%s", err, out)
	}
	waitUntil(t, "switch-session -w did not go to the tests pane", uiTimeout, func() (bool, string) {
		got := focusedIn(t, base, "api")
		return got == want && slices.Contains(attachedSessions(base), "api"), got
	})
	if out, err := tuiosCLI(t, base, "switch-session", "-s", "api", "-w", "tests", "api"); err != nil || strings.Contains(out, "already") {
		t.Errorf("switch-session -w to the session the client shows: %v\n%s", err, out)
	}
	alive(t, term, "after switch-session -w")
}

func homeAndAPI(t *testing.T) (string, *tuitest.Terminal) {
	t.Helper()
	base := t.TempDir()
	killDaemon(t, base)
	for _, args := range [][]string{
		{"new", "home", "--detach"}, {"new", "api", "--detach"},
		{"new-window", "tests", "-s", "api", "--no-focus"},
	} {
		if out, err := tuiosCLI(t, base, args...); err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
	}
	term := attachIn(t, base, "home", startOpts{cols: 110, rows: 30})
	waitWindowCount(t, term, 1, "home")
	return base, term
}
