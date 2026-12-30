package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuitest"
)

// TestRigLetsATapeActForThePerson is issue #2253. The docs rig plays tapes
// against a throwaway daemon, and a tape's keys do not act for the person,
// so the rig could not drive a TML form, the Inbox thread or the dock key.
//
// A rig is a daemon and a client that both run with TUIOS_RIG=1, with a
// socket, a config and a state folder that are not the person's (the suite
// gives every test its own). There, a tape's Press of Down and Enter picks a
// row of a TML surface in a pane, and the daemon's copy of the surface's
// state (tml get) holds the pick. The same tape with no TUIOS_RIG is refused
// with the notice, and the daemon's state keeps "none": that is the guard as
// it was. So is a tape in a client with no TUIOS_RIG attached to a rig. The client draws the pick either way, so the screen alone does not
// tell the two apart.
//
// What it must not open, and where that is tested: send-keys still never
// acts for the person, in a rig too (below), and a daemon whose socket or
// folders are the person's is not a rig (TestRigRefusal in internal/session).
//
// Negative control: see NEGATIVE_CONTROLS.md, "The docs rig".
func TestRigLetsATapeActForThePerson(t *testing.T) {
	const refused = "A key that send-keys or a tape typed does not act"
	for _, c := range []struct {
		name, rig, picked string
		clientRig         *string
	}{
		{"rig", "1", "TestAttachReplay", nil},
		{"no rig", "", "none", nil},
		{"rig daemon, plain client", "1", "none", new(string)},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			t.Setenv("TUIOS_RIG", c.rig)
			const sess = "e2e-rig"
			mustCLI(t, base, "new", sess, "--detach")
			clientRig := c.rig
			if c.clientRig != nil {
				clientRig = *c.clientRig
			}
			term := startIn(t, base, startOpts{cols: 120, rows: 36, args: []string{"attach", sess}, env: []string{"TUIOS_RIG=" + clientRig}})
			waitWindowCount(t, term, 1, "the first pane")
			doc := writeTMLDoc(t, base, "run.tml", tmlRunDoc)
			var opened struct {
				Surface string `json:"surface"`
			}
			if out := mustCLI(t, base, "tml", "show", doc, "--pane", "--json", "-s", sess); json.Unmarshal([]byte(out), &opened) != nil || opened.Surface == "" {
				t.Fatalf("tuios tml show --pane printed %q", out)
			}
			if err := term.WaitFor(func(s tuitest.Screen) bool {
				return screenHas(s, "Summary", "Picked: none")
			}, uiTimeout); err != nil {
				t.Fatalf("the pane never drew the surface: %v\n%s", err, term.Snapshot())
			}
			picked := func() string {
				var got struct {
					State struct {
						Picked string `json:"picked"`
					} `json:"state"`
				}
				_ = json.Unmarshal([]byte(mustCLI(t, base, "tml", "get", opened.Surface)), &got)
				return got.State.Picked
			}
			waitPicked := func(want, what string) {
				t.Helper()
				deadline := time.Now().Add(uiTimeout)
				for picked() != want {
					if time.Now().After(deadline) {
						t.Fatalf("ASSERTION: %s: the surface's state holds %q, want %q\n%s", what, picked(), want, term.Snapshot())
					}
					pause(t, "poll again until the state it waits for shows", 50*time.Millisecond)
				}
			}
			tape := filepath.Join(base, "pick.tape")
			if err := os.WriteFile(tape, []byte("Press Down Enter\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			mustCLI(t, base, "tape", "exec", "-s", sess, tape)
			if clientRig == "" {
				if err := term.WaitForText(refused, uiTimeout); err != nil {
					t.Fatalf("ASSERTION: the tape was not refused: %v\n%s", err, term.Snapshot())
				}
				waitPicked("none", "a tape outside a rig")
				saveArtifact(t, term, artifactDir(t), "rig-off")
				return
			}
			waitPicked(c.picked, "a tape in a rig")
			if strings.Contains(term.Screen().Text(), refused) {
				t.Fatalf("ASSERTION: a tape was refused in a rig\n%s", term.Snapshot())
			}
			saveArtifact(t, term, artifactDir(t), "rig-on")
			mustCLI(t, base, "send-keys", "-s", sess, "Up,Enter")
			if err := term.WaitForText(refused, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: send-keys was not refused in a rig: %v\n%s", err, term.Snapshot())
			}
			waitPicked(c.picked, "send-keys in a rig")
		})
	}
}

