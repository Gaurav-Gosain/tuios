package session

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
)

type paneResult struct {
	session, window, id, summary string
	dir, path                    string
	size                         int64
	file                         os.FileInfo
	digest                       [sha256.Size]byte
}

func (r *paneResult) read(dir string) ([]byte, os.FileInfo, error) {
	if dir == "" || dir != r.dir || !filepath.IsAbs(r.path) || r.path != filepath.Clean(r.path) || strings.IndexFunc(r.path, unicode.IsControl) >= 0 {
		return nil, nil, os.ErrInvalid
	}
	rel, err := filepath.Rel(dir, r.path)
	if err != nil || !filepath.IsLocal(rel) {
		return nil, nil, os.ErrInvalid
	}
	root, err := openRealDir(dir, false)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = root.Close() }()
	f, err := pathroot.OpenFile(root, rel, os.O_RDONLY|oNonBlock, 0)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = f.Close() }()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || fi.Size() != r.size || r.file != nil && !os.SameFile(fi, r.file) {
		return nil, nil, os.ErrInvalid
	}
	if n, err := fileLinks(f); err != nil || n > 1 {
		return nil, nil, os.ErrInvalid
	}
	data, err := io.ReadAll(io.LimitReader(f, previewTextMax+1))
	if err != nil || int64(len(data)) != min(r.size, previewTextMax+1) {
		return nil, nil, os.ErrInvalid
	}
	end, err := f.Stat()
	if err != nil || end.Size() != r.size || !end.ModTime().Equal(fi.ModTime()) {
		return nil, nil, os.ErrInvalid
	}
	return data, fi, nil
}

func (d *Daemon) verbReportResult(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session  string `json:"session"`
		Window   string `json:"window"`
		ID       string `json:"command_id"`
		Exit     *int   `json:"exit_code"`
		Duration *int64 `json:"duration_ms"`
		Path     string `json:"log_path"`
		Size     *int64 `json:"log_bytes"`
		Complete bool   `json:"log_complete"`
	}
	if e := decodeParams(params, &p); e != nil {
		return nil, e
	}
	pa := d.paneAuthority(cs)
	if pa == nil || pa.plugin != "" || pa.hosted || cs.viaLink || cs.tokenBound.Load() != nil || pa.sessionID == "" || pa.window != p.Window {
		return nil, newVerbError(ErrVerbForbidden, "Report the result from its own local pane. Give the full window ID.")
	}
	if p.Duration == nil || *p.Duration < 0 || p.Size == nil || *p.Size < 0 || p.Exit != nil && (*p.Exit < -1 || *p.Exit > 255) {
		return nil, newVerbError(ErrVerbInvalidParams, "Give nonnegative duration_ms and log_bytes. Use an exit code from -1 to 255.")
	}
	s, e := d.resolveVerbSession(cs, p.Session)
	if e != nil {
		return nil, e
	}
	w, pty, e := d.resolveWindowPTY(s, p.Window)
	if e != nil {
		return nil, e
	}
	if w.Host != "" || w.ID != pa.window || s.ID != pa.sessionID || p.ID == "" || p.ID != pty.ShellFacts().commandID(pty.ID) {
		return nil, expiredCommandID()
	}
	prev := pty.result.Load()
	if prev != nil && prev.id == p.ID {
		return nil, newVerbError(ErrVerbConditionFailed, "This command already has a result. Check the pane.")
	}
	status := "unknown"
	if p.Exit != nil {
		status = strconv.Itoa(*p.Exit)
	}
	r := &paneResult{session: s.ID, window: w.ID, id: p.ID, path: p.Path, size: *p.Size}
	r.summary = fmt.Sprintf("Exit %s · %d ms · %d B", status, *p.Duration, *p.Size)
	if p.Complete && pa.grants.Has(GrantFiles) {
		r.dir = d.windowFolder(w.ID)
		data, fi, err := r.read(r.dir)
		if err == nil {
			r.file, r.digest = fi, sha256.Sum256(data)
		}
	}
	if r.file == nil {
		r.summary += " · Log incomplete"
	}
	if s.GetPTY(pty.ID) != pty || pty.IsExited() || p.ID != pty.ShellFacts().commandID(pty.ID) || !pty.result.CompareAndSwap(prev, r) {
		return nil, expiredCommandID()
	}
	s.PublishLiveFacts()
	return map[string]any{"summary": r.summary, "result_id": r.id, "log_complete": r.file != nil}, nil
}

func (d *Daemon) verbPreviewResult(cs *connState, params json.RawMessage) (any, *verbError) {
	var p struct {
		Session string `json:"session"`
		Window  string `json:"window"`
		ID      string `json:"result_id"`
		Nonce   string `json:"human_nonce"`
	}
	if e := decodeParams(params, &p); e != nil {
		return nil, e
	}
	s, e := d.resolveVerbSession(cs, p.Session)
	if e != nil {
		return nil, e
	}
	attached := func() bool {
		h, ok := d.humanNonceHolder(p.Nonce, s.ID, cs)
		return ok && !h.presence && cs != nil && !cs.viaLink
	}
	if !attached() {
		return nil, newVerbError(ErrVerbNotHuman, "Open the log from a client attached to this local session.")
	}
	w, pty, e := d.resolveWindowPTY(s, p.Window)
	if e != nil {
		return nil, e
	}
	r := pty.result.Load()
	current := func() bool {
		g, _ := d.manager.grants.effective(w.ID)
		return g.Has(GrantFiles) && w.Host == "" && w.ID == p.Window && r != nil && r.window == w.ID && r.session == s.ID && r.id == p.ID && s.GetPTY(pty.ID) == pty && pty.result.Load() == r
	}
	if !current() {
		return nil, newVerbError(ErrVerbConditionFailed, "The result expired or access changed. Check the pane.")
	}
	if r.file == nil {
		return nil, newVerbError(ErrVerbConditionFailed, "The log is incomplete. Check the tool report.")
	}
	data, _, err := r.read(d.windowFolder(w.ID))
	if os.IsNotExist(err) {
		return nil, newVerbError(ErrVerbConditionFailed, "The log is missing. Check the tool report.")
	}
	if err != nil || sha256.Sum256(data) != r.digest || !current() || !attached() {
		return nil, newVerbError(ErrVerbConditionFailed, "The log or access changed. Check the tool report.")
	}
	text := cutUTF8(string(data), previewTextMax)
	if !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0 {
		return nil, newVerbError(ErrVerbConditionFailed, "The log is not UTF-8 text. Check the tool report.")
	}
	return map[string]any{"text": text, "truncated": int64(len(text)) < r.size}, nil
}
