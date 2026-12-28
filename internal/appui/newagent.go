package appui

import (
	"cmp"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Caller runs a daemon verb on one machine.
type Caller func(verb string, params map[string]any, out any) error

// Quota is how much of its limits an agent program used on a machine.
type Quota struct {
	Harness string       `json:"harness"`
	Model   string       `json:"model,omitempty"`
	Week    *QuotaWindow `json:"week,omitempty"`
	Short   *QuotaWindow `json:"short,omitempty"`
}

// QuotaWindow is one limit: the share used, in percent, and its length.
type QuotaWindow struct {
	Used    float64 `json:"used_percent"`
	Reset   string  `json:"resets_at,omitempty"`
	Minutes int     `json:"window_minutes"`
}

func (q Quota) top() *QuotaWindow {
	if q.Week == nil || q.Short != nil && q.Short.Used > q.Week.Used {
		return q.Short
	}
	return q.Week
}

// Left says how much of the limit that is used most is left, or "".
func (q Quota) Left() string {
	w := q.top()
	if w == nil {
		return ""
	}
	left := int(max(0, 100-w.Used))
	switch {
	case w.Minutes <= 0 || w.Minutes >= 7*24*60:
		return fmt.Sprintf("%d%% left this week", left)
	case w.Minutes%60 == 0:
		return fmt.Sprintf("%d%% left in %d h", left, w.Minutes/60)
	}
	return fmt.Sprintf("%d%% left in %d min", left, w.Minutes)
}

// Share is the part that is left of the limit that is used most, from 0 to 1.
func (q Quota) Share() float32 {
	w := q.top()
	if w == nil {
		return 1
	}
	return float32(min(100, max(0, 100-w.Used)) / 100)
}

// Full says when that limit starts again, as "full again at 18:00" or "full
// again on Friday", or "".
func (q Quota) Full(now time.Time) string {
	w := q.top()
	if w == nil {
		return ""
	}
	t, err := time.Parse(time.RFC3339, w.Reset)
	if err != nil || !t.After(now) {
		return ""
	}
	t = t.In(now.Location())
	day := func(t time.Time) time.Time {
		y, m, d := t.Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	switch days := int(day(t).Sub(day(now)).Hours() / 24); {
	case days == 0:
		return "full again at " + t.Format("15:04")
	case days == 1:
		return "full again tomorrow at " + t.Format("15:04")
	case days < 7:
		return "full again on " + t.Format("Monday")
	}
	return "full again on " + t.Format("2 January")
}

// Words is what is left and when it is full again, as "62% left, full again at
// 18:00", or "".
func (q Quota) Words(now time.Time) string {
	if q.top() == nil {
		return ""
	}
	left := fmt.Sprintf("%d%% left", int(q.Share()*100+0.5))
	if full := q.Full(now); full != "" {
		return left + ", " + full
	}
	return left
}

// AgentProgram is an agent that a machine can start.
type AgentProgram struct {
	Harness    string `json:"harness"`
	Name       string `json:"name"`
	Command    string `json:"command"`
	Installed  bool   `json:"installed"`
	SignedIn   string `json:"signed_in"`
	UsageLimit bool   `json:"usage_limit"`
	Quota      *Quota `json:"-"`
	// Uses counts its agents and conversations on the machine.
	Uses int `json:"-"`
}

// Label is what to call the program. It is one word where the maker has one:
// "Claude" for Claude Code.
func (g AgentProgram) Label() string {
	return strings.TrimSuffix(cmp.Or(g.Name, g.Command, g.Harness), " Code")
}

// Ready reports whether a new agent of this program can work now.
func (g AgentProgram) Ready() bool { return g.SignedIn != "no" && !g.UsageLimit }

// Note is the short line beside the program: why it cannot work, or how much
// of its quota is left.
func (g AgentProgram) Note() string {
	switch {
	case g.SignedIn == "no":
		return "Not signed in"
	case g.UsageLimit:
		return "Usage limit"
	case g.Quota != nil:
		return g.Quota.Left()
	}
	return ""
}

// StartChoices is what a machine offers for a new agent: its programs, the
// one used most first and then those that are signed in, and the folders used
// last.
type StartChoices struct {
	Agents  []AgentProgram
	Folders []string
}

const foldersKept = 8

// ReadStartChoices reads what a machine offers for a new agent. st is what
// the app knows about the machine. Without the list of programs it gives the
// error. The quota and the older folders are left out when they do not load.
func ReadStartChoices(call Caller, st State) (StartChoices, error) {
	var ready struct {
		Agents []AgentProgram `json:"agents"`
	}
	var past struct {
		Conversations []pastTalk `json:"conversations"`
	}
	var usage struct {
		Quota []Quota `json:"quota"`
	}
	var err error
	var wg sync.WaitGroup
	wg.Go(func() { err = call("agent-readiness", map[string]any{}, &ready) })
	wg.Go(func() { _ = call("list-conversations", map[string]any{}, &past) })
	wg.Go(func() { _ = call("pane-usage", map[string]any{"quota": true}, &usage) })
	wg.Wait()
	if err != nil {
		return StartChoices{}, err
	}
	uses := map[string]int{}
	for _, ag := range st.Agents {
		uses[ag.Harness]++
	}
	for _, p := range past.Conversations {
		uses[p.Harness]++
	}
	var out StartChoices
	for _, g := range ready.Agents {
		if !g.Installed || g.Command == "" {
			continue
		}
		g.Uses = uses[g.Harness]
		for _, q := range usage.Quota {
			if q.Harness == g.Harness && q.top() != nil && (g.Quota == nil || g.Quota.top().Used < q.top().Used) {
				g.Quota = &q
			}
		}
		out.Agents = append(out.Agents, g)
	}
	unsure := func(g AgentProgram) int {
		if g.SignedIn == "yes" {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out.Agents, func(x, y AgentProgram) int { return cmp.Or(y.Uses-x.Uses, unsure(x)-unsure(y)) })
	out.Folders = lastFolders(st, past.Conversations)
	return out, nil
}

type pastTalk struct {
	Harness string `json:"harness"`
	Cwd     string `json:"cwd"`
	EndedAt int64  `json:"ended_at"`
}

// OpenFolders are the folders of the agents and the sessions of a machine, the
// one used last first. They need no call to the machine.
func OpenFolders(st State) []string { return lastFolders(st, nil) }

func lastFolders(st State, past []pastTalk) []string {
	type use struct {
		dir string
		at  int64
	}
	var all []use
	for _, ag := range st.Agents {
		if ag.Host == "" {
			all = append(all, use{ag.Cwd, ag.StateAt})
		}
	}
	for _, p := range past {
		all = append(all, use{p.Cwd, p.EndedAt})
	}
	slices.SortStableFunc(all, func(x, y use) int { return cmp.Compare(y.at, x.at) })
	for _, s := range st.Sessions {
		all = append(all, use{dir: s.Folder()})
	}
	var out []string
	for _, u := range all {
		if dir := path.Clean(u.dir); path.IsAbs(dir) && !slices.Contains(out, dir) && len(out) < foldersKept {
			out = append(out, dir)
		}
	}
	return out
}

// NewAgent is what the person chose for a new agent.
type NewAgent struct {
	Text     string
	Pictures int
	Harness  string
	Folder   string
	// Worktree starts the agent in a new worktree of the repository in
	// Folder, so that its changes stay apart.
	Worktree bool
	// Card is the task card the agent takes, or nil.
	Card *Card
}

// Defaults fills in what the person did not choose. last is the start before
// this one on the machine. With text, the result can start as it is.
func (c StartChoices) Defaults(n, last NewAgent) NewAgent {
	ready := func(h string) bool { g, ok := c.Agent(h); return ok && g.Ready() }
	want := []string{n.Harness}
	if n.Card != nil {
		want = append(want, n.Card.Harness)
	}
	want = append(want, last.Harness)
	for _, g := range c.Agents {
		want = append(want, g.Harness)
	}
	if n.Harness == "" {
		if i := slices.IndexFunc(want, ready); i >= 0 {
			n.Harness = want[i]
		} else if len(c.Agents) > 0 {
			n.Harness = c.Agents[0].Harness
		}
	}
	if n.Folder == "" {
		n.Folder = last.Folder
	}
	if n.Folder == "" && len(c.Folders) > 0 {
		n.Folder = c.Folders[0]
	}
	if n.Text == "" && n.Card != nil {
		n.Text = n.Card.Title
	}
	return n
}

// Agent is the program with the harness id h.
func (c StartChoices) Agent(h string) (AgentProgram, bool) {
	i := slices.IndexFunc(c.Agents, func(g AgentProgram) bool { return g.Harness == h })
	if i < 0 {
		return AgentProgram{}, false
	}
	return c.Agents[i], true
}

// Rights are the rights that the start needs on its machine.
func (n NewAgent) Rights() []string {
	out := []string{"open"}
	if n.Text != "" || n.Pictures > 0 || n.Card != nil {
		out = append(out, "write")
	}
	if n.Pictures > 0 {
		out = append(out, "files")
	}
	return out
}

type startProblem string

func (p startProblem) Error() string { return string(p) }

const chooseAgent startProblem = "Choose an agent."

// Problem says in plain words why n cannot start on machine, or "".
func (c StartChoices) Problem(machine string, n NewAgent) string {
	g, ok := c.Agent(n.Harness)
	switch {
	case len(c.Agents) == 0:
		return "No agent program is installed on " + machine + "."
	case !ok:
		return chooseAgent.Error()
	case g.SignedIn == "no":
		return g.Label() + " is not signed in on " + machine + ". Sign in there, or choose another agent."
	case !path.IsAbs(n.Folder):
		return "Choose a folder."
	case n.Worktree && n.Card != nil && n.Card.Project == "":
		return "This task has no project, so its agent cannot work in a new worktree."
	}
	return ""
}

// Warning says what the person must know before n starts, or "".
func (c StartChoices) Warning(n NewAgent) string {
	if g, ok := c.Agent(n.Harness); ok && g.UsageLimit {
		return g.Label() + " is at its usage limit. A new agent can stop at once."
	}
	return ""
}

// StartedAgent is where a new agent runs. The first prompt goes to its queue,
// which types it when the agent is ready.
type StartedAgent struct {
	Session, Window, Name, Harness string
	// Branch and Folder are set for a new worktree.
	Branch, Folder string
	// Note says what did not work beside the start.
	Note string
}

// Undo closes the terminal of an agent that was just started and puts its card
// back, while the agent still holds the card as the start left it. It never
// ends a session with a terminal in it. A new worktree goes only when nothing in
// it changed and no other terminal is open there, and kept says what stays and
// why. The branch always stays.
func (s StartedAgent) Undo(call Caller, card *Card) (kept string, err error) {
	var stays string
	if card != nil {
		stays, err = s.putBack(call, card)
	}
	clean := s.Branch != "" && s.unchanged(call)
	if stop := call("close-window", map[string]any{"session": s.Session, "window": s.Window}, nil); stop != nil {
		return "", errors.Join(err, stop)
	}
	copied := " Its copy " + s.Branch + " stays, because it can hold changes."
	switch {
	case s.Branch == "":
		copied = ""
	case !clean:
	case !s.empty(call):
		copied = " Its copy " + s.Branch + " stays, because another terminal can use it."
	default:
		gone := call("remove-worktree", map[string]any{"session": s.Session}, nil)
		if dc.VerbReplyLost(gone) {
			return "", errors.Join(err, gone)
		}
		if gone == nil {
			copied = ""
		}
	}
	if stays += copied; stays != "" {
		stays = "The agent stopped." + stays
	}
	return stays, err
}

// releasedStep is a line of a card's history.
type releasedStep struct {
	Action string `json:"action"`
	By     string `json:"by"`
	Holder string `json:"holder"`
	Reason string `json:"reason"`
}

// quit reports whether the daemon took the card from a pane because its agent
// ended. No person or agent changed the card then.
func (r releasedStep) quit(window string) bool {
	return r.Action == "released" && r.By == "tuios" && r.Holder == window && r.Reason == "agent left"
}

func (s StartedAgent) putBack(call Caller, card *Card) (stays string, err error) {
	var now struct {
		dc.Task
		History []releasedStep `json:"history"`
	}
	if err := call("get-task", map[string]any{"session": card.Session, "id": card.ID}, &now); err != nil {
		return "", err
	}
	was := card.Stage
	if s.Note == "" && (was == dc.StageTodo || was == dc.StagePlan || was == "") {
		was = dc.StageDoing
	}
	quit := now.Holder == nil && len(now.History) > 0 && now.History[len(now.History)-1].quit(s.Window)
	mine := quit || now.Holder != nil && now.Holder.Window == s.Window
	if s.Note != "" {
		mine = now.Holder == nil
	}
	changed := " Its card stays, because it changed."
	if s.Note != "" {
		changed = ""
	}
	if !mine || now.Stage != was || now.Blocked != nil || now.Title != card.Title {
		return changed, nil
	}
	back := []VerbCall{card.stage(card.Stage)}
	if s.Note == "" && !quit {
		back = append([]VerbCall{card.step("release-task", nil)}, back...)
	}
	if card.Blocked != nil {
		back = append(back, card.step("block-task", map[string]any{"reason": card.Blocked.Reason}))
	}
	err = RunOn(call, &now.Task, &back)
	if dc.VerbErrCode(err) == dc.ErrVerbConditionFailed {
		return changed, nil
	}
	return "", err
}

func (s StartedAgent) unchanged(call Caller) bool {
	var out struct {
		Worktrees []struct {
			Changes *int `json:"changes"`
			Commits *int `json:"commits"`
		} `json:"worktrees"`
	}
	if call("list-worktrees", map[string]any{"session": s.Session, "changes": true}, &out) != nil || len(out.Worktrees) != 1 {
		return false
	}
	w := out.Worktrees[0]
	return w.Changes != nil && *w.Changes == 0 && w.Commits != nil && *w.Commits == 0
}

// empty reports whether no terminal but the one of the agent is in the session.
func (s StartedAgent) empty(call Caller) bool {
	var out struct {
		Windows []struct {
			ID string `json:"window_id"`
		} `json:"windows"`
	}
	if call("list-windows", map[string]any{"session": s.Session}, &out) != nil {
		return false
	}
	for _, w := range out.Windows {
		if w.ID != s.Window {
			return false
		}
	}
	return true
}

// Listed reports whether the machine lists the agent, so that its queue takes
// a prompt.
func (s StartedAgent) Listed(st State) bool {
	return slices.ContainsFunc(st.Agents, func(ag dc.Agent) bool {
		return ag.Window == s.Window && ag.Session == s.Session && ag.Harness != ""
	})
}

// ErrStartUnsure says that the machine did not confirm the start, so the agent
// can run already.
var ErrStartUnsure error = startProblem("The machine did not confirm the start. Look at Agents before you start it again.")

const branchTries = 5

// Start starts n on the machine of call and returns at once. It sends no
// text: the caller queues it when the agent is listed, and can keep it on the
// device until then.
func (c StartChoices) Start(call Caller, st State, n NewAgent) (StartedAgent, error) {
	g, ok := c.Agent(n.Harness)
	if !ok {
		return StartedAgent{}, chooseAgent
	}
	if n.Card == nil || n.Card.Blocked == nil {
		return startAgent(call, st, g, n)
	}
	if err := Run(call, []VerbCall{n.Card.step("block-task", map[string]any{"clear": true})}); err != nil {
		return StartedAgent{}, err
	}
	s, err := startAgent(call, st, g, n)
	if err != nil && !errors.Is(err, ErrStartUnsure) {
		_ = Run(call, []VerbCall{n.Card.step("block-task", map[string]any{"reason": n.Card.Blocked.Reason})})
	}
	return s, err
}

func startAgent(call Caller, st State, g AgentProgram, n NewAgent) (StartedAgent, error) {
	if n.Worktree {
		return startInWorktree(call, st, g, n)
	}
	session := SessionFor(n.Folder, st)
	if n.Card != nil && n.Card.Project == "" {
		session = n.Card.Session
	}
	p := map[string]any{"session": session, "agent": g.Command, "cwd": n.Folder, "no_wait": true, "focus": false}
	name := AgentName(n.Text, st)
	if name != "" {
		p["name"] = name
	}
	if n.Card != nil {
		p["task"], p["task_session"] = n.Card.ID, n.Card.Session
	}
	var out struct {
		Session  string `json:"session"`
		Window   string `json:"window_id"`
		Name     string `json:"name"`
		TaskNote string `json:"task_note"`
	}
	if err := call("start-agent", p, &out); err != nil {
		if dc.VerbReplyLost(err) {
			return StartedAgent{}, ErrStartUnsure
		}
		return StartedAgent{}, err
	}
	return StartedAgent{Session: cmp.Or(out.Session, session), Window: out.Window, Name: cmp.Or(out.Name, name, g.Label()), Harness: g.Harness, Note: out.TaskNote}, nil
}

func startInWorktree(call Caller, st State, g AgentProgram, n NewAgent) (StartedAgent, error) {
	base := BranchName(n.Text)
	var out struct {
		Session string `json:"session"`
		Window  string `json:"window_id"`
		Branch  string `json:"branch"`
		Path    string `json:"path"`
	}
	var err error
	for try := 1; try <= branchTries; try++ {
		branch := base
		if try > 1 {
			branch = fmt.Sprintf("%s-%d", base, try)
		}
		err = call("new-worktree", map[string]any{"repo": n.Folder, "branch": branch, "new_branch": true, "command": []string{g.Command}}, &out)
		if dc.VerbErrCode(err) != "branch_exists" {
			break
		}
	}
	if err != nil {
		if dc.VerbReplyLost(err) {
			return StartedAgent{}, ErrStartUnsure
		}
		return StartedAgent{}, err
	}
	s := StartedAgent{Session: out.Session, Window: out.Window, Name: AgentName(n.Text, st), Harness: g.Harness, Branch: out.Branch, Folder: out.Path}
	if s.Name == "" {
		s.Name = g.Label()
	} else if call("set-window", map[string]any{"session": s.Session, "window": s.Window, "name": s.Name}, nil) != nil {
		s.Name = g.Label()
	}
	if n.Card != nil && call("claim-task", map[string]any{"session": n.Card.Session, "id": n.Card.ID, "window": s.Window}, nil) != nil {
		s.Note = "The agent runs, but it did not take the task."
	}
	return s, nil
}

// SessionFor is the session for a new agent in folder: the one that is open
// there, or a new name after the folder.
func SessionFor(folder string, st State) string {
	folder = path.Clean(folder)
	taken := map[string]bool{}
	for _, s := range st.Sessions {
		taken[s.Name] = true
	}
	for _, s := range st.Sessions {
		if d := s.Folder(); d != "" && path.Clean(d) == folder {
			return s.Name
		}
	}
	for _, ag := range st.Agents {
		if ag.Host == "" && ag.Cwd != "" && path.Clean(ag.Cwd) == folder && taken[ag.Session] {
			return ag.Session
		}
	}
	return unused(cmp.Or(slug(path.Base(folder), 32), "agents"), taken)
}

// AgentName is a short name for an agent from the first words of its task, or
// "" for a task with no letters.
func AgentName(text string, st State) string {
	taken := map[string]bool{}
	for _, ag := range st.Agents {
		taken[ag.Name] = true
	}
	name := slug(firstWords(text, 4), 28)
	if name == "" {
		return ""
	}
	return unused(name, taken)
}

// BranchName is a branch for a task.
func BranchName(text string) string {
	return cmp.Or(slug(firstWords(text, 6), 40), "agent")
}

func unused(name string, taken map[string]bool) string {
	out := name
	for i := 2; taken[out]; i++ {
		out = fmt.Sprintf("%s-%d", name, i)
	}
	return out
}

func firstWords(text string, n int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(text), "\n")
	words := strings.Fields(line)
	return strings.Join(words[:min(n, len(words))], " ")
}

func slug(text string, limit int) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case r < 128 && (unicode.IsLetter(r) || unicode.IsDigit(r)):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > limit {
		s = s[:limit]
		if i := strings.LastIndexByte(s, '-'); i > limit/2 {
			s = s[:i]
		}
	}
	return strings.Trim(s, "-")
}
