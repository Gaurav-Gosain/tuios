// Package newtask is the New task form of guios: the text of a card, its
// project, its stage, the agent to start on it and its machine. It asks what
// the form of the terminal client asks and files the card the same way.
package newtask

import (
	"cmp"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/spawn"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

const (
	titleMax     = 200
	addTimeout   = 10 * time.Second
	imageTimeout = 30 * time.Second
	placeTimeout = 20 * time.Second
	startTimeout = 5 * time.Minute
)

var stages = []string{session.TaskStageTodo, session.TaskStagePlan}

// Fields of the form, for where a notice shows.
const (
	FieldTask = iota + 1
	FieldAgent
	FieldMachine
)

// Caller runs a verb of a daemon as the person and waits up to timeout.
type Caller interface {
	LongVerb(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error)
	HumanNonce() (string, error)
}

// Place is where the form was opened: the session, its machine ("" is this
// one), the window with the focus and its folder.
type Place struct {
	Session, Host, Window, Dir string
}

// Image is a picture that goes with the card.
type Image struct {
	Name string
	Data []byte
}

// Read is what the form reads as it opens: the project of the folder and the
// agents that are installed where the session runs.
type Read struct {
	Project string
	Agents  []spawn.Agent
	Err     error
}

// Deps is what the form acts on.
type Deps struct {
	// Where returns the place the card belongs to, ok false for none.
	Where func() (p Place, ok bool)
	// Call returns the daemon of a machine, "" for the one of this machine.
	Call func(host string) (Caller, error)
	// Hosts returns the names of the other machines.
	Hosts func() []string
	// ReposRoot returns the folder for clones on a machine, "" for none.
	ReposRoot func(host string) string
	// Image returns the picture that a paste holds. text is what was pasted.
	Image func(text string) (Image, bool)
	// Read reads the project and the agents, ReadPlace when nil.
	Read func(p Place, c Caller) Read
	// Notify shows a short message. Post runs fn on the main thread.
	Notify func(text string)
	Post   func(fn func())
}

// Sheet is the form of one window. What is typed stays until the card is
// added.
type Sheet struct {
	Open   *ui.Signal[bool]
	Task   *ui.Signal[string]
	Images *ui.Signal[[]Image]
	// NoProject keeps the card in the session. Stage is the index of the
	// stage, Agent the index in Found, Machine the index in Machines.
	NoProject, Stage, Agent, Machine *ui.Signal[int]
	Found                            *ui.Signal[Read]
	Reading                          *ui.Signal[bool]
	Machines                         *ui.Signal[[]string]
	Notice                           *ui.Signal[string]
	NoticeAt                         *ui.Signal[int]

	d      Deps
	at     Place
	agent  string
	gen    int
	filing bool
}

// New returns a closed form.
func New(d Deps) *Sheet {
	if d.Read == nil {
		d.Read = ReadPlace
	}
	return &Sheet{
		Open: ui.NewSignal(false), Task: ui.NewSignal(""), Images: ui.NewSignalFunc[[]Image](nil, func(_, _ []Image) bool { return false }),
		NoProject: ui.NewSignal(0), Stage: ui.NewSignal(0), Agent: ui.NewSignal(0), Machine: ui.NewSignal(0),
		Found: ui.NewSignalFunc(Read{}, func(_, _ Read) bool { return false }), Reading: ui.NewSignal(false),
		Machines: ui.NewSignalFunc[[]string](nil, slices.Equal), Notice: ui.NewSignal(""), NoticeAt: ui.NewSignal(0), d: d,
	}
}

// ReadPlace reads the project and the agents of p. It runs git or asks the
// daemon c, so call it off the main thread.
func ReadPlace(p Place, c Caller) Read {
	info := spawn.Read(p.Dir)
	var out Read
	if p.Host == "" {
		if n := worktree.NormalizeRemote(info.Origin); n != "" && !strings.HasPrefix(n, "file:") {
			out.Project = info.Origin
		}
		for _, a := range info.Agents {
			if a.Installed {
				out.Agents = append(out.Agents, a)
			}
		}
		return out
	}
	var st session.DispatchStatus
	raw, err := c.LongVerb("get-task-dispatch", map[string]any{"session": p.Session, "window": p.Window}, 5*time.Second)
	if err == nil && json.Unmarshal(raw, &st) == nil && st.Board != nil {
		out.Project = st.Board.Project
	}
	var res struct {
		Agents []session.AgentReadiness `json:"agents"`
	}
	raw, err = c.LongVerb("agent-readiness", map[string]any{}, 5*time.Second)
	if err == nil {
		err = json.Unmarshal(raw, &res)
	}
	out.Err = err
	for _, a := range info.Agents {
		if slices.ContainsFunc(res.Agents, func(r session.AgentReadiness) bool { return r.Harness == a.ID && r.Installed }) {
			out.Agents = append(out.Agents, a)
		}
	}
	return out
}

// Show opens the form for the session shown, from a handler.
func (sh *Sheet) Show() {
	if sh.Open.Peek() {
		return
	}
	if sh.filing {
		sh.d.Notify("The last card is still being added. Open the form again in a moment.")
		return
	}
	at, ok := sh.d.Where()
	if !ok {
		sh.d.Notify("A task card needs a session. Open a session first.")
		return
	}
	if at.Host != sh.at.Host || at.Session != sh.at.Session {
		sh.NoProject.Set(0)
	}
	sh.at = at
	picked := sh.machine()
	var machines []string
	if at.Host == "" {
		if hosts := sh.d.Hosts(); len(hosts) > 0 {
			machines = append([]string{"", session.TaskMachineAny}, hosts...)
		}
	}
	sh.Machines.Set(machines)
	sh.Machine.Set(max(slices.Index(machines, picked), 0))
	sh.Notice.Set("")
	sh.Reading.Set(true)
	sh.Open.Set(true)
	sh.gen++
	gen := sh.gen
	go func() {
		c, err := sh.d.Call(at.Host)
		found := Read{Err: err}
		if err == nil {
			found = sh.d.Read(at, c)
		}
		sh.d.Post(func() { sh.apply(gen, found) })
	}()
}

func (sh *Sheet) apply(gen int, found Read) {
	if gen != sh.gen {
		return
	}
	sh.Found.Set(found)
	sh.Reading.Set(false)
	sh.Agent.Set(max(slices.IndexFunc(found.Agents, func(a spawn.Agent) bool { return a.ID == sh.agent }), 0))
	if sh.Notice.Peek() == reading {
		sh.Notice.Set("")
	}
}

func (sh *Sheet) machine() string {
	if m := sh.Machines.Peek(); sh.Machine.Peek() < len(m) {
		return m[sh.Machine.Peek()]
	}
	return ""
}

// MachineLabel is the name of a machine in the form.
func MachineLabel(v string) string {
	switch v {
	case session.TaskMachineAny:
		return "Any machine"
	case "":
		return "This machine"
	}
	return v
}

// ProjectLabel is the short name of a project, "" for none.
func ProjectLabel(url string) string {
	p := worktree.NormalizeRemote(url)
	if _, path, ok := strings.Cut(p, "/"); ok {
		return path
	}
	return p
}

// Split cuts the text of a card into its title, the first line, and the rest.
func Split(text string) (title, prompt string) {
	title, prompt, _ = strings.Cut(strings.TrimSpace(text), "\n")
	return strings.TrimSpace(title), strings.TrimSpace(prompt)
}

// Paste takes the picture of a paste into the card. It reports false for a
// paste without one.
func (sh *Sheet) Paste(text string) bool {
	if sh.d.Image == nil {
		return false
	}
	im, ok := sh.d.Image(text)
	if !ok {
		return false
	}
	images := sh.Images.Peek()
	if im.Name == "" {
		im.Name = "image-" + strconv.Itoa(len(images)+1) + ".png"
	}
	ext := filepath.Ext(im.Name)
	base := strings.TrimSuffix(im.Name, ext)
	for n := 2; slices.ContainsFunc(images, func(o Image) bool { return o.Name == im.Name }); n++ {
		im.Name = base + "-" + strconv.Itoa(n) + ext
	}
	sh.Images.Set(append(slices.Clone(images), im))
	return true
}

// DropImage takes picture i out of the card.
func (sh *Sheet) DropImage(i int) {
	sh.Images.Set(slices.Delete(slices.Clone(sh.Images.Peek()), i, i+1))
}

const reading = "tuios still reads the project and the agents. Try again in a moment."

func (sh *Sheet) fail(field int, why string) {
	sh.Notice.Set(why)
	sh.NoticeAt.Set(field)
}

type card struct {
	title, prompt, project, stage, machine string
	images                                 []Image
	others                                 []string
	at                                     Place
	agent                                  spawn.Agent
	start                                  bool
}

// File adds the card, and starts the agent on it with start. It returns
// false, with a notice, when something is missing.
func (sh *Sheet) File(start bool) bool {
	found := sh.Found.Peek()
	c := card{at: sh.at, stage: stages[sh.Stage.Peek()], machine: sh.machine(), images: sh.Images.Peek(), start: start}
	c.title, c.prompt = Split(sh.Task.Peek())
	if sh.NoProject.Peek() == 0 {
		c.project = found.Project
	}
	where := cmp.Or(sh.at.Host, "this machine")
	switch {
	case c.title == "":
		sh.fail(FieldTask, "Write the task first. The first line is its title.")
	case len(c.title) > titleMax:
		sh.fail(FieldTask, "The first line is the title, and it is longer than 200 bytes. Put the rest on the next line.")
	case sh.Reading.Peek():
		sh.fail(0, reading)
	case start && found.Err != nil:
		sh.fail(FieldAgent, "The agents on "+where+" could not be read: "+said(found.Err)+".")
	case start && len(found.Agents) == 0:
		sh.fail(FieldAgent, "No agent is installed on "+where+" to start.")
	case c.machine != "" && c.project == "":
		sh.fail(FieldMachine, "A card of the session only starts on this machine. Pick a project, or This machine.")
	default:
		if start {
			c.agent = found.Agents[sh.Agent.Peek()]
			sh.agent = c.agent.ID
		}
		for _, m := range sh.Machines.Peek() {
			if m != "" && m != session.TaskMachineAny && m != c.machine {
				c.others = append(c.others, m)
			}
		}
		sh.file(c)
		return true
	}
	return false
}

func (sh *Sheet) file(c card) {
	sh.filing = true
	sh.Open.Set(false)
	go func() {
		id, call, note, err := sh.add(c)
		sh.d.Post(func() {
			sh.filing = false
			if err != nil {
				sh.fail(0, "The card was not added: "+said(err)+".")
				sh.Open.Set(true)
				return
			}
			sh.Task.Set("")
			sh.Images.Set(nil)
			if !c.start {
				sh.d.Notify(note)
			}
		})
		if err == nil && c.start {
			said := sh.start(c, id, call)
			sh.d.Post(func() { sh.d.Notify(note + " " + said) })
		}
	}()
}

type verb func(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error)

func (sh *Sheet) add(c card) (id string, call verb, note string, err error) {
	d, err := sh.d.Call(c.at.Host)
	if err != nil {
		return "", nil, "", err
	}
	nonce, err := d.HumanNonce()
	if err != nil {
		return "", nil, "", err
	}
	call = func(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
		if name != "place-agent" {
			params["human_nonce"] = nonce
		}
		return d.LongVerb(name, params, timeout)
	}
	prompt := c.prompt
	for _, im := range c.images {
		prompt = strings.TrimSpace(prompt + "\n" + im.Name + " (attached)")
	}
	params := map[string]any{"session": c.at.Session, "title": c.title, "stage": c.stage}
	for k, v := range map[string]string{"prompt": prompt, "project": c.project, "machine": c.machine} {
		if v != "" {
			params[k] = v
		}
	}
	raw, err := call("add-task", params, addTimeout)
	if err != nil {
		return "", nil, "", err
	}
	var row session.TaskRow
	if json.Unmarshal(raw, &row) != nil || row.ID == "" {
		return "", nil, "", errors.New("the daemon gave no card")
	}
	where := c.at.Session
	if c.project != "" {
		where = ProjectLabel(c.project)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Added %s to %s.", row.ID, where)
	for _, im := range c.images {
		if _, err := call("attach-task", map[string]any{"session": c.at.Session, "id": row.ID, "name": im.Name,
			"content": base64.StdEncoding.EncodeToString(im.Data)}, imageTimeout); err != nil {
			fmt.Fprintf(&b, " The image %s could not be attached: %s.", im.Name, said(err))
		}
	}
	return row.ID, call, b.String(), nil
}

func (sh *Sheet) start(c card, id string, call verb) string {
	failed := func(err error) string { return c.agent.Cmd + " did not start: " + said(err) + "." }
	prompt := "Take task " + id + ": tuios task get " + id + "."
	params := map[string]any{"agent": c.agent.Cmd, "session": c.at.Session, "task": id}
	if c.stage == session.TaskStagePlan {
		prompt += " Write a plan first, and wait for the person before you change files."
		if spawn.CanPlan(c.agent.ID) {
			params["permission_mode"] = "plan"
		}
	}
	params["prompt"] = prompt
	env := map[string]string{"PATH": os.Getenv("PATH")}
	where := ""
	if c.machine != "" {
		ask := map[string]any{"agent": c.agent.Cmd, "task": id, "task_session": c.at.Session, "local_origin": c.project, "env": env}
		if c.machine != session.TaskMachineAny {
			ask["exclude"] = append(c.others, federation.LocalHostName)
		}
		var ans session.PlaceAnswer
		raw, err := call("place-agent", ask, placeTimeout)
		if err == nil {
			err = json.Unmarshal(raw, &ans)
		}
		if err != nil {
			return failed(err)
		}
		if ans.Host != "" {
			far, err := sh.d.Call(ans.Host)
			if err != nil {
				return failed(err)
			}
			where = " on " + ans.Host
			params["task_host"], params["task_session"], params["repo_url"] = ans.TaskHost, c.at.Session, c.project
			if root := sh.d.ReposRoot(ans.Host); root != "" {
				params["repos_root"] = root
			}
			if ans.Clone {
				params["clone"] = true
			}
			call = func(name string, params map[string]any, timeout time.Duration) (json.RawMessage, error) {
				return far.LongVerb(name, params, timeout)
			}
		}
	}
	if c.at.Host == "" && where == "" {
		params["env"] = env
	}
	raw, err := call("start-agent", params, startTimeout)
	if err != nil {
		return failed(err)
	}
	var res struct {
		Ready  bool   `json:"ready"`
		Reason string `json:"reason"`
	}
	_ = json.Unmarshal(raw, &res)
	if !res.Ready && res.Reason != "" {
		return c.agent.Cmd + " started on it and is not ready: " + strings.TrimSuffix(res.Reason, ".") + "."
	}
	return c.agent.Cmd + " works on it" + where + "."
}

func said(err error) string {
	msg := err.Error()
	if ve, ok := errors.AsType[*session.VerbCallError](err); ok {
		msg = ve.Message
	}
	return strings.TrimSuffix(strings.TrimSpace(msg), ".")
}
