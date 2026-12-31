//go:build linux || darwin

package agents

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

type pipeTransport struct {
	r *os.File
	w *os.File
}

func (p *pipeTransport) Read(b []byte) (int, error)  { return p.r.Read(b) }
func (p *pipeTransport) Write(b []byte) (int, error) { return p.w.Write(b) }
func (p *pipeTransport) Diagnostic() string          { return "" }
func (p *pipeTransport) Close() error {
	e1 := p.r.Close()
	e2 := p.w.Close()
	if e1 != nil {
		return e1
	}
	return e2
}

func startLinkedDaemons(t *testing.T) (hubSocket, farSocket string, hub, far *session.Daemon) {
	t.Helper()
	rtDir := testutil.RuntimeDir(t)
	farSocket = filepath.Join(rtDir, "far.sock")
	hubSocket = filepath.Join(rtDir, "hub.sock")
	t.Setenv("XDG_RUNTIME_DIR", rtDir)
	t.Setenv("TUIOS_SOCKET", hubSocket)

	far = session.NewDaemon(&session.DaemonConfig{
		Version:            "v0.14.0-test",
		SocketPath:         farSocket,
		DisableAutoRestore: true,
	})
	far.SetLinkPolicies(map[string]config.HostConfig{"*": {Allow: config.LinkCapabilities}})
	if err := far.Start(); err != nil {
		t.Fatalf("start far daemon: %v", err)
	}
	t.Cleanup(far.Stop)

	dial := func(_ context.Context, _ federation.Host) (federation.Transport, error) {
		hubR, remoteW, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		remoteR, hubW, err := os.Pipe()
		if err != nil {
			_ = hubR.Close()
			_ = remoteW.Close()
			return nil, err
		}
		hubSide := &pipeTransport{r: hubR, w: hubW}
		farSide := &pipeTransport{r: remoteR, w: remoteW}
		go func() {
			_ = federation.ServeProxyFor(farSide, farSide, func(open federation.StreamOpen) (net.Conn, error) {
				path := session.LinkSocketPath(farSocket)
				if open.Human {
					path = session.LinkHumanSocketPath(farSocket)
				}
				return net.DialTimeout("unix", path, 3*time.Second)
			})
			_ = farSide.Close()
		}()
		return hubSide, nil
	}

	hub = session.NewDaemon(&session.DaemonConfig{
		Version:            "v0.14.0-test",
		SocketPath:         hubSocket,
		DisableAutoRestore: true,
		Hosts:              []federation.Host{{Name: "juniper-lab", Addr: "unused"}},
		HostDial:           dial,
	})
	if err := hub.Start(); err != nil {
		t.Fatalf("start hub daemon: %v", err)
	}
	t.Cleanup(hub.Stop)
	return hubSocket, farSocket, hub, far
}

func waitUntil(t *testing.T, timeout time.Duration, desc string, cond func() bool) {
	t.Helper()
	if cond() {
		return
	}
	tk := time.NewTicker(25 * time.Millisecond)
	defer tk.Stop()
	dl := time.NewTimer(timeout)
	defer dl.Stop()
	for {
		select {
		case <-dl.C:
			t.Fatalf("timed out waiting for %s", desc)
		case <-tk.C:
			if cond() {
				return
			}
		}
	}
}

