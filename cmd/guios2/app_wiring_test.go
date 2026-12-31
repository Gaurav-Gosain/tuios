//go:build linux || darwin

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/agents"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/changes"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/prefs"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/slot"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func testPrefs() *prefs.Prefs {
	set := settings.Default()
	set.FontFamily = "JetBrainsMono Nerd Font Mono"
	set.NotifyWaiting = true
	set.NotifyDone = true
	set.NotifyFailed = true
	return &prefs.Prefs{
		Settings:   ui.NewSignalFunc(set, func(a, b settings.Settings) bool { return false }),
		TuiosTheme: ui.NewSignal([2]string{"", ""}),
		Dock:       ui.NewSignalFunc(config.DockConfig{}, func(a, b config.DockConfig) bool { return false }),
	}
}

func requestApprovalAsync(t *testing.T, socketPath, sessName, winID, summary string) <-chan string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		vc, err := session.DialVerbClientAt(socketPath, "v0.14.0-test")
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		defer vc.Close()
		raw, err := vc.Call("request-approval", map[string]any{
			"session": sessName,
			"window":  winID,
			"harness": "claude-code",
			"summary": summary,
			"tool":    "Bash",
			"target":  "go test ./internal/tiles",
		})
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		var out struct {
			Decision string `json:"decision"`
			Reason   string `json:"reason"`
		}
		_ = json.Unmarshal(raw, &out)
		if out.Decision != "" {
			ch <- out.Decision
		} else {
			ch <- "REASON:" + out.Reason
		}
	}()
	return ch
}

func TestAppWiringOpenInPaneRealDaemon(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	rillDir := filepath.Join(fakeHome, "rillmap")
	buildStage2RillmapRepo(t, rillDir)

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	markerFile := filepath.Join(fakeHome, "opened-file.txt")
	cfg := config.DefaultConfig()
	cfg.Appearance.Sidebar.Editor = `sh -c 'printf "%s" "$2" > "$1"; printf "OPENED_OK:%s\n" "$(basename "$2")"; sleep 30' _ ` + markerFile + ` {file}`
	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    cfg,
		LocalName: "This Mac",
		Quit:      func() {},
		SendNotif: func(mygo.NotificationOptions) error { return nil },
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	cl.OnEvent(func(m proto.Message) {
		if a.uiCtx != nil {
			a.uiCtx.Post(func() { a.st.Event(m) })
		}
	})
	tt.Frame()
	a.Attach(a.uiCtx, cl, hubSock)
	cl.Go("subscribe", nil, nil)

	stageWaitUntil(t, tt, 8*time.Second, "Rillmap session connected", func() bool {
		return tt.HasText("Rillmap") && a.st.Selected.Peek() != ""
	})

	listWinCount := func() []string {
		raw, err := hubVC.Call("list-windows", map[string]any{"session": "Rillmap"})
		if err != nil {
			return nil
		}
		var out struct {
			Windows []struct {
				ID string `json:"window_id"`
			} `json:"windows"`
		}
		_ = json.Unmarshal(raw, &out)
		ids := make([]string, 0, len(out.Windows))
		for _, w := range out.Windows {
			ids = append(ids, w.ID)
		}
		return ids
	}
	beforeWins := listWinCount()

	if err := tt.Click("Files"); err != nil {
		t.Fatalf("click Files: %v", err)
	}
	targetFile := filepath.Join(rillDir, "internal/tiles/cache.go")
	a.Files().OpenFile(targetFile)
	stageWaitUntil(t, tt, 6*time.Second, "cache.go preview ready", func() bool {
		return tt.HasText("Open in pane") && tt.HasText("expired")
	})

	if err := tt.Click("Open in pane"); err != nil {
		t.Fatalf("click Open in pane: %v", err)
	}
	stageWaitUntil(t, tt, 6*time.Second, "new pane opened with target file", func() bool {
		return len(listWinCount()) > len(beforeWins) && tt.HasText("Opened cache.go in a pane.")
	})

	afterWins := listWinCount()
	beforeSet := map[string]bool{}
	for _, id := range beforeWins {
		beforeSet[id] = true
	}
	var newWinID string
	for _, id := range afterWins {
		if !beforeSet[id] {
			newWinID = id
			break
		}
	}
	if newWinID == "" {
		t.Fatalf("could not find newly opened window id: before=%v after=%v", beforeWins, afterWins)
	}

	stageWaitUntil(t, tt, 6*time.Second, "pane output confirms opened file", func() bool {
		raw, err := hubVC.Call("capture-pane", map[string]any{"session": "Rillmap", "window": newWinID})
		if err != nil {
			return false
		}
		got, _ := os.ReadFile(markerFile)
		return strings.Contains(string(raw), "OPENED_OK:cache.go") && string(got) == targetFile
	})

	a.Files().OpenFile(filepath.Join(rillDir, "README.md"))
	stageWaitUntil(t, tt, 6*time.Second, "Markdown preview ready", func() bool {
		return tt.HasText("Source") && tt.HasText("Vector tile server")
	})
	if err := tt.Click("Source"); err != nil {
		t.Fatalf("click Source toggle: %v", err)
	}
	tt.Frame()
	if !a.Files().MDSource.Peek() || !tt.HasText("Rendered") {
		t.Fatal("Markdown Source toggle did not switch to raw source")
	}

	if err := tt.Click("Show panes"); err != nil {
		t.Fatalf("click Show panes from Files: %v", err)
	}
	tt.Frame()
	if a.mode.Peek() != "" {
		t.Fatalf("Show panes did not exit Files mode: mode=%q", a.mode.Peek())
	}
}

