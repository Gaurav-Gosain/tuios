package main

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/browser"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/changes"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/compare"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/preview"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/webpreview"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

func (a *app) readReviewIndex(_ context.Context, host, sess, win string) (*review.Index, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return nil, errNoDaemon
	}
	call := func(params map[string]any) ([]review.File, error) {
		var out struct {
			Files []review.File `json:"files"`
		}
		if err := r.Call("review-diff", params, &out); err != nil {
			return nil, err
		}
		return out.Files, nil
	}
	return review.ReadIndex(call, sess, win)
}

func (a *app) listCheckpoints(host, sess, win string) (changes.CheckpointList, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.CheckpointList{}, errNoDaemon
	}
	params := map[string]any{}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	var out struct {
		Enabled     bool                  `json:"enabled"`
		Checkpoints []worktree.Checkpoint `json:"checkpoints"`
	}
	if err := r.Call("list-checkpoints", params, &out); err != nil {
		return changes.CheckpointList{}, err
	}
	return changes.CheckpointList{
		Enabled:     out.Enabled,
		Checkpoints: out.Checkpoints,
	}, nil
}

func (a *app) checkpointDiff(host, sess, win string, n, contextLines int) (*review.Diff, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return nil, errNoDaemon
	}
	if contextLines <= 0 {
		contextLines = changes.DefaultContextLines
	}
	params := map[string]any{
		"n":       n,
		"context": contextLines,
	}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	var out struct {
		Base      string        `json:"base"`
		Files     []review.File `json:"files"`
		Totals    review.Totals `json:"totals"`
		Truncated bool          `json:"truncated"`
	}
	if err := r.Call("checkpoint-diff", params, &out); err != nil {
		return nil, err
	}
	return &review.Diff{
		Base:      out.Base,
		Files:     out.Files,
		Totals:    out.Totals,
		Truncated: out.Truncated,
	}, nil
}

func (a *app) restoreCheckpoint(host, sess, win string, n int) error {
	r := a.ag.Remote(host)
	if r == nil {
		return errNoDaemon
	}
	params := map[string]any{"n": n}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	return r.Call("restore-checkpoint", params, nil)
}

func (a *app) previewCommit(host, sess, win string) (*review.CommitPreview, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return nil, errNoDaemon
	}
	var status review.CommitStatus
	if err := r.Call("ship-status", map[string]any{"session": sess, "window": win, "preview": true}, &status); err != nil {
		return nil, err
	}
	return status.Preview, status.Check(nil)
}

func (a *app) shipCommit(host, sess, win, message string, previous *review.CommitPreview) (changes.ShipResult, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.ShipResult{}, errNoDaemon
	}
	var status review.CommitStatus
	instance, err := r.CallRun("", "ship-status", map[string]any{"session": sess, "window": win, "preview": true}, &status)
	if err != nil {
		return changes.ShipResult{}, err
	}
	if err := status.Check(previous); err != nil {
		return changes.ShipResult{}, err
	}
	params := map[string]any{"message": message, "expected_tree": status.Preview.Tree, "staged": status.Preview.Staged}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	var out struct {
		Branch string `json:"branch"`
		Commit string `json:"commit"`
	}
	if err := r.CallAs(instance, "ship-commit", params, &out); err != nil {
		return changes.ShipResult{}, err
	}
	return changes.ShipResult{
		Branch: out.Branch,
		Commit: out.Commit,
	}, nil
}

func extractShipPreview(err error) (changes.ShipPreview, bool) {
	var verr *dc.VerbCallError
	if !errors.As(err, &verr) || verr.Code != "confirm_required" || verr.Hint == nil {
		return changes.ShipPreview{}, false
	}
	return changes.ShipPreview{
		Lines:        append([]string(nil), verr.Hint.Available...),
		ConfirmToken: verr.Hint.Confirm,
		Summary:      verr.Message,
	}, true
}

func (a *app) shipPushPreview(host, sess, win string) (changes.ShipPreview, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.ShipPreview{}, errNoDaemon
	}
	params := map[string]any{}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	err := r.Call("ship-push", params, nil)
	if prev, ok := extractShipPreview(err); ok {
		return prev, nil
	}
	if err != nil {
		return changes.ShipPreview{}, err
	}
	return changes.ShipPreview{}, errors.New("push did not return a confirmation preview")
}

func (a *app) shipPush(host, sess, win, confirmToken string) (changes.ShipResult, *changes.ShipPreview, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.ShipResult{}, nil, errNoDaemon
	}
	params := map[string]any{"confirm": confirmToken}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	var out struct {
		Branch string `json:"branch"`
		Commit string `json:"commit"`
		Remote string `json:"remote"`
	}
	if err := r.Call("ship-push", params, &out); err != nil {
		if fresh, ok := extractShipPreview(err); ok {
			return changes.ShipResult{}, &fresh, nil
		}
		return changes.ShipResult{}, nil, err
	}
	return changes.ShipResult{
		Branch: out.Branch,
		Commit: out.Commit,
		Remote: out.Remote,
	}, nil, nil
}

