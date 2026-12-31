package spawn

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/store"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// Fields of the dialog, for where a notice shows.
const (
	FieldTask = iota + 1
	FieldAgent
	FieldModel
	FieldWhere
	FieldBranch
	FieldBase
	FieldAttempts
	FieldStart
)

// Where values.
const (
	InFolder   = 0
	InWorktree = 1
)

const startTimeout = 5 * time.Minute

// Verber runs a verb of the daemon on a connection of its own, waiting up
// to timeout: *client.Client.
type Verber interface {
	LongVerb(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error)
}

// Deps is what the dialog acts on.
type Deps struct {
	Store *store.Store
	// Notify shows a short message. Post runs fn on the main thread.
	Notify func(text string)
	Post   func(fn func())
	// Read reads the folder's state, Read when nil. Tests replace it.
	Read func(folder string) Info
}

// Sheet is the new agent dialog of one window.
type Sheet struct {
	Open  *ui.Signal[bool]
	Task  *ui.Signal[string]
	Model *ui.Signal[string]
	// Agent is the index of the agent in Info.Agents, Where InFolder or
	// InWorktree, Attempts how many to start.
	Agent, Where *ui.Signal[int]
	Attempts     *ui.Signal[float64]
	Branch, Base *ui.Signal[string]
	// Info is what Read found, Reading true until it is in.
	Info    *ui.Signal[Info]
	Reading *ui.Signal[bool]
	// Notice says why the dialog did not start, at the field NoticeAt.
	Notice   *ui.Signal[string]
	NoticeAt *ui.Signal[int]

	d          Deps
	folder     string
	session    string
	branchAuto string
	starting   bool
	gen        int
}

// New returns a closed dialog.
func New(d Deps) *Sheet {
	if d.Read == nil {
		d.Read = Read
	}
	return &Sheet{
		Open: ui.NewSignal(false), Task: ui.NewSignal(""), Model: ui.NewSignal(""),
		Agent: ui.NewSignal(0), Where: ui.NewSignal(InFolder), Attempts: ui.NewSignal(1.0),
		Branch: ui.NewSignal(""), Base: ui.NewSignal(""),
		Info: ui.NewSignalFunc(Info{}, func(a, b Info) bool { return false }), Reading: ui.NewSignal(false),
		Notice: ui.NewSignal(""), NoticeAt: ui.NewSignal(0), d: d,
	}
}

// Show opens the dialog for the folder of the session shown, from a
// handler. A task typed before and not started stays.
func (sh *Sheet) Show() {
	st := sh.d.Store
	sh.folder, sh.session = proto.Home(), ""
	if ss := st.Active(); ss != nil {
		data := ss.Data.Peek()
		sh.session = st.Session(st.Selected.Peek()).Name.Peek()
		if dir := data.WorkDir(); dir != "" && filepath.IsAbs(dir) {
			sh.folder = filepath.Clean(dir)
		}
	}
	sh.Notice.Set("")
	sh.Reading.Set(true)
	sh.Open.Set(true)
	sh.gen++
	gen, folder, read := sh.gen, sh.folder, sh.d.Read
	go func() {
		info := read(folder)
		sh.d.Post(func() { sh.apply(gen, info) })
	}()
}

func (sh *Sheet) apply(gen int, info Info) {
	if gen != sh.gen {
		return
	}
	prev := ""
	if old := sh.Info.Peek(); sh.Agent.Peek() < len(old.Agents) {
		prev = old.Agents[sh.Agent.Peek()].ID
	}
	sh.Info.Set(info)
	sh.Reading.Set(false)
	sh.Agent.Set(max(slices.IndexFunc(info.Agents, func(a Agent) bool { return a.ID == prev }), 0))
	if info.Repo == "" {
		sh.Where.Set(InFolder)
		sh.Attempts.Set(1)
	}
	if b := sh.Base.Peek(); b == "" || !slices.Contains(info.Branches, b) {
		sh.Base.Set(info.Head)
	}
}

// FollowTask sets the branch from the task, unless the user typed one.
func (sh *Sheet) FollowTask() {
	if cur := strings.TrimSpace(sh.Branch.Peek()); cur != "" && cur != sh.branchAuto {
		return
	}
	b := BranchName(sh.Task.Peek())
	sh.Branch.Set(b)
	sh.branchAuto = b
}

// AutoBranch tells whether the branch is the one the task suggests.
func (sh *Sheet) AutoBranch() bool {
	b := strings.TrimSpace(sh.Branch.Get())
	return b != "" && b == sh.branchAuto
}

// CanWorktree tells whether the folder is in a git repository.
func (sh *Sheet) CanWorktree() bool { return sh.Info.Peek().Repo != "" }

// SetWhere moves the agents to the folder or to worktrees.
func (sh *Sheet) SetWhere(w int) {
	if w == InWorktree && !sh.CanWorktree() {
		sh.fail(FieldWhere, sh.noWorktree())
		sh.Where.Set(InFolder)
		return
	}
	sh.Notice.Set("")
	sh.Where.Set(w)
	if w == InFolder {
		sh.Attempts.Set(1)
	}
}

// SetAttempts sets how many to start. More than one need worktrees.
func (sh *Sheet) SetAttempts(n int) {
	n = min(max(n, 1), MaxAttempts)
	if n > 1 && sh.Where.Peek() != InWorktree {
		if !sh.CanWorktree() {
			sh.fail(FieldAttempts, sh.noWorktree())
			n = 1
		} else {
			sh.Where.Set(InWorktree)
		}
	}
	sh.Attempts.Set(float64(n))
}

