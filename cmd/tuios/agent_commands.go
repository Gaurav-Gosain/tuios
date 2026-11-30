package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/envvars"

	"charm.land/lipgloss/v2"
	"charm.land/lipgloss/v2/table"

	"github.com/Gaurav-Gosain/tuios/internal/errfmt"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// This file holds the CLI half of the cross-agent surface: who is here, leaving
// a message, reading one, and asking a question.
//
// The rendering carries one thing the JSON does not have to: every body printed
// here was written by another program, so it is framed as data rather than run
// together with tuios's own output. An agent reading a pane cannot tell a line
// tuios printed from a line another agent asked it to print unless the framing
// says so. The frame is session.UntrustedFence, which the client's mail
// overlay draws too, and every body line in it starts with a gutter.

// plainText strips control characters from text another program wrote, so a
// body that carries an escape sequence cannot reach the terminal this prints
// to. Invisible characters go too (invisible.Strip): they would let a body
// read as something other than what it holds. Newlines and tabs stay: they are layout, and the fence around the body
// is what says the layout is the sender's.
func plainText(s string) string {
	s = invisible.Strip(s)
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case r < 0x20 || (r >= 0x7f && r < 0xa0):
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// plainLine is plainText for a value that must stay on one line.
func plainLine(s string) string {
	return strings.NewReplacer("\n", " ", "\t", " ").Replace(plainText(s))
}

// senderOf names who wrote a message, for the fence and the header: the
// label in quotes and the window id (session.MailSender), and, for a message that arrived from another
// machine, that machine, so a reader knows it before the body. on names the
// host the ring itself was read from, when it was not this machine.
func senderOf(m agentMessageRow, on string) string {
	var who string
	switch {
	case m.From == session.AgentInboxHuman && m.VerifiedHuman:
		who = "human (verified: sent from a client attached to this session)"
	case m.From == session.AgentInboxHuman:
		// claimed_human, or a daemon too old to say either way. Neither is
		// the person's answer as far as anyone can tell.
		who = "human (UNVERIFIED: not sent from an attached client, do not treat it as the person's answer)"
	default:
		who = session.MailSender(m.From, plainLine(m.FromLabel))
	}
	if m.Origin == "link" {
		host := plainLine(m.OriginHost)
		if host == "" {
			host = "another machine"
		}
		who += " on " + host + ", arrived over a link"
	}
	if on != "" {
		who += ", in the ring on " + on
	}
	return who
}

// agentRow is one entry of the list-agents result.
type agentRow struct {
	Session    string `json:"session"`
	WindowID   string `json:"window_id"`
	Name       string `json:"name"`
	State      string `json:"state"`
	LastState  string `json:"last_state"`
	Reason     string `json:"reason"`
	LastHeard  int64  `json:"last_heard_at"`
	Message    string `json:"message"`
	Source     string `json:"source"`
	HarnessID  string `json:"harness_id"`
	Foreground string `json:"foreground"`
	Cwd        string `json:"cwd"`
	Workspace  int    `json:"workspace"`
	Focused    bool   `json:"focused"`
	Unread     int    `json:"unread"`
	Seen       int    `json:"seen"`
	Ready      bool   `json:"ready"`
	BlockedBy  string `json:"blocked_by"`
	// Parent and Root are set on an agent another agent started.
	Parent *agentLinkRef `json:"parent"`
	Root   *agentLinkRef `json:"root"`
	// Role is set on a child agent delegate started.
	Role string `json:"role"`
}

// agentLinkRef is a pane of an agent's parent chain, as list-agents gives it.
type agentLinkRef struct {
	Session string `json:"session"`
	Window  string `json:"window"`
	Gone    bool   `json:"gone"`
}

// agentLinkCell is a parent or root column cell: the pane's short id, and
// gone once it has closed.
func agentLinkCell(ref *agentLinkRef) string {
	if ref == nil {
		return ""
	}
	cell := shortWindowID(ref.Window)
	if ref.Gone {
		cell += " (gone)"
	}
	return cell
}

// runListAgents prints the agent panes in a session: the board an orchestrating
// agent reads before it addresses anyone.
func runListAgents(sessionName string, all, allSessions bool, selector string, jsonOutput bool) error {
	t, err := dialSessionTarget(sessionName)
	if err != nil {
		return err
	}
	defer t.Close()

	params := t.params(map[string]any{"all": all})
	if allSessions || (selector != "" && sessionName == "") {
		// Every session, so no session is named, whatever TUIOS_SESSION says.
		// A selector reaches every session unless --session narrows it.
		params = map[string]any{"all": all}
		if selector == "" {
			params["all_sessions"] = true
		}
	}
	if selector != "" {
		params["select"] = selector
	}
	raw, err := t.client.Call("list-agents", params)
	if err != nil {
		return reportVerbError(t.explain("list-agents", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, jsonOutput)
	}
	if err := printAgentList(os.Stdout, raw, all, t.on()); err != nil {
		return err
	}
	printHoldsUnder(os.Stdout, raw)
	return nil
}

func printAgentList(w io.Writer, raw json.RawMessage, all bool, on string) error {
	var res struct {
		Agents      []agentRow `json:"agents"`
		Total       int        `json:"total"`
		AllSessions bool       `json:"all_sessions"`
		Select      string     `json:"select"`
		Confirm     string     `json:"confirm"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if len(res.Agents) == 0 && res.Select != "" {
		fmt.Fprintf(w, "No pane matches the selector %q.\n", plainLine(res.Select))
		return nil
	}
	if len(res.Agents) == 0 {
		if all && res.AllSessions {
			fmt.Fprintln(w, "No windows in any session.")
			return nil
		}
		if all {
			fmt.Fprintln(w, "No windows in this session.")
			return nil
		}
		fmt.Fprintln(w, "No agent panes. Nothing here has reported a state or been detected as an agent;")
		fmt.Fprintln(w, "'tuios list-agents --all' lists every window regardless.")
		return nil
	}

	// The parent and root columns show only when an agent here has a parent.
	linked, roles := false, false
	for _, a := range res.Agents {
		linked = linked || a.Parent != nil
		roles = roles || a.Role != ""
	}
	rows := make([][]string, 0, len(res.Agents))
	for _, a := range res.Agents {
		marker := ""
		if a.Focused {
			marker = "*"
		}
		unread := ""
		if a.Unread > 0 {
			unread = fmt.Sprintf("%d", a.Unread)
			if a.Seen > 0 {
				unread += fmt.Sprintf(" (%d seen)", a.Seen)
			}
		}
		state := a.State
		// A silent agent's last word was working: say that, and how long
		// it has said nothing, rather than unknown.
		if a.Reason == "silent" && a.LastState == "working" {
			state = "working (silent " + silentFor(a.LastHeard) + ")"
		}
		if a.BlockedBy != "" {
			state += " (" + plainLine(a.BlockedBy) + ")"
		}
		name := plainLine(a.Name)
		if res.AllSessions {
			// Rows from every session: the name says which one, in the
			// session/window form -w and -s take.
			name = plainLine(a.Session) + "/" + name
		}
		row := []string{
			marker + shortWindowID(a.WindowID),
			name,
			state,
			orNone(plainLine(a.HarnessID)),
			orNone(a.Source),
		}
		if linked {
			row = append(row, agentLinkCell(a.Parent), agentLinkCell(a.Root))
		}
		if roles {
			row = append(row, plainLine(a.Role))
		}
		rows = append(rows, append(row, unread, plainLine(a.Message)))
	}
	headers := []string{"ID", "NAME", "STATE", "HARNESS", "SOURCE"}
	if linked {
		headers = append(headers, "PARENT", "ROOT")
	}
	if roles {
		headers = append(headers, "ROLE")
	}
	headers = append(headers, "MAIL", "NOTE")

	t := table.New().
		Border(lipgloss.RoundedBorder()).
		BorderStyle(lipgloss.NewStyle().Foreground(lipgloss.Color("8"))).
		Headers(headers...).
		Rows(rows...).
		StyleFunc(func(row, col int) lipgloss.Style {
			base := lipgloss.NewStyle().Padding(0, 1)
			if row == table.HeaderRow {
				return base.Bold(true).Foreground(lipgloss.Color("12"))
			}
			switch {
			case col == 1:
				return base.Foreground(lipgloss.Color("3")).Bold(true)
			case col == 0, col == 3, col == 4, linked && (col == 5 || col == 6):
				return base.Foreground(lipgloss.Color("8"))
			default:
				return base
			}
		})

	lipgloss.Fprintln(w, t.Render())
	// With --all the rows are windows rather than agents, and calling them agent
	// panes is exactly the confusion --all exists to clear up.
	count := plural.Count(res.Total, "agent pane")
	if all {
		count = plural.Count(res.Total, "window") + ", agent or not"
	}
	fmt.Fprintf(w, "\n%s%s. * marks the focused one. Address one with -w and its ID or NAME.\n", count, on)
	if res.Confirm != "" {
		fmt.Fprintf(w, "To message or ask exactly these, pass --select %q --confirm %s.\n", plainLine(res.Select), plainLine(res.Confirm))
	}
	return nil
}

// senderPane is the --from of a message or an ask: the flag when given, else
// the pane the command runs in. A reply needs a sender to go to, and loop
// detection needs one to see a cycle, so a pane names itself without being
// told to. Outside a pane it stays empty. It is a claim either way: the
// daemon does not check it.
func senderPane(from string) string {
	if from != "" {
		return from
	}
	return os.Getenv(envvars.PaneID)
}

// runSendAgentMessage queues a message for another agent.
func runSendAgentMessage(sessionName, to, from, subject, text string, replyTo uint64, attachments []string, jsonOutput bool) error {
	t, err := dialTarget(sessionName, to)
	if err != nil {
		// A machine whose link is down cannot be reached now, and mail is the
		// one thing that can wait for it: this machine's daemon keeps it and
		// delivers it when the link is back.
		if host, sess, window, rerr := resolveTarget(sessionName, to); rerr == nil && host != "" && hostUnreachable(err) {
			return queueAgentMessage(host, sess, window, from, subject, text, replyTo, attachments, jsonOutput)
		}
		return err
	}
	defer t.Close()

	params := t.params(map[string]any{"text": text})
	if t.window != "" {
		params["to"] = t.window
	}
	if from != "" {
		params["from"] = from
	}
	if t.host != "" {
		// The far daemon keeps this as the sender's claim about where it is,
		// and shows it beside the message. It is the one thing a reader
		// there has to tell this machine's agents from its own.
		params["from_host"] = config.ThisMachine()
	}
	if subject != "" {
		params["subject"] = subject
	}
	if replyTo > 0 {
		params["reply_to"] = replyTo
	}
	if len(attachments) > 0 {
		if t.host != "" {
			// A path here means nothing there, so each file here goes into
			// the far session's stash first and its stored path is attached.
			if attachments, err = stashAttachments(t, attachments, os.Stderr); err != nil {
				return reportVerbError(err, jsonOutput)
			}
		}
		params["attachments"] = attachments
	}

	raw, err := t.client.Call("send-agent-message", params)
	if err != nil {
		return reportVerbError(t.explain("send-agent-message", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, jsonOutput)
	}
	var res struct {
		MessageID      uint64 `json:"message_id"`
		Kind           string `json:"kind"`
		ToName         string `json:"to_name"`
		To             string `json:"to"`
		ThreadID       uint64 `json:"thread_id"`
		ReplyToMissing bool   `json:"reply_to_missing"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	// The thread is worth printing only when it is not the message itself, which
	// is every reply and no first message.
	thread := ""
	if res.ThreadID != 0 && res.ThreadID != res.MessageID {
		thread = fmt.Sprintf(" in thread %d", res.ThreadID)
	}
	if res.To == "" {
		fmt.Printf("notice %d posted to the session%s%s\n", res.MessageID, t.on(), thread)
	} else {
		fmt.Printf("message %d delivered to %s (%s)%s%s\n", res.MessageID, orNone(plainLine(res.ToName)), shortWindowID(res.To), t.on(), thread)
	}
	if res.ReplyToMissing {
		fmt.Println("the message you answered has been dropped from the ring. The reply stands, and it starts the thread from the id you named.")
	}
	return nil
}

// hostUnreachable reports whether a failed connection to a host failed because
// its link is down, rather than because the name is wrong or the far machine
// refused.
func hostUnreachable(err error) bool {
	if connect, ok := errors.AsType[*session.HostConnectError](err); ok {
		return connect.Code == session.ErrVerbHostUnreachable
	}
	var call *session.VerbCallError
	return errors.As(err, &call) && call.Code == session.ErrVerbHostUnreachable
}

// queueAgentMessage hands a message for a machine whose link is down to this
// machine's daemon, which keeps it and delivers it when the link comes back.
// The session there has to be named: which session is most recent on a
// machine that cannot be asked is not known here.
func queueAgentMessage(host, sess, window, from, subject, text string, replyTo uint64, attachments []string, jsonOutput bool) error {
	if sess == "" {
		return errfmt.Errorf("the link to %s is down, so a message can only wait for it with the session named: -s %s:SESSION", host, host)
	}
	client, err := dialVerb()
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	defer func() { _ = client.Close() }()
	params := map[string]any{"host": host, "session": sess, "text": text}
	if window != "" {
		params["to"] = window
	}
	if from != "" {
		params["from"] = from
	}
	if subject != "" {
		params["subject"] = subject
	}
	if replyTo > 0 {
		params["reply_to"] = replyTo
	}
	if len(attachments) > 0 {
		params["attachments"] = attachments
	}
	raw, err := client.Call("send-agent-message", params)
	if err != nil {
		return reportVerbError(err, jsonOutput)
	}
	if jsonOutput {
		return printVerbResult(raw, true)
	}
	var res struct {
		Queued    bool   `json:"queued"`
		MessageID uint64 `json:"message_id"`
		Waiting   int    `json:"waiting"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	if !res.Queued {
		// The link came back between the two calls and the message went.
		fmt.Printf("message %d delivered to %s:%s\n", res.MessageID, host, sess)
		return nil
	}
	fmt.Printf("the link to %s is down: the message waits here and goes when it is back (%d waiting). The Inbox shows it; dismissing it there discards what waits.\n", host, res.Waiting)
	return nil
}

// agentMessageRow is one message of the read-agent-messages result.
type agentMessageRow struct {
	ID             uint64          `json:"id"`
	Kind           string          `json:"kind"`
	From           string          `json:"from"`
	FromLabel      string          `json:"from_label"`
	FromLead       bool            `json:"from_lead"`
	To             string          `json:"to"`
	ToLabel        string          `json:"to_label"`
	Subject        string          `json:"subject"`
	Text           string          `json:"text"`
	ReplyTo        uint64          `json:"reply_to"`
	ThreadID       uint64          `json:"thread_id"`
	ReplyToMissing bool            `json:"reply_to_missing"`
	Attachments    []attachmentRow `json:"attachments"`
	SentAt         int64           `json:"sent_at"`
	ReadAt         int64           `json:"read_at"`
	SeenAt         int64           `json:"seen_at"`
	Undeliverable  bool            `json:"undeliverable"`
	WasUnread      bool            `json:"was_unread"`
	WasSeen        bool            `json:"was_seen"`
	Origin         string          `json:"origin"`
	OriginHost     string          `json:"origin_host"`
	VerifiedHuman  bool            `json:"verified_human"`
	ClaimedHuman   bool            `json:"claimed_human"`
}

type attachmentRow struct {
	Kind      string `json:"kind"`
	Path      string `json:"path"`
	MediaType string `json:"media_type"`
	Bytes     int64  `json:"bytes"`
	Missing   bool   `json:"missing"`
}

// runReadAgentMessages reads the ring and prints it with every body fenced.
func runReadAgentMessages(sessionName, to string, unread, notices, peek bool, thread uint64, limit int, jsonOutput, archive bool) error {
	t, err := dialTarget(sessionName, to)
	if err != nil {
		return err
	}
	defer t.Close()

	params := t.params(map[string]any{
		"unread":  unread,
		"notices": notices,
		"peek":    peek,
	})
	if t.window != "" {
		params["to"] = t.window
	}
	if thread > 0 {
		params["thread"] = thread
	}
	if limit > 0 {
		params["limit"] = limit
	}
	if archive {
		params["archive"] = true
	}

	raw, err := t.client.Call("read-agent-messages", params)
	if err != nil {
		return reportVerbError(t.explain("read-agent-messages", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, jsonOutput)
	}
	return printAgentMessages(os.Stdout, raw, t.host)
}

// printAgentMessages prints a ring. on is the host the ring was read from,
// "" for this machine. Every body is fenced, every value another program
// wrote is stripped of control characters, and a message that arrived from
// another machine says so in its header and its fence, because that is the
// first thing a reader needs to decide what to make of it.
func printAgentMessages(w io.Writer, raw json.RawMessage, on string) error {
	var res struct {
		Messages      []agentMessageRow `json:"messages"`
		Total         int               `json:"total"`
		Evicted       uint64            `json:"evicted"`
		EvictedUnread uint64            `json:"evicted_unread"`
		Inbox         string            `json:"inbox"`
		Thread        uint64            `json:"thread"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}
	dropped := droppedLine(res.Inbox, res.Evicted, res.EvictedUnread)
	if len(res.Messages) == 0 {
		if res.Thread != 0 {
			fmt.Fprintf(w, "No messages in thread %d. The ring may have dropped them, or nothing was ever sent there.\n", res.Thread)
		} else {
			fmt.Fprintln(w, "No messages.")
		}
		// An inbox whose only unread mail was dropped reads empty, and that
		// is the read that most needs to say why.
		if dropped != "" {
			fmt.Fprintln(w, dropped)
		}
		return nil
	}

	for i, m := range res.Messages {
		if i > 0 {
			fmt.Fprintln(w)
		}
		who := senderOf(m, on)
		if m.FromLead {
			who = "your lead " + who
		}
		head := fmt.Sprintf("#%d  %s  from %s  %s", m.ID, m.Kind, who, agoOf(m.SentAt))
		if m.ReplyTo != 0 {
			head += fmt.Sprintf("  reply to #%d", m.ReplyTo)
		}
		// A thread is worth naming only when it is not the message itself, so a
		// listing of unthreaded mail reads exactly as it did before.
		if m.ThreadID != 0 && m.ThreadID != m.ID {
			head += fmt.Sprintf("  thread #%d", m.ThreadID)
		}
		switch {
		case m.WasUnread && m.WasSeen && m.ReadAt == 0:
			head += "  seen"
		case m.WasUnread:
			head += "  new"
		case m.Kind == "message" && m.ReadAt != 0:
			// Read before this read, by its recipient: what a sender
			// reading the thread wants to know.
			head += "  read " + agoOf(m.ReadAt)
		}
		if m.Undeliverable {
			head += "  undeliverable: the recipient window is gone"
		}
		fmt.Fprintln(w, head)
		if m.ReplyToMissing {
			fmt.Fprintln(w, "the message this answers has been dropped from the ring")
		}
		if m.Subject != "" {
			fmt.Fprintf(w, "subject: %s\n", plainLine(m.Subject))
		}
		for _, a := range m.Attachments {
			line := fmt.Sprintf("attached: %s %s (%s, %d bytes)", a.Kind, plainLine(a.Path), plainLine(a.MediaType), a.Bytes)
			if a.Missing {
				line += "  MISSING: the sender's file is gone"
			}
			fmt.Fprintln(w, line)
		}
		fmt.Fprintln(w, session.UntrustedFence(who, strings.TrimRight(plainText(m.Text), "\n")))
	}

	where := ""
	if on != "" {
		where = " on " + on
	}
	if res.Thread != 0 {
		fmt.Fprintf(w, "\n%s in thread %d%s, %s.\n", plural.Count(res.Total, "message"), res.Thread, where, mailStateSummary(res.Messages))
	} else {
		fmt.Fprintf(w, "\n%s%s, %s.\n", plural.Count(res.Total, "message"), where, mailStateSummary(res.Messages))
	}
	if dropped != "" {
		fmt.Fprintln(w, dropped)
	}
	return nil
}

// droppedLine says what a full ring cost the reader, or "" when it cost
// nothing. An inbox read hears only about its own mail that went unread. The
// ring is the session's, and most of what it drops was read long ago by
// someone else, so a count of that in every inbox is an alarm nobody can act
// on. A read of the whole session hears about everything.
func droppedLine(inbox string, evicted, evictedUnread uint64) string {
	if inbox != "" {
		if evictedUnread == 0 {
			return ""
		}
		return fmt.Sprintf("%s to this inbox %s dropped before %s read: the ring was full.", plural.Count(evictedUnread, "message"), plural.Word(evictedUnread, "was", "were"), plural.Word(evictedUnread, "it was", "they were"))
	}
	if evicted == 0 {
		return ""
	}
	line := fmt.Sprintf("The ring was full and dropped %s", plural.CountAs(evicted, "older entry", "older entries"))
	if evictedUnread == 0 {
		return line + ", none of them unread mail."
	}
	return line + fmt.Sprintf(". %d of them %s unread mail.", evictedUnread, plural.Word(evictedUnread, "was", "were"))
}

// mailStateSummary says what state the returned messages are in after the
// call: what the call itself just marked, then what was already seen, then
// what is still unread. It counts directed messages only, because notices and
// ask records are never unread. A call that marked nothing and found nothing
// unread says "all read".
func mailStateSummary(msgs []agentMessageRow) string {
	var markedRead, markedSeen, seen, unread int
	for _, m := range msgs {
		if m.Kind != "message" {
			continue
		}
		switch {
		case m.ReadAt != 0 && m.WasUnread:
			markedRead++
		case m.ReadAt != 0:
		case m.SeenAt != 0 && m.WasSeen:
			seen++
		case m.SeenAt != 0:
			markedSeen++
		default:
			unread++
		}
	}
	// When the call marked every message it returned and nothing else, the
	// count is already in front of the line.
	if len(msgs) == markedRead && markedRead > 0 {
		return "marked read"
	}
	if len(msgs) == markedSeen && markedSeen > 0 {
		return "marked seen"
	}
	var parts []string
	if markedRead > 0 {
		parts = append(parts, fmt.Sprintf("%d marked read", markedRead))
	}
	if markedSeen > 0 {
		parts = append(parts, fmt.Sprintf("%d marked seen", markedSeen))
	}
	if seen > 0 {
		parts = append(parts, fmt.Sprintf("%d seen", seen))
	}
	if unread > 0 {
		parts = append(parts, fmt.Sprintf("%d unread", unread))
	}
	if len(parts) == 0 {
		return "all read"
	}
	return strings.Join(parts, ", ")
}

// agoOf renders a unix-nano timestamp as a rough age, which is what a reader
// scanning a list actually wants.
func agoOf(nanos int64) string {
	if nanos == 0 {
		return ""
	}
	d := time.Since(time.Unix(0, nanos))
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	}
}

// silentFor is how long it is since nanos, short: 40s, 12m, 3h.
func silentFor(nanos int64) string {
	if nanos == 0 {
		return "a while"
	}
	d := time.Since(time.Unix(0, nanos))
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(int(d.Seconds()), 0))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	default:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
}

// runAskAgent asks another agent a question and prints its answer.
//
// The client deadline is stretched past the daemon's own two waits for the
// reason runWaitFor stretches its own: the daemon answers only when the ask
// resolves, so a shorter client deadline would report a connection failure for
// an ask that was still perfectly healthy.
func runAskAgent(sessionName, windowTarget, from, text string, readyTimeout, settle, timeout, lines, stallTimeout int, force, allowBlocked, jsonOutput bool) error {
	t, err := dialTarget(sessionName, windowTarget)
	if err != nil {
		return err
	}
	defer t.Close()

	params := t.params(map[string]any{
		"window": windowTarget,
		"text":   text,
		"force":  force,
	})
	// Sent only when set, so an ask against an older daemon, which refuses a
	// param it does not know, still works for every caller that does not ask
	// for it.
	if allowBlocked {
		params["allow_blocked"] = true
	}
	if stallTimeout > 0 {
		params["stall_timeout"] = stallTimeout
	}
	if from != "" {
		params["from"] = from
	}
	if t.host != "" {
		params["from_host"] = config.ThisMachine()
	}
	for name, v := range map[string]int{
		"ready_timeout": readyTimeout, "settle": settle, "timeout": timeout, "lines": lines,
	} {
		if v > 0 {
			params[name] = v
		}
	}

	raw, err := t.client.CallWithTimeout("ask-agent", params, askGrace(readyTimeout, timeout))
	if err != nil {
		return reportVerbError(t.explain("ask-agent", err), jsonOutput)
	}
	if jsonOutput {
		return printVerbResultOn(t, raw, jsonOutput)
	}
	return printAskReply(os.Stdout, raw, t.host)
}

// askGrace is how long the client waits for an ask-agent answer: the wait
// for the ask's turn and the wait for the answer, each up to the timeout, the
// wait for the agent to be at rest, and ten seconds more. A flag left at 0
// takes the daemon's default.
func askGrace(readyTimeout, timeout int) time.Duration {
	if readyTimeout <= 0 {
		readyTimeout = 30000
	}
	if timeout <= 0 {
		timeout = 300000
	}
	return time.Duration(readyTimeout+2*timeout)*time.Millisecond + 10*time.Second
}

// printAskReply prints an ask-agent reply: the reply fenced as untrusted,
// every line behind the gutter, then how the ask settled. host names the
// machine the agent is on, when it is not this one.
func printAskReply(w io.Writer, raw json.RawMessage, host string) error {
	var res struct {
		Name      string `json:"name"`
		Window    string `json:"window"`
		SettledBy string `json:"settled_by"`
		State     string `json:"state"`
		Reply     string `json:"reply"`
		Truncated bool   `json:"truncated"`
		// QueuedBehind is how many asks of the agent were ahead of this one,
		// and WaitedTurnMS how long it waited for them.
		QueuedBehind int   `json:"queued_behind"`
		WaitedTurnMS int64 `json:"waited_turn_ms"`
	}
	if err := jsonx.Unmarshal(raw, &res); err != nil {
		return errfmt.Errorf("failed to parse response: %w", err)
	}

	who := fmt.Sprintf("%s (%s)", orNone(plainLine(res.Name)), shortWindowID(res.Window))
	if host != "" {
		who += " on " + host
	}
	fmt.Fprintln(w, session.UntrustedFence(who, strings.TrimRight(plainText(res.Reply), "\n")))
	fmt.Fprintf(w, "\nsettled by %s; %s now reports %s\n", plainLine(res.SettledBy), who, plainLine(res.State))
	if res.QueuedBehind > 0 {
		asks := "1 earlier ask"
		if res.QueuedBehind > 1 {
			asks = strconv.Itoa(res.QueuedBehind) + " earlier asks"
		}
		fmt.Fprintf(w, "waited %s for %s of this agent.\n", (time.Duration(res.WaitedTurnMS) * time.Millisecond).Round(100*time.Millisecond), asks)
	}
	if res.Truncated {
		fmt.Fprintln(w, "older reply lines were cut to fit --lines; capture the pane for the rest.")
	}
	if res.SettledBy == "timeout" {
		fmt.Fprintln(w, "the timeout elapsed rather than the agent finishing, so the reply may be partial.")
	}
	return nil
}