// TestRigTapeOpensTheAgentThread is the first item of issue #2253. The docs
// rig's agents-view screenshot needs the thread of an agent, and a tape that
// opens the agents view outside a rig gets no conversation: the read of the
// transcript must be signed as the person, and a tape's key is not theirs.
// In a rig, the rig's own client counts as the person for the thread too,
// with the limits TestRigLetsATapeActForThePerson checks.
//
// One pane is joined to a Claude Code transcript with the real SessionStart
// hook. A tape presses ctrl+b i. In a rig the thread shows the agent's
// answer. Outside a rig, and in a rig whose client has no TUIOS_RIG, it does
// not, and the thread says why.
//
// "rig with its own home" is how the docs site takes the agents view: HOME
// is a throwaway folder and the XDG folders are its defaults
// (~/.config, ~/.local/state). The daemon compares them with the account's
// home, not with HOME, so that rig is a rig too. It compared them with HOME
// before, refused to be a rig, and the thread said the client was not the
// person.
//
// Negative control: see NEGATIVE_CONTROLS.md, "The docs rig".
func TestRigTapeOpensTheAgentThread(t *testing.T) {
	const answer = "The rig agent wrote this answer"
	for _, c := range []struct {
		name, rig, clientRig string
		shows                bool
		ownHome              bool
	}{
		{"rig", "1", "1", true, false},
		{"rig with its own home", "1", "1", true, true},
		{"no rig", "", "", false, false},
		{"rig daemon, plain client", "1", "", false, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			base := t.TempDir()
			killDaemon(t, base)
			t.Setenv("TUIOS_RIG", c.rig)
			const sess = "e2e-rig-thread"
			var homeEnv []string
			if c.ownHome {
				home := xdgDir(base, "HOME")
				homeEnv = []string{"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"), "XDG_STATE_HOME=" + filepath.Join(home, ".local", "state")}
				start := exec.Command(tuiosBin, "new", sess, "--detach")
				start.Dir = workDirIn(t, base)
				start.Env = append(os.Environ(), "SHELL=/bin/sh")
				for _, key := range xdgKeys {
					start.Env = append(start.Env, key+"="+xdgDir(base, key))
				}
				start.Env = append(start.Env, homeEnv...)
				if out, err := start.CombinedOutput(); err != nil {
					t.Fatalf("tuios new: %v\n%s", err, out)
				}
			} else {
				mustCLI(t, base, "new", sess, "--detach")
			}
			var wins struct {
				Windows []struct {
					ID string `json:"window_id"`
				} `json:"windows"`
			}
			if out := mustCLI(t, base, "list-windows", "-s", sess, "--json"); json.Unmarshal([]byte(out), &wins) != nil || len(wins.Windows) != 1 {
				t.Fatalf("tuios list-windows printed %q", out)
			}
			path := filepath.Join(atProjects(base), "demo", "rig.jsonl")
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(atRecord("first", answer)+"\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			hook := exec.Command(tuiosBin, "agent-hook", "claude-code", "--session", sess, "--window", wins.Windows[0].ID)
			hook.Dir = workDirIn(t, base)
			hook.Env = append(os.Environ(), "SHELL=/bin/sh")
			for _, key := range xdgKeys {
				hook.Env = append(hook.Env, key+"="+xdgDir(base, key))
			}
			hook.Stdin = strings.NewReader(string(hookPayload(path, "rig")))
			if out, err := hook.CombinedOutput(); err != nil {
				t.Fatalf("agent-hook SessionStart: %v\n%s", err, out)
			}
			term := startIn(t, base, startOpts{cols: 160, rows: 50, shippedLooks: true, args: []string{"attach", sess}, env: append([]string{"TUIOS_RIG=" + c.clientRig}, homeEnv...)})
			waitWindowCount(t, term, 1, "the first pane")
			tape := filepath.Join(base, "thread.tape")
			if err := os.WriteFile(tape, []byte("Press ctrl+b\nPress i\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			mustCLI(t, base, "tape", "exec", "-s", sess, tape)
			if c.shows {
				if err := term.WaitForText(answer, uiTimeout); err != nil {
					t.Fatalf("ASSERTION: the thread in a rig did not show the conversation: %v\n%s", err, term.Snapshot())
				}
				saveArtifact(t, term, artifactDir(t), "rig-thread-on")
				return
			}
			const why = "did not accept this client as the person"
			if err := term.WaitForText(why, uiTimeout); err != nil {
				t.Fatalf("ASSERTION: the thread outside a rig did not say why it is empty: %v\n%s", err, term.Snapshot())
			}
			if strings.Contains(term.Screen().Text(), answer) {
				t.Fatalf("ASSERTION: a tape outside a rig read the conversation\n%s", term.Snapshot())
			}
			const later = "The rig agent wrote this later"
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(atRecord("second", later) + "\n")
			if cerr := f.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				t.Fatal(err)
			}
			stayTrue(t, "the thread a tape opened reads nothing when the agent writes more", 2*time.Second, func() (bool, string) {
				s := term.Screen().Text()
				return !strings.Contains(s, answer) && !strings.Contains(s, later), s
			})
			saveArtifact(t, term, artifactDir(t), "rig-thread-off")
		})
	}
}