func TestAppWiringReviewLocalRemoteAndSendNoteToAgent(t *testing.T) {
	hubSock, farSock, fakeHome := startStageDaemons(t)
	rillDir := filepath.Join(fakeHome, "rillmap")
	juniperDir := filepath.Join(fakeHome, "juniper")
	buildStage2RillmapRepo(t, rillDir)
	buildStage2RillmapRepo(t, juniperDir)

	hubVC := dialVC(t, hubSock)
	farVC := dialVC(t, farSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session Rillmap: %v", err)
	}
	if _, err := farVC.Call("new-session", map[string]any{"name": "Juniper", "cwd": juniperDir}); err != nil {
		t.Fatalf("new-session Juniper: %v", err)
	}
	farWin := newDaemonWindow(t, farVC, "Juniper", "Remote review", juniperDir, `sleep 60`, 1)

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
		SendNotif: func(mygo.NotificationOptions) error { return nil },
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	if a.filesScreen != nil || a.reviewScreen != nil {
		t.Fatal("Files and Review screens must be lazily constructed, not built at startup")
	}
	rs := a.Review()
	if rs.Branch.Peek() != "" || rs.AgentName.Peek() != "" || rs.AgentStatus.Peek() != "" {
		t.Fatalf("Review started with fabricated defaults: branch=%q agent=%q status=%q",
			rs.Branch.Peek(), rs.AgentName.Peek(), rs.AgentStatus.Peek())
	}

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	cl.OnEvent(func(m proto.Message) {
		if a.uiCtx != nil {
			a.uiCtx.Post(func() { a.st.Event(m) })
		}
	})
	tt.Frame()
	a.Attach(a.uiCtx, cl, hubSock)
	cl.Go("subscribe", nil, nil)

	stageWaitUntil(t, tt, 10*time.Second, "local and remote daemons connected", func() bool {
		a.ag.RefreshNow()
		return tt.HasText("Rillmap") && a.st.Selected.Peek() != "" && a.ag.Remote("juniper-lab") != nil && tt.HasText("Review")
	})

	if err := tt.Click("Review"); err != nil {
		t.Fatalf("click Review: %v", err)
	}
	stageWaitUntil(t, tt, 8*time.Second, "Review loaded real git diff with 3 context lines", func() bool {
		return tt.HasText("3 changed files") && tt.HasText("Context 3") && tt.HasText("cache.go")
	})

	d := a.reviewScreen.Diff.Peek()
	if d == nil {
		t.Fatal("Review diff is nil")
	}
	f := d.FileByPath("internal/tiles/cache.go")
	if f == nil || len(f.Hunks) == 0 {
		t.Fatalf("cache.go missing from diff: %+v", d.Files)
	}
	ctxCount := 0
	for _, ln := range f.Hunks[0].Lines {
		if ln.Op == review.OpContext {
			ctxCount++
		}
	}
	if ctxCount < 3 {
		t.Fatalf("expected >= 3 context lines in cache.go hunk, got %d", ctxCount)
	}

	if err := tt.Click("Expand context"); err != nil {
		t.Fatalf("click Expand context: %v", err)
	}
	stageWaitUntil(t, tt, 6*time.Second, "context expanded to 10 lines", func() bool {
		return a.Review().ContextLines.Peek() == 10 && !a.Review().Loading.Peek() && tt.HasText("Context 10")
	})

	if err := tt.Click("Toggle diff layout"); err != nil {
		t.Fatalf("click Toggle diff layout: %v", err)
	}
	tt.Frame()
	if !a.Review().SplitMode.Peek() || !tt.HasText("Split") {
		t.Fatalf("Split mode did not activate: split=%v", a.Review().SplitMode.Peek())
	}
	if err := tt.Click("Toggle diff layout"); err != nil {
		t.Fatalf("click Toggle diff layout back to Unified: %v", err)
	}
	tt.Frame()

	a.Review().AddNote("internal/tiles/cache.go", review.SideNew, 31, "return now.Sub(item.savedAt) > item.ttl", "Use >= for boundary expiry.")
	tt.Frame()
	if err := tt.Click("Send note"); err != nil {
		t.Fatalf("click Send note (no agent): %v", err)
	}
	stageWaitUntil(t, tt, 4*time.Second, "no-agent error shown and notes kept", func() bool {
		return tt.HasText("No agent is running in this session")
	})
	if len(a.reviewScreen.Notes.Peek()) != 1 {
		t.Fatalf("notes were lost when no agent was running: len=%d", len(a.reviewScreen.Notes.Peek()))
	}

	if err := tt.Click("Stage file"); err != nil {
		t.Fatalf("click Stage file: %v", err)
	}
	stageWaitUntil(t, tt, 6*time.Second, "Stage file confirmed via daemon review-stage", func() bool {
		return tt.HasText("Staged " + filepath.Base(a.reviewScreen.SelectedFile.Peek()) + ".")
	})
	stagedPath := a.reviewScreen.SelectedFile.Peek()
	out, err := exec.Command("git", "-C", rillDir, "diff", "--cached", "--name-only").CombinedOutput()
	if err != nil || !strings.Contains(string(out), stagedPath) {
		t.Fatalf("git index did not stage %q: err=%v out=%q", stagedPath, err, string(out))
	}

	agentOutFile := filepath.Join(fakeHome, "agent-inbox.txt")
	agentWin := newDaemonWindow(t, hubVC, "Rillmap", "Tile cache", rillDir, `stty -icanon; tee `+agentOutFile, 1)
	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "Rillmap",
		"window":  agentWin,
		"harness": "claude-code",
		"state":   "idle",
		"message": "Ready for review",
	}); err != nil {
		t.Fatalf("set-agent-state: %v", err)
	}
	stageWaitUntil(t, tt, 8*time.Second, "agent visible in agents controller", func() bool {
		a.ag.RefreshNow()
		_, ok := a.ag.FindAgentForSession("", "Rillmap")
		return ok
	})

	a.openMode("review")
	tt.Advance(5 * time.Second)
	stageWaitUntil(t, tt, 8*time.Second, "review bound to live agent and diff loaded", func() bool {
		return a.reviewScreen.AgentTarget.Peek() != "" && !a.reviewScreen.Loading.Peek() && tt.HasText("Tile cache") && tt.HasText("Send note")
	})
	a.reviewScreen.AddNote("cmd/rill/serve.go", review.SideNew, 11, "w.WriteHeader(http.StatusNotFound)", "Log missing tile key.")
	tt.Advance(5 * time.Second)
	tt.Frame()
	if err := tt.Click("Send note"); err != nil {
		t.Fatalf("click Send note (with agent): %v", err)
	}
	stageWaitUntil(t, tt, 6*time.Second, "notes delivered to agent via QueuePrompt", func() bool {
		return len(a.reviewScreen.Notes.Peek()) == 0 && tt.HasText("Sent 2 notes")
	})

	deadline := time.Now().Add(6 * time.Second)
	gotNotes := false
	for time.Now().Before(deadline) {
		tt.Frame()
		b, _ := os.ReadFile(agentOutFile)
		got := string(b)
		if strings.Contains(got, "internal/tiles/cache.go") &&
			strings.Contains(got, "Use >= for boundary expiry.") &&
			strings.Contains(got, "cmd/rill/serve.go") &&
			strings.Contains(got, "Log missing tile key.") {
			gotNotes = true
			break
		}
	}
	if !gotNotes {
		rawQ, _ := hubVC.Call("list-queued", map[string]any{"session": "Rillmap", "window": agentWin})
		rawCap, _ := hubVC.Call("capture-pane", map[string]any{"session": "Rillmap", "window": agentWin})
		b, _ := os.ReadFile(agentOutFile)
		t.Fatalf("agent pane did not receive full combined review notes:\nfile=%q\nqueued=%s\ncap=%s", string(b), string(rawQ), string(rawCap))
	}

	a.Review().Diff.Set(nil)
	a.Review().LoadTarget(changes.LoadRequest{
		Host:    "juniper-lab",
		Session: "Juniper",
		Window:  farWin,
		Base:    "main",
		Context: 3,
	})
	stageWaitUntil(t, tt, 8*time.Second, "remote Review diff loaded over federation link", func() bool {
		rd := a.Review().Diff.Peek()
		return rd != nil && len(rd.Files) == 3 && rd.FileByPath("internal/tiles/cache.go") != nil
	})

	if err := tt.Click("Filter changed files"); err != nil {
		t.Fatalf("click Filter changed files: %v", err)
	}
	tt.Frame()
	if !a.Review().ShowFilter.Peek() {
		t.Fatal("Filter changed files did not open filter input")
	}
	if err := tt.Click("Show panes"); err != nil {
		t.Fatalf("click Show panes from Review: %v", err)
	}
	tt.Frame()
	if a.mode.Peek() != "" {
		t.Fatalf("Show panes did not exit Review mode: mode=%q", a.mode.Peek())
	}
}

