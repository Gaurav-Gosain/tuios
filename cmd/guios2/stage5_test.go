//go:build linux || darwin

package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func saveStage5Shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GUIOS2_STAGE5_SHOTS")
	if dir == "" {
		return
	}
	tt.SetScale(2)
	for range 6 {
		tt.Advance(16 * time.Millisecond)
		tt.Frame()
	}
	saveStagePNG(t, dir, name, tt)
}

func TestStage5InlineEditorRealDaemonAndConflict(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "rillmap")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	cachePath := filepath.Join(workDir, "cache.go")
	origGo := "package tiles\n\nimport \"time\"\n\nconst DefaultTTL = 15 * time.Minute\n\n// Entry stores one rendered map tile with its expiry time.\ntype Entry struct {\n\tKey     string\n\tBytes   []byte\n\tExpires time.Time\n}\n\nfunc (e Entry) Expired(now time.Time) bool {\n\tif e.Expires.IsZero() {\n\t\treturn false\n\t}\n\treturn now.After(e.Expires)\n}\n"
	if err := os.WriteFile(cachePath, []byte(origGo), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "router.go"), []byte("package tiles\n\nfunc Route(key string) string {\n\treturn \"/tiles/\" + key\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workDir, "README.md"), []byte("# Rillmap\n\nTile cache and renderer.\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "rillmap", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "session ready", func() bool {
		return len(a.st.Sessions.Peek()) > 0
	})

	a.openMode("files")
	tt.Frame()
	a.Files().OpenFile(cachePath)
	stageWaitUntil(t, tt, 5*time.Second, "cache.go preview loaded", func() bool {
		return tt.HasText("DefaultTTL")
	})

	if err := tt.Click("Edit file"); err != nil {
		t.Fatalf("click Edit file: %v", err)
	}
	tt.Frame()
	editedGo := strings.Replace(origGo, "15 * time.Minute", "30 * time.Minute", 1) + "\nfunc Warm(keys []string) int {\n\treturn len(keys)\n}\n"
	a.Files().SetEditText(editedGo)
	tt.Frame()
	if !tt.HasText("Unsaved") || !tt.HasText("Save") {
		t.Fatalf("expected Unsaved pill and Save button in editor, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "files-edit-dark.png")

	externalGo := strings.Replace(origGo, "15 * time.Minute", "1 * time.Hour", 1) + "\n// Updated by background worker on disk.\n"
	if err := os.WriteFile(cachePath, []byte(externalGo), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("click Save file: %v", err)
	}
	stageWaitUntil(t, tt, 5*time.Second, "disk conflict banner shown", func() bool {
		return tt.HasText("cache.go changed on disk since you opened it.")
	})
	if err := tt.Click("Show both"); err != nil {
		t.Fatalf("click Show both: %v", err)
	}
	tt.Frame()
	if !tt.HasText("Your version") || !tt.HasText("On disk") {
		t.Fatalf("expected side-by-side conflict view, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "files-edit-conflict-dark.png")

	if err := tt.Click("Keep mine"); err != nil {
		t.Fatalf("click Keep mine: %v", err)
	}
	stageWaitUntil(t, tt, 5*time.Second, "Keep mine wrote edited Go file to disk", func() bool {
		b, rerr := os.ReadFile(cachePath)
		return rerr == nil && string(b) == editedGo
	})
}

func TestStage5AgentsBoardMailAndArtifactsRealDaemons(t *testing.T) {
	hubSock, farSock, fakeHome := startStageDaemons(t)
	localDir := filepath.Join(fakeHome, "rillmap")
	remoteDir := filepath.Join(fakeHome, "juniper-eval")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(remoteDir, 0o755); err != nil {
		t.Fatal(err)
	}

	hubVC := dialVC(t, hubSock)
	farVC := dialVC(t, farSock)

	for _, name := range []string{"rillmap", "api-gateway"} {
		if _, err := hubVC.Call("new-session", map[string]any{"name": name, "cwd": localDir}); err != nil {
			t.Fatalf("hub new-session %s: %v", name, err)
		}
	}
	for _, name := range []string{"ml-eval", "tile-render"} {
		if _, err := farVC.Call("new-session", map[string]any{"name": name, "cwd": remoteDir}); err != nil {
			t.Fatalf("far new-session %s: %v", name, err)
		}
	}

	tokPath := filepath.Join(localDir, "pane.tok")
	firstWinCmd := fmt.Sprintf("printf '%%s' \"$TUIOS_PANE_TOKEN\" > %q; sleep 60", tokPath)

	type agentSpec struct {
		vc      *session.VerbClient
		sock    string
		session string
		name    string
		harness string
		state   string
		msg     string
		ask     string
		opts    []string
		cmd     string
	}
	specs := []agentSpec{
		{hubVC, hubSock, "rillmap", "tile-cache", "claude", "working", "Checking cache eviction policy", "Tile cache TTL for preview builds?", []string{"15 minutes", "1 hour"}, firstWinCmd},
		{hubVC, hubSock, "rillmap", "schema-bot", "claude", "working", "Running Postgres migration diff on staging", "", nil, "sleep 60"},
		{hubVC, hubSock, "rillmap", "ui-polish", "codex", "working", "Verifying dark contrast across sidebar badges", "", nil, "sleep 60"},
		{hubVC, hubSock, "api-gateway", "auth-guard", "claude", "working", "Auditing OAuth token refresh jitter", "Allow rotating staging signing key now?", []string{"Approve", "Wait"}, "sleep 60"},
		{hubVC, hubSock, "api-gateway", "docs-sync", "codex", "done", "Updated OpenAPI 3.1 examples and verified links", "", nil, "sleep 60"},
		{farVC, farSock, "ml-eval", "gpu-eval", "claude", "working", "Benchmarking FP8 kv-cache throughput on H100", "Keep 4096-token batch size for nightly run?", []string{"Keep 4096", "Drop to 2048"}, "sleep 60"},
		{farVC, farSock, "ml-eval", "dataset-prep", "codex", "working", "Sharding 180k evaluation prompts into parquet", "", nil, "sleep 60"},
		{farVC, farSock, "tile-render", "vector-bake", "claude", "working", "Rebuilding zoom 12-15 vector tiles for EU region", "", nil, "sleep 60"},
		{farVC, farSock, "tile-render", "font-atlas", "codex", "done", "Packed CJK SDF glyph atlas (14.2 MB -> 9.8 MB)", "", nil, "sleep 60"},
	}

	winIDs := make([]string, len(specs))
	for i, sp := range specs {
		id := newDaemonWindow(t, sp.vc, sp.session, sp.name, localDir, sp.cmd, 1)
		winIDs[i] = id
		if _, err := sp.vc.Call("set-agent-state", map[string]any{
			"session": sp.session,
			"window":  id,
			"harness": sp.harness,
			"state":   sp.state,
			"message": sp.msg,
		}); err != nil {
			t.Fatalf("set-agent-state %s: %v", sp.name, err)
		}
		if sp.ask != "" {
			askSpec := sp
			askWin := id
			go func() {
				vc := dialVC(t, askSpec.sock)
				_, _ = vc.Call("ask-human", map[string]any{
					"session":  askSpec.session,
					"window":   askWin,
					"question": askSpec.ask,
					"options":  askSpec.opts,
					"timeout":  25000,
				})
			}()
		}
	}

	var paneTok string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		b, err := os.ReadFile(tokPath)
		if err == nil && len(strings.TrimSpace(string(b))) > 0 {
			paneTok = strings.TrimSpace(string(b))
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if paneTok == "" {
		t.Fatalf("did not capture TUIOS_PANE_TOKEN from first agent pane")
	}

	paneVC := dialVC(t, hubSock)
	if _, err := paneVC.Call("restrict-connection", map[string]any{
		"scope":      "own",
		"pane_id":    winIDs[0],
		"pane_token": paneTok,
	}); err != nil {
		t.Fatalf("restrict-connection paneVC: %v", err)
	}
	openArtifact := func(title, body string, closeVal string) {
		raw, err := paneVC.Call("tml-open", map[string]any{
			"session": "rillmap",
			"target":  "pane",
			"doc":     fmt.Sprintf(`<tml version="1" title=%q><card title=%q><text>%s</text></card></tml>`, title, title, body),
		})
		if err != nil {
			t.Fatalf("tml-open artifact %s: %v", title, err)
		}
		var out struct {
			Surface string `json:"surface"`
		}
		_ = json.Unmarshal(raw, &out)
		if closeVal != "" && out.Surface != "" {
			if _, err := paneVC.Call("tml-close", map[string]any{
				"surface": out.Surface,
				"value":   closeVal,
			}); err != nil {
				t.Fatalf("tml-close artifact %s: %v", title, err)
			}
		}
	}
	openArtifact("Tile cache benchmark report", "p99 read latency dropped from 4.8 ms to 1.2 ms across 12,000 tiles.", "accepted: 1.2 ms p99")
	openArtifact("Live eviction heatmap", "Zoom 12-14 hit rate at 98.4% with 30-minute TTL.", "")

	if _, err := hubVC.Call("send-agent-message", map[string]any{
		"session": "rillmap",
		"to":      "human",
		"from":    winIDs[1],
		"subject": "Staging migration verified",
		"text":    "All 14 Postgres migrations ran cleanly against the staging snapshot in 2.4s. Zero lock waits observed. Ready to schedule production window?",
	}); err != nil {
		t.Fatalf("hub send-agent-message: %v", err)
	}
	if _, err := farVC.Call("send-agent-message", map[string]any{
		"session": "ml-eval",
		"to":      "human",
		"from":    winIDs[5],
		"subject": "Nightly H100 eval baseline",
		"text":    "FP8 KV cache hit 1,420 tok/s with +0.02 perplexity delta over BF16. Full comparison table is saved in eval/fp8-summary.md.",
	}); err != nil {
		t.Fatalf("far send-agent-message: %v", err)
	}

	a, tt, _ := startAppForStage3(t, hubSock, true)
	a.ag.AttachMachine("juniper-lab", "juniper-lab", agents.HostTransport(hubSock, "juniper-lab"))

	stageWaitUntil(t, tt, 10*time.Second, "all 9 agents across 2 machines with 3 needs", func() bool {
		a.ag.RefreshNow()
		return len(a.ag.Rows.Peek()) >= 9 && a.ag.NeedsCount.Peek() >= 3
	})

	a.openMode("agents")
	tt.Frame()
	a.ag.OpenViewMode("board")
	tt.Frame()
	if !tt.HasText("tile-cache") || !tt.HasText("gpu-eval") || !tt.HasText("juniper-lab") {
		t.Fatalf("expected 9 agents across This Mac and juniper-lab on board, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "agents-board-dark.png")

	a.ag.OpenViewMode("mail")
	stageWaitUntil(t, tt, 6*time.Second, "human mail loaded from both machines", func() bool {
		return len(a.ag.MailItems.Peek()) >= 2
	})
	msgs := a.ag.MailItems.Peek()
	var targetMailID uint64
	var targetFrom string
	for _, m := range msgs {
		if m.Subject == "Staging migration verified" {
			targetMailID = m.ID
			targetFrom = m.From
			break
		}
	}
	if targetMailID == 0 {
		t.Fatalf("could not find Staging migration verified mail in %+v", msgs)
	}
	a.ag.SendHumanMailReplyTo("", "rillmap", targetFrom, targetMailID, "Looks solid. Schedule production for 02:00 UTC and post the rollback checksum first.")
	stageWaitUntil(t, tt, 6*time.Second, "human reply attached to mail thread", func() bool {
		for _, m := range a.ag.MailItems.Peek() {
			if m.ID == targetMailID && len(m.Replies) > 0 {
				return true
			}
		}
		return false
	})
	tt.Frame()
	if !tt.HasText("Schedule production for 02:00 UTC") {
		t.Fatalf("expected human reply visible in mail view, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "agents-mail-dark.png")

	a.ag.OpenViewMode("list")
	for _, r := range a.ag.Rows.Peek() {
		if r.Window == winIDs[0] {
			a.ag.Select(r.Key)
			a.ag.ActiveTab.Set("artifacts")
			a.ag.LoadArtifacts(r)
			break
		}
	}
	stageWaitUntil(t, tt, 6*time.Second, "artifacts loaded for tile-cache", func() bool {
		return !a.ag.ArtifactsLoading.Peek() && len(a.ag.Artifacts.Peek()) >= 2
	})
	tt.Frame()
	if !tt.HasText("Tile cache benchmark report") || !tt.HasText("Live eviction heatmap") {
		t.Fatalf("expected real artifacts rendered, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "agents-artifacts-dark.png")
}

func TestStage5Scrollback5000Rows40HitsAndNavigatorPreview(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "rillmap")
	apiDir := filepath.Join(fakeHome, "api-gateway")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(apiDir, 0o755); err != nil {
		t.Fatal(err)
	}

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "rillmap", "cwd": workDir}); err != nil {
		t.Fatalf("new-session rillmap: %v", err)
	}
	if _, err := hubVC.Call("new-session", map[string]any{"name": "api-gateway", "cwd": apiDir}); err != nil {
		t.Fatalf("new-session api-gateway: %v", err)
	}

	scrollCmd := `awk 'BEGIN{for(i=1;i<=5000;i++){if(i==4980||i==4988||(i>=125&&i%125==0&&i<=4750)) printf "14:%02d:%02d WARN ERR_TIMEOUT tile=12/%d/8 host=juniper\n",int(i/60)%60,i%60,i; else printf "14:%02d:%02d INFO GET /tiles/12/%d/8.png 200 %dms hit\n",int(i/60)%60,i%60,i,(i%9)+1}}'; sleep 60`
	winScroll := newDaemonWindow(t, hubVC, "rillmap", "tile-worker", workDir, scrollCmd, 1)
	_ = newDaemonWindow(t, hubVC, "rillmap", "tests", workDir, `printf '$ go test ./tiles/...\nok  \trillmap/tiles/cache\t0.142s\nok  \trillmap/tiles/router\t0.088s\nPASS\n'; sleep 60`, 1)
	_ = newDaemonWindow(t, hubVC, "api-gateway", "server", apiDir, `printf 'gateway listening on :8443\nGET /healthz 200 0.4ms\nPOST /v1/tokens 201 3.1ms\n'; sleep 60`, 1)
	_, _ = hubVC.Call("focus-window", map[string]any{"session": "rillmap", "window": winScroll})

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "both sessions loaded in store", func() bool {
		return len(a.st.Sessions.Peek()) >= 2
	})
	a.st.Select("rillmap")
	tt.Frame()

	a.ch.reg.Run(actions.Entry{ID: "scrollback.open"})
	stageWaitUntil(t, tt, 8*time.Second, "scrollback captured 5000 lines with 40 hits", func() bool {
		if a.scrollBrowser == nil {
			return false
		}
		if len(a.scrollBrowser.Lines.Peek()) < 5000 {
			a.scrollBrowser.Reload()
			time.Sleep(80 * time.Millisecond)
			return false
		}
		return true
	})
	a.scrollBrowser.Query.Set("ERR_TIMEOUT")
	tt.Frame()
	if hits := a.scrollBrowser.HitCount(); hits != 40 {
		t.Fatalf("expected 40 ERR_TIMEOUT hits across 5000 lines, got %d (lines=%d)", hits, len(a.scrollBrowser.Lines.Peek()))
	}
	if a.scrollBrowser.MatchesOnly.Peek() {
		t.Fatal("expected MatchesOnly false so context rows surround marked hits")
	}
	if !tt.HasText("40 / 40 hits · 5000 lines") {
		t.Fatalf("expected newest hit 40 / 40 counter in scrollback header, texts: %q", tt.Texts())
	}
	tt.Frame()
	if !tt.HasText("4988") || !tt.HasText("ERR_TIMEOUT") {
		t.Fatalf("expected scrollback viewport scrolled to newest hit row 4988, texts: %q", tt.Texts())
	}
	saveStage5Shot(t, tt, "scrollback-dark.png")

	a.scrollBrowser.Close()
	tt.Frame()

	a.ch.reg.Run(actions.Entry{ID: "navigator.open"})
	stageWaitUntil(t, tt, 6*time.Second, "navigator shows living terminal preview", func() bool {
		return tt.HasText("rillmap") && tt.HasText("api-gateway") &&
			(tt.HasText("tile-worker") && (tt.HasText("200") || tt.HasText("ERR_TIMEOUT")))
	})
	saveStage5Shot(t, tt, "navigator-dark.png")
}

func TestStage5DesktopMenuItemsAllWired(t *testing.T) {
	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
	})
	t.Cleanup(a.Detach)

	menu := desktop.BuildMenu(a.ch.reg)
	for _, sec := range menu.Sections {
		for _, it := range sec.Items {
			if it.Separator {
				continue
			}
			if !a.ch.reg.Runs(actions.Entry{ID: it.ID}) {
				t.Errorf("desktop menu item %q (%s -> %s) has no registered handler in app registry", it.ID, sec.Title, it.Title)
			}
		}
	}

	probeIn := os.Getenv("GUIOS2_PARITY_IN")
	probeOut := os.Getenv("GUIOS2_PARITY_OUT")
	if probeIn != "" && probeOut != "" {
		raw, err := os.ReadFile(probeIn)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		if err := json.Unmarshal(raw, &ids); err != nil {
			t.Fatal(err)
		}
		type probeRow struct {
			Reg    bool `json:"reg"`
			Router bool `json:"router"`
			Menu   bool `json:"menu"`
		}
		res := make(map[string]probeRow, len(ids))
		for _, id := range ids {
			_, inMenu := menu.FindItem(id)
			res[id] = probeRow{
				Reg:    a.ch.reg.Runs(actions.Entry{ID: id}),
				Router: a.router.Handles(id),
				Menu:   inMenu,
			}
		}
		out, err := json.MarshalIndent(res, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(probeOut, out, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
