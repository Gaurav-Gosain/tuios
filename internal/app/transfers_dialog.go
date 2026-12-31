package app

import (
	"encoding/json"
	"maps"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"tuios.dev/cellstr"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/pastequote"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/textedit"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const overlayKindCopyDialog = "copydialog"

const overlayKindTransfers = "transfers"

const copyDialogWidth = 58

const transferReceiveDir = ""

type copyDialogKind int

const (
	copyDialogCancel copyDialogKind = iota + 1
	copyDialogConflict
	copyDialogSendHost
	copyDialogSendDir
	copyDialogDrop
)

const (
	copyDropRowSend = iota
	copyDropRowPaste
)

var copyConflictChoices = []string{"Skip", "Keep both", "Replace"}

var copyConflictWire = []string{"skip", "keep-both", "replace"}

type copyDialog struct {
	kind      copyDialogKind
	row       session.TransferRow
	rows      []string
	list      listnav.State
	all       bool
	input     textedit.Line
	err       string
	src       session.Endpoint
	name      string
	hosts     []string
	host      string
	drop      *dropAsk
	size      int64
	sizeKnown bool
	big       bool
	sent      bool
}

type dropAsk struct {
	comp   *composer.Model
	window string
	host   string
	text   string
	paths  []string
	size   int64
}

type pendingDrop struct {
	comp   *composer.Model
	window string
	host   string
	paths  []string
	ids    []string
	done   map[string]bool
	failed bool
}

// CopyDialogOpen reports whether the copy dialog owns the keyboard.
func (m *OS) CopyDialogOpen() bool { return m.transfers.dialog != nil }

func (m *OS) openCopyDialog(d *copyDialog) {
	switch d.kind {
	case copyDialogCancel:
		d.rows = []string{"Keep copying", "Cancel the copy"}
	case copyDialogDrop:
		d.rows = []string{"Send", "Paste the path", "Cancel"}
	}
	m.transfers.dialog = d
	m.transfersChanged()
}

// CloseCopyDialog hides the dialog and does nothing else.
func (m *OS) CloseCopyDialog() {
	m.transfers.dialog = nil
	m.transfersChanged()
}

func (d *copyDialog) rowCount() int {
	n := len(d.rows)
	if d.kind == copyDialogConflict && d.row.ConflictCount > 1 {
		n++
	}
	return n
}

// CopyDialogMove steps the dialog's cursor.
func (m *OS) CopyDialogMove(delta int) {
	d := m.transfers.dialog
	if d == nil || d.kind == copyDialogSendDir {
		return
	}
	n := d.rowCount()
	if n == 0 {
		return
	}
	d.list.Move(delta, n, n, m.listWraps(), nil)
}

// CopyDialogSelect puts the cursor on row idx.
func (m *OS) CopyDialogSelect(idx int) {
	if d := m.transfers.dialog; d != nil && idx >= 0 && idx < d.rowCount() {
		d.list.Cursor = idx
	}
}

// CopyDialogKey handles one key while the dialog is up. text is what the key
// types, for the folder field.
func (m *OS) CopyDialogKey(key, text string) tea.Cmd {
	d := m.transfers.dialog
	if d == nil {
		return nil
	}
	if key == "esc" {
		if d.kind == copyDialogSendDir && len(d.hosts) > 0 {
			m.openSendHosts(d.src, d.name, d.hosts)
			return nil
		}
		m.CloseCopyDialog()
		return nil
	}
	if d.kind == copyDialogSendDir {
		switch key {
		case "enter":
			return m.CopyDialogActivate(0)
		default:
			if changed, _ := lineKey(&d.input, key, text, printableRunes); changed {
				d.err = ""
			}
		}
		return nil
	}
	if delta, ok := listDelta(m.ListKeys, key, listOverlayRows); ok {
		m.CopyDialogMove(delta)
		return nil
	}
	switch key {
	case "shift+tab":
		m.CopyDialogMove(-1)
	case "tab":
		m.CopyDialogMove(1)
	case "space":
		if d.kind == copyDialogConflict && d.row.ConflictCount > 1 {
			d.all = !d.all
		}
	case "enter":
		return m.CopyDialogActivate(d.list.Cursor)
	}
	return nil
}

// CopyDialogPaste types a paste into the folder field of a send. The other
// questions take no text, and drop it.
func (m *OS) CopyDialogPaste(text string) {
	if d := m.transfers.dialog; d != nil && d.kind == copyDialogSendDir {
		if lineInsert(&d.input, text, printableRunes) {
			d.err = ""
		}
	}
}

func (m *OS) closeAnsweredCopy(id string) {
	if d := m.transfers.dialog; d != nil && d.sent && d.row.ID == id {
		m.CloseCopyDialog()
	}
}

func (m *OS) refreshCopyDialog(row session.TransferRow) {
	d := m.transfers.dialog
	if d == nil || d.row.ID != row.ID {
		return
	}
	switch d.kind {
	case copyDialogCancel:
		if transferEnded(row.State) {
			m.CloseCopyDialog()
		}
	case copyDialogConflict:
		switch {
		case row.State != "conflict" || len(row.Conflicts) == 0:
			m.CloseCopyDialog()
		case len(d.row.Conflicts) == 0 || d.row.Conflicts[0].Rel != row.Conflicts[0].Rel:
			d.all, d.list = false, listnav.State{}
			d.row = row
		}
	}
}

// CopyDialogActivate answers the dialog with row idx.
func (m *OS) CopyDialogActivate(idx int) tea.Cmd {
	d := m.transfers.dialog
	if d == nil {
		return nil
	}
	d.list.Cursor = idx
	switch d.kind {
	case copyDialogCancel:
		if idx != 1 {
			m.CloseCopyDialog()
			return nil
		}
		d.sent = true
		return m.transferCallCmd("transfer-cancel", d.row.Name, map[string]any{"id": d.row.ID})
	case copyDialogConflict:
		if idx >= len(d.rows) {
			d.all = !d.all
			return nil
		}
		d.sent = true
		choice := copyConflictWire[idx]
		if len(d.row.Conflicts) > 0 && d.row.Conflicts[0].Protected && idx == 1 {
			choice = "replace"
		}
		params := map[string]any{"id": d.row.ID, "choice": choice}
		if d.all || len(d.row.Conflicts) == 0 {
			params["all"] = true
		} else {
			params["rel"] = d.row.Conflicts[0].Rel
		}
		return m.transferCallCmd("transfer-answer", d.row.Name, params)
	case copyDialogSendHost:
		if idx < 0 || idx >= len(d.hosts) {
			return nil
		}
		next := &copyDialog{
			kind: copyDialogSendDir, src: d.src, name: d.name, hosts: d.hosts,
			host: d.hosts[idx],
		}
		next.input.Set(transferReceiveDir)
		m.transfers.dialog = next
		m.transfersChanged()
		return nil
	case copyDialogSendDir:
		dir := strings.TrimSpace(d.input.String())
		if dir != "" && !session.IsHostPath(dir) {
			d.err = "Type a full path, or one that starts with ~."
			return nil
		}
		m.CloseCopyDialog()
		return m.startSendCmd(d.src, d.name, d.host, dir)
	case copyDialogDrop:
		m.CloseCopyDialog()
		ask := d.drop
		switch idx {
		case copyDropRowPaste:
			m.pasteDropPaths(ask)
		case copyDropRowSend:
			return m.sendDropCmd(ask)
		}
		return nil
	}
	return nil
}

// SidebarFileSend is the rail's send action: the file or folder under the
// cursor goes to another machine. It asks which machine, then which folder.
func (m *OS) SidebarFileSend() tea.Cmd {
	if m.fileActionRefuse() {
		return nil
	}
	name, p, ok := m.fileActionTarget()
	if !ok {
		m.ShowNotification("Put the cursor on a file first.", "info", m.Settings.NotificationDuration)
		return nil
	}
	src := session.Endpoint{Path: p}
	switch {
	case m.filesView.Host != "" && m.AttachedHost != "":
		m.ShowNotification("tuios cannot send a file from a host that you reach through another host.", "warning", m.Settings.NotificationDuration)
		return nil
	case m.filesView.Host != "":
		src.Host = m.filesView.Host
	case m.AttachedHost != "":
		src.Host = m.AttachedHost
	}
	var hosts []string
	if src.Host != "" {
		hosts = append(hosts, "")
	}
	for _, h := range m.FederationHosts {
		if h.Name != src.Host && h.Name != federation.LocalHostName && h.Status == string(federation.StatusUp) {
			hosts = append(hosts, h.Name)
		}
	}
	if len(hosts) == 0 {
		m.ShowNotification("No other host is up. Add a host in Settings, or wait for its link.", "info", m.Settings.NotificationDuration)
		return nil
	}
	m.openSendHosts(src, name, hosts)
	return nil
}

func (m *OS) openSendHosts(src session.Endpoint, name string, hosts []string) {
	rows := make([]string, len(hosts))
	for i, h := range hosts {
		rows[i] = transferPlace(h)
	}
	m.transfers.dialog = &copyDialog{kind: copyDialogSendHost, src: src, name: name, hosts: hosts, rows: rows}
	m.transfersChanged()
}

func (m *OS) startSendCmd(src session.Endpoint, name, host, dir string) tea.Cmd {
	call := m.transferCaller()
	onHost := m.verbOnHostCaller()
	params := map[string]any{
		"src":      map[string]any{"host": src.Host, "path": src.Path},
		"dst":      map[string]any{"host": host, "path": dir},
		"conflict": "merge",
		"each":     "keep-both",
		"place":    "into",
	}
	return func() tea.Msg {
		if dir != "" {
			if _, err := onHost(host, "file-mkdir", map[string]any{"path": dir}); err != nil {
				return transferCallMsg{Verb: "file-mkdir", Name: name, Err: err}
			}
		}
		raw, err := call("transfer-start", params, transferCallTimeout)
		msg := transferCallMsg{Verb: "transfer-start", Name: name, Err: err}
		if err == nil {
			var row session.TransferRow
			if jsonx.Unmarshal(raw, &row) == nil && row.ID != "" {
				msg.Row = &row
			}
		}
		return msg
	}
}

func (m *OS) verbOnHostCaller() func(host, verb string, params map[string]any) (json.RawMessage, error) {
	return m.verbOnHostCallerFor(nil, transferCallTimeout)
}

func (m *OS) verbOnHostCallerFor(stop <-chan struct{}, timeout time.Duration) func(host, verb string, params map[string]any) (json.RawMessage, error) {
	if m.transfers.call != nil {
		call := m.transfers.call
		return func(host, verb string, params map[string]any) (json.RawMessage, error) {
			p := map[string]any{"host": host}
			maps.Copy(p, params)
			return call(verb, p, timeout)
		}
	}
	build := ""
	if m.DaemonClient != nil {
		build = m.DaemonClient.ClientVersion()
	}
	return func(host, verb string, params map[string]any) (json.RawMessage, error) {
		client, err := session.DialVerbClientAs(build)
		if err != nil {
			return nil, err
		}
		defer func() { _ = client.Close() }()
		if stop != nil {
			done := make(chan struct{})
			defer close(done)
			go func() {
				select {
				case <-stop:
					_ = client.Close()
				case <-done:
				}
			}()
		}
		if host != "" {
			if _, err := client.CallWithTimeout("open-host-connection", map[string]any{"host": host}, transferCallTimeout); err != nil {
				return nil, err
			}
		}
		return client.CallWithTimeout(verb, params, timeout)
	}
}

type dropProbeMsg struct {
	picture  []byte
	ask      dropAsk
	fallback bool
}

type dropSentMsg struct {
	ask   dropAsk
	paths []string
	rows  []session.TransferRow
	err   error
}

// DropPaste looks at a bracketed paste before it reaches the focused pane.
// When the pane runs on another machine and the paste is only paths, it
// returns the command that checks the paths are files on this machine, and
// the paste waits for the answer. Otherwise it returns nil and the paste goes
// through as it always did. A pane on this machine is never touched.
func (m *OS) DropPaste(text string) tea.Cmd {
	w := m.GetFocusedWindow()
	if w == nil || !m.IsDaemonSession || m.imagePasteReason() != "" || m.notThePersonsKey() {
		return nil
	}
	return m.probeDrop(dropAsk{window: w.ID, host: w.Host, text: text})
}

func (m *OS) probeDrop(ask dropAsk) tea.Cmd {
	if ask.host != "" && m.AttachedHost != "" {
		return nil
	}
	if ask.host == "" {
		ask.host = m.AttachedHost
	}
	if ask.host == "" || ask.host == federation.LocalHostName {
		return nil
	}
	paths, ok := parseDroppedPaths(ask.text)
	if !ok {
		return nil
	}
	ask.paths = paths
	return func() tea.Msg {
		for _, p := range paths {
			fi, err := os.Stat(p)
			if err != nil {
				return dropProbeMsg{ask: ask, fallback: true}
			}
			if fi.Mode().IsRegular() {
				ask.size += fi.Size()
			}
			if len(paths) == 1 {
				return dropProbeMsg{ask: ask, picture: temporaryPicture(p, fi)}
			}
		}
		return dropProbeMsg{ask: ask}
	}
}

func (m *OS) pasteDropText(ask *dropAsk) {
	if ask.comp != nil {
		if m.composerLive(ask.comp) {
			ask.comp.Paste(ask.text, false)
		}
	} else if w := m.windowByID(ask.window); w != nil {
		m.PasteIntoWindow(w, ask.text)
	}
}

func (m *OS) dropReader(comp *composer.Model, w *terminal.Window) pastequote.Dialect {
	if comp != nil || w == nil {
		return pastequote.Agent
	}
	return m.paneDialect(w)
}

func (m *OS) pasteDropPaths(ask *dropAsk) {
	text, refusal := quotePaths(m.dropReader(ask.comp, m.windowByID(ask.window)), ask.paths)
	if refusal != "" {
		m.ShowNotification(refusal, "warning", m.Settings.NotificationDuration*2)
		return
	}
	ask.text = text
	m.pasteDropText(ask)
}

func (m *OS) applyDropProbe(msg dropProbeMsg) tea.Cmd {
	ask := msg.ask
	if ask.comp != nil && !m.composerLive(ask.comp) {
		return nil
	}
	if msg.fallback {
		m.pasteDropText(&ask)
		return nil
	}
	if msg.picture != nil {
		if ask.comp != nil {
			img, err := composer.NewImage(msg.picture)
			if err == nil {
				img.Name = filepath.Base(ask.paths[0])
			}
			m.applyReplyImage(replyImageMsg{comp: ask.comp, img: img, err: err})
			return m.replyPreviewCmd()
		}
		return m.sendPicture(ask, msg.picture)
	}
	m.openCopyDialog(&copyDialog{kind: copyDialogDrop, drop: &ask})
	return nil
}

func (m *OS) sendDropCmd(ask *dropAsk) tea.Cmd {
	call := m.transferCaller()
	a := *ask
	return func() tea.Msg {
		raw, err := call("drop-files", map[string]any{"host": a.host, "paths": a.paths}, transferCallTimeout)
		if err != nil {
			return dropSentMsg{ask: a, err: err}
		}
		var res struct {
			Paths     []string              `json:"paths"`
			Transfers []session.TransferRow `json:"transfers"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			return dropSentMsg{ask: a, err: err}
		}
		return dropSentMsg{ask: a, paths: res.Paths, rows: res.Transfers}
	}
}

func (m *OS) applyDropSent(msg dropSentMsg) tea.Cmd {
	if msg.err != nil {
		m.ShowNotification(transferCallFailed(transferCallMsg{Verb: "drop-files", Name: dropName(msg.ask.paths), Err: msg.err})+" Nothing was pasted.", "error", m.Settings.NotificationDuration*2)
		return nil
	}
	pd := &pendingDrop{comp: msg.ask.comp, window: msg.ask.window, host: msg.ask.host, paths: msg.paths, done: map[string]bool{}}
	for _, r := range msg.rows {
		pd.ids = append(pd.ids, r.ID)
	}
	m.transfers.drops = append(m.transfers.drops, pd)
	var cmds []tea.Cmd
	for _, r := range msg.rows {
		cmds = append(cmds, m.applyTransferRow(r, false))
	}
	m.transfersChanged()
	if len(pd.ids) == 0 {
		cmds = append(cmds, m.finishDrop(pd))
	}
	return batchCmds(append(cmds, m.transfersLingerCmd())...)
}

func (m *OS) dropCopyEnded(row session.TransferRow) (tea.Cmd, bool) {
	for _, pd := range m.transfers.drops {
		if !slices.Contains(pd.ids, row.ID) {
			continue
		}
		pd.done[row.ID] = true
		if row.State != "done" {
			pd.failed = true
			if row.State == "failed" {
				m.ShowNotification(transferFailedText(row)+" Nothing was pasted.", "error", m.Settings.NotificationDuration*2)
			}
		}
		if len(pd.done) < len(pd.ids) {
			return nil, true
		}
		return m.finishDrop(pd), true
	}
	return nil, false
}

func (m *OS) finishDrop(pd *pendingDrop) tea.Cmd {
	m.transfers.drops = sortx.DeleteFunc(m.transfers.drops, func(x *pendingDrop) bool { return x == pd })
	if pd.failed {
		return nil
	}
	w := m.windowByID(pd.window)
	if pd.comp == nil && w == nil {
		m.ShowNotification("The pane closed before the path was pasted. The file is on "+transferPlace(pd.host)+".", "warning", m.Settings.NotificationDuration)
		return nil
	}
	text, refusal := quotePaths(m.dropReader(pd.comp, w), pd.paths)
	if refusal != "" {
		m.ShowNotification("The file is on "+transferPlace(pd.host)+". "+refusal, "warning", m.Settings.NotificationDuration*2)
		return nil
	}
	if pd.comp != nil {
		if m.composerLive(pd.comp) {
			pd.comp.Paste(text, false)
		} else {
			m.ShowNotification("The draft closed before tuios could paste the path. Find the file on "+transferPlace(pd.host)+".", "warning", m.Settings.NotificationDuration)
		}
		return nil
	}
	if !m.PasteIntoWindow(w, text) {
		m.ShowNotification("The file is on "+transferPlace(pd.host)+", but its path was not pasted. Exit copy mode first.", "warning", m.Settings.NotificationDuration*2)
		return nil
	}
	what := "path"
	if len(pd.paths) > 1 {
		what = "paths"
	}
	m.ShowNotification("Copied to "+transferPlace(pd.host)+" and checked. Pasted the "+what+" on "+transferPlace(pd.host)+".", "success", m.Settings.NotificationDuration)
	return nil
}

func dropName(paths []string) string {
	if len(paths) == 1 {
		return filepath.Base(paths[0])
	}
	return countOf(len(paths), "file")
}

func parseDroppedPaths(s string) ([]string, bool) {
	if s == "" || len(s) > 64<<10 || strings.ContainsRune(s, 0) {
		return nil, false
	}
	var words []string
	var cur strings.Builder
	in := false
	end := func() {
		if in {
			words = append(words, cur.String())
			cur.Reset()
			in = false
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			end()
			i++
		case c == '\\':
			if i+1 == len(s) {
				return nil, false
			}
			cur.WriteByte(s[i+1])
			i += 2
			in = true
		case c == '\'':
			j := strings.IndexByte(s[i+1:], '\'')
			if j < 0 {
				return nil, false
			}
			cur.WriteString(s[i+1 : i+1+j])
			i += j + 2
			in = true
		case c == '"':
			i++
			closed := false
			for i < len(s) {
				if s[i] == '\\' && i+1 < len(s) && strings.IndexByte("\"\\$`", s[i+1]) >= 0 {
					cur.WriteByte(s[i+1])
					i += 2
					continue
				}
				if s[i] == '"' {
					closed = true
					i++
					break
				}
				cur.WriteByte(s[i])
				i++
			}
			if !closed {
				return nil, false
			}
			in = true
		default:
			cur.WriteByte(c)
			i++
			in = true
		}
	}
	end()
	if len(words) == 0 || len(words) > 64 {
		return nil, false
	}
	for i, w := range words {
		if strings.HasPrefix(w, "file://") {
			u, err := url.Parse(w)
			if err != nil || (u.Host != "" && u.Host != "localhost") || u.Path == "" {
				return nil, false
			}
			w = u.Path
		}
		if !strings.HasPrefix(w, "/") || strings.ContainsAny(w, "\x00\r\n") {
			return nil, false
		}
		words[i] = path.Clean(w)
	}
	return words, true
}