func TestAppWiringTrayLiveQuestionAndApproval(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	rillDir := filepath.Join(fakeHome, "rillmap")
	buildStage2RillmapRepo(t, rillDir)

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	wAsk := newDaemonWindow(t, hubVC, "Rillmap", "Tile cache", rillDir, `sleep 60`, 1)
	wApprove := newDaemonWindow(t, hubVC, "Rillmap", "Index builder", rillDir, `sleep 60`, 1)

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	var notifs []mygo.NotificationOptions
	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
		SendNotif: func(o mygo.NotificationOptions) error {
			notifs = append(notifs, o)
			return nil
		},
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	ttTray := ui.NewTesterWith(func() {
		a.uiCtx = ui.Current()
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.Align(s.Center), s.Justify(s.Center), s.Padding(16))
		a.trayCtrl.View()
	}, 440, 620, ui.TesterOptions{Dark: true})
	t.Cleanup(ttTray.Close)

	ttTray.Frame()
	a.Attach(a.uiCtx, cl, hubSock)

	askAns := askRemoteOrLocal(t, hubSock, "Rillmap", wAsk, "When should a tile expire?", []string{"15 minutes", "1 hour", "1 day"})
	stageWaitUntil(t, ttTray, 10*time.Second, "live question appears in Tray with its own options", func() bool {
		a.ag.RefreshNow()
		return ttTray.HasText("When should a tile expire?") && ttTray.HasText("15 minutes") && ttTray.HasText("1 hour") && ttTray.HasText("1 day")
	})
	if ttTray.HasText("Allow") || ttTray.HasText("Deny") {
		t.Fatalf("question showed Allow/Deny instead of its own options: %q", ttTray.Texts())
	}

	if err := ttTray.Click("1 hour Tile cache"); err != nil {
		t.Fatalf("click question option in tray: %v", err)
	}
	select {
	case ans := <-askAns:
		if ans != "1 hour" {
			t.Fatalf("daemon received ask answer %q, want %q", ans, "1 hour")
		}
	case <-time.After(6 * time.Second):
		t.Fatal("timed out waiting for tray question answer at real daemon")
	}

	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "Rillmap",
		"window":  wApprove,
		"harness": "claude-code",
		"state":   "needs_input",
		"kind":    "approval",
		"message": "approve Bash: go test ./internal/tiles",
	}); err != nil {
		t.Fatalf("set-agent-state for approval: %v", err)
	}
	approveAns := requestApprovalAsync(t, hubSock, "Rillmap", wApprove, "approve Bash: go test ./internal/tiles")
	stageWaitUntil(t, ttTray, 10*time.Second, "live approval appears in Tray with Allow and Deny", func() bool {
		select {
		case early := <-approveAns:
			t.Fatalf("request-approval returned before Tray answered: %s", early)
		default:
		}
		a.ag.RefreshNow()
		hasHold := false
		for _, r := range a.ag.Rows.Peek() {
			if r.Window == wApprove && r.Item != nil && r.Item.RequestID != "" {
				hasHold = true
				break
			}
		}
		return hasHold && ttTray.HasText("approve Bash: go test ./internal/tiles") && ttTray.HasText("Allow") && ttTray.HasText("Deny")
	})
	if err := ttTray.Click("Allow Index builder"); err != nil {
		t.Fatalf("click Allow in tray: %v", err)
	}
	appDeadline := time.Now().Add(6 * time.Second)
	answered := ""
	for time.Now().Before(appDeadline) && answered == "" {
		ttTray.Frame()
		select {
		case dec := <-approveAns:
			answered = dec
		default:
		}
	}
	if answered != "once" {
		t.Fatalf("daemon approval answer=%q (want once); trayStatus=%q agStatus=%q", answered, a.trayCtrl.Status.Peek(), a.ag.StatusText.Peek())
	}
	if len(notifs) < 2 {
		t.Fatalf("expected live notifications for question and approval, got %d", len(notifs))
	}
}

