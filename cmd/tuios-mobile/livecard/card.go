package livecard

import (
	"bytes"
	"encoding/json"
	"runtime"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Look is how the card is drawn.
type Look string

// The looks of the card. Automatic is only a choice of the person: a Card has
// one of the other three.
const (
	Automatic Look = ""
	Task      Look = "task"
	List      Look = "list"
	Tilly     Look = "tilly"
)

// State is what an agent on the card does, and the mood of the whole card.
type State string

// The states of an agent. Lost says that the machine gave no news.
const (
	Works   State = "works"
	Needs   State = "needs"
	Ended   State = "ended"
	Stopped State = "stopped"
	Lost    State = "lost"
)

// StepKind picks the sign of a step.
type StepKind string

// The kinds of a step.
const (
	Edit   StepKind = "edit"
	Run    StepKind = "run"
	Read   StepKind = "read"
	Search StepKind = "search"
	Think  StepKind = "think"
	Other  StepKind = "other"
)

// The answers that a button of the card gives.
const (
	Allow = "allow"
	Deny  = "deny"
)

// MostAgents is how many agents a card names. The others are in More.
const MostAgents = 3

const (
	nameMost    = 40
	whereMost   = 60
	stepMost    = 80
	planMost    = 80
	sayMost     = 160
	wordsMost   = 120
	commandMost = 80
	noteMost    = 120
	titleMost   = 80
	chipMost    = 16
	linesMost   = 400

	stateMost = 3800
)

// Agent is one agent on the card. A fact that nobody knows is nil or empty, and
// the card then leaves it out.
type Agent struct {
	Name string `json:"name"`
	// Where is the session and the machine: "web on devbox".
	Where string `json:"where"`
	State State  `json:"state"`
	// Since is when this state began, unix milliseconds, or 0.
	Since int64 `json:"since,omitempty"`
	// Took is how long the turn of an ended agent was, in milliseconds, or 0.
	Took    int64    `json:"took,omitempty"`
	Step    *Step    `json:"step,omitempty"`
	Plan    *Plan    `json:"plan,omitempty"`
	Changes *Changes `json:"changes,omitempty"`
	// Say is the first sentence of the last words of the agent.
	Say string `json:"say,omitempty"`
	Ask *Ask   `json:"ask,omitempty"`
}

// Step is what an agent does now. Word is the verb: "Edit". Text is what it acts
// on: "split.go".
type Step struct {
	Kind StepKind `json:"kind"`
	Word string   `json:"word"`
	Text string   `json:"text,omitempty"`
}

// Plan is the task list of an agent. Done counts the finished steps. At is the
// number of the step in work, from 1, or 0 when none is. Now is its text.
type Plan struct {
	Done  int    `json:"done"`
	At    int    `json:"at,omitempty"`
	Total int    `json:"total"`
	Now   string `json:"now,omitempty"`
}

// Changes counts what an agent changed in its files.
type Changes struct {
	Files   int `json:"files"`
	Added   int `json:"added"`
	Removed int `json:"removed"`
}

// Ask is a question that waits for the person.
type Ask struct {
	// ID names the question on its machine. The card hands it back with an
	// answer and does not read it.
	ID string `json:"id"`
	// Kind is approval, plan, ask or question.
	Kind string `json:"kind"`
	// Short says only what kind of question it is, for a locked screen that
	// shows no more: "asks to run a command".
	Short string `json:"short"`
	Words string `json:"words"`
	// Command is all of the command, file or address that the question is
	// about, or empty when it is not known or does not fit. Shell says that it
	// is a command.
	Command string `json:"command,omitempty"`
	Shell   bool   `json:"shell,omitempty"`
	Risky   bool   `json:"risky,omitempty"`
	// May are the buttons: Allow, Deny. It is empty when only the app answers.
	May []string `json:"may,omitempty"`
	// Unlocked says that a touch on a locked device may answer. iOS always
	// asks for the unlock.
	Unlocked bool `json:"unlocked,omitempty"`
	// Part is the start of a command that does not fit, and Long says that
	// there is one. The words of the card show it. The buttons never allow it.
	Part string `json:"-"`
	Long bool   `json:"long,omitempty"`
	// Note takes the place of the buttons after a press: "Sending", then what
	// the machine reported.
	Note string `json:"note,omitempty"`
	// Item names the question on this device, or is empty while the person needs
	// no call for it. The card does not get it.
	Item string `json:"-"`
}

// Chooser picks the look of the card. It keeps a look until the number of
// agents or the kind of their state changes, so a new step never changes it.
type Chooser struct {
	set  bool
	key  chosenFor
	look Look
}

type chosenFor struct {
	agents, needs int
	works         bool
}

// Choose returns the look for the agents of c, with wish the choice of the
// person. known is false while the app has not read yet what the agents did:
// the look is then open until it has.
func (h *Chooser) Choose(wish Look, c Card, known bool) Look {
	if wish != Automatic {
		*h = Chooser{}
		return wish
	}
	k := chosenFor{agents: len(c.Agents) + c.More}
	for _, a := range c.Agents {
		switch a.State {
		case Needs:
			k.needs = min(k.needs+1, 2)
		case Works, Lost:
			k.works = true
		}
	}
	over := !k.works && k.needs == 0
	if h.set && (k == h.key || over) {
		return h.look
	}
	look := Task
	switch {
	case k.needs == 1:
	case k.needs > 1, k.agents > 1:
		look = List
	case k.agents == 1 && c.Agents[0].Plan == nil && c.Agents[0].Say != "":
		look = Tilly
	}
	if known && k.agents > 0 {
		*h = Chooser{set: true, key: k, look: look}
	}
	return look
}

// Clean is s on one line, without control characters and without the
// characters that turn or hide text.
func Clean(s string) string {
	return strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError, unsafe(r):
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))), " ")
}