func (a *app) shipPRPreview(host, sess, win, title string, draft bool) (changes.ShipPreview, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.ShipPreview{}, errNoDaemon
	}
	params := map[string]any{}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	if title != "" {
		params["title"] = title
	}
	if draft {
		params["draft"] = true
	}
	err := r.Call("ship-pr", params, nil)
	if prev, ok := extractShipPreview(err); ok {
		return prev, nil
	}
	if err != nil {
		return changes.ShipPreview{}, err
	}
	return changes.ShipPreview{}, errors.New("pull request did not return a confirmation preview")
}

func (a *app) shipPR(host, sess, win, title string, draft bool, confirmToken string) (changes.ShipResult, *changes.ShipPreview, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return changes.ShipResult{}, nil, errNoDaemon
	}
	params := map[string]any{"confirm": confirmToken}
	if sess != "" {
		params["session"] = sess
	}
	if win != "" {
		params["window"] = win
	}
	if title != "" {
		params["title"] = title
	}
	if draft {
		params["draft"] = true
	}
	var out struct {
		Branch string `json:"branch"`
		Commit string `json:"commit"`
		Remote string `json:"remote"`
		PR     *struct {
			URL string `json:"url"`
		} `json:"pr"`
	}
	if err := r.Call("ship-pr", params, &out); err != nil {
		if fresh, ok := extractShipPreview(err); ok {
			return changes.ShipResult{}, &fresh, nil
		}
		return changes.ShipResult{}, nil, err
	}
	prURL := ""
	if out.PR != nil {
		prURL = out.PR.URL
	}
	return changes.ShipResult{
		Branch: out.Branch,
		Commit: out.Commit,
		Remote: out.Remote,
		PRURL:  prURL,
	}, nil, nil
}

func (a *app) loadPreviewForSelectedSession() {
	host := ""
	if ss := a.st.Session(a.st.Selected.Peek()); ss != nil {
		if p := a.st.Pane(ss.Focus.Peek()); p != nil {
			host = p.Data.Peek().Host
		}
	}
	a.Preview().Refresh(host, a.selectedSessionName())
}

func (a *app) listPreviewServers(_ context.Context, host, sess string) ([]preview.Server, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return nil, errNoDaemon
	}
	params := map[string]any{}
	if sess != "" {
		params["session"] = sess
	}
	var out struct {
		Supported bool `json:"supported"`
		Ports     []struct {
			Session string `json:"session"`
			Window  string `json:"window"`
			Port    int    `json:"port"`
			Addr    string `json:"addr"`
			Comm    string `json:"comm"`
		} `json:"ports"`
	}
	if err := r.Call("list-ports", params, &out); err != nil {
		return nil, err
	}
	seen := map[int]bool{}
	var srvs []preview.Server
	for _, p := range out.Ports {
		if p.Port <= 0 || seen[p.Port] {
			continue
		}
		seen[p.Port] = true
		srvs = append(srvs, preview.Server{
			Host:    host,
			Session: p.Session,
			Window:  p.Window,
			Port:    p.Port,
			Addr:    p.Addr,
			Comm:    p.Comm,
		})
	}
	sort.Slice(srvs, func(i, j int) bool { return srvs[i].Port < srvs[j].Port })
	return srvs, nil
}

func (a *app) createPreviewPage() (browser.Page, error) {
	if a.newPreviewPage != nil {
		return a.newPreviewPage()
	}
	if a.win == nil || !mygo.WebViewAvailable() {
		return nil, errors.New("no embedded web view is available on this platform")
	}
	return browser.NewPage(a.win, nil)
}

func (a *app) previewSecret(host string, port int) []byte {
	a.mu.Lock()
	if len(a.previewKey) != sha256.Size {
		a.previewKey = make([]byte, sha256.Size)
		_, _ = rand.Read(a.previewKey)
	}
	root := a.previewKey
	a.mu.Unlock()
	h := hmac.New(sha256.New, root)
	_, _ = fmt.Fprintf(h, "%q %d", host, port)
	return h.Sum(nil)
}

func (a *app) openPreviewGateway(_ context.Context, host string, port int) (*webpreview.Gateway, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return nil, errNoDaemon
	}
	return webpreview.Start(webpreview.Options{
		Port:            port,
		Key:             a.previewSecret(host, port),
		AllowAnyWebView: true,
		Dial: func(dctx context.Context) (net.Conn, error) {
			return r.DialPort(dctx, port)
		},
	})
}