func TestAppWiringStageHunkTwoHunksRealDaemon(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	rillDir := filepath.Join(fakeHome, "rillmap")
	buildStage2RillmapRepo(t, rillDir)

	var baseLines strings.Builder
	baseLines.WriteString("package tiles\n\n")
	baseLines.WriteString("const alpha = 1\n")
	for i := 1; i <= 14; i++ {
		baseLines.WriteString("var pad" + string(rune('A'+i-1)) + " = 0\n")
	}
	baseLines.WriteString("const omega = 1\n")
	multiPath := filepath.Join(rillDir, "internal/tiles/multi.go")
	if err := os.WriteFile(multiPath, []byte(baseLines.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, rillDir, "add", "internal/tiles/multi.go")
	runGit(t, rillDir, "commit", "-m", "add multi.go")

	changed := strings.Replace(baseLines.String(), "const alpha = 1", "const alpha = 2", 1)
	changed = strings.Replace(changed, "const omega = 1", "const omega = 9", 1)
	if err := os.WriteFile(multiPath, []byte(changed), 0o644); err != nil {
		t.Fatal(err)
	}

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
		SendNotif: func(mygo.NotificationOptions) error { return nil },
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		a.View()
	}, 1440, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	cl.OnEvent(func(m proto.Message) {
		if a.uiCtx != nil {
			a.uiCtx.Post(func() { a.st.Event(m) })
		}
	})
	tt.Frame()
	a.Attach(a.uiCtx, cl, hubSock)
	cl.Go("subscribe", nil, nil)

	stageWaitUntil(t, tt, 8*time.Second, "Rillmap connected", func() bool {
		return tt.HasText("Rillmap") && a.st.Selected.Peek() != "" && tt.HasText("Review")
	})
	if err := tt.Click("Review"); err != nil {
		t.Fatalf("click Review: %v", err)
	}
	stageWaitUntil(t, tt, 8*time.Second, "multi.go appears in Review", func() bool {
		d := a.Review().Diff.Peek()
		return d != nil && d.FileByPath("internal/tiles/multi.go") != nil
	})
	a.Review().SelectedFile.Set("internal/tiles/multi.go")
	stageWaitUntil(t, tt, 6*time.Second, "two hunks loaded for multi.go", func() bool {
		f := a.Review().Diff.Peek().FileByPath("internal/tiles/multi.go")
		return f != nil && len(f.Hunks) == 2 && tt.HasText("Stage hunk")
	})

	if err := tt.Click("Stage hunk"); err != nil {
		t.Fatalf("click Stage hunk: %v", err)
	}
	stageWaitUntil(t, tt, 6*time.Second, "first hunk staged through real daemon", func() bool {
		return tt.HasText("Unstage hunk") && tt.HasText("Staged hunk.")
	})

	cachedDiff, err := exec.Command("git", "-C", rillDir, "diff", "--cached", "--", "internal/tiles/multi.go").CombinedOutput()
	if err != nil {
		t.Fatalf("git diff --cached: %v\n%s", err, cachedDiff)
	}
	unstagedDiff, err := exec.Command("git", "-C", rillDir, "diff", "--", "internal/tiles/multi.go").CombinedOutput()
	if err != nil {
		t.Fatalf("git diff: %v\n%s", err, unstagedDiff)
	}
	if !strings.Contains(string(cachedDiff), "+const alpha = 2") || strings.Contains(string(cachedDiff), "+const omega = 9") {
		t.Fatalf("index must contain only hunk 1, got:\n%s", string(cachedDiff))
	}
	if !strings.Contains(string(unstagedDiff), "+const omega = 9") || strings.Contains(string(unstagedDiff), "+const alpha = 2") {
		t.Fatalf("working tree diff must still contain only hunk 2, got:\n%s", string(unstagedDiff))
	}
}

