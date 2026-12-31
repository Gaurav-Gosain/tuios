//go:build linux || darwin

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/desktop"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

func saveStage4Shot(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("GUIOS2_STAGE4_SHOTS")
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

func TestStage4Gap1DesktopMenuTrayNotifications(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "menu-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "menu-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	winID := newDaemonWindow(t, hubVC, "menu-demo", "build-bot", workDir, "sleep 60", 1)
	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "menu-demo",
		"window":  winID,
		"harness": "claude",
		"state":   "working",
		"message": "Checking cache settings",
	}); err != nil {
		t.Fatalf("set-agent-state: %v", err)
	}

	a, tt, _ := startAppForStage3(t, hubSock, true)
	fakePlat := &desktop.Fake{}
	a.InstallDesktop(fakePlat)

	if len(fakePlat.Menu.Sections) < 4 {
		t.Fatalf("expected OS menu bar with >=4 sections, got %d", len(fakePlat.Menu.Sections))
	}
	if !fakePlat.TrayAttached || fakePlat.TrayCtrl == nil {
		t.Fatalf("expected tray controller attached to desktop platform")
	}

	stageWaitUntil(t, tt, 6*time.Second, "local session in store", func() bool {
		return len(a.st.Sessions.Peek()) > 0
	})

	if !fakePlat.ClickMenuItem("changes.toggle") {
		t.Fatalf("could not click Session -> Review menu item")
	}
	tt.Frame()
	if got := a.mode.Peek(); got != "review" {
		t.Fatalf("expected mode review after menu click, got %q", got)
	}

	if !fakePlat.ClickMenuItem("navigator.open") {
		t.Fatalf("could not click Session -> Pane navigator menu item")
	}
	tt.Frame()
	if !tt.HasText("menu-demo") {
		t.Fatalf("expected pane navigator to show session menu-demo")
	}

	answerCh := make(chan string, 1)
	go func() {
		vc := dialVC(t, hubSock)
		out, err := vc.Call("ask-human", map[string]any{
			"session":  "menu-demo",
			"window":   winID,
			"question": "Cache TTL for preview?",
			"options":  []string{"15 minutes", "1 hour"},
			"timeout":  15000,
		})
		if err != nil {
			answerCh <- "ERR:" + err.Error()
			return
		}
		var res struct {
			Answer string `json:"answer"`
		}
		_ = json.Unmarshal(out, &res)
		answerCh <- res.Answer
	}()

	var itemID string
	stageWaitUntil(t, tt, 6*time.Second, "tray item with options", func() bool {
		a.ag.RefreshNow()
		for _, it := range a.trayCtrl.Items.Peek() {
			if strings.Contains(it.Summary, "Cache TTL") {
				itemID = it.ID
				return len(it.Options) == 2
			}
		}
		return false
	})

	fakePlat.FireNotificationAction(itemID, "opt:1", "")
	select {
	case ans := <-answerCh:
		if ans != "1 hour" {
			t.Fatalf("expected daemon to receive '1 hour' from OS notification action, got %q", ans)
		}
	case <-time.After(6 * time.Second):
		t.Fatalf("timed out waiting for wait-for-answer after notification action")
	}

	answerCh2 := make(chan string, 1)
	go func() {
		vc := dialVC(t, hubSock)
		out, err := vc.Call("ask-human", map[string]any{
			"session":  "menu-demo",
			"window":   winID,
			"question": "Deploy staging build?",
			"options":  []string{"Yes", "No"},
			"timeout":  15000,
		})
		if err != nil {
			answerCh2 <- "ERR:" + err.Error()
			return
		}
		var res struct {
			Answer string `json:"answer"`
		}
		_ = json.Unmarshal(out, &res)
		answerCh2 <- res.Answer
	}()

	var itemID2 string
	stageWaitUntil(t, tt, 6*time.Second, "second tray item", func() bool {
		a.ag.RefreshNow()
		for _, it := range a.trayCtrl.Items.Peek() {
			if strings.Contains(it.Summary, "Deploy staging") {
				itemID2 = it.ID
				return true
			}
		}
		return false
	})

	a.openMode("")
	tt.Frame()
	fakePlat.FireNotificationClick(itemID2)
	tt.Frame()
	if got := a.mode.Peek(); got != "agents" {
		t.Fatalf("expected notification click to open agents mode, got %q", got)
	}
	fakePlat.FireNotificationAction(itemID2, "opt:0", "")
	select {
	case ans := <-answerCh2:
		if ans != "Yes" {
			t.Fatalf("expected second answer 'Yes', got %q", ans)
		}
	case <-time.After(6 * time.Second):
		t.Fatalf("timed out waiting for second answer")
	}
}