func (d *copyDialog) title() string {
	switch d.kind {
	case copyDialogCancel:
		return "Cancel copy"
	case copyDialogConflict:
		if len(d.row.Conflicts) > 0 && d.row.Conflicts[0].Protected {
			return "Protected file"
		}
		return "File is there"
	case copyDialogSendHost:
		return "Send to host"
	case copyDialogSendDir:
		return "Send to folder"
	case copyDialogDrop:
		if d.drop != nil && len(d.drop.paths) > 1 {
			return "Send files"
		}
		return "Send file"
	}
	return ""
}

func (d *copyDialog) lines() []string {
	name := printableTitle(d.row.Name)
	switch d.kind {
	case copyDialogCancel:
		where := transferPlace(d.row.Dst.Host)
		return []string{"Cancel the copy of " + name + "?", "The parts on " + where + " are removed."}
	case copyDialogConflict:
		return conflictLines(d.row)
	case copyDialogSendHost:
		return []string{"Send " + printableTitle(d.name) + " to which host?", "Only hosts whose link is up are listed."}
	case copyDialogSendDir:
		what := printableTitle(d.name)
		if d.sizeKnown {
			what += " (" + units.Bytes(d.size) + ")"
		}
		lines := []string{"Send " + what + " to " + transferPlace(d.host) + ".", "Leave this blank for the receive folder, or type a folder path."}
		if d.big {
			lines = append(lines, "The file is large. The copy can take a long time. Cancel it in the transfers panel.")
		}
		return lines
	case copyDialogDrop:
		a := d.drop
		what := printableTitle(dropName(a.paths))
		note := "After the copy, tuios pastes the new path."
		if len(a.paths) > 1 {
			note = "After the copy, tuios pastes the new paths."
		}
		return []string{
			"Send " + what + " (" + units.Bytes(a.size) + ") to " + transferPlace(a.host) + "?",
			note,
		}
	}
	return nil
}

