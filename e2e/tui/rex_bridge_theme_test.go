package tuie2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/rexclient"
)

type fakeRexApp struct {
	mu      sync.Mutex
	refuse  bool
	imports []string
	raw     []string
	ctl     *rexclient.Control
}

func startFakeRexApp(t *testing.T, sock string) *fakeRexApp {
	t.Helper()
	ep, err := rexclient.ParseEndpoint("unix://"+sock, "", "", os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	ctl, err := rexclient.DialAppEvents(ep, "e2e app", 64)
	if err != nil {
		t.Fatalf("the fake Rex app did not connect: %v", err)
	}
	a := &fakeRexApp{ctl: ctl}
	t.Cleanup(func() { _ = ctl.Close() })
	go func() {
		for ev := range ctl.Events() {
			if ev.Type != "client_perform_requested" {
				continue
			}
			var p struct {
				CallID string `json:"call_id"`
				Action string `json:"action"`
				Args   struct {
					Path string `json:"path"`
				} `json:"args"`
			}
			_ = json.Unmarshal(ev.Payload, &p)
			a.mu.Lock()
			a.raw = append(a.raw, string(ev.Payload))
			refuse := a.refuse
			if p.Action == "client.theme.import" && !refuse {
				a.imports = append(a.imports, p.Args.Path)
			}
			a.mu.Unlock()
			if refuse {
				_, _ = ctl.Call("client.reply", map[string]any{"call_id": p.CallID, "error": map[string]string{"code": "refused", "message": "Remote Control is off."}})
				continue
			}
			_, _ = ctl.Call("client.reply", map[string]any{"call_id": p.CallID, "result": nil})
		}
	}()
	return a
}

func (a *fakeRexApp) got() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.imports...)
}

func (a *fakeRexApp) bridgeConnected() (bool, string) {
	clients, err := a.ctl.Clients(nil, 2*time.Second)
	if err != nil {
		return false, err.Error()
	}
	var names []string
	for _, c := range clients {
		names = append(names, c.Info.Name)
	}
	return slices.Contains(names, "tuios bridge"), strings.Join(names, ", ")
}

func (a *fakeRexApp) setRefuse(on bool) {
	a.mu.Lock()
	a.refuse = on
	a.mu.Unlock()
}

func (r *rexBackend) blockColour(session, block string) string {
	out, err := r.try("api", "call", "-s", session, "com.superlogical.terminal.format", `{"block_id":"`+block+`","args":{"format":"vt","extra_palette":true}}`)
	var res struct {
		Content string `json:"content"`
	}
	if i := strings.Index(out, "{"); err != nil || i < 0 || json.Unmarshal([]byte(out[i:]), &res) != nil {
		return ""
	}
	key := "\x1b]4;1;rgb:"
	i := strings.Index(res.Content, key)
	if i < 0 {
		return ""
	}
	rgb := res.Content[i+len(key):]
	if j := strings.Index(rgb, "\x1b"); j >= 0 {
		rgb = rgb[:j]
	}
	return "#" + strings.ReplaceAll(rgb, "/", "")
}