func TestStage4Gap3FilesInlineEditAndQuickLook(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "files-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	notePath := filepath.Join(workDir, "notes.txt")
	if err := os.WriteFile(notePath, []byte("initial line\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "files-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "session in store", func() bool {
		return len(a.st.Sessions.Peek()) > 0
	})

	a.openMode("files")
	tt.Frame()
	a.Files().OpenFile(notePath)
	stageWaitUntil(t, tt, 5*time.Second, "file loaded", func() bool {
		return tt.HasText("initial line")
	})

	a.Files().StartEdit()
	a.Files().EditText.Set("edited from guios2 inline editor\n")
	tt.Frame()
	saveStage4Shot(t, tt, "files-edit-dark.png")

	if err := tt.Click("Save file"); err != nil {
		t.Fatalf("click Save file: %v", err)
	}
	stageWaitUntil(t, tt, 5*time.Second, "file saved on disk", func() bool {
		b, rerr := os.ReadFile(notePath)
		return rerr == nil && strings.Contains(string(b), "edited from guios2 inline editor")
	})

	a.openQuickLook(notePath)
	tt.Frame()
	if !a.lookMounted.Peek() || a.lookPanel == nil {
		t.Fatalf("expected Quick Look panel to mount for %s", notePath)
	}
}

func TestStage4Gap4PopupAndTMLSurface(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "tml-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "tml-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}

	a, tt, cl := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "session connected to real daemon", func() bool {
		return len(a.st.Sessions.Peek()) > 0 && !tt.HasText("Connecting to the tuios daemon.")
	})
	if !cl.ActsAsPerson() {
		t.Fatalf("expected attached guios2 client to register presence with draws_popups")
	}

	doc := `<tml version="1" title="Approval Inspector">
  <state>{"build": "2026.12.31", "passed": 412, "hosts": 2, "commit": "bdfa3158f"}</state>
  <card title="Production deploy checklist" meta="main">
    <text>Staging checks passed for build <b>{state.build}</b> on <c role="accent">{state.hosts} hosts</c>.</text>
    <kv>
      <item k="Commit" v="{state.commit}"/>
      <item k="Targets" v="This Mac, juniper-lab"/>
      <item k="Migrations" v="0 pending"/>
    </kv>
    <row gap="3">
      <stat label="passed" value="{state.passed}" role="success"/>
      <stat label="failed" value="0" role="mute"/>
    </row>
    <row gap="2">
      <button key="a" on-press="close('approved')">Approve release</button>
      <button key="c" on-press="close('cancelled')">Cancel</button>
    </row>
  </card>
</tml>`

	type openRes struct {
		val string
		err error
	}
	resCh := make(chan openRes, 1)
	go func() {
		vc := dialVC(t, hubSock)
		raw, err := vc.Call("tml-open", map[string]any{
			"session": "tml-demo",
			"target":  "popup",
			"doc":     doc,
			"wait":    true,
		})
		if err != nil {
			resCh <- openRes{err: err}
			return
		}
		var out struct {
			Value string `json:"value"`
		}
		_ = json.Unmarshal(raw, &out)
		resCh <- openRes{val: out.Value}
	}()

	var openErr error
	stageWaitUntil(t, tt, 4*time.Second, "real TML popup rendered content and button", func() bool {
		select {
		case r := <-resCh:
			openErr = r.err
			t.Fatalf("tml-open returned early: val=%q err=%v texts=%q", r.val, r.err, tt.Texts())
		default:
		}
		return tt.HasText("Approval Inspector") &&
			tt.HasText("Production deploy checklist") &&
			tt.HasText("Approve release") &&
			!tt.HasText("Connecting to the tuios daemon.")
	})
	_ = openErr

	saveStage4Shot(t, tt, "popup-tml-dark.png")

	if err := tt.Click("Approve release"); err != nil {
		rBtn, okBtn := tt.Find("Approve release")
		rPop, okPop := tt.Find("Popup Approval Inspector")
		rSurf, okSurf := tt.Find("Surface")
		t.Fatalf("click Approve release: %v (btn=%+v/%v pop=%+v/%v surf=%+v/%v anim=%v)", err, rBtn, okBtn, rPop, okPop, rSurf, okSurf, tt.Animating())
	}

	var got openRes
	gotRes := false
	stageWaitUntil(t, tt, 8*time.Second, "tml-open wait resolved with approved", func() bool {
		select {
		case got = <-resCh:
			gotRes = true
			return true
		default:
			return false
		}
	})
	if !gotRes || got.err != nil {
		t.Fatalf("tml-open failed: %v", got.err)
	}
	if got.val != "approved" {
		t.Fatalf("expected tml-open to return 'approved', got %q", got.val)
	}
	stageWaitUntil(t, tt, 6*time.Second, "popup closed after pressing Approve release", func() bool {
		return !tt.HasText("Production deploy checklist")
	})
}

