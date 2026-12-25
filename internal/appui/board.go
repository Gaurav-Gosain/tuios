package appui

import (
	"cmp"
	"maps"
	"slices"
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Column is a column of the task board.
type Column int

// The columns, in order. A card goes to ColNeedsYou by itself, when it is
// blocked or its agent waits for the person.
const (
	ColToDo Column = iota
	ColWorking
	ColNeedsYou
	ColReview
	ColDone
	Columns
)

// String is the title of the column.
func (c Column) String() string {
	return [...]string{"To do", "At work", "Needs you", "Review", "Finished"}[c]
}

// Card is a task card on a machine that the app is connected to.
type Card struct {
	Machine string
	dc.Task
}

// Key tells cards apart across machines.
func (c Card) Key() string { return c.Machine + "\x00" + c.Session + "\x00" + c.ID }

// Pane is the session and the window of the agent that holds the card.
func (c Card) Pane() (session, window string, ok bool) {
	if c.Holder == nil || c.Holder.Window == "" || c.Holder.Host != "" {
		return "", "", false
	}
	return cmp.Or(c.Holder.Session, c.Session), c.Holder.Window, true
}

func (c Card) agentWaits() bool {
	return c.Holder != nil && (c.Holder.State == dc.AgentNeedsInput || c.Holder.State == dc.AgentErrored)
}

// Column is where the card is.
func (c Card) Column() Column {
	switch c.Stage {
	case dc.StageDone, dc.StageShipped:
		return ColDone
	}
	if c.Blocked != nil || c.agentWaits() {
		return ColNeedsYou
	}
	switch c.Stage {
	case dc.StageReview:
		return ColReview
	case dc.StagePlan, dc.StageDoing, dc.StageVerify:
		return ColWorking
	}
	return ColToDo
}

// Status is the short line below the title of the card.
func (c Card) Status() string {
	who := ""
	if c.Holder != nil {
		who = cmp.Or(c.Holder.Name, c.Holder.Harness, "An agent")
	}
	switch {
	case c.Column() == ColDone:
		return ""
	case c.Blocked != nil:
		return cmp.Or(strings.TrimSpace(c.Blocked.Reason), "Blocked")
	case who != "" && c.Holder.State == dc.AgentNeedsInput:
		return who + " asks you"
	case who != "" && c.Holder.State == dc.AgentErrored:
		return who + " stopped with an error"
	case c.Verify != nil && c.Verify.State == "running" && c.Stage == dc.StageVerify:
		return "The check runs"
	case who != "":
		return who
	case c.Stage == dc.StageTodo && strings.TrimSpace(c.Note) != "":
		return strings.TrimSpace(c.Note)
	case c.Column() == ColWorking:
		return "No agent works on it"
	}
	return ""
}

// Board is the cards of every machine in their columns.
type Board [Columns][]Card

// BoardOf sorts cards into columns: the oldest first, and in Done the newest
// first.
func BoardOf(cards []Card) Board {
	var b Board
	for _, c := range cards {
		if c.Host == "" {
			b[c.Column()] = append(b[c.Column()], c)
		}
	}
	for col := range b {
		slices.SortStableFunc(b[col], func(x, y Card) int {
			if Column(col) == ColDone {
				x, y = y, x
			}
			return cmp.Or(cmp.Compare(x.StageAt, y.StageAt), cmp.Compare(x.Key(), y.Key()))
		})
	}
	return b
}

// First is the column to show first on a phone: the one that waits for the
// person, then the first that has cards.
func (b Board) First() Column {
	for _, c := range []Column{ColNeedsYou, ColReview, ColWorking, ColToDo, ColDone} {
		if len(b[c]) > 0 {
			return c
		}
	}
	return ColToDo
}

// ReadCards reads the cards of every session of a machine.
func ReadCards(machine string, call Caller) ([]Card, error) {
	var out struct {
		Tasks []dc.Task `json:"tasks"`
	}
	if err := call("list-tasks", map[string]any{"all_sessions": true}, &out); err != nil {
		return nil, err
	}
	cards := make([]Card, len(out.Tasks))
	for i, t := range out.Tasks {
		cards[i] = Card{Machine: machine, Task: t}
	}
	return cards, nil
}

// VerbCall is one daemon call.
type VerbCall struct {
	Verb   string
	Params map[string]any
}

// Move is what a drop of a card on a column does.
type Move struct {
	// Why says why the card cannot go there. The other fields are then empty.
	Why string
	// Start asks for an agent first: the start sheet with this card.
	Start bool
	Do    []VerbCall
	// Undo puts the card back.
	Undo []VerbCall
}

func (c Card) step(verb string, more map[string]any) VerbCall {
	p := map[string]any{"session": c.Session, "id": c.ID}
	for k, v := range more {
		p[k] = v
	}
	return VerbCall{verb, p}
}

func (c Card) stage(s string) VerbCall { return c.step("set-task-stage", map[string]any{"stage": s}) }

// MoveTo is the move of the card to column to. Nothing happens in its own
// column.
func (c Card) MoveTo(to Column) Move {
	if to == c.Column() {
		return Move{}
	}
	unblock, release := c.Blocked != nil, false
	var m Move
	switch to {
	case ColNeedsYou:
		return Move{Why: "A card goes here by itself when its agent needs you."}
	case ColWorking, ColReview:
		if c.agentWaits() {
			return Move{Why: "Answer its agent first."}
		}
		if to == ColWorking && c.Holder == nil {
			return Move{Start: true}
		}
		stage := dc.StageDoing
		if to == ColReview {
			stage = dc.StageReview
		}
		if c.Stage != stage {
			m.Do = append(m.Do, c.stage(stage))
		}
	case ColToDo:
		if release = c.Holder != nil; release {
			m.Do = append(m.Do, c.step("release-task", nil))
		}
		if c.Stage != dc.StageTodo {
			m.Do = append(m.Do, c.stage(dc.StageTodo))
		}
	case ColDone:
		unblock, release = false, c.Holder != nil
		m.Do = append(m.Do, c.step("finish-task", nil))
	}
	if unblock {
		m.Do = append([]VerbCall{c.step("block-task", map[string]any{"clear": true})}, m.Do...)
	}
	m.Undo = append(m.Undo, c.stage(c.Stage))
	if _, window, ok := c.Pane(); ok && release {
		m.Undo = append(m.Undo, c.step("claim-task", map[string]any{"window": window}))
		if c.Stage == dc.StageTodo || c.Stage == dc.StagePlan {
			m.Undo = append(m.Undo, c.stage(c.Stage))
		}
	}
	if c.Blocked != nil {
		m.Undo = append(m.Undo, c.step("block-task", map[string]any{"reason": c.Blocked.Reason}))
	}
	return m
}

// Run runs steps in order and stops at the first error.
func Run(call Caller, steps []VerbCall) error {
	for _, s := range steps {
		if err := call(s.Verb, s.Params, nil); err != nil {
			return err
		}
	}
	return nil
}

// RunOn runs steps on card as it was read, and stops at the first error. The
// machine compares the holder and the stage of the card when it makes each
// change, and refuses with dc.ErrVerbConditionFailed when they are others. Each
// step that ran leaves steps, and card is then as the machine gave it back.
func RunOn(call Caller, card *dc.Task, steps *[]VerbCall) error {
	for len(*steps) > 0 {
		v := (*steps)[0]
		params := maps.Clone(v.Params)
		if v.Verb != "claim-task" {
			params["if_stage_at"], params["if_holder"] = card.StageAt, ""
			if card.Holder != nil {
				params["if_holder"] = card.Holder.Window
			}
		}
		var now dc.Task
		if err := call(v.Verb, params, &now); err != nil {
			return err
		}
		if *steps = (*steps)[1:]; now.StageAt != 0 {
			*card = now
		}
	}
	return nil
}

// AddCard is the step that adds a card to the To do column of a session.
func AddCard(session, text string) VerbCall {
	text = strings.TrimSpace(text)
	title, _, more := strings.Cut(text, "\n")
	p := map[string]any{"session": session, "title": strings.TrimSpace(title)}
	if more {
		p["prompt"] = text
	}
	return VerbCall{"add-task", p}
}

// Apply puts the card of a task event into cards. removed says that the card
// is gone.
func Apply(cards []Card, machine string, t dc.Task, removed bool) []Card {
	c := Card{Machine: machine, Task: t}
	i := slices.IndexFunc(cards, func(x Card) bool { return x.Key() == c.Key() })
	switch {
	case removed && i >= 0:
		return slices.Delete(slices.Clone(cards), i, i+1)
	case removed:
		return cards
	case i >= 0:
		cards = slices.Clone(cards)
		cards[i] = c
		return cards
	}
	return append(slices.Clone(cards), c)
}