func (sh *Sheet) noWorktree() string {
	if sh.Reading.Peek() {
		return locales.SpawnReading()
	}
	return locales.SpawnNoRepo()
}

func (sh *Sheet) fail(f int, why string) {
	sh.Notice.Set(why)
	sh.NoticeAt.Set(f)
}

// Start checks the dialog and starts the agents. It returns false, with a
// notice, when something is missing.
func (sh *Sheet) Start() bool {
	info := sh.Info.Peek()
	task := strings.TrimSpace(sh.Task.Peek())
	branch := strings.TrimSpace(sh.Branch.Peek())
	base := strings.TrimSpace(sh.Base.Peek())
	model := strings.TrimSpace(sh.Model.Peek())
	worktree := sh.Where.Peek() == InWorktree
	attempts := int(sh.Attempts.Peek())
	switch {
	case sh.starting:
		sh.fail(FieldStart, locales.SpawnStarting())
	case sh.Reading.Peek():
		sh.fail(FieldStart, locales.SpawnReadingAll())
	case task == "":
		sh.fail(FieldTask, locales.SpawnWriteTask())
	case len(info.Agents) == 0:
		sh.fail(FieldAgent, locales.SpawnNoAgent())
	case !info.Agents[sh.Agent.Peek()].Installed:
		sh.fail(FieldAgent, locales.SpawnNotInstalled(info.Agents[sh.Agent.Peek()].Cmd))
	case strings.HasPrefix(model, "-"):
		sh.fail(FieldModel, locales.SpawnBadModel())
	case worktree && !sh.CanWorktree():
		sh.fail(FieldWhere, sh.noWorktree())
	case worktree && branch == "":
		sh.fail(FieldBranch, locales.SpawnWriteBranch())
	case worktree && strings.IndexFunc(branch, func(r rune) bool { return !session.FanNameChar(r) }) >= 0:
		sh.fail(FieldBranch, locales.SpawnBranchChars())
	case worktree && !session.FanNameRefOK(branch):
		sh.fail(FieldBranch, locales.SpawnBranchGit())
	case worktree && strings.HasPrefix(base, "-"):
		sh.fail(FieldBase, locales.SpawnBadBase())
	default:
		return sh.start(info, task, branch, base, model, worktree, attempts)
	}
	return false
}

func (sh *Sheet) start(info Info, task, branch, base, model string, worktree bool, attempts int) bool {
	v, ok := sh.d.Store.Commander().(Verber)
	if !ok {
		sh.fail(FieldStart, locales.SpawnNoDaemon())
		return false
	}
	ag := info.Agents[sh.Agent.Peek()]
	params := map[string]any{"prompt": task, "env": map[string]string{"PATH": os.Getenv("PATH")}}
	verb, what := "start-agent", ag.Cmd
	if worktree {
		verb, what = "fan", branch
		spec := ag.Cmd
		if model != "" {
			spec += " --model " + shellWord(model)
		}
		params["count"], params["name"], params["agent"], params["repo"] = attempts, branch, spec, sh.folder
		if base != "" {
			params["base"] = base
		}
		sh.d.Store.ExpectNew()
	} else {
		params["agent"], params["cwd"] = ag.Cmd, sh.folder
		if model != "" {
			params["args"] = []string{"--model", model}
		}
		if sh.session != "" {
			params["session"] = sh.session
		}
		if w := TaskWords(task, 3); len(w) > 0 {
			params["name"] = strings.Join(w, "-")
		}
	}
	sh.starting = true
	sh.Open.Set(false)
	switch {
	case !worktree:
		sh.d.Notify(locales.SpawnStartingFolder(what))
	case attempts > 1:
		sh.d.Notify(locales.SpawnStartingFan(attempts))
	default:
		sh.d.Notify(locales.SpawnStartingWorktree(ag.Cmd))
	}
	go func() {
		raw, err := v.LongVerb(verb, params, startTimeout)
		var res struct {
			Session      string `json:"session"`
			Reason       string `json:"reason"`
			Total        int    `json:"total"`
			Ready        bool   `json:"ready"`
			Group        string `json:"group"`
			PromptStatus string `json:"prompt_status"`
		}
		if err == nil {
			_ = json.Unmarshal(raw, &res)
		}
		sh.d.Post(func() {
			sh.starting = false
			if err != nil {
				msg := strings.TrimSuffix(strings.TrimSpace(err.Error()), ".")
				if ve, ok := errors.AsType[*session.VerbCallError](err); ok {
					msg = strings.TrimSuffix(strings.TrimSpace(ve.Message), ".")
				}
				sh.d.Notify(locales.SpawnFailed(msg))
				return
			}
			sh.Task.Set("")
			sh.Branch.Set("")
			sh.branchAuto = ""
			switch {
			case verb == "fan" && attempts > 1:
				sh.d.Notify(locales.SpawnStartedFan(res.Total, res.Group))
			case verb == "fan":
				sh.d.Notify(locales.SpawnStartedWorktree(what))
			case !res.Ready && res.Reason != "":
				sh.d.Notify(locales.SpawnNotReady(what))
			case res.PromptStatus != "" && res.PromptStatus != session.PromptSent:
				sh.d.Notify(locales.SpawnTaskNotSent(what))
			default:
				sh.d.Notify(locales.SpawnStartedIn(what, res.Session))
			}
		})
	}()
	return true
}