func conflictLines(row session.TransferRow) []string {
	if len(row.Conflicts) == 0 {
		return []string{"A file is there on " + transferPlace(row.Dst.Host) + "."}
	}
	c := row.Conflicts[0]
	if c.Protected {
		action := "Write"
		if c.Existing {
			action = "Replace"
		}
		return []string{action + " the protected file on " + transferPlace(row.Dst.Host) + "?", strconv.Quote(c.Path), "This file can run code or control access."}
	}
	name := printableTitle(path.Base(filepath.ToSlash(c.Rel)))
	first := name + " is there on " + transferPlace(row.Dst.Host) + "."
	var age string
	switch {
	case c.DstMTime > c.SrcMTime:
		age = "newer"
	case c.DstMTime < c.SrcMTime:
		age = "older"
	}
	var size string
	switch diff := c.DstSize - c.SrcSize; {
	case diff > 0:
		size = units.Bytes(diff) + " larger"
	case diff < 0:
		size = units.Bytes(-diff) + " smaller"
	default:
		size = "the same size"
	}
	second := "The file there is "
	if age != "" {
		second += age + " and "
	}
	second += size + "."
	out := []string{first, second}
	if row.ConflictCount > 1 {
		if others := row.ConflictCount - 1; others == 1 {
			out = append(out, "1 other file of this copy is there too.")
		} else {
			out = append(out, countOf(others, "other file")+" of this copy are there too.")
		}
	}
	return out
}