const zeroWidthJoiner = 0x200d

func unsafe(r rune) bool {
	switch r {
	case 0x115f, 0x1160, 0x3164, 0xffa0, 0x2800:
		return true
	}
	return unicode.IsControl(r) || r != zeroWidthJoiner && unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs, unicode.Zl, unicode.Zp)
}

const (
	ellipsis = "…"
	charMost = 64
	charRoom = 4
)

// Cut is s with at most most characters, as a person counts them, and with
// room for charRoom bytes for each. An ellipsis takes the place of what is left out.
func Cut(s string, most int) string {
	if most <= 0 {
		return ""
	}
	it := graphemes.FromString(s)
	room := most*charRoom + charMost
	n, end := 0, 0
	for it.Next() {
		n++
		if n <= most && it.Start() <= room-len(ellipsis) {
			end = it.Start()
		}
		if n > most || it.End() > room || it.End()-it.Start() > charMost {
			return strings.TrimRight(s[:end], " ") + ellipsis
		}
	}
	return s
}

// FirstSentence is the first sentence of s.
func FirstSentence(s string) string {
	s = Clean(s)
	for i, r := range s {
		end := i + utf8.RuneLen(r)
		switch r {
		case '.', '!', '?':
			if end < len(s) && s[end] != ' ' || r == '.' && shortened(s[:i]) {
				continue
			}
			return s[:end]
		case '。', '！', '？':
			return s[:end]
		}
	}
	return s
}

func shortened(s string) bool {
	word := strings.ToLower(strings.TrimLeft(s[strings.LastIndexByte(s, ' ')+1:], "("))
	switch word {
	case "e.g", "i.e", "etc", "vs", "approx", "no", "mr", "ms", "dr":
		return true
	}
	return word != "" && len(word) < 3 && strings.Trim(word, "0123456789") == ""
}

// WholeCommand is cmd when the card can show all of it as it is. A card never
// has a button that allows a command that it does not show. Android measures the
// command again for its card, so there it may be longer.
func WholeCommand(cmd string) (string, bool) {
	cmd = strings.TrimSpace(cmd)
	odd := func(r rune) bool {
		return r == zeroWidthJoiner || r != ' ' && unicode.IsSpace(r) || unsafe(r)
	}
	if cmd == "" || !utf8.ValidString(cmd) || strings.ContainsFunc(cmd, odd) || Cut(cmd, commandRoom()) != cmd {
		return "", false
	}
	return cmd, true
}