func (a *app) fetchPreviewPage(ctx context.Context, host string, port int, pagePath string) (preview.PageResult, error) {
	r := a.ag.Remote(host)
	if r == nil {
		return preview.PageResult{}, errNoDaemon
	}
	if pagePath == "" || !strings.HasPrefix(pagePath, "/") {
		pagePath = "/"
	}
	tr := &http.Transport{
		DialContext: func(dctx context.Context, _, _ string) (net.Conn, error) {
			return r.DialPort(dctx, port)
		},
		DisableKeepAlives: true,
	}
	defer tr.CloseIdleConnections()
	cl := &http.Client{Transport: tr, Timeout: 10 * time.Second}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d%s", port, pagePath), nil)
	if err != nil {
		return preview.PageResult{}, err
	}
	resp, err := cl.Do(req)
	if err != nil {
		return preview.PageResult{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return preview.PageResult{}, err
	}
	title, els := preview.ParsePage(pagePath, body)
	excerpt := strings.TrimSpace(string(body))
	if len(excerpt) > 400 {
		excerpt = excerpt[:400]
	}
	return preview.PageResult{
		StatusCode:  resp.StatusCode,
		ContentType: resp.Header.Get("Content-Type"),
		Path:        pagePath,
		Title:       title,
		Elements:    els,
		RawExcerpt:  excerpt,
	}, nil
}

func (a *app) sendPreviewComment(host, sess, message string) error {
	if sess == "" {
		sess = a.selectedSessionName()
	}
	row, ok := a.ag.FindAgentForSession(host, sess)
	if !ok {
		return errors.New("No agent is running in this session. Your comment was kept.")
	}
	return a.ag.SendMessageTo(row.Key, message)
}

func (a *app) compareVerbs() compare.Verbs {
	a.mu.Lock()
	cl := a.localClient
	a.mu.Unlock()
	if cl != nil {
		return cl
	}
	return remoteCompareVerbs{remote: func() *dc.Remote { return a.ag.Remote("") }}
}

type remoteCompareVerbs struct {
	remote func() *dc.Remote
}

func (v remoteCompareVerbs) LongVerb(name string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	r := v.remote()
	if r == nil {
		return nil, errNoDaemon
	}
	var raw json.RawMessage
	if err := r.Call(name, params, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (a *app) agentLastWords(sessName string) string {
	if row, ok := a.ag.FindAgentForSession("", sessName); ok {
		if s := strings.TrimSpace(row.Preview); s != "" {
			return s
		}
	}
	return ""
}

func (a *app) openCompare() {
	sessName := a.selectedSessionName()
	a.compareView = compare.New(compare.Options{
		Verbs:     a.compareVerbs(),
		Session:   sessName,
		LastWords: a.agentLastWords,
		OnGo: func(target string) bool {
			for _, id := range a.st.Sessions.Peek() {
				if ss := a.st.Session(id); ss != nil && ss.Name.Peek() == target {
					a.st.Select(id)
					a.openMode("")
					return true
				}
			}
			return false
		},
		OnClose: func() { a.openMode("") },
		OnKept: func(text, kept string) {
			if a.notify != nil && text != "" {
				a.notify(text)
			}
			for _, id := range a.st.Sessions.Peek() {
				if ss := a.st.Session(id); ss != nil && ss.Name.Peek() == kept {
					a.st.Select(id)
					break
				}
			}
			a.openMode("")
		},
	})
}

func (a *app) compareTopBar() {
	sessName := func() string {
		if ss := a.st.Session(a.st.Selected.Get()); ss != nil {
			return ss.Name.Get()
		}
		return "Sessions"
	}
	back := func() { a.openMode("") }
	bar := ui.Current().TitleBar()
	ui.Row().Style(s.Direction(s.Horizontal), s.Height(theme.TopBar), s.Padding(0, 16), s.PaddingEnd(func() float32 { return bar.Get().Right + 16 }), s.Gap(8), s.Align(s.Center), s.NoShrink(true)).DragWindow().Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.Cursor(s.CursorPointer), s.Hover(s.Background(s.Palette.SurfacePressed))).
			Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Text(sessName).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
		})
		ui.Text("›").Style(s.FontSize(13), s.TextColor(theme.Text3))
		ui.Text("Compare").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		ui.Box().Style(s.Grow(1))
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Padding(5, 10), s.Radius(7), s.NoShrink(true), s.Background(theme.Fill), s.BorderWidth(1), s.BorderColor(theme.Line), s.Cursor(s.CursorPointer)).
			Focusable().Role(ui.RoleButton).Label("Show panes").OnClick(back).Children(func() {
			ui.Text("Show panes").Style(s.FontSize(12.5), s.FontWeight(s.Medium), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		})
	})
}