func TestAppWiringStaleQuestionAndApprovalRefused(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	rillDir := filepath.Join(fakeHome, "rillmap")
	buildStage2RillmapRepo(t, rillDir)

	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "Rillmap", "cwd": rillDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	wAsk := newDaemonWindow(t, hubVC, "Rillmap", "Tile cache", rillDir, `sleep 60`, 1)
	wApp := newDaemonWindow(t, hubVC, "Rillmap", "Index builder", rillDir, `sleep 60`, 1)

	cl, err := client.Connect(true)
	if err != nil {
		t.Fatalf("client.Connect: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	a := newApp(appOptions{
		Prefs:     testPrefs(),
		Config:    config.DefaultConfig(),
		LocalName: "This Mac",
		Quit:      func() {},
		SendNotif: func(mygo.NotificationOptions) error { return nil },
	})
	t.Cleanup(func() {
		a.Detach()
		slot.Register(slot.Terminal, nil)
		slot.Register(slot.Browser, nil)
	})

	ttTray := ui.NewTesterWith(func() {
		a.uiCtx = ui.Current()
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.Align(s.Center), s.Justify(s.Center), s.Padding(16))
		a.trayCtrl.View()
	}, 440, 620, ui.TesterOptions{Dark: true})
	t.Cleanup(ttTray.Close)

	ttTray.Frame()
	a.Attach(a.uiCtx, cl, hubSock)

	ask1 := askRemoteOrLocal(t, hubSock, "Rillmap", wAsk, "First question?", []string{"Option A", "Option B"})
	stageWaitUntil(t, ttTray, 8*time.Second, "first question shown in Tray", func() bool {
		a.ag.RefreshNow()
		return ttTray.HasText("First question?") && ttTray.HasText("Option A")
	})

	var askRowKey string
	var ask1Item *dc.AttentionItem
	for _, r := range a.ag.Rows.Peek() {
		if r.Window == wAsk {
			askRowKey = r.Key
			ask1Item = r.Item
			break
		}
	}
	errCh := make(chan error, 1)
	a.ag.AnswerRow(askRowKey, "not-a-valid-option", -1, func(err error) { errCh <- err })
	var unknownErr error
	dl := time.Now().Add(4 * time.Second)
	for time.Now().Before(dl) && unknownErr == nil {
		ttTray.Frame()
		select {
		case unknownErr = <-errCh:
		default:
		}
	}
	if unknownErr == nil {
		t.Fatal("AnswerRow accepted unknown choice instead of returning an error")
	}
	select {
	case ans := <-ask1:
		t.Fatalf("unknown choice sent answer %q to daemon", ans)
	default:
	}

	if err := a.ag.Remote("").AnswerAsk(*ask1Item, "Option B"); err != nil {
		t.Fatalf("dismiss ask1 on daemon: %v", err)
	}
	<-ask1
	ask2 := askRemoteOrLocal(t, hubSock, "Rillmap", wAsk, "Second question?", []string{"Option A", "Option C"})
	stageWaitUntil(t, nil, 6*time.Second, "second question active on daemon", func() bool {
		raw, _ := hubVC.Call("list-attention", nil)
		return strings.Contains(string(raw), "Second question?")
	})

	if err := ttTray.Click("Option A Tile cache"); err != nil {
		t.Fatalf("click stale Option A in Tray: %v", err)
	}
	stageWaitUntil(t, ttTray, 6*time.Second, "Tray refuses stale question click", func() bool {
		return strings.Contains(a.trayCtrl.Status.Peek(), agents.ErrQuestionChanged.Error())
	})
	select {
	case ans := <-ask2:
		t.Fatalf("stale Tray click answered new question with %q", ans)
	default:
	}
	a.ag.RefreshNow()
	for _, r := range a.ag.Rows.Peek() {
		if r.Window == wAsk && r.Item != nil {
			_ = a.ag.Remote("").AnswerAsk(*r.Item, "Option C")
		}
	}
	<-ask2

	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "Rillmap",
		"window":  wApp,
		"harness": "claude-code",
		"state":   "needs_input",
		"kind":    "approval",
		"message": "approve Bash: echo first",
	}); err != nil {
		t.Fatalf("set-agent-state approval 1: %v", err)
	}
	app1 := requestApprovalAsync(t, hubSock, "Rillmap", wApp, "approve Bash: echo first")
	stageWaitUntil(t, ttTray, 8*time.Second, "first approval shown in Tray", func() bool {
		a.ag.RefreshNow()
		for _, r := range a.ag.Rows.Peek() {
			if r.Window == wApp && r.Item != nil && r.Item.RequestID != "" {
				return ttTray.HasText("approve Bash: echo first") && ttTray.HasText("Allow")
			}
		}
		return false
	})

	var app1ReqID string
	for _, r := range a.ag.Rows.Peek() {
		if r.Window == wApp && r.Item != nil {
			app1ReqID = r.Item.RequestID
		}
	}
	if err := a.ag.Remote("").CallHuman("reply-approval", map[string]any{"request_id": app1ReqID, "decision": "deny"}, nil); err != nil {
		t.Fatalf("clear approval 1 on daemon: %v", err)
	}
	<-app1
	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "Rillmap",
		"window":  wApp,
		"harness": "claude-code",
		"state":   "needs_input",
		"kind":    "approval",
		"message": "approve Bash: rm -rf /tmp/danger",
	}); err != nil {
		t.Fatalf("set-agent-state approval 2: %v", err)
	}
	app2 := requestApprovalAsync(t, hubSock, "Rillmap", wApp, "approve Bash: rm -rf /tmp/danger")
	stageWaitUntil(t, nil, 6*time.Second, "second approval active on daemon", func() bool {
		raw, _ := hubVC.Call("list-attention", nil)
		return strings.Contains(string(raw), "rm -rf /tmp/danger")
	})

	if err := ttTray.Click("Allow Index builder"); err != nil {
		t.Fatalf("click stale Allow in Tray: %v", err)
	}
	stageWaitUntil(t, ttTray, 6*time.Second, "Tray refuses stale approval click", func() bool {
		return strings.Contains(a.trayCtrl.Status.Peek(), agents.ErrQuestionChanged.Error())
	})
	select {
	case dec := <-app2:
		t.Fatalf("stale Tray click answered new approval with %q", dec)
	default:
	}

	ttAg := ui.NewTesterWith(func() {
		a.uiCtx = ui.Current()
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		a.ag.View()
	}, 1188, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(ttAg.Close)
	stageWaitUntil(t, ttAg, 6*time.Second, "Agents card shows approval 2", func() bool {
		a.ag.RefreshNow()
		for _, r := range a.ag.Rows.Peek() {
			if r.Window == wApp && r.Item != nil && r.Item.RequestID != "" {
				a.ag.Select(r.Key)
				return ttAg.HasText("rm -rf /tmp/danger") && ttAg.HasText("Allow once")
			}
		}
		return false
	})
	ttAg.Advance(agents.AskSettle)
	ttAg.Frame()

	var app2ReqID string
	for _, r := range a.ag.Rows.Peek() {
		if r.Window == wApp && r.Item != nil {
			app2ReqID = r.Item.RequestID
		}
	}
	if err := a.ag.Remote("").CallHuman("reply-approval", map[string]any{"request_id": app2ReqID, "decision": "deny"}, nil); err != nil {
		t.Fatalf("clear approval 2 on daemon: %v", err)
	}
	<-app2
	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "Rillmap",
		"window":  wApp,
		"harness": "claude-code",
		"state":   "needs_input",
		"kind":    "approval",
		"message": "approve Bash: third command",
	}); err != nil {
		t.Fatalf("set-agent-state approval 3: %v", err)
	}
	app3 := requestApprovalAsync(t, hubSock, "Rillmap", wApp, "approve Bash: third command")
	stageWaitUntil(t, nil, 6*time.Second, "third approval active on daemon", func() bool {
		raw, _ := hubVC.Call("list-attention", nil)
		return strings.Contains(string(raw), "third command")
	})

	if err := ttAg.Click("Allow once"); err != nil {
		t.Fatalf("click stale Allow once in Agents view: %v", err)
	}
	stageWaitUntil(t, ttAg, 6*time.Second, "Agents question card refuses stale click", func() bool {
		return strings.Contains(a.ag.StatusText.Peek(), agents.ErrQuestionChanged.Error())
	})
	select {
	case dec := <-app3:
		t.Fatalf("stale Agents card click answered new approval with %q", dec)
	default:
	}
}

