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
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/fileops"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/terminal"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

type farCaller = func(host, verb string, params map[string]any) (json.RawMessage, error)

const (
	farPathStatTimeout = 5 * time.Second
	farPathStatNames   = 256
)

type panePlace struct {
	host string
	why  string
}

func (m *OS) paneFilesPlace(w *terminal.Window) panePlace {
	switch {
	case w.Host != "" && m.AttachedHost != "" && w.Host != m.AttachedHost:
		return panePlace{why: "The pane runs on a host that you reach through another host."}
	case w.Host != "":
		return panePlace{host: w.Host}
	case m.AttachedHost != "":
		return panePlace{host: m.AttachedHost}
	case slices.Contains(hintRemoteShells, hintForeground(w)):
		return panePlace{why: "The pane shows another machine."}
	}
	if host, ok := hintCwdHost(w.Cwd); ok && host != "" && !isLocalHost(host) {
		return panePlace{why: "The pane's folder is on another machine."}
	}
	return panePlace{}
}

func (m *OS) filesRules() config.FilesConfig {
	if m.UserConfig == nil {
		return config.FilesConfig{}
	}
	return m.UserConfig.Files
}

func (m *OS) farFilesOn(host string) bool {
	r := m.filesRules().Remote
	return (r.Enabled == nil || *r.Enabled) && r.HostAllowed(host)
}

func (m *OS) farFilesRefusal(host string, use config.RemoteUse) string {
	rules := m.filesRules()
	r := rules.Remote
	switch {
	case r.Enabled != nil && !*r.Enabled:
		return "Files of other machines are off. Turn on files.remote.enabled in the settings."
	case !r.HostAllowed(host):
		return "The files of " + sanitizeLinkText(host) + " are off. Change files.remote.allow_hosts or deny_hosts."
	case !rules.RemoteAllows(host, use):
		switch use {
		case config.RemotePreview:
			return "The preview of files on other machines is off. Turn on files.remote.preview."
		case config.RemoteOpenSystem:
			return "Open with the system app is off for files on other machines. Turn on files.remote.open_system."
		case config.RemoteCopyHere:
			return "Copy to this machine is off. Turn on files.remote.copy_here."
		}
		return "The path menu rows for other machines are off. Turn on files.remote.menu."
	}
	return ""
}

func pathKey(host, p string) string {
	if host == "" {
		return p
	}
	return host + "\x00" + p
}

func splitPathKey(key string) (host, p string, ok bool) {
	return strings.Cut(key, "\x00")
}

func (m *OS) panePathOn(w *terminal.Window, host, text string) (string, string) {
	if host == "" {
		return hintLocalPath(w, text)
	}
	p := stripLineCol(text)
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || rest[0] == '/') {
		return "~" + rest, ""
	}
	if path.IsAbs(p) {
		return path.Clean(p), ""
	}
	if fg := hintForeground(w); fg != "" {
		return "", "The pane runs " + fg + ", so its folder is not known."
	}
	if dir, _, ok := session.ParseCwdAnnouncement(w.Cwd); ok && path.IsAbs(dir) {
		return path.Join(dir, p), ""
	}
	return "", "The pane's folder is not known."
}

func (m *OS) placedPathURL(host, p string, line int) string {
	if host == "" {
		return pathLinkURL(p, line)
	}
	if st, ok := m.paths.known[pathKey(host, p)]; ok && st.abs != "" {
		p = st.abs
	}
	return farPathURL(host, p, line)
}

func farPathURL(host, p string, line int) string {
	s := (&url.URL{Scheme: "file", Host: host, Path: p}).String()
	if line > 0 {
		s += "#L" + strconv.Itoa(line)
	}
	return s
}

func (m *OS) fileHostKnown(host string) bool {
	if host == "" {
		return false
	}
	if host == m.AttachedHost {
		return true
	}
	for _, h := range m.FederationHosts {
		if h.Name == host {
			return true
		}
	}
	for _, w := range m.Windows {
		if w != nil && w.Host == host {
			return true
		}
	}
	return slices.Contains(m.configuredHostNames(), host)
}