// TestRigTapeUsesAFormOnTheArtifactsTab is the second item of issue #2253.
// The docs rig's agents-artifacts screenshot needs a choice made in an
// agent's TML form while the agents view draws it. TestCockpitArtifacts does
// this with a keyboard; here every key comes from a tape.
//
// A tape opens the agents view with ctrl+b i, and the form moves into the
// Artifacts tab with the focus on its first button, Staging. A second tape
// presses Tab and Enter, which is Prod: Enter alone would choose Staging. In
// a rig the daemon's state of the form holds "prod". Outside a rig, and in a
// rig whose client has no TUIOS_RIG, the tape is refused with the notice and
// the state keeps "none".
//
// Negative control: see NEGATIVE_CONTROLS.md, "The docs rig".
func TestRigTapeUsesAFormOnTheArtifactsTab(t *testing.T) {
	for _, c := range rigCases {
		t.Run(c.name, func(t *testing.T) {
			f := openRigForm(t, c.rig, c.clientRig)
			f.play(t, "view.tape", "Press ctrl+b\nPress i\n")
			waitText(t, f.term, "the form on the Artifacts tab", "You are in this surface.", "Ship v0.11.0? Target: none")
			f.play(t, "choose.tape", "Press Tab Enter\n")
			if !c.acts {
				waitText(t, f.term, "the notice that refuses the tape", rigSurfaceRefusal)
				stayTrue(t, "a tape outside a rig chooses nothing in the form", time.Second, func() (bool, string) {
					got := f.target(t)
					return got == "none", "the form's target is " + got
				})
				saveArtifact(t, f.term, artifactDir(t), "rig-artifacts-off")
				return
			}
			waitUntil(t, "a tape in a rig chooses Prod in the form", uiTimeout, func() (bool, string) {
				got := f.target(t)
				return got == "prod", "the form's target is " + got + "\n" + f.term.Snapshot()
			})
			waitText(t, f.term, "the choice on the Artifacts tab", "You are in this surface.", "Target: prod")
			if strings.Contains(f.term.Screen().Text(), rigSurfaceRefusal) {
				t.Fatalf("ASSERTION: a tape was refused in a rig\n%s", f.term.Snapshot())
			}
			saveArtifact(t, f.term, artifactDir(t), "rig-artifacts-on")
		})
	}
}