func TestReviewUsesSelectedAgent(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "Local", Quit: func() {}})
	defer slot.Register(slot.Terminal, nil)
	defer slot.Register(slot.Browser, nil)
	defer slot.Register(slot.TML, nil)
	defer a.Detach()
	a.st.Apply(motionState(1, false))
	other := motionState(1, false)
	ss := &other.Sessions[0]
	ss.ID = "remote"
	ss.Panes = nil
	ss.Pane = proto.Pane{}
	ss.Layout = nil
	a.st.ApplyHost("lab", other)
	a.ag.Rows.Set([]agents.Row{
		{Key: "first", Session: "Rillmap", Window: "p1", Name: "first"},
		{Key: "chosen", Host: "lab", Session: "Rillmap", Window: "build", Name: "chosen"},
	})
	a.ag.Select("chosen")
	loaded := make(chan changes.LoadRequest, 1)
	a.reviewScreen = changes.NewReviewScreen(changes.ReviewOptions{
		Post:     func(func()) {},
		LoadDiff: func(_ context.Context, req changes.LoadRequest) (*review.Diff, error) { loaded <- req; return nil, nil },
	})
	a.ag.OnReview()
	select {
	case req := <-loaded:
		if a.st.Selected.Peek() != "remote" || req.Host != "lab" || req.Session != "Rillmap" || req.Window != "build" || a.Review().AgentTarget.Peek() != "chosen" {
			t.Fatalf("review request %+v, recipient %q", req, a.Review().AgentTarget.Peek())
		}
	case <-time.After(time.Second):
		t.Fatal("the review did not load")
	}
}