func (m *OS) farFileLink(rawURL string) (host, p string, line int, ok bool) {
	bare, line := splitLineFragment(rawURL)
	u, err := url.Parse(bare)
	if err != nil || !strings.EqualFold(u.Scheme, "file") || u.Host == "" || isLocalHost(u.Hostname()) || !m.fileHostKnown(u.Host) {
		return "", "", 0, false
	}
	p = u.Path
	if strings.HasPrefix(p, "/~") {
		p = p[1:]
	}
	return u.Host, p, line, p != ""
}

func (m *OS) placePaneFileURL(w *terminal.Window, rawURL string) string {
	if len(rawURL) < 5 || !strings.EqualFold(rawURL[:5], "file:") {
		return rawURL
	}
	place := m.paneFilesPlace(w)
	if place.host == "" {
		return rawURL
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Host != "" && m.fileHostKnown(u.Host)) {
		return rawURL
	}
	u.Host = place.host
	return u.String()
}

func statFarPaths(call farCaller, far map[string][]string, out map[string]pathStat, now time.Time) map[string]string {
	if len(far) == 0 || call == nil {
		for host, ps := range far {
			for _, p := range ps {
				out[pathKey(host, p)] = pathStat{at: now}
			}
		}
		return nil
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	homes := map[string]string{}
	for host, ps := range far {
		wg.Go(func() {
			got, home := statFarHost(call, host, ps, now)
			mu.Lock()
			defer mu.Unlock()
			maps.Copy(out, got)
			if home != "" {
				homes[host] = home
			}
		})
	}
	wg.Wait()
	return homes
}

func statFarHost(call farCaller, host string, ps []string, now time.Time) (map[string]pathStat, string) {
	out := make(map[string]pathStat, len(ps))
	byDir := map[string][]string{}
	var dirs []string
	for _, p := range ps {
		d := path.Dir(p)
		if _, seen := byDir[d]; !seen {
			dirs = append(dirs, d)
		}
		byDir[d] = append(byDir[d], path.Base(p))
	}
	home := ""
	for _, dir := range dirs {
		names := byDir[dir]
		for len(names) > 0 {
			chunk := names[:min(len(names), farPathStatNames)]
			names = names[len(chunk):]
			var reply struct {
				Path  string             `json:"path"`
				Infos []session.FileInfo `json:"infos"`
			}
			raw, err := call(host, "file-stat", map[string]any{"path": dir, "names": chunk})
			if err != nil || jsonx.Unmarshal(raw, &reply) != nil {
				for _, n := range chunk {
					out[pathKey(host, path.Join(dir, n))] = pathStat{at: now}
				}
				continue
			}
			found := make(map[string]session.FileInfo, len(reply.Infos))
			for _, info := range reply.Infos {
				found[info.Name] = info
			}
			for _, n := range chunk {
				info, ok := found[n]
				st := pathStat{at: now, exists: ok, dir: ok && fileInfoDir(info)}
				if ok && reply.Path != "" && strings.HasPrefix(dir, "~") {
					st.abs = path.Join(reply.Path, n)
				}
				out[pathKey(host, path.Join(dir, n))] = st
			}
			if rest, ok := strings.CutPrefix(dir, "~"); ok && reply.Path != "" && strings.HasSuffix(reply.Path, rest) {
				home = strings.TrimSuffix(reply.Path, rest)
			}
		}
	}
	return out, home
}

func fileInfoDir(info session.FileInfo) bool {
	return info.Kind == "dir" || (info.Kind == "symlink" && info.LinkKind == "dir")
}

type pathAct int

const (
	pathActPreview pathAct = iota
	pathActEdit
	pathActSystem
	pathActCopyHere
	pathActReveal
)

type farPathMsg struct {
	act    pathAct
	host   string
	path   string
	line   int
	exists bool
	info   session.FileInfo
	err    error
	press  int
}

func (m *OS) farPathAct(host, p string, line int, act pathAct) tea.Cmd {
	use := map[pathAct]config.RemoteUse{
		pathActPreview: config.RemotePreview, pathActEdit: config.RemoteMenu, pathActReveal: config.RemoteMenu,
		pathActSystem: config.RemoteOpenSystem, pathActCopyHere: config.RemoteCopyHere,
	}[act]
	if why := m.farFilesRefusal(host, use); why != "" {
		m.ShowNotification(why, "info", m.Settings.NotificationDuration)
		return nil
	}
	if act == pathActSystem || act == pathActCopyHere {
		if m.IsRemoteClient() {
			m.ShowNotification("This client is remote. tuios can not put the file on the machine you use.", "info", m.Settings.NotificationDuration)
			return nil
		}
	}
	call, press := m.verbOnHostCallerFor(nil, farPathStatTimeout), m.personPress()
	return func() tea.Msg {
		msg := farPathMsg{act: act, host: host, path: p, line: line, press: press}
		raw, err := call(host, "file-stat", map[string]any{"path": p})
		if err != nil {
			msg.err = err
			return msg
		}
		var st farStat
		if err := jsonx.Unmarshal(raw, &st); err != nil {
			msg.err = err
			return msg
		}
		msg.exists, msg.info = st.Exists, st.Info
		if st.Exists && st.Info.Path != "" {
			msg.path = st.Info.Path
		}
		return msg
	}
}

func (m *OS) handleFarPath(msg farPathMsg) tea.Cmd {
	m.dialogKeys.asked = msg.press
	name := printableTitle(path.Base(msg.path))
	host := sanitizeLinkText(msg.host)
	d := m.Settings.NotificationDuration
	switch {
	case msg.err != nil:
		m.ShowNotification("tuios could not read "+name+" on "+host+": "+verbErrText(msg.err)+".", "error", d)
		return nil
	case !msg.exists:
		m.applyPathStatsQuiet(map[string]pathStat{pathKey(msg.host, msg.path): {at: time.Now()}})
		m.ShowNotification(name+" is not on "+host+". Check the path.", "warning", d)
		return nil
	}
	dir := fileInfoDir(msg.info)
	switch msg.act {
	case pathActPreview:
		if !dir && msg.info.Size > m.filesRules().RemotePreviewAskBytes() {
			ask := farOpenAsk{host: msg.host, path: msg.path, name: path.Base(msg.path), preview: true, line: msg.line}
			m.offerFarOpen(ask, name+" on "+host+" is "+units.Bytes(msg.info.Size)+". The preview reads only the part it shows. Click to preview it.")
			return nil
		}
		return m.OpenQuickLookPathOn(msg.host, msg.path, msg.line, dir)
	case pathActEdit:
		if dir {
			return m.revealPath(msg.host, msg.path, true)
		}
		return m.openEditorOn(msg.host, msg.path, msg.line)
	case pathActReveal:
		return m.revealPath(msg.host, msg.path, dir)
	case pathActSystem:
		ask := farOpenAsk{host: msg.host, path: msg.path, name: path.Base(msg.path), dir: dir, guard: true}
		if note := m.systemOpenGuard(ask.name, dir, msg.info.Perm); note != "" {
			m.ShowNotification(note, "warning", m.Settings.NotificationWarningDuration)
			return nil
		}
		return m.askOpenType(ask)
	case pathActCopyHere:
		m.openCopyHere(msg.host, msg.path, dir, msg.info.Size)
		return nil
	}
	return nil
}

func (m *OS) pathAction(host, p string, line int, act pathAct) tea.Cmd {
	if host != "" {
		return m.farPathAct(host, p, line, act)
	}
	info, err := os.Stat(p)
	if err != nil {
		m.ShowNotification(printableTitle(filepath.Base(p))+" is not on this machine. Check the path.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	switch act {
	case pathActPreview:
		return m.OpenQuickLookPath(p, line, info.IsDir())
	case pathActEdit:
		if info.IsDir() {
			return m.revealPath("", p, true)
		}
		return m.openInEditor(p, line)
	case pathActReveal:
		return m.revealPath("", p, info.IsDir())
	case pathActSystem:
		if m.IsRemoteClient() {
			m.ShowNotification("This client is remote. tuios can not open the file on the machine you use.", "info", m.Settings.NotificationDuration)
			return nil
		}
		ask := farOpenAsk{path: p, name: filepath.Base(p), dir: info.IsDir(), guard: true}
		if note := m.systemOpenGuard(ask.name, ask.dir, uint32(info.Mode().Perm())); note != "" {
			m.ShowNotification(note, "warning", m.Settings.NotificationWarningDuration)
			return nil
		}
		return m.askOpenType(ask)
	}
	return nil
}

func (m *OS) systemOpenGuard(name string, dir bool, perm uint32) string {
	if m.filesRules().Remote.OpenPrograms {
		return ""
	}
	if !dir && perm&0o111 != 0 || config.IsProgramName(name) {
		return printableTitle(name) + " can run as a program. tuios does not open programs or scripts with the system app. Turn on files.remote.open_programs to allow it."
	}
	return ""
}

func openTypeKey(name string) string { return strings.ToLower(path.Ext(name)) }

func (m *OS) askOpenType(ask farOpenAsk) tea.Cmd {
	key := openTypeKey(ask.name)
	if ask.dir || m.openTypesOK[key] || m.filesRules().Remote.OpenTypeAllowed(ask.name) {
		m.runFarAsk(ask)
		return m.TakeSidebarCmd()
	}
	ask.typeAsk = true
	what := "this type of file"
	if key != "" {
		what = key + " files"
	}
	open := "Open " + printableTitle(ask.name)
	if ask.host != "" {
		open = "Open a " + m.farCopyWord() + " of " + printableTitle(ask.name)
	}
	m.offerFarOpen(ask, open+" with the system app? Click to open it. tuios asks once for "+what+".")
	return nil
}

// OpenQuickLookPathOn opens quick look on path p of host, at line when it is
// more than 0. An empty host is this machine.
func (m *OS) OpenQuickLookPathOn(host, p string, line int, dir bool) tea.Cmd {
	if host == "" {
		return m.OpenQuickLookPath(p, line, dir)
	}
	if m.quickLook.open {
		m.CloseQuickLook()
	}
	t := quickLookTarget{host: host, path: p, name: path.Base(p), dir: dir, source: line > 0 && !dir}
	ql := &m.quickLook
	ql.open, ql.free = true, true
	cmd := m.quickLookShow(t)
	ql.inside = true
	ql.wantLine = line
	return cmd
}

func (m *OS) openEditorOn(host, p string, line int) tea.Cmd {
	if host == "" {
		return m.openInEditor(p, line)
	}
	argv, err := fileops.EditorArgv(m.Settings.SidebarEditor)
	if err != nil {
		m.LogError("Could not read the editor command: %v", err)
		m.ShowNotification(editorCommandNote, "warning", m.Settings.NotificationDuration)
		return nil
	}
	command := fileops.EditorCommand(argv, p, line)
	if host == m.AttachedHost {
		m.AddWindow(path.Base(p), command...)
		m.ShowNotification("Opened the file in a new pane on "+sanitizeLinkText(host)+".", "success", m.Settings.NotificationDuration)
		return nil
	}
	name, sess := path.Base(p), m.SessionName
	dial := m.sessionDaemonDialer()
	return func() tea.Msg {
		client, err := dial()
		if err != nil {
			return NewWindowOnHostMsg{Host: host, Err: err}
		}
		defer func() { _ = client.Close() }()
		_, err = client.CallWithTimeout("new-window", map[string]any{
			"session": sess, "host": host, "name": name, "command": command, "focus": true,
		}, newWindowOnHostTimeout)
		return NewWindowOnHostMsg{Host: host, Err: err}
	}
}

func (m *OS) revealPath(host, p string, dir bool) tea.Cmd {
	if m.learnOff(learnNoteFiles) {
		return nil
	}
	if m.quickLook.open {
		m.CloseQuickLook()
	}
	m.CloseFilesView()
	origin := ""
	if w := m.GetFocusedWindow(); w != nil {
		origin = w.ID
	}
	folder, pick := path.Dir(p), path.Base(p)
	if host == "" {
		folder, pick = filepath.Dir(p), filepath.Base(p)
	}
	if dir {
		folder, pick = p, ""
	}
	return m.openFilesViewPick(host, folder, pick, origin)
}

func (m *OS) openCopyHere(host, p string, dir bool, size int64) {
	d := &copyDialog{kind: copyDialogSendDir, src: session.Endpoint{Host: host, Path: p}, name: path.Base(p), host: "", size: size, sizeKnown: !dir}
	if size > m.filesRules().OpenCopyMaxBytes() && !dir {
		d.big = true
	}
	d.input.Set(transferReceiveDir)
	m.transfers.dialog = d
	m.transfersChanged()
}

func (m *OS) farFileLinkLabel(rawURL string) (string, bool) {
	host, p, line, ok := m.farFileLink(rawURL)
	if !ok {
		return "", false
	}
	if home := m.farHomes[host]; home != "" {
		if rest, under := strings.CutPrefix(p, home); under && (rest == "" || rest[0] == '/') {
			p = "~" + rest
		}
	}
	if line > 0 {
		p += ":" + strconv.Itoa(line)
	}
	return host + ":" + p, true
}

type pathMenuTarget struct {
	host string
	path string
	line int
}

func (t pathMenuTarget) active() bool { return t.path != "" }

func (m *OS) pathMenuAt(x, y int) (pathMenuTarget, bool) {
	link, ok := m.linkAtHow(x, y, pathNow)
	if !ok {
		return pathMenuTarget{}, false
	}
	bare, line := splitLineFragment(link.URL)
	if host, p, line, ok := m.farFileLink(link.URL); ok {
		return pathMenuTarget{host: host, path: p, line: line}, true
	}
	if p, ok := linkFilePath(bare); ok {
		return pathMenuTarget{path: p, line: line}, true
	}
	return pathMenuTarget{}, false
}

// PathUnder reports whether a path link is under screen (x, y), so a right
// click there opens the path menu.
func (m *OS) PathUnder(x, y int) bool {
	_, ok := m.pathMenuAt(x, y)
	return ok
}

func (m *OS) pathMenu(t pathMenuTarget) (string, []ContextMenuItem) {
	name := path.Base(t.path)
	if t.host == "" {
		name = filepath.Base(t.path)
	}
	title := printableTitle(name)
	if t.host != "" {
		title += " on " + printableTitle(t.host)
	}
	far := t.host != ""
	rules := m.filesRules()
	return title, m.menu("path",
		is(far, mfFar)|
			is(far && rules.RemoteAllows(t.host, config.RemoteMenu), mfFarMenu)|
			is(!far || rules.RemoteAllows(t.host, config.RemotePreview), mfCanOpen)|
			is((!far || rules.RemoteAllows(t.host, config.RemoteOpenSystem)) && !m.IsRemoteClient(), mfOn)|
			is(far && rules.RemoteAllows(t.host, config.RemoteCopyHere) && !m.IsRemoteClient(), mfTarget)|
			is(far && rules.RemoteReadOnly(), mfReadOnly))
}

// PathMenuAction runs a row of the path menu on the path the menu was opened
// on.
func (m *OS) PathMenuAction(action string) tea.Cmd {
	t := m.menuPath
	if !t.active() {
		return nil
	}
	switch action {
	case "path_preview":
		return m.pathAction(t.host, t.path, t.line, pathActPreview)
	case "path_edit":
		return m.pathAction(t.host, t.path, t.line, pathActEdit)
	case "path_open_system":
		return m.pathAction(t.host, t.path, t.line, pathActSystem)
	case "path_copy_here":
		return m.pathAction(t.host, t.path, t.line, pathActCopyHere)
	case "path_reveal":
		return m.pathAction(t.host, t.path, t.line, pathActReveal)
	case "path_copy":
		m.ShowNotification("Copied the path.", "success", m.Settings.NotificationDuration)
		return tea.SetClipboard(t.path)
	case "path_copy_far":
		m.ShowNotification("Copied the host and the path.", "success", m.Settings.NotificationDuration)
		return tea.SetClipboard(t.host + ":" + t.path)
	}
	return nil
}
