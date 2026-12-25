package appui

import (
	"strings"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Touch is where a touch on a row of the Inbox leads.
type Touch int

const (
	// TouchSheet shows the thing itself, with the answers it takes.
	TouchSheet Touch = iota
	// TouchTalk opens the conversation of the agent.
	TouchTalk
	// TouchPane opens the terminal of the pane.
	TouchPane
)

// TouchOf is where a touch on an agent with the open item about it leads.
// Either can be nil. A row never leads to a bare terminal when the thing it
// stands for shows better as text.
func TouchOf(ag *dc.Agent, it *dc.AttentionItem) Touch {
	harness := ag != nil && ag.Harness != "" || it != nil && it.Harness != ""
	inPane := TouchPane
	if harness {
		inPane = TouchTalk
	}
	if it == nil {
		if ag == nil || ag.State == dc.AgentErrored {
			return TouchSheet
		}
		return inPane
	}
	if it.Window == "" || it.Host != "" || it.SnoozedUntil != 0 || it.RequestID != "" {
		return TouchSheet
	}
	switch it.Kind {
	case dc.AttentionApproval, dc.AttentionQuestion, dc.AttentionFinished, dc.AttentionNotice:
		return inPane
	case dc.AttentionMail, dc.AttentionErrored, dc.AttentionResume, dc.AttentionPlan, dc.AttentionAsk, dc.AttentionHeldMail, dc.AttentionOutbox:
		return TouchSheet
	}
	return TouchPane
}

// AnsweredThere reports whether tuios takes the answer to an item only at a
// client on the machine that asks: a request for access, a live upgrade, a
// plugin change or a secret. The daemon refuses the answer over a link.
func AnsweredThere(it *dc.AttentionItem) bool {
	return it != nil && it.Kind == dc.AttentionAsk && (it.Access != nil || it.Upgrade != nil || it.Secret != nil || len(it.Plugin) > 0)
}

// ItemText is an Inbox item in words.
type ItemText struct {
	Title string
	// Body says what happened, and Quote is text that a program or an agent
	// wrote.
	Body, Quote string
	// Points are what the answer Yes means, one sentence each.
	Points []string
	// Warnings are what the person must know before the answer.
	Warnings []string
	// Next says what the person can do, when the buttons do not say it.
	Next string
}

// askedBy says who asks with the name of the pane. The daemon sends the program
// and the id of the pane, and no person knows a pane by its id.
func askedBy(who, name string) string {
	program, _, ok := strings.Cut(who, "pane ")
	if name = strings.TrimSpace(name); !ok || name == "" {
		return who
	}
	return program + "the pane " + name
}

// TextOf is the words for an item of machine about name. Its Title is empty
// for an item that its own question describes best.
func TextOf(machine, name string, it *dc.AttentionItem) ItemText {
	sum := strings.TrimSpace(it.Summary)
	if AnsweredThere(it) {
		t := ItemText{Title: sum, Next: "Answer this on " + machine + ". tuios shows the question on its screen."}
		if ac := it.Access; ac != nil {
			if ac.Who != "" {
				t.Body = "Asked by " + askedBy(ac.Who, it.Name) + "."
			}
			t.Quote, t.Points = strings.TrimSpace(ac.Reason), ac.Meaning
			if ac.Warning != "" {
				t.Warnings = append(t.Warnings, ac.Warning)
			}
			t.Warnings = append(t.Warnings, ac.NameWarnings...)
		}
		if it.Secret != nil {
			t.Body, t.Quote = "A program waits for a secret.", it.Secret.Program
		}
		return t
	}
	switch it.Kind {
	case dc.AttentionErrored:
		if it.Window == "" && it.Session == "" {
			return ItemText{Title: name, Body: sum}
		}
		return ItemText{Title: name + " stopped with an error", Quote: sum}
	case dc.AttentionHeldMail:
		return ItemText{Title: "Mail waits on " + it.ForHost, Body: sum}
	case dc.AttentionResume:
		t := ItemText{Title: "Start " + name + " again?", Quote: sum, Body: "It stopped when tuios on " + machine + " started again."}
		if it.Harness != "" {
			t.Title = "Resume " + name + "?"
			t.Body += " Its conversation is saved."
		}
		if e := strings.TrimSpace(it.Ended); e != "" {
			t.Body = e
		}
		if len(it.RiskyFlags) > 0 {
			t.Warnings = []string{"This command turns off safety checks:\n" + strings.Join(it.RiskyFlags, "\n")}
		}
		if it.WaitsFor != "" {
			t.Title = name + " waits to start"
		}
		switch it.WaitsFor {
		case "memory":
			t.Next = "It starts when " + machine + " has enough free memory."
		case "turn":
			t.Next = "It starts after the agents before it."
		}
		return t
	}
	return ItemText{}
}

// MailToShow are the messages that a person who opens a mail item must see:
// every message from the first unread one, and the one before it. When all is
// read it is the last message with the one before it.
func MailToShow(msgs []dc.Message) []dc.Message {
	from := len(msgs) - 1
	for i, m := range msgs {
		if m.Unread && m.To == "human" {
			from = i
			break
		}
	}
	return msgs[max(0, from-1):]
}