func TestStage4Gap2AgentsBoardMailArtifactsAttachmentsSnooze(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "fleet-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "fleet-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	winID := newDaemonWindow(t, hubVC, "fleet-demo", "api-worker", workDir, "sleep 60", 1)
	if _, err := hubVC.Call("set-agent-state", map[string]any{
		"session": "fleet-demo",
		"window":  winID,
		"harness": "claude",
		"state":   "working",
		"message": "Running schema migrations",
	}); err != nil {
		t.Fatalf("set-agent-state: %v", err)
	}

	if _, err := hubVC.Call("send-agent-message", map[string]any{
		"session": "fleet-demo",
		"to":      "human",
		"from":    winID,
		"subject": "Schema ready",
		"text":    "All migrations passed local checks.",
	}); err != nil {
		t.Fatalf("send-agent-message to human: %v", err)
	}

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "agent row in fleet", func() bool {
		a.ag.RefreshNow()
		return len(a.ag.Rows.Peek()) > 0
	})

	a.openMode("agents")
	tt.Frame()

	a.ag.OpenViewMode("board")
	tt.Frame()
	if !tt.HasText("Agents board") || !tt.HasText("api-worker") {
		t.Fatalf("expected board view to display Agents board and api-worker")
	}
	saveStage4Shot(t, tt, "agents-board-dark.png")

	a.ag.OpenViewMode("mail")
	stageWaitUntil(t, tt, 5*time.Second, "human mail loaded", func() bool {
		return len(a.ag.MailItems.Peek()) > 0
	})
	tt.Frame()
	if !tt.HasText("Schema ready") {
		t.Fatalf("expected human mail subject 'Schema ready' in mail view")
	}

	a.ag.OpenViewMode("list")
	row, ok := a.ag.SelectedRow()
	if !ok {
		t.Fatalf("expected selected agent row")
	}
	a.ag.ActiveTab.Set("artifacts")
	a.ag.LoadArtifacts(row)
	stageWaitUntil(t, tt, 5*time.Second, "artifacts query finished", func() bool {
		return !a.ag.ArtifactsLoading.Peek()
	})
	if errMsg := a.ag.ArtifactsErr.Peek(); errMsg != "" {
		t.Fatalf("artifact-list returned error: %s", errMsg)
	}

	a.ag.ActiveTab.Set("conversation")
	a.ag.AddAttachment("internal/api/routes.go")
	a.ag.InsertMention("README.md")
	a.ag.ReplyText.Set(a.ag.ReplyText.Peek() + "check handler")
	var sendDone bool
	var sendErr error
	a.ag.SendReply(func(err error) {
		sendErr = err
		sendDone = true
	})
	stageWaitUntil(t, tt, 5*time.Second, "SendReply finished", func() bool {
		return sendDone
	})
	if sendErr != nil {
		t.Fatalf("SendReply with attachment and mention failed: %v", sendErr)
	}
	if len(a.ag.Attachments.Peek()) != 0 {
		t.Fatalf("expected attachments cleared after SendReply")
	}

	answerDone := make(chan struct{})
	go func() {
		defer close(answerDone)
		vc := dialVC(t, hubSock)
		_, _ = vc.Call("ask-human", map[string]any{
			"session":  "fleet-demo",
			"window":   winID,
			"question": "Pause rollout?",
			"options":  []string{"Continue", "Stop"},
			"timeout":  10000,
		})
	}()

	stageWaitUntil(t, tt, 6*time.Second, "agent waiting for answer", func() bool {
		a.ag.RefreshNow()
		return a.ag.NeedsCount.Peek() >= 1
	})
	a.ag.SnoozeRow(row.Key, 15*time.Minute)
	tt.Frame()
	if a.ag.NeedsCount.Peek() != 0 {
		t.Fatalf("expected NeedsCount 0 after SnoozeRow, got %d", a.ag.NeedsCount.Peek())
	}
	a.ag.UnsnoozeRow(row.Key)
	tt.Frame()
	if a.ag.NeedsCount.Peek() < 1 {
		t.Fatalf("expected NeedsCount >= 1 after UnsnoozeRow, got %d", a.ag.NeedsCount.Peek())
	}

	a.ag.SetSeedConversation(row.Key, []appui.Entry{{Kind: "assistant", Text: "Done."}})
	a.ag.AnswerRow(row.Key, "Continue", 0, nil)
	stageWaitUntil(t, tt, 5*time.Second, "ask-human answered", func() bool {
		select {
		case <-answerDone:
			return true
		default:
			return false
		}
	})
}