func TestInboxRevealsWaitingAgent(t *testing.T) {
	a := newApp(appOptions{Prefs: testPrefs(), Config: config.DefaultConfig(), LocalName: "Local", Quit: func() {}})
	defer slot.Register(slot.Terminal, nil)
	defer slot.Register(slot.Browser, nil)
	defer slot.Register(slot.TML, nil)
	defer a.Detach()
	a.ag.Rows.Set([]agents.Row{
		{Key: "worker", Group: appui.GroupWorking},
		{Key: "waiting", Group: appui.GroupNeeds},
	})
	a.ag.Select("worker")
	a.ag.Query.Set("worker")
	a.ag.Filter.Set("working")
	a.ag.ActiveTab.Set("artifacts")
	a.openInbox()
	if a.mode.Peek() != "agents" || a.ag.Selected.Peek() != "waiting" || a.ag.Query.Peek() != "" || a.ag.Filter.Peek() != "needs" || a.ag.ActiveTab.Peek() != "conversation" {
		t.Fatal("Inbox hid the waiting agent")
	}
	a.ag.SelectedOption.Set(1)
	a.openInbox()
	if a.ag.SelectedOption.Peek() != 1 {
		t.Fatal("opening Inbox reset the pending answer")
	}
}

func TestFontSizeResizesLiveTerminal(t *testing.T) {
	hub, _, home := startStageDaemons(t)
	vc := dialVC(t, hub)
	if _, err := vc.Call("new-session", map[string]any{"name": "Font", "cwd": home}); err != nil {
		t.Fatal(err)
	}
	p := &parityRig{t: t, hub: hub}
	p.mount(true)
	p.selectName("Font", 1)
	pane := p.panes.Pane(p.data().Focus)
	p.wait("terminal grid", func() bool {
		if pane.Terminal() == nil {
			return false
		}
		_, _, ok := pane.Terminal().RowMetrics()
		return ok
	})
	term := pane.Terminal()
	h, _, _ := term.RowMetrics()
	set := p.pr.Settings.Peek().Clone()
	set.FontSize *= 2
	p.pr.Settings.Set(set)
	p.wait("larger terminal text", func() bool {
		got, _, ok := term.RowMetrics()
		return ok && got > h
	})
	if pane.Terminal() != term {
		t.Fatal("the font change replaced the terminal")
	}
}