func createSessionWindow(t *testing.T, socketPath, sessName, winName string) string {
	t.Helper()
	vc, err := session.DialVerbClientAt(socketPath, "v0.14.0-test")
	if err != nil {
		t.Fatalf("dial %s: %v", socketPath, err)
	}
	defer vc.Close()
	if _, err := vc.Call("new-session", map[string]any{"name": sessName}); err != nil {
		t.Fatalf("new-session %s: %v", sessName, err)
	}
	raw, err := vc.Call("new-window", map[string]any{"session": sessName, "name": winName})
	if err != nil {
		t.Fatalf("new-window %s: %v", winName, err)
	}
	var out struct {
		WindowID string `json:"window_id"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || out.WindowID == "" {
		t.Fatalf("new-window response %s: %v", string(raw), err)
	}
	return out.WindowID
}

func askHumanAsync(t *testing.T, socketPath, sessName, winID, question string, opts []string) <-chan string {
	t.Helper()
	ch := make(chan string, 1)
	go func() {
		vc, err := session.DialVerbClientAt(socketPath, "v0.14.0-test")
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		defer vc.Close()
		raw, err := vc.Call("ask-human", map[string]any{
			"session":  sessName,
			"window":   winID,
			"question": question,
			"options":  opts,
			"timeout":  20000,
		})
		if err != nil {
			ch <- "ERR:" + err.Error()
			return
		}
		var out struct {
			Answer string `json:"answer"`
		}
		_ = json.Unmarshal(raw, &out)
		ch <- out.Answer
	}()
	return ch
}

func TestAgentsListsAndAnswersLocalAndRemoteFederationQuestions(t *testing.T) {
	hubSock, farSock, _, _ := startLinkedDaemons(t)

	localWin := createSessionWindow(t, hubSock, "Rillmap", "Tile cache")
	remoteWin := createSessionWindow(t, farSock, "Juniper", "Index builder")

	hubVC, err := session.DialVerbClientAt(hubSock, "v0.14.0-test")
	if err != nil {
		t.Fatalf("dial hub: %v", err)
	}
	t.Cleanup(func() { _ = hubVC.Close() })
	waitUntil(t, 8*time.Second, "federation link up", func() bool {
		raw, err := hubVC.Call("list-hosts", nil)
		if err != nil {
			return false
		}
		var out struct {
			Hosts []struct {
				Host   string `json:"host"`
				Status string `json:"status"`
			} `json:"hosts"`
		}
		if json.Unmarshal(raw, &out) != nil {
			return false
		}
		for _, h := range out.Hosts {
			if h.Host == "juniper-lab" && h.Status == "up" {
				return true
			}
		}
		return false
	})

	localAns := askHumanAsync(t, hubSock, "Rillmap", localWin, "When should a tile expire?", []string{"15 minutes", "1 hour", "1 day"})
	remoteAns := askHumanAsync(t, farSock, "Juniper", remoteWin, "Rebuild the vector index?", []string{"Keep current", "Rebuild now"})

	st := store.New(nil)
	var uiCtx *ui.Context
	ag := New("This Mac", func(fn func()) {
		if uiCtx != nil {
			uiCtx.Post(fn)
		} else {
			fn()
		}
	})
	t.Cleanup(ag.Close)

	tt := ui.NewTesterWith(func() {
		uiCtx = ui.Current()
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill)).Children(func() {
			ag.TopBar(st)
			ag.View()
		})
	}, 1188, 900, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	ag.AttachLocal(hubSock)

	localKey := rowKey("", "Rillmap", localWin)
	remoteKey := rowKey("juniper-lab", "Juniper", remoteWin)

	waitUntil(t, 10*time.Second, "both local and remote questions listed", func() bool {
		ag.RefreshNow()
		tt.Frame()
		hasLocal, hasRemote := false, false
		for _, r := range ag.Rows.Peek() {
			if r.Key == localKey && r.Item != nil {
				hasLocal = true
			}
			if r.Key == remoteKey && r.Item != nil {
				hasRemote = true
			}
		}
		return hasLocal && hasRemote
	})

	ag.SetSeedConversation(localKey, []appui.Entry{
		{ID: "u1", Role: transcriptview.RoleUser, Kind: transcriptview.KindText, Text: "Expire stale tiles on read. Add a test."},
		{ID: "a1", Role: transcriptview.RoleAssistant, Kind: transcriptview.KindText, Text: "The tests pass with a one-hour limit. I need a default for the server."},
	})
	ag.Select(localKey)
	tt.Frame()

	for _, want := range []string{"When should a tile expire?", "15 minutes", "1 hour", "1 day"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in local agent view: %q", want, tt.Texts())
		}
	}
	if tt.HasText("Send answer") {
		t.Fatalf("single-choice question should not show Send answer button")
	}

	if err := tt.Click("1 hour"); err != nil {
		t.Fatalf("early click option: %v", err)
	}
	tt.Frame()
	select {
	case got := <-localAns:
		t.Fatalf("early click before AskSettle answered prematurely with %q", got)
	default:
	}

	tt.Advance(AskSettle)
	tt.Frame()
	if err := tt.Click("1 hour"); err != nil {
		t.Fatalf("one-step click option: %v", err)
	}

	select {
	case got := <-localAns:
		if got != "1 hour" {
			t.Fatalf("local ask-human got %q, want %q", got, "1 hour")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for local ask-human reply")
	}

	ag.Select(remoteKey)
	tt.Frame()

	for _, want := range []string{"juniper-lab", "Rebuild the vector index?", "Keep current", "Rebuild now"} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in remote agent view: %q", want, tt.Texts())
		}
	}

	tt.Advance(AskSettle)
	tt.Frame()
	tt.Key(0, ui.Key2)
	tt.Frame()

	select {
	case got := <-remoteAns:
		if got != "Rebuild now" {
			t.Fatalf("remote federation ask-human got %q, want %q", got, "Rebuild now")
		}
	case <-time.After(8 * time.Second):
		t.Fatal("timed out waiting for remote federation ask-human reply")
	}
}

func TestQuestionCardMultiChoiceAndFreeTextKeepSendButton(t *testing.T) {
	ag := New("This Mac", nil)
	ag.Open.Set(true)
	rows := []Row{
		{
			Key: "/s/multi", Session: "s", Window: "multi", Name: "multi-agent", Machine: "This Mac",
			Group: appui.GroupNeeds, State: dc.AgentNeedsInput,
			Item: &dc.AttentionItem{
				ID: "m1", RequestID: "req-m1", Kind: "multi", Summary: "Pick targets",
				Options: []string{"linux", "darwin", "windows"},
			},
		},
		{
			Key: "/s/free", Session: "s", Window: "free", Name: "free-agent", Machine: "This Mac",
			Group: appui.GroupNeeds, State: dc.AgentNeedsInput,
			Item: &dc.AttentionItem{
				ID: "f1", RequestID: "req-f1", Kind: dc.AttentionAsk, Summary: "Enter tag name",
			},
		},
	}
	ag.Rows.Set(rows)
	ag.Select("/s/multi")

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ag.View()
	}, 1200, 800, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	if !tt.HasText("Send answer") {
		t.Fatalf("multi-choice question missing Send answer button: %q", tt.Texts())
	}

	ag.Select("/s/free")
	tt.Frame()
	if !tt.HasText("Send answer") || !tt.HasText("Enter tag name") {
		t.Fatalf("free-text question missing Send answer button: %q", tt.Texts())
	}
	if _, ok := tt.AccessNamed("Answer text"); !ok {
		t.Fatalf("free-text question missing Answer text input")
	}
}