func TestStage4Gap6NavigatorScrollbackEnded(t *testing.T) {
	hubSock, _, fakeHome := startStageDaemons(t)
	workDir := filepath.Join(fakeHome, "nav-demo")
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	hubVC := dialVC(t, hubSock)
	if _, err := hubVC.Call("new-session", map[string]any{"name": "nav-demo", "cwd": workDir}); err != nil {
		t.Fatalf("new-session: %v", err)
	}
	winID := newDaemonWindow(t, hubVC, "nav-demo", "shell", workDir, "printf 'STAGE4_SCROLL_ALPHA\\nSTAGE4_SCROLL_ERROR_42\\n'; sleep 60", 1)
	_, _ = hubVC.Call("focus-window", map[string]any{"session": "nav-demo", "window": winID})

	a, tt, _ := startAppForStage3(t, hubSock, true)
	stageWaitUntil(t, tt, 6*time.Second, "session and pane ready", func() bool {
		ids := a.st.Sessions.Peek()
		if len(ids) == 0 {
			return false
		}
		ss := a.st.Session(ids[0])
		return ss != nil && len(ss.Panes.Peek()) > 0
	})

	a.ended.Set([]proto.Conversation{
		{Agent: "claude", ID: "conv-1", Title: "Refactor cache layer", Name: "cache-work"},
	})
	tt.Frame()
	if !tt.HasText("Ended") || !tt.HasText("Refactor cache layer") {
		t.Fatalf("expected Ended section in sidebar with Refactor cache layer")
	}

	a.ch.reg.Run(actions.Entry{ID: "navigator.open"})
	tt.Frame()
	if !tt.HasText("nav-demo") {
		t.Fatalf("expected navigator overlay to list nav-demo")
	}
	saveStage4Shot(t, tt, "navigator-dark.png")
	tt.Key(0, ui.KeyEscape)
	tt.Frame()

	a.ch.reg.Run(actions.Entry{ID: "scrollback.open"})
	stageWaitUntil(t, tt, 6*time.Second, "scrollback captured marker", func() bool {
		if a.scrollBrowser == nil {
			return false
		}
		if !strings.Contains(a.scrollBrowser.FilteredText(), "STAGE4_SCROLL_ERROR_42") {
			a.scrollBrowser.Reload()
			return false
		}
		return true
	})
	a.scrollBrowser.Query.Set("ERROR_42")
	tt.Frame()
	if vis := a.scrollBrowser.Filtered(); len(vis) == 0 {
		t.Fatalf("expected scrollback filter to match ERROR_42")
	}
	saveStage4Shot(t, tt, "scrollback-dark.png")
}