// TestRigTapeDocksASurface is the third item of issue #2253. The docs rig's
// tml-dock screenshot needs ctrl+b t f, which docks a floating TML surface as
// a pane.
//
// A tape presses the three keys on an agent's floating form. In a rig the
// daemon's record of the window is no longer a popup, and the client says the
// surface is docked. Outside a rig, and in a rig whose client has no
// TUIOS_RIG, the tape is refused with the notice and the window stays a popup.
//
// Negative control: see NEGATIVE_CONTROLS.md, "The docs rig".
func TestRigTapeDocksASurface(t *testing.T) {
	for _, c := range rigCases {
		t.Run(c.name, func(t *testing.T) {
			f := openRigForm(t, c.rig, c.clientRig)
			if !f.popup(t) {
				t.Fatalf("the form did not open as a popup\n%s", f.term.Snapshot())
			}
			f.play(t, "dock.tape", "Press ctrl+b\nPress t\nPress f\n")
			if !c.acts {
				waitText(t, f.term, "the notice that refuses the tape", rigSurfaceRefusal)
				stayTrue(t, "a tape outside a rig leaves the form a popup", time.Second, func() (bool, string) {
					return f.popup(t), f.term.Snapshot()
				})
				saveArtifact(t, f.term, artifactDir(t), "rig-dock-off")
				return
			}
			waitUntil(t, "a tape in a rig docks the form as a pane", uiTimeout, func() (bool, string) {
				return !f.popup(t), f.term.Snapshot()
			})
			waitText(t, f.term, "the docked form", "Surface: docked as a pane", "Ship it")
			saveArtifact(t, f.term, artifactDir(t), "rig-dock-on")
		})
	}
}

const rigSurfaceRefusal = "tape typed does not act on a surface for you"

var rigCases = []struct {
	name, rig, clientRig string
	acts                 bool
}{
	{"rig", "1", "1", true},
	{"no rig", "", "", false},
	{"rig daemon, plain client", "1", "", false},
}

type rigForm struct {
	base, sess, surface string
	term                *tuitest.Terminal
}

func openRigForm(t *testing.T, rig, clientRig string) rigForm {
	t.Helper()
	f := rigForm{base: t.TempDir(), sess: "e2e-rig-form"}
	killDaemon(t, f.base)
	useShippedLooks(f.base)
	t.Setenv("TUIOS_RIG", rig)
	mustCLI(t, f.base, "new", f.sess, "--detach")
	mustCLI(t, f.base, "new-window", "-s", f.sess, "planner", "--grants", "write")
	mustCLI(t, f.base, "set-agent-state", "working", "-s", f.sess, "-w", "planner", "--harness", "claude-code", "-m", "Bash go test ./...")
	f.term = startIn(t, f.base, startOpts{cols: 160, rows: 45, shippedLooks: true, args: []string{"attach", f.sess}, env: []string{"TUIOS_RIG=" + clientRig}})
	waitWindowCount(t, f.term, 2, "the two panes")
	doc := writeTMLDoc(t, f.base, "form.tml", cockpitFormDoc)
	shown := filepath.Join(f.base, "shown.json")
	mustCLI(t, f.base, "send-text", "-s", f.sess, "-w", "planner", tuiosBin+" tml show "+doc+" --width 70 --height 14 --json > "+shown+"\n")
	waitText(t, f.term, "the floating form", "Ship v0.11.0? Target: none", "dock as a pane")
	waitUntil(t, "tml show prints the surface", uiTimeout, func() (bool, string) {
		raw, err := os.ReadFile(shown)
		if err != nil {
			return false, err.Error()
		}
		var opened struct {
			Surface string `json:"surface"`
		}
		_ = json.Unmarshal(raw, &opened)
		f.surface = opened.Surface
		return f.surface != "", string(raw)
	})
	return f
}

func (f rigForm) play(t *testing.T, name, script string) {
	t.Helper()
	path := filepath.Join(f.base, name)
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	mustCLI(t, f.base, "tape", "exec", "-s", f.sess, path)
}

func (f rigForm) target(t *testing.T) string {
	t.Helper()
	out := mustCLI(t, f.base, "tml", "get", f.surface)
	var got struct {
		State struct {
			Target string `json:"target"`
		} `json:"state"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("tuios tml get printed %q: %v", out, err)
	}
	return got.State.Target
}

func (f rigForm) popup(t *testing.T) bool {
	t.Helper()
	out := mustCLI(t, f.base, "list-windows", "-s", f.sess, "--json")
	var got struct {
		Windows []struct {
			Title string `json:"title"`
			Name  string `json:"display_name"`
			Popup bool   `json:"popup"`
		} `json:"windows"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("tuios list-windows printed %q: %v", out, err)
	}
	for _, w := range got.Windows {
		if strings.Contains(w.Title+w.Name, "Release check") {
			return w.Popup
		}
	}
	t.Fatalf("no window holds the form: %s", out)
	return false
}
