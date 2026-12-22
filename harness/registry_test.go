package harness

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestBundledScreenRulesPolicy is the policy check, narrowed from
// "nothing ships enabled" and argued for on purpose.
//
// The old rule cost more than it saved. Reading another program's UI is a
// maintenance treadmill, but a harness waiting on a human was measured emitting
// nothing at all: no output, no title, no progress sequence. With rules off, the
// pane goes quiet, the stall timer calls it idle and the alert policy ignores
// idle, so the state a user most needs to be told about was the one state
// nothing could reach. Off-by-default made that unreachable for everyone who had
// not hand-written rules, which is everyone.
//
// What the treadmill actually costs is bounded in the safe direction: a rule
// that rots stops matching, classification returns no opinion, and the pane
// behaves exactly as it did before the rule existed. The expensive direction is a
// rule matching something it should not, so bundled rules carry several strings
// together rather than any one of them.
//
// Working rules ship for every harness that has chrome to key on, so an
// unhooked pane can say it is busy rather than drifting to unknown on the
// silence timer. Idle ships only for the harnesses in screenIdleHarnesses:
// the ones whose idle screen was measured here, or for which herdr ships an
// idle rule from its own live pane reads. Three things keep that honest. An
// idle rule has to prove an input box is on the screen (the loader refuses one
// that does not), every idle rule is outranked by every working and
// needs_input rule of its manifest, so a screen showing the box and a live
// turn at once reads as the louder state, and the daemon holds an idle
// verdict through a confirmation window before it publishes it.
func TestBundledScreenRulesPolicy(t *testing.T) {
	screenIdleHarnesses := map[string]bool{
		"antigravity": true, "claude-code": true, "codex": true, "gemini-cli": true, "opencode": true,
		"cline": true, "devin": true, "grok": true, "kiro": true, "letta": true, "maki": true, "qwen": true, "vibe": true,
	}
	r, _ := Load()
	for _, id := range r.IDs() {
		m := r.Lookup(id)
		if !m.Screen.Enabled {
			continue
		}
		minLoud := 1 << 30
		for _, rule := range m.Screen.Rule {
			if rule.State != "idle" && rule.Priority < minLoud {
				minLoud = rule.Priority
			}
		}
		for i, rule := range m.Screen.Rule {
			if rule.State == "idle" && !screenIdleHarnesses[id] {
				t.Errorf("bundled manifest %q ships idle rule %d; idle ships only where it was measured or herdr ships it",
					id, i)
			}
			if rule.State == "idle" && rule.Priority >= minLoud {
				t.Errorf("bundled manifest %q idle rule %d has priority %d, not below every louder rule (%d)",
					id, i, rule.Priority, minLoud)
			}
			if !corroborated(&rule.Gate) {
				t.Errorf("bundled manifest %q rule %d rests on a single string; a bundled rule needs corroboration",
					id, i)
			}
		}
	}
}

func corroborated(g *Gate) bool {
	if len(g.Regex) > 0 || len(g.All) > 0 || len(g.Any) >= 2 {
		return true
	}
	for i := range g.AllOf {
		if corroborated(&g.AllOf[i]) {
			return true
		}
	}
	if len(g.AnyOf) == 0 {
		return false
	}
	for i := range g.AnyOf {
		if !corroborated(&g.AnyOf[i]) {
			return false
		}
	}
	return true
}