func (m *OS) renderCopyDialog() (string, overlay.Geometry, []overlayRowHit) {
	d := m.transfers.dialog
	pal := m.dialogUI(overlayKindCopyDialog)
	bg := pal.Canvas
	width := overlay.DialogFitWidth(copyDialogWidth, m.modalRoomWidth())

	var body []string
	for i, l := range d.lines() {
		var lines []string
		if i == 1 && d.kind == copyDialogConflict && len(d.row.Conflicts) > 0 && d.row.Conflicts[0].Protected {
			lines = cellstr.Wrap(l, max(width-2, 1), cellstr.WrapOptions{Hard: true})
		} else {
			lines = wrapPlain(l, max(width-2, 1))
		}
		for _, wrapped := range lines {
			ink := pal.FgDim
			if i == 0 {
				body = append(body, chromekit.Fill(overlay.PlainText(bg, " ")+
					overlay.BoldText(bg, pal.Fg, true, wrapped), width, bg))
				continue
			}
			body = append(body, dialogBodyLine(wrapped, width, ink, bg))
		}
	}

	if d.kind == copyDialogSendDir {
		body = append(body, chromekit.Fill(fieldRow(&d.input, width, bg, pal), width, bg))
		note, ink := "A file that is there stays. The copy gets a new name.", pal.FgMute
		if d.err != "" {
			note, ink = d.err, pal.Warn
		}
		body = dialogWrapped(body, note, width, ink, bg)
		content, geo := overlay.Dialog{
			Title: d.title(), Width: width, Body: strings.Join(body, "\n"), Room: m.askPanelRoom(),
			Hints: []overlay.Hint{{Key: overlay.EnterKey(), Label: "send"}, {Key: "esc", Label: "back"}},
		}.Render(pal)
		return content, geo, nil
	}

	labels, risky, hints := d.rows, -1, answerHints("cancel")
	switch d.kind {
	case copyDialogCancel:
		risky, hints = 1, answerHints("back")
	case copyDialogConflict:
		risky = len(d.rows) - 1
		if d.rowCount() > len(d.rows) {
			all := "[ ] Same answer for all files"
			if d.all {
				all = "[x] Same answer for all files"
			}
			labels = append(slices.Clone(labels), all)
			hints = sortx.Insert(hints, 1, overlay.Hint{Key: "space", Label: "all files"})
		}
	}
	if d.sent {
		body, hints = waitingText(body, "Sending your answer...", width, pal), nil
	}
	return m.renderAnswerDialog(overlay.Dialog{Title: d.title(), Width: width, Hints: hints}, body, answerRows(labels, d.list.Cursor, risky, width, pal), pal)
}