// PartOf is the start of a command that the card cannot show whole.
func PartOf(cmd string) string { return Cut(Clean(cmd), commandRoom()) }

func commandRoom() int {
	if runtime.GOOS == "android" {
		return 2 * commandMost
	}
	return commandMost
}

// Fit is c with its texts clean and short enough for the state of a Live
// Activity. It leaves out facts of the last agents first, and never cuts a
// command that has a button to allow it.
func (c Card) Fit() Card {
	c.Title, c.Side, c.Chip = short(c.Title, titleMost), short(c.Side, whereMost), short(c.Chip, chipMost)
	c.Body, c.Short = lines(c.Body), lines(c.Short)
	if n := len(c.Agents) - MostAgents; n > 0 {
		c.More += n
		c.Agents = c.Agents[:MostAgents]
	}
	agents := make([]Agent, len(c.Agents))
	for i, a := range c.Agents {
		agents[i] = a.fit()
	}
	c.Agents = agents
	for _, cut := range []func(a *Agent){
		func(a *Agent) { a.Say = Cut(a.Say, sayMost/2) },
		func(a *Agent) {
			if a.Plan != nil {
				a.Plan.Now = Cut(a.Plan.Now, planMost/2)
			}
		},
		func(a *Agent) {
			if a.Step != nil {
				a.Step.Text = Cut(a.Step.Text, stepMost/2)
			}
		},
		func(a *Agent) { a.Say = "" },
		func(a *Agent) {
			a.Where = Cut(a.Where, whereMost/3)
			if a.Ask != nil {
				a.Ask.Words, a.Ask.Note = Cut(a.Ask.Words, wordsMost/3), Cut(a.Ask.Note, noteMost/3)
			}
		},
	} {
		for i := len(agents) - 1; i >= 0; i-- {
			if c.size() <= stateMost {
				return c
			}
			cut(&agents[i])
		}
	}
	for _, most := range []int{linesMost / 2, linesMost / 4, 0} {
		if c.size() <= stateMost {
			return c
		}
		c.Body, c.Short = Cut(c.Body, most), Cut(c.Short, most)
	}
	for len(c.Agents) > 1 && c.size() > stateMost {
		c.Agents = c.Agents[:len(c.Agents)-1]
		c.More++
	}
	return c
}

func (a Agent) fit() Agent {
	a.Name, a.Where, a.Say = short(a.Name, nameMost), short(a.Where, whereMost), short(a.Say, sayMost)
	if a.Step != nil {
		x := *a.Step
		x.Word, x.Text = short(x.Word, chipMost), short(x.Text, stepMost)
		a.Step = &x
	}
	if a.Plan != nil {
		x := *a.Plan
		x.Now = short(x.Now, planMost)
		a.Plan = &x
		if x.Total <= 0 || x.Done < 0 || x.Done > x.Total || x.At < 0 || x.At > x.Total {
			a.Plan = nil
		}
	}
	if a.Ask != nil {
		x := *a.Ask
		x.Words, x.Short, x.Note = short(x.Words, wordsMost), short(x.Short, nameMost), short(x.Note, noteMost)
		cmd, whole := WholeCommand(x.Command)
		if x.Risky || !whole {
			x.May = slices.DeleteFunc(slices.Clone(x.May), func(b string) bool { return b == Allow })
		}
		x.Command, x.Long = cmd, !whole && (x.Command != "" || x.Part != "")
		a.Ask = &x
	}
	return a
}

func short(s string, most int) string { return Cut(Clean(s), most) }

func lines(s string) string {
	var out []string
	for l := range strings.SplitSeq(s, "\n") {
		out = append(out, short(l, nameMost+2+2*commandMost))
	}
	return Cut(strings.Join(out, "\n"), linesMost)
}

func (c Card) size() int {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(c)
	return b.Len() + bytes.Count(b.Bytes(), []byte("/"))
}