// TestBadManifestIsReportedNotSkipped checks a broken file is named in an error
// and does not take the rest of the registry down with it.
func TestBadManifestIsReportedNotSkipped(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "wrongversion.toml", `
schema_version = 99
id             = "wrongversion"
[detect]
comm = ["wrongversion"]
`)
	write(t, dir, "generic.toml", `
schema_version = 1
id             = "generic"
[detect]
comm = ["pi"]
`)
	write(t, dir, "empty.toml", `
schema_version = 1
id             = "empty"
[detect]
`)
	write(t, dir, "badstate.toml", `
schema_version = 1
id             = "badstate"
[detect]
comm = ["badstate"]
[[screen.rule]]
state = "confused"
any   = ["what"]
`)
	write(t, dir, "fine.toml", `
schema_version = 1
id             = "fine"
[detect]
comm = ["finetool"]
`)

	r, errs := Load(dir)
	if len(errs) != 4 {
		t.Fatalf("got %d load errors, want 4: %v", len(errs), errs)
	}
	var joined strings.Builder
	for _, e := range errs {
		joined.WriteString(e.Source)
		joined.WriteString(": ")
		joined.WriteString(e.Err.Error())
		joined.WriteString("\n")
	}
	for _, want := range []string{"schema_version", "generic name", "matches nothing", "unknown state"} {
		if !strings.Contains(joined.String(), want) {
			t.Errorf("errors do not mention %q:\n%s", want, joined.String())
		}
	}
	if r.Lookup("fine") == nil {
		t.Error("a valid manifest was lost because a sibling was broken")
	}
	if r.Lookup("claude-code") == nil {
		t.Error("bundled manifests were lost because a user file was broken")
	}
}

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
}

// TestBundledArchiveMatchesFiles holds manifests.tar.gz to manifests/*.toml:
// the same names in the same order with the same bytes. It fails when a
// bundled manifest is edited without `go generate ./harness`.
func TestBundledArchiveMatchesFiles(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("manifests", "*.toml"))
	if err != nil {
		t.Fatal(err)
	}
	files, err := bundledFiles()
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(paths) {
		t.Fatalf("the archive holds %d manifests and manifests/ holds %d; run go generate ./harness", len(files), len(paths))
	}
	for i, p := range paths {
		want, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if files[i].name != filepath.ToSlash(p) {
			t.Fatalf("archive entry %d is %s, want %s; run go generate ./harness", i, files[i].name, p)
		}
		if !bytes.Equal(files[i].data, want) {
			t.Errorf("%s differs from its copy in the archive; run go generate ./harness", p)
		}
	}

	type entry = struct{ name, id string }
	var ids, aliases []entry
	for _, p := range paths {
		m, err := parseManifest(p, mustRead(t, p))
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, entry{m.ID, m.ID})
		for _, a := range m.Aliases {
			aliases = append(aliases, entry{a, m.ID})
		}
	}
	want := map[string]string{}
	for _, e := range append(ids, aliases...) {
		if _, taken := want[e.name]; !taken {
			want[e.name] = e.id
		}
	}
	got := map[string]string{}
	for i, e := range bundledNameTable {
		if i > 0 && bundledNameTable[i-1].name >= e.name {
			t.Fatalf("names_gen.go is not sorted at %q; run go generate ./harness", e.name)
		}
		got[e.name] = e.id
	}
	if !maps.Equal(got, want) {
		t.Fatalf("names_gen.go does not match the manifests; run go generate ./harness\ngot  %v\nwant %v", got, want)
	}

	wantCmd := map[string]string{}
	for _, p := range paths {
		m, err := parseManifest(p, mustRead(t, p))
		if err != nil {
			t.Fatal(err)
		}
		wantCmd[m.ID] = m.Command()
	}
	gotCmd := map[string]string{}
	for i, e := range bundledCommandTable {
		if i > 0 && bundledCommandTable[i-1].id >= e.id {
			t.Fatalf("names_gen.go's command table is not sorted at %q; run go generate ./harness", e.id)
		}
		gotCmd[e.id] = e.command
	}
	if !maps.Equal(gotCmd, wantCmd) {
		t.Fatalf("names_gen.go's command table does not match the manifests; run go generate ./harness\ngot  %v\nwant %v", gotCmd, wantCmd)
	}
}

func TestBundledCommand(t *testing.T) {
	for id, want := range map[string]string{
		"claude-code": "claude",
		"gemini-cli":  "gemini",
		"antigravity": "agy",
		"codex":       "codex",
		"no-such":     "no-such",
		"":            "",
	} {
		if got := BundledCommand(id); got != want {
			t.Errorf("BundledCommand(%q) = %q, want %q", id, got, want)
		}
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}
