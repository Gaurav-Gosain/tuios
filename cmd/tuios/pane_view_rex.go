package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/serverscope"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const paneViewBackendSession = "rex"

const paneViewHistoryPage = 2000

type rexEnv struct {
	block string
	token string
	bin   string
}

func takeRexEnv() rexEnv {
	e := rexEnv{block: os.Getenv("REX_BLOCK"), token: os.Getenv("OSC7577_TOKEN"), bin: os.Getenv("REX_BIN_DIR")}
	_ = os.Unsetenv("OSC7577_TOKEN")
	_ = os.Unsetenv("REX_BLOCK")
	return e
}

func createBackendPane(sessionName, cwd string, command []string, cols, rows int) (string, error) {
	if err := ensureDaemon(); err != nil {
		return "", err
	}
	win := map[string]any{"session": sessionName, "cwd": cwd, "focus": false, "cols": cols, "rows": rows}
	sess := map[string]any{"name": sessionName, "cwd": cwd, "width": cols, "height": rows, "window": true}
	if len(command) > 0 {
		win["command"], sess["command"] = command, command
	}
	var res struct {
		WindowID string `json:"window_id"`
	}
	for range 3 {
		raw, err := localVerb("new-window", win, 0, false)
		if err == nil {
			if jerr := jsonx.Unmarshal(raw, &res); jerr != nil || res.WindowID == "" {
				return "", errfmt.Errorf("failed to read the new pane's id: %v: %s", jerr, raw)
			}
			return res.WindowID, nil
		}
		if !verbCode(err, session.ErrVerbSessionNotFound) {
			return "", err
		}
		raw, err = localVerb("new-session", sess, 0, false)
		if err == nil {
			if jerr := jsonx.Unmarshal(raw, &res); jerr != nil || res.WindowID == "" {
				return "", errfmt.Errorf("failed to read the new pane's id: %v: %s", jerr, raw)
			}
			return res.WindowID, nil
		}
		if !verbCode(err, session.ErrVerbSessionExists) {
			return "", err
		}
	}
	return "", errfmt.Errorf("failed to open a pane in session %s: it was created and removed while pane-view tried", sessionName)
}

func verbCode(err error, code string) bool {
	var verr *session.VerbCallError
	return errors.As(err, &verr) && verr.Code == code
}

func resumeReport(token string, pid int, now time.Time, pairs string) string {
	body := "pid=" + strconv.Itoa(pid) + ":time=" + strconv.FormatInt(now.Unix(), 10) + ":" + pairs
	sum := sha256.Sum256([]byte(body + ":" + token))
	return "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
}

func resumeArgv(rexBin, sessionName, window, server string) []string {
	argv := []string{resumeProgram(rexBin), "pane-view", "--own", "-s", sessionName, "-w", window}
	if server != "" {
		argv = append(argv, "--server", server)
	}
	if rexBin != "" {
		argv = append(argv, "--rex-bin", rexBin)
	}
	return argv
}

func resumeProgram(rexBin string) string {
	if rexBin != "" {
		return rexBin
	}
	self, err := os.Executable()
	if err != nil {
		return "tuios"
	}
	self, _ = filepath.EvalSymlinks(self)
	if p, err := exec.LookPath("tuios"); err == nil {
		if q, err := filepath.EvalSymlinks(p); err == nil && q == self {
			return "tuios"
		}
	}
	return self
}

func resumeArgvPair(argv []string) string {
	enc := make([]string, len(argv))
	for i, a := range argv {
		enc[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	return "argv=" + strings.Join(enc, ",")
}

func (v *paneView) reportResume() {
	if !v.own || v.rex.token == "" || v.host != "" {
		return
	}
	v.writeOut([]byte(resumeReport(v.rex.token, os.Getpid(), time.Now(), resumeArgvPair(resumeArgv(v.rexBin, v.session, v.window, serverscope.Name())))))
}

func (v *paneView) clearResume() string {
	if !v.own || v.rex.token == "" || v.host != "" {
		return ""
	}
	return resumeReport(v.rex.token, os.Getpid(), time.Now(), "clear=1")
}

func (v *paneView) olderHistory(before int64) []byte {
	want := v.history
	if want <= 0 || v.host != "" {
		return nil
	}
	var pages [][]byte
	got := 0
	for got < want {
		count := min(paneViewHistoryPage, want-got)
		raw, err := localVerb("pane-history", map[string]any{
			"session": v.session, "window": v.window, "before": before, "count": count,
		}, 5*time.Second, false)
		if err != nil {
			break
		}
		var page struct {
			Rows   string `json:"rows"`
			First  int64  `json:"first"`
			Count  int    `json:"count"`
			Oldest int64  `json:"oldest"`
		}
		if jsonx.Unmarshal(raw, &page) != nil || page.Count <= 0 {
			break
		}
		pages = append(pages, []byte(page.Rows))
		got += page.Count
		before = page.First
		if page.First <= page.Oldest {
			break
		}
	}
	var b []byte
	for _, p := range slices.Backward(pages) {
		b = append(b, p...)
	}
	return b
}

func historyPush(rows []byte, screenRows int) []byte {
	if len(rows) == 0 {
		return nil
	}
	out := append([]byte(nil), rows...)
	out = append(out, "\x1b[0m"...)
	out = append(out, strings.Repeat("\n", max(screenRows, 1))...)
	return append(out, "\x1b[H"...)
}

func (v *paneView) replacePane() (session.PaneStreamReply, error) {
	cwd, _ := os.Getwd()
	id, err := createBackendPane(v.session, cwd, nil, v.cols, v.rows)
	if err != nil {
		return session.PaneStreamReply{}, err
	}
	v.window, v.sessionID = id, ""
	return v.connect()
}

func (v *paneView) closePane() {
	if v.host != "" {
		return
	}
	_, _ = localVerb("close-window", map[string]any{"session": v.session, "window": v.window}, 3*time.Second, false)
}

const (
	paneViewSettle    = 300 * time.Millisecond
	paneViewSettleMax = 1500 * time.Millisecond
)

func (v *paneView) settledSize() (int, int) {
	cols, rows := v.termSize()
	deadline := time.Now().Add(paneViewSettleMax)
	stable := time.Now()
	for time.Now().Before(deadline) && time.Since(stable) < paneViewSettle {
		time.Sleep(50 * time.Millisecond)
		if c, r := v.termSize(); c != cols || r != rows {
			cols, rows, stable = c, r, time.Now()
		}
	}
	return cols, rows
}

func rexProgram(e rexEnv) string {
	if e.bin != "" {
		if p := filepath.Join(e.bin, "rex"); fileIsExec(p) {
			return p
		}
	}
	if p, err := exec.LookPath("rex"); err == nil {
		return p
	}
	return ""
}

func fileIsExec(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir() && st.Mode()&0o111 != 0
}
