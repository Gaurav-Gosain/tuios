package app

import (
	"cmp"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/composer"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/listnav"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/testknob"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const overlayKindTaskCapture = "taskcapture"

type tcField uint8

const (
	tcTask tcField = iota
	tcProject
	tcStage
	tcAgent
	tcMachine
	tcFields
)

const tcTaskRows = 6

const tcTitleMax = 200

var tcStages = []string{session.TaskStageTodo, session.TaskStagePlan}

type taskCapture struct {
	ed        *composer.Model
	wires     draftWires
	field     tcField
	project   string
	projectIn bool
	noProject bool
	stage     int
	agents    []spawnAgent
	agent     int
	agentsErr string
	agentsIn  bool
	waiting   bool
	waitStart bool
	waitNonce string
	machines  []string
	machine   int
	notice    string
	gen       uint64
	host      string
	session   string
}

func (m *OS) tcMachineValues() []string {
	if m.AttachedHost != "" {
		return nil
	}
	var hosts []string
	for _, h := range m.FederationHosts {
		if h.Name != federation.LocalHostName && h.Name != "" {
			hosts = append(hosts, h.Name)
		}
	}
	if len(hosts) == 0 {
		return nil
	}
	return append([]string{"", session.TaskMachineAny}, hosts...)
}

func tcMachineLabel(v string) string {
	switch v {
	case session.TaskMachineAny:
		return "Any machine"
	case "":
		return "This machine"
	}
	return v
}

func (s *taskCapture) lastField() tcField {
	if len(s.machines) == 0 {
		return tcAgent
	}
	return tcMachine
}

// TaskCaptureOpen reports whether the sheet is up and owns the keyboard.
func (m *OS) TaskCaptureOpen() bool { return m.taskCapture != nil && !m.taskCaptureClosed }

// OpenTaskCapture opens the sheet, with the draft of the last one when it
// was closed with esc.
func (m *OS) OpenTaskCapture() tea.Cmd {
	if m.TaskCaptureOpen() {
		return nil
	}
	if m.tcFiling != nil {
		return m.holdTaskCaptureOpen()
	}
	if m.SessionName == "" {
		m.ShowNotification("A task card needs a session. Start tuios with a daemon.", "warning", m.Settings.NotificationDuration)
		return nil
	}
	s := m.taskCapture
	if s == nil {
		s = &taskCapture{ed: composer.New(composer.Options{MaxRows: tcTaskRows, Placeholder: "What is the task? The first line is its title.", Images: true})}
	}
	m.taskCapture, m.taskCaptureClosed = s, false
	s.field, s.notice = tcTask, ""
	return m.tcLoad(s)
}

func (m *OS) tcLoad(s *taskCapture) tea.Cmd {
	m.tcOpenGen++
	if s.host != m.AttachedHost {
		s.agents = nil
	}
	if s.host != m.AttachedHost || s.session != m.SessionName {
		s.noProject = false
	}
	s.gen, s.host, s.session, s.agentsErr = m.tcOpenGen, m.AttachedHost, m.SessionName, ""
	s.agentsIn, s.projectIn, s.waiting = false, false, false
	s.ed.SetPreviewer(m.replyPreviewer())
	c := m.newReplyMentions("", "")
	if !m.BrowserClient && (!m.RemoteClient || m.SSHIsLoopback) && m.AttachedHost == "" {
		c.dir = m.spawnFolder()
	}
	s.ed.SetCompleter(c)
	s.wires = draftWires{mentions: c}
	s.project = ""
	picked := ""
	if s.machine < len(s.machines) {
		picked = s.machines[s.machine]
	}
	s.machines, s.machine = m.tcMachineValues(), 0
	if i := slices.Index(s.machines, picked); i >= 0 && s.machines != nil && picked != "" {
		s.machine = i
	}
	return m.tcReadCmd(s)
}

func (m *OS) tcReadCmd(s *taskCapture) tea.Cmd {
	var agents, project tea.Cmd
	if !s.agentsIn {
		agents = m.tcAgentsCmd(s.gen)
	}
	if !s.projectIn {
		if m.AttachedHost != "" {
			project = m.tcHostProjectCmd(s.gen)
		} else {
			project = tcProjectCmd(s.gen, s.wires.mentions.dir)
		}
		s.projectIn = project == nil
	}
	return batchCmds(agents, project)
}

func (m *OS) tcFileAfterWait(s *taskCapture) tea.Cmd {
	if !s.waiting {
		return nil
	}
	s.waiting, s.notice = false, ""
	if !m.TaskCaptureOpen() {
		return nil
	}
	return m.tcFile(s.waitStart, s.waitNonce)
}

func (m *OS) tcOpening(gen uint64) *taskCapture {
	if s := m.taskCapture; s != nil && s.gen == gen {
		return s
	}
	return nil
}

type tcProjectMsg struct {
	gen  uint64
	host string
	url  string
	err  error
}

func tcProjectCmd(gen uint64, dir string) tea.Cmd {
	if dir == "" {
		return nil
	}
	return func() tea.Msg {
		if hold := testknob.Millis("project_read_hold_ms"); hold > 0 {
			time.Sleep(hold)
		}
		url, err := worktree.OriginURL(dir)
		if err != nil || worktree.NormalizeRemote(url) == "" || strings.HasPrefix(worktree.NormalizeRemote(url), "file:") {
			return tcProjectMsg{gen: gen}
		}
		return tcProjectMsg{gen: gen, url: url}
	}
}

func (m *OS) tcHostProjectCmd(gen uint64) tea.Cmd {
	w := m.GetFocusedWindow()
	if w == nil {
		return nil
	}
	call, host, params := m.inboxActCaller(), m.AttachedHost, map[string]any{"session": m.SessionName, "window": w.ID}
	return func() tea.Msg {
		var st session.DispatchStatus
		raw, err := call("get-task-dispatch", params, 5*time.Second)
		if err == nil {
			err = jsonx.Unmarshal(raw, &st)
		}
		if err != nil || st.Board == nil {
			return tcProjectMsg{gen: gen, host: host, err: err}
		}
		return tcProjectMsg{gen: gen, host: host, url: st.Board.Project}
	}
}

func (m *OS) applyTCProject(msg tcProjectMsg) tea.Cmd {
	s := m.tcOpening(msg.gen)
	if s == nil {
		return nil
	}
	if msg.host == m.AttachedHost {
		s.project, s.projectIn = msg.url, true
		if msg.err != nil && !s.noProject {
			s.waiting, s.notice = false, "The project could not be read. Enter now adds the card to this session only."
			return nil
		}
	}
	return m.tcFileAfterWait(s)
}

func (s *taskCapture) projectLabel() string {
	if !s.projectIn && !s.noProject {
		return "looking"
	}
	if s.project == "" || s.noProject {
		return "None, this session"
	}
	p := worktree.NormalizeRemote(s.project)
	if _, path, ok := strings.Cut(p, "/"); ok {
		return path
	}
	return p
}

type tcAgentsMsg struct {
	gen    uint64
	host   string
	agents []spawnAgent
	err    error
}

func (m *OS) tcAgentsCmd(gen uint64) tea.Cmd {
	var there inboxVerbCall
	host := m.AttachedHost
	if host != "" {
		there = m.inboxActCaller()
	}
	return func() tea.Msg {
		info := spawnInfoCmd(0, "")().(spawnInfoMsg)
		installed := func(a spawnAgent) bool { return a.installed }
		if there != nil {
			var res struct {
				Agents []session.AgentReadiness `json:"agents"`
			}
			raw, err := there("agent-readiness", map[string]any{}, spawnReadyTimeout)
			if err == nil {
				err = jsonx.Unmarshal(raw, &res)
			}
			if err != nil {
				return tcAgentsMsg{gen: gen, host: host, err: err}
			}
			ready := map[string]bool{}
			for _, a := range res.Agents {
				ready[a.Harness] = a.Installed
			}
			installed = func(a spawnAgent) bool { return ready[a.id] }
		}
		var out []spawnAgent
		for _, a := range info.agents {
			if installed(a) {
				out = append(out, a)
			}
		}
		return tcAgentsMsg{gen: gen, host: host, agents: out}
	}
}

func (m *OS) applyTCAgents(msg tcAgentsMsg) tea.Cmd {
	s := m.tcOpening(msg.gen)
	if s == nil {
		return nil
	}
	if msg.host != m.AttachedHost {
		return m.tcFileAfterWait(s)
	}
	s.agentsErr, s.agentsIn = "", true
	if msg.err != nil {
		s.agentsErr = tcVerbMessage(msg.err)
	}
	cur := ""
	if s.agent < len(s.agents) {
		cur = s.agents[s.agent].id
	} else if m.Inbox.ck.spawnLast != "" {
		cur = m.Inbox.ck.spawnLast
	}
	s.agents = msg.agents
	s.agent = 0
	for i, a := range s.agents {
		if a.id == cur {
			s.agent = i
			break
		}
	}
	return m.tcFileAfterWait(s)
}

func (m *OS) closeTaskCapture(keep bool) {
	if keep {
		m.taskCaptureClosed = true
		return
	}
	m.taskCapture, m.taskCaptureClosed = nil, false
}

// TaskCapturePaste puts a paste into the task. An image path becomes the
// image, as in a reply.
func (m *OS) TaskCapturePaste(text string) tea.Cmd {
	s := m.taskCapture
	if !m.TaskCaptureOpen() || s.field != tcTask {
		return nil
	}
	s.notice, s.waiting = "", false
	return m.composerPasteCmd(s.ed, "", text)
}

// TaskCaptureKey handles a key while the sheet is up.
func (m *OS) TaskCaptureKey(msg tea.KeyPressMsg) tea.Cmd {
	s := m.taskCapture
	if !m.TaskCaptureOpen() {
		return nil
	}
	s.notice, s.waiting = "", false
	key := msg.String()
	switch key {
	case "tab":
		s.field = (s.field + 1) % tcFields
		return nil
	case "shift+tab":
		s.field = (s.field + tcFields - 1) % tcFields
		return nil
	case "ctrl+enter":
		return m.taskCaptureFile(true)
	case "esc":
		m.closeTaskCapture(true)
		return nil
	}
	if s.field == tcTask {
		switch s.ed.Update(msg, m.ProcessingRemoteKeys) {
		case composer.EventSend:
			return m.taskCaptureFile(false)
		case composer.EventClose:
			m.closeTaskCapture(true)
		case composer.EventCopy, composer.EventCut:
			return m.CopyFromEditor(s.ed.Copied())
		case composer.EventPaste:
			return m.composerClipboardCmd(s.ed, "")
		}
		return nil
	}
	d := 0
	switch key {
	case "left", "h":
		d = -1
	case "right", "l", "space":
		d = 1
	case "enter":
		return m.taskCaptureFile(false)
	}
	switch motion := m.ListKeys.Keys(key, true); motion {
	case listnav.Up:
		s.field--
		return nil
	case listnav.Down:
		s.field = min(s.field+1, s.lastField())
		return nil
	}
	step := func(i, n int) int { return (i + d + n) % max(n, 1) }
	switch s.field {
	case tcProject:
		if (s.project != "" || !s.projectIn) && d != 0 {
			s.noProject = !s.noProject
		}
	case tcStage:
		s.stage = step(s.stage, len(tcStages))
	case tcAgent:
		s.agent = step(s.agent, len(s.agents))
	case tcMachine:
		s.machine = step(s.machine, len(s.machines))
	}
	return nil
}

func tcSplit(parts []composer.Part) (title string, prompt []composer.Part) {
	var t strings.Builder
	inTitle := true
	for _, p := range parts {
		if !inTitle || p.Kind == composer.PartImage {
			prompt = append(prompt, p)
			continue
		}
		head, rest, cut := strings.Cut(p.Text, "\n")
		t.WriteString(head)
		if cut {
			inTitle = false
			if strings.TrimSpace(rest) != "" {
				prompt = append(prompt, composer.Part{Kind: p.Kind, Text: rest, N: p.N})
			}
		}
	}
	return strings.TrimSpace(t.String()), prompt
}

type tcFiledMsg struct {
	s    *taskCapture
	text string
	err  error
	next tea.Cmd
}

type tcStartedMsg struct {
	text string
	warn bool
}

func (m *OS) taskCaptureFile(start bool) tea.Cmd { return m.tcFile(start, m.inboxNonce()) }

func (m *OS) tcFile(start bool, nonce string) tea.Cmd {
	s := m.taskCapture
	if s.host != m.AttachedHost || s.session != m.SessionName {
		load := m.tcLoad(s)
		s.notice = "Moved to " + printableTitle(m.SessionName) + " on " + cmp.Or(printableTitle(m.AttachedHost), "this machine") + ". The choices were read again: check them and press enter again."
		return load
	}
	wait := func(why string) tea.Cmd {
		s.waiting, s.waitStart, s.waitNonce, s.notice = true, start, nonce, why
		return nil
	}
	parts, ok := s.ed.SubmitParts()
	if !ok {
		s.field = tcTask
		return nil
	}
	title, promptParts := tcSplit(parts)
	switch {
	case title == "":
		s.notice, s.field = "Write the task first. The first line is its title.", tcTask
		return nil
	case len(title) > tcTitleMax:
		s.notice, s.field = "The first line is the title, and it is longer than 200 bytes. Put the rest on the next line.", tcTask
		return nil
	case start && len(s.agents) == 0 && s.agentsErr != "":
		s.notice, s.field = "The agents on "+cmp.Or(printableTitle(m.AttachedHost), "this machine")+" could not be read: "+s.agentsErr, tcAgent
		return nil
	case start && len(s.agents) == 0 && !s.agentsIn:
		return wait("tuios looks for the agents on " + cmp.Or(printableTitle(m.AttachedHost), "this machine") + ". The card starts when it finds one.")
	case start && len(s.agents) == 0:
		s.notice, s.field = "No agent is installed on "+cmp.Or(printableTitle(m.AttachedHost), "this machine")+" to start.", tcAgent
		return nil
	case !s.projectIn && !s.noProject:
		return wait("tuios looks for the project of this pane. Then it adds the card.")
	}
	sess := m.SessionName
	project := ""
	if !s.noProject {
		project = s.project
	}
	where := sess
	if project != "" {
		where = s.projectLabel()
	}
	stage := tcStages[s.stage]
	machine := ""
	if s.machine < len(s.machines) {
		machine = s.machines[s.machine]
	}
	if machine != "" && project == "" {
		s.notice, s.field = "A card of the session only starts on this machine. Pick a project, or This machine.", tcMachine
		return nil
	}
	var agent spawnAgent
	if start {
		agent = s.agents[s.agent]
		m.Inbox.ck.spawnLast = agent.id
	}
	call := m.inboxActCaller()
	local := m.AttachedHost == ""
	build := ""
	if m.DaemonClient != nil {
		build = m.DaemonClient.ClientVersion()
	}
	others := sortx.DeleteFunc(slices.Clone(s.machines), func(v string) bool { return v == "" || v == session.TaskMachineAny || v == machine })
	m.closeTaskCapture(false)
	m.tcFiling = s
	return func() tea.Msg {
		prompt, images := tcAttachmentParts(promptParts)
		params := map[string]any{"session": sess, "title": title, "stage": stage, "human_nonce": nonce}
		if prompt != "" {
			params["prompt"] = prompt
		}
		if project != "" {
			params["project"] = project
		}
		if machine != "" {
			params["machine"] = machine
		}
		raw, err := call("add-task", params, tcAddTaskTimeout)
		if err != nil {
			return tcFiledMsg{s: s, err: err}
		}
		var row session.TaskRow
		if err := jsonx.Unmarshal(raw, &row); err != nil || row.ID == "" {
			return tcFiledMsg{s: s, err: errfmt.Errorf("read the add-task answer: no card id")}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "Added %s to %s.", row.ID, where)
		for _, im := range images {
			ap := map[string]any{"session": sess, "id": row.ID, "name": im.name, "human_nonce": nonce,
				"content": base64.StdEncoding.EncodeToString(im.data)}
			if _, err := call("attach-task", ap, 30*time.Second); err != nil {
				fmt.Fprintf(&b, " The image %s could not be attached: %s", im.name, printableTitle(err.Error()))
			}
		}
		filed := b.String()
		if !start {
			return tcFiledMsg{s: s, text: filed}
		}
		return tcFiledMsg{s: s, text: filed, next: func() tea.Msg {
			first := "Take task " + row.ID + ": tuios task get " + row.ID + "."
			if stage == session.TaskStagePlan {
				first = "Take task " + row.ID + ": tuios task get " + row.ID + ". Write a plan first, and wait for the person before you change files."
			}
			sp := map[string]any{"agent": agent.cmd, "session": sess, "task": row.ID, "human_nonce": nonce, "prompt": first}
			if stage == session.TaskStagePlan && slices.Contains(agent.launch.Permissions, "plan") {
				sp["permission_mode"] = "plan"
			}
			start := call
			where := ""
			if machine != "" {
				pp := map[string]any{"agent": agent.cmd, "task": row.ID, "task_session": sess, "local_origin": project}
				if machine != session.TaskMachineAny {
					pp["exclude"] = append(others, federation.LocalHostName)
				}
				if local {
					pp["env"] = map[string]string{"PATH": os.Getenv("PATH")}
				}
				ans, err := placeCall(call, pp)
				if err != nil {
					return tcStartedMsg{warn: true, text: filed + " " + agent.cmd + " did not start: " + tcVerbMessage(err)}
				}
				if host := ans.Host; host != "" {
					where = " on " + host
					sp["task"], sp["task_host"], sp["task_session"] = row.ID, ans.TaskHost, sess
					sp["repo_url"] = project
					if root := config.HostReposRoot(host); root != "" {
						sp["repos_root"] = root
					}
					if ans.Clone {
						sp["clone"] = true
					}
					start = hostCaller(host, build)
				}
			}
			if local && where == "" {
				sp["env"] = map[string]string{"PATH": os.Getenv("PATH")}
			}
			raw, err := start("start-agent", sp, spawnStartTimeout)
			if err != nil {
				return tcStartedMsg{warn: true, text: filed + " " + agent.cmd + " did not start: " + err.Error()}
			}
			var res struct {
				Ready  bool
				Reason string
			}
			_ = jsonx.Unmarshal(raw, &res)
			if !res.Ready && res.Reason != "" {
				return tcStartedMsg{warn: true, text: filed + " " + agent.cmd + " started on it and is not ready: " + printableTitle(res.Reason)}
			}
			return tcStartedMsg{text: filed + " " + agent.cmd + " works on it" + where + "."}
		}}
	}
}

func (m *OS) applyTCFiled(msg tcFiledMsg) tea.Cmd {
	if m.tcFiling != msg.s {
		return nil
	}
	m.tcFiling = nil
	pending := m.tcPending
	m.tcPending = nil
	if msg.err != nil {
		m.tcOpenGen++
		m.taskCapture, m.taskCaptureClosed = msg.s, false
		msg.s.gen, msg.s.notice = m.tcOpenGen, "The card was not added: "+msg.err.Error()
		return m.tcReadCmd(msg.s)
	}
	var open tea.Cmd
	if pending != nil && m.tcPendingHolds(pending) {
		open = m.OpenTaskCapture()
	}
	if msg.next != nil {
		return batchCmds(open, msg.next)
	}
	m.ShowNotification(msg.text, "success", m.Settings.NotificationDuration)
	return open
}

const tcAddTaskTimeout = 10 * time.Second

type tcPendingOpen struct {
	gen     uint64
	session string
	window  string
}

type tcPendingTimeoutMsg struct{ gen uint64 }

func (m *OS) holdTaskCaptureOpen() tea.Cmd {
	if m.tcPending != nil {
		return nil
	}
	m.tcPendingGen++
	gen := m.tcPendingGen
	m.tcPending = &tcPendingOpen{gen: gen, session: m.SessionName, window: m.GetFocusedWindowID()}
	return tea.Tick(tcAddTaskTimeout, func(time.Time) tea.Msg { return tcPendingTimeoutMsg{gen: gen} })
}

func (m *OS) tcPendingHolds(p *tcPendingOpen) bool {
	return !m.AnyOverlayOpen() && m.SessionName == p.session && m.GetFocusedWindowID() == p.window
}

func (m *OS) applyTCPendingTimeout(msg tcPendingTimeoutMsg) {
	if m.tcPending == nil || m.tcPending.gen != msg.gen {
		return
	}
	m.tcPending = nil
	m.ShowNotification("The last card is still being added. Open the sheet again in a moment.", "info", m.Settings.NotificationDuration)
}

func (m *OS) applyTCStarted(msg tcStartedMsg) {
	kind := "success"
	if msg.warn {
		kind = "warning"
	}
	m.ShowNotification(msg.text, kind, m.Settings.NotificationDuration)
}

func tcVerbMessage(err error) string {
	if callErr, ok := errors.AsType[*session.VerbCallError](err); ok {
		return printableTitle(callErr.Message)
	}
	return printableTitle(err.Error())
}

type tcImage struct {
	name string
	data []byte
}

func tcAttachmentParts(parts []composer.Part) (string, []tcImage) {
	var b strings.Builder
	var images []tcImage
	used := map[string]bool{}
	for i, p := range parts {
		if p.Kind != composer.PartImage || p.Image == nil {
			b.WriteString(p.Text)
			continue
		}
		name := p.Image.Name
		if name == "" {
			name = "image-" + strconv.Itoa(i+1) + "." + cmp.Or(p.Image.Format, "png")
		}
		ext := filepath.Ext(name)
		base := strings.TrimSuffix(name, ext)
		for n := 2; used[name]; n++ {
			name = base + "-" + strconv.Itoa(n) + ext
		}
		used[name] = true
		images = append(images, tcImage{name: name, data: p.Image.Data})
		if t := b.String(); t != "" && !strings.HasSuffix(t, " ") && !strings.HasSuffix(t, "\n") {
			b.WriteByte(' ')
		}
		b.WriteString(name)
		b.WriteString(" (attached) ")
	}
	return strings.TrimSpace(b.String()), images
}
