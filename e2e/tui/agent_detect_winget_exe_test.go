package tuie2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// agyScript is the agent's side of the stand-in: it waits for a line from the
// test, so the process stays in the pane's foreground until then.
const agyScript = `#!/bin/sh
read -r _
exit 0
`

// TestAnAgyExeInWingetLinksIsAntigravity covers the half of Windows agent
// detection that every platform shares. winget installs Antigravity's CLI as
// ...\WinGet\Links\agy.exe, a native binary, so comm, exe and argv0 all carry
// ".exe". The manifest names the program agy, and agy is short enough that the
// name only counts beside an exe path the manifest knows.
//
// The stand-in is the e2e fakeclaude program, copied as WinGet/Links/agy.exe:
// a real executable, so comm reads agy.exe and exe the copy's path, where a
// script would read as its interpreter. The test waits for the pane's harness
// to read antigravity on the agy name.
//
// How this could pass wrongly, written down first:
//   - Any process called agy could be taken for Antigravity, and then the path
//     would prove nothing. The same binary, linked as tools/agy.exe, runs next
//     and must match no manifest.
//
// NEGATIVE CONTROLS: with BaseName keeping ".exe", comm and argv0 read agy.exe
// and the pane never reads antigravity. With the winget glob gone from
// antigravity.toml, the name matches and the require refuses the path, with
// the same failure. With the glob widened to **/agy.exe, the copy in tools
// reads as antigravity too.
func TestAnAgyExeInWingetLinksIsAntigravity(t *testing.T) {
	base := t.TempDir()
	useShippedLooks(base)
	links := filepath.Join(base, "WinGet", "Links")
	if err := os.MkdirAll(links, 0o755); err != nil {
		t.Fatal(err)
	}
	agy := filepath.Join(links, "agy.exe")
	if out, err := exec.Command("go", "build", "-o", agy, "./testdata/fakeclaude").CombinedOutput(); err != nil {
		t.Fatalf("build the stand-in agy.exe: %v\n%s", err, out)
	}
	script := filepath.Join(base, "agy.sh")
	if err := os.WriteFile(script, []byte(agyScript), 0o755); err != nil {
		t.Fatal(err)
	}
	writeConfig(t, base, "[daemon]\nagent_detect_seconds = 1\n")
	killDaemon(t, base)
	const session = "e2e-winget-agy"
	if out, err := tuiosCLI(t, base, "new", session, "--detach"); err != nil {
		t.Fatalf("create %s: %v\n%s", session, err, out)
	}

	type manifest struct {
		ID      string `json:"id"`
		Matched bool   `json:"matched"`
		Rule    string `json:"rule"`
		Reason  string `json:"reason"`
	}
	type explanation struct {
		HarnessID      string `json:"harness_id"`
		MatchedHarness string `json:"matched_harness"`
		Process        struct {
			Comm  string `json:"comm"`
			Exe   string `json:"exe"`
			Argv0 string `json:"argv0"`
		} `json:"process"`
		Manifests []manifest `json:"manifests"`
	}
	var res explanation
	var raw string
	defer func() {
		if err := os.WriteFile(filepath.Join(artifactDir(t), "explain-agent-detect.json"), []byte(raw), 0o644); err != nil {
			t.Errorf("save the explanation: %v", err)
		}
	}()
	explain := func() (bool, string) {
		out, err := tuiosCLI(t, base, "explain-agent-detect", "-s", session, "-w", "0", "--json")
		if err != nil {
			return false, err.Error() + ": " + out
		}
		raw, res = out, explanation{}
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			return false, "not JSON: " + out
		}
		return true, out
	}
	antigravity := func() manifest {
		for _, m := range res.Manifests {
			if m.ID == "antigravity" {
				return m
			}
		}
		t.Fatalf("no antigravity manifest in the explanation: %s", raw)
		return manifest{}
	}

	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", "0", agy+" "+script+"\n"); err != nil {
		t.Fatalf("start agy.exe: %v\n%s", err, out)
	}
	waitUntil(t, "the pane runs agy.exe from WinGet/Links and reads antigravity", 20*time.Second, func() (bool, string) {
		if ok, out := explain(); !ok {
			return false, out
		}
		return res.Process.Comm == "agy.exe" && res.HarnessID == "antigravity", raw
	})
	if res.Process.Exe != agy {
		t.Errorf("ASSERTION: exe is %q, want the copy %s", res.Process.Exe, agy)
	}
	if m := antigravity(); !m.Matched || m.Rule != "comm=agy" {
		t.Errorf("ASSERTION: the antigravity manifest did not match on comm=agy (matched %v, rule %q, reason %q)", m.Matched, m.Rule, m.Reason)
	}

	// The same binary outside winget's folder. The script exits on a line,
	// and the shell starts the copy.
	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", "0", "\n"); err != nil {
		t.Fatalf("end agy.exe: %v\n%s", err, out)
	}
	tools := filepath.Join(base, "tools")
	if err := os.MkdirAll(tools, 0o755); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(tools, "agy.exe")
	if err := os.Link(agy, other); err != nil {
		t.Fatal(err)
	}
	if out, err := tuiosCLI(t, base, "send-text", "-s", session, "-w", "0", other+" "+script+"\n"); err != nil {
		t.Fatalf("start tools/agy.exe: %v\n%s", err, out)
	}
	// The pane keeps the label of the program before until the detector has
	// read the new one, so the wait is for the new process and the label
	// both. A detector that takes the name alone keeps antigravity and fails.
	waitUntil(t, "the pane runs agy.exe from tools and leaves antigravity", 20*time.Second, func() (bool, string) {
		if ok, out := explain(); !ok {
			return false, out
		}
		return res.Process.Exe == other && res.HarnessID != "antigravity", raw
	})
	if m := antigravity(); m.Matched || res.MatchedHarness != "" {
		t.Errorf("ASSERTION: agy.exe outside winget's folder was taken for %q (antigravity matched %v on %q): %s", res.MatchedHarness, m.Matched, m.Rule, raw)
	}
}