// TestRexBridgeTheme: with [rex] bridge = true, the bridge gives each Rex
// block that shows a tuios pane the colours of the tuios theme, and asks each
// Rex app to import the theme once per theme. A Rex app that refuses, as one
// with Remote Control off does, gets no error and is asked again on the next
// connection.
//
// How it could pass wrongly, written down first:
//   - The colours could be Rex's own: the test reads palette colour 1 of the
//     block, which is Rex's default before the bridge and the theme's red
//     after, and changes the theme to see it change again.
//   - The import could be asked on every connection: the test turns the
//     bridge off and on and checks that the app gets no second import.
//   - The bridge could ask itself or a tuios pane: only the fake app answers,
//     and it must see exactly the imports the test expects.
//   - The imported file could be any file: it must be byte for byte what
//     tuios theme export --format ghostty prints.
//   - The bridge could give up on a theme when no Rex app is open: the test
//     closes the app, changes the theme, and opens a new app that attaches
//     to a session, as the Rex app does.
//
// NEGATIVE CONTROLS (e2e/tui/NEGATIVE_CONTROLS.md, "Rex bridge theme").
func TestRexBridgeTheme(t *testing.T) {
	requireReal(t, "it sets the colours of the blocks of a real Rex server")
	base := t.TempDir()
	sock := xdgDir(base, "XDG_RUNTIME_DIR") + "/rex/server.sock"
	cfgBody := func(bridge bool, themeID string) {
		body := "[appearance]\ntheme = \"" + themeID + "\"\n\n[rex]\nbridge = false\n"
		if bridge {
			body = "[appearance]\ntheme = \"" + themeID + "\"\n\n[rex]\nbridge = true\nserver = \"unix://" + sock + "\"\n"
		}
		writeConfig(t, base, body)
	}
	cfgBody(false, "dracula")
	killDaemon(t, base)
	if out, err := tuiosCLI(t, base, "start-server"); err != nil {
		t.Fatalf("start the daemon: %v\n%s", err, out)
	}
	rex := newRexBackend(t, base, ", backend = true")

	var made struct {
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	rex.jsonOf(&made, "new", "work", "--json")
	if len(made.Windows) != 1 || len(made.Windows[0].Blocks) != 1 {
		t.Fatalf("rex new gave %+v", made)
	}
	plain := made.Windows[0].Blocks[0]
	var res struct {
		Blocks []string `json:"block_ids"`
	}
	rex.jsonOf(&res, "do", "-b", plain, "tuios_split", "direction=right", "folder="+base)
	if len(res.Blocks) != 1 {
		t.Fatalf("ASSERTION: tuios_split made %d blocks, want 1", len(res.Blocks))
	}
	block := res.Blocks[0]
	waitTextOf(t, "the new block's pane", uiTimeout*3, func() string { return rex.ownedPane(block) },
		func(s string) bool { return s != "" && backendPanes(t, base)[s] })

	app := startFakeRexApp(t, sock)
	var transcript []map[string]any
	record := func(step string) {
		app.mu.Lock()
		raw := append([]string(nil), app.raw...)
		app.mu.Unlock()
		transcript = append(transcript, map[string]any{"step": step, "block_red": rex.blockColour("work", block),
			"plain_red": rex.blockColour("work", plain), "imports": app.got(), "perform_requests": raw})
	}
	t.Cleanup(func() {
		b, _ := json.MarshalIndent(transcript, "", "  ")
		saveText(t, "rex-bridge-theme-transcript", string(b))
		if b, err := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log")); err == nil {
			var rexLines []string
			for line := range strings.SplitSeq(string(b), "\n") {
				if strings.Contains(line, "[REX]") {
					rexLines = append(rexLines, line)
				}
			}
			saveText(t, "rex-bridge-theme-daemon-log", strings.Join(rexLines, "\n"))
		}
	})

	red := func(id string) string {
		t.Helper()
		out, err := tuiosCLI(t, base, "theme", "export", id, "--format", "ghostty")
		if err != nil {
			t.Fatalf("theme export %s: %v\n%s", id, err, out)
		}
		for line := range strings.SplitSeq(out, "\n") {
			if v, ok := strings.CutPrefix(line, "palette = 1="); ok {
				return strings.ToLower(strings.TrimSpace(v))
			}
		}
		t.Fatalf("theme export %s has no palette colour 1:\n%s", id, out)
		return ""
	}
	draculaRed, nordRed := red("dracula"), red("nord")
	before := rex.blockColour("work", block)
	if before == draculaRed || before == "" {
		t.Fatalf("the block starts with red %q, want Rex's own red, not dracula's %s", before, draculaRed)
	}
	stayTrue(t, "NEGATIVE CONTROL: no bridge, so the block keeps Rex's colours and the app gets no import", time.Second, func() (bool, string) {
		c := rex.blockColour("work", block)
		return c == before && len(app.got()) == 0, c
	})
	record("bridge off")

	wantRed := func(what, want string) {
		t.Helper()
		waitTextOf(t, what, uiTimeout*3, func() string { return rex.blockColour("work", block) }, func(s string) bool { return s == want })
	}
	bridgeOff := func() {
		t.Helper()
		waitUntil(t, "the bridge leaves the Rex server", uiTimeout*3, func() (bool, string) {
			on, names := app.bridgeConnected()
			return !on, names
		})
	}
	wantImports := func(what string, want ...string) {
		t.Helper()
		waitTextOf(t, what, uiTimeout*3, func() string { return strings.Join(app.got(), " ") }, func(s string) bool {
			got := app.got()
			if len(got) != len(want) {
				return false
			}
			for i := range want {
				if filepath.Base(got[i]) != want[i] {
					return false
				}
			}
			return true
		})
	}

	cfgBody(true, "dracula")
	wantRed("the block has dracula's red once the bridge is on", draculaRed)
	wantImports("the app imports tuios-dracula once", "tuios-dracula")
	if c := rex.blockColour("work", plain); c == draculaRed {
		t.Errorf("ASSERTION: the plain Rex block, which shows no tuios pane, got the colour %s", c)
	}
	path := app.got()[0]
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ASSERTION: the imported file %s: %v", path, err)
	}
	export, _ := tuiosCLI(t, base, "theme", "export", "dracula", "--format", "ghostty")
	if string(file) != export {
		t.Errorf("ASSERTION: the imported file is not what tuios theme export dracula --format ghostty prints:\n%s\nwant:\n%s", file, export)
	}
	record("bridge on, dracula")

	cfgBody(false, "dracula")
	bridgeOff()
	cfgBody(true, "dracula")
	stayTrue(t, "no second import of the same theme after the bridge connects again", 2*time.Second, func() (bool, string) {
		got := app.got()
		return len(got) == 1, strings.Join(got, " ")
	})
	record("bridge on again, dracula")

	cfgBody(true, "nord")
	wantRed("the block has nord's red after the theme change", nordRed)
	wantImports("the app imports tuios-nord", "tuios-dracula", "tuios-nord")
	record("nord")

	app.setRefuse(true)
	cfgBody(true, "gruvbox_dark")
	waitTextOf(t, "the bridge logs the refused import", uiTimeout*3, func() string {
		b, _ := os.ReadFile(filepath.Join(xdgDir(base, "XDG_STATE_HOME"), "tuios", "daemon.log"))
		return string(b)
	}, func(s string) bool { return strings.Contains(s, "did not import the theme gruvbox_dark") })
	record("gruvbox_dark, refused")
	app.setRefuse(false)
	cfgBody(false, "gruvbox_dark")
	bridgeOff()
	cfgBody(true, "gruvbox_dark")
	wantImports("the app imports tuios-gruvbox_dark on the next connection", "tuios-dracula", "tuios-nord", "tuios-gruvbox_dark")
	record("gruvbox_dark, accepted")

	_ = app.ctl.Close()
	cfgBody(true, "catppuccin_mocha")
	wantRed("the block has catppuccin_mocha's red with no Rex app open", red("catppuccin_mocha"))
	record("catppuccin_mocha, no app")
	app = startFakeRexApp(t, sock)
	var work struct {
		Results []struct {
			Target struct {
				Session string `json:"session_id"`
			} `json:"target"`
		} `json:"results"`
	}
	rex.jsonOf(&work, "api", "call", "target.resolve", `{"kinds":["session"],"queries":["work"]}`)
	if len(work.Results) != 1 {
		t.Fatalf("no Rex session work: %+v", work)
	}
	if _, err := app.ctl.Call("session.attach", map[string]string{"session_id": work.Results[0].Target.Session}); err != nil {
		t.Fatalf("the new fake Rex app did not attach to work: %v", err)
	}
	wantImports("a Rex app that opens later imports tuios-catppuccin_mocha", "tuios-catppuccin_mocha")
	record("catppuccin_mocha, late app")
	t.Run("second app", func(t *testing.T) {
		other := startFakeRexApp(t, sock)
		if _, err := other.ctl.Call("session.attach", map[string]string{"session_id": work.Results[0].Target.Session}); err != nil {
			t.Fatal(err)
		}
		waitTextOf(t, "the second app imports the active theme", uiTimeout*3, func() string {
			return strings.Join(other.got(), " ")
		}, func(s string) bool {
			return filepath.Base(s) == "tuios-catppuccin_mocha" && len(other.got()) == 1
		})
		if got := app.got(); len(got) != 1 {
			t.Fatalf("The first app got %d imports. Expected one.", len(got))
		}
	})
}
