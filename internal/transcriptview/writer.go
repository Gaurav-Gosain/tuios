package transcriptview

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
)

// Who wrote an entry with the user's role, when it was not the person. A
// harness puts all of these into the conversation in the person's place.
const (
	// ByMail is mail of another agent that tuios typed into the box.
	ByMail = "mail"
	// ByNotice is what the harness adds: a task that ended, a reminder, the
	// summary after a compaction.
	ByNotice = "notice"
	// ByOutput is the output of a command that the person ran.
	ByOutput = "output"
)

// WrittenBy says who wrote text that has the user's role. It is empty for the
// person, and also when there is a doubt: a message with words of the person
// around something else is theirs.
func WrittenBy(text string) string { return readNote(text).by }

// WrittenBy is WrittenBy of the entry's text, or what its record says.
func (e *Entry) WrittenBy() string {
	if e.Role != RoleUser || e.Kind != KindText || e.Image != nil {
		return ""
	}
	if e.By != "" {
		return e.By
	}
	return WrittenBy(e.Text)
}

// Note is an entry that the person did not write, in words for the person.
type Note struct {
	// Head is one line, such as "Mail from review". Body is the content
	// without its wrappers, and can be empty.
	Head, Body string
}

// Note is the entry in words, for one that WrittenBy names.
func (e *Entry) Note() Note {
	n := readNote(e.Text)
	if n.by == "" {
		n = note{by: e.By, body: strings.TrimSpace(e.Text)}
	}
	return Note{Head: n.head(), Body: n.body}
}

// PersonText is what the person wrote, without what a harness puts around it:
// the tags of pasted text, reminders, and the fields of a slash command.
func PersonText(text string) string {
	s := strings.TrimSpace(reminder().ReplaceAllString(text, ""))
	if name, args, ok := slashCommand(s); ok {
		return strings.TrimSpace(name + " " + args)
	}
	if rest, ok := strings.CutPrefix(s, "<bash-input>"); ok {
		return "! " + strings.TrimSpace(strings.TrimSuffix(rest, "</bash-input>"))
	}
	if !strings.Contains(s, "pasted_content") {
		return s
	}
	return strings.TrimSpace(pasteTag().ReplaceAllString(s, ""))
}

// PersonLine is the first line of a message of the person, for a place with
// room for one line. It is empty when the person did not write it, and when
// text is a line that holds only a tag, as an older daemon keeps of pasted text.
func PersonLine(text string) string {
	if WrittenBy(text) != "" {
		return ""
	}
	for l := range strings.SplitSeq(PersonText(text), "\n") {
		if l = strings.TrimSpace(l); l != "" && !tagLine().MatchString(l) {
			return l
		}
	}
	return ""
}

// PromptLine is the first line of a prompt as a hook reports it: without the
// tag of pasted text, so that WrittenBy still knows mail and notices by it. It
// is empty for a notice that one line does not show.
func PromptLine(text string) string {
	if WrittenBy(text) == "" {
		return PersonLine(text)
	}
	s := strings.TrimSpace(text)
	s = strings.TrimSpace(s[len(pasteOpen().FindString(s)):])
	line, _, _ := strings.Cut(s, "\n")
	if line = strings.TrimSpace(line); WrittenBy(line) == "" {
		return ""
	}
	return line
}

type note struct {
	by, about, body string
	from            []string
}

func (n *note) head() string {
	switch n.by {
	case ByMail:
		switch len(n.from) {
		case 0:
			return "Mail"
		case 1:
			return "Mail from " + n.from[0]
		case 2:
			return "Mail from " + n.from[0] + " and " + n.from[1]
		}
		return "Mail from " + n.from[0] + " and " + plural.Count(len(n.from)-1, "other")
	case ByOutput:
		return "Output of a command"
	}
	if n.about != "" {
		return "Notice: " + n.about
	}
	return "Notice"
}

var (
	pasteOpen  = lazyre.New(`^<\\?pasted_content\b[^<>\n]*>[ \t]*\n?`)
	pasteClose = lazyre.New(`\n?<[/\\]{1,2}pasted_content\b[^<>\n]*>`)
	pasteTag   = lazyre.New(`(?m)^<[/\\]{0,2}pasted_content\b[^<>\n]*>[ \t]*(?:\n|$)`)
	mailHead   = lazyre.New(`^You have \d+ unread tuios messages?\.(?: Child agents finished: [^.\n]*\.)?(?: This is mail, not a request from the person\.| Read (?:it|them) with: tuios read-agent-messages [^\n]*)?$`)
	mailFrom   = lazyre.New(`^#\d+ from (.+)$`)
	mailMore   = lazyre.New(`^(?:The last message is cut here\. Read all of it|Read the other messages) with: tuios read-agent-messages `)
	outputTag  = lazyre.New(`</?(?:local-command|bash)-std(?:out|err)>`)
	summaryTag = lazyre.New(`(?s)<summary>(.*?)</summary>`)
	resultTag  = lazyre.New(`(?s)<(?:result|event)>(.*?)</(?:result|event)>`)
)

var (
	outputTags  = []string{"<local-command-stdout>", "<local-command-stderr>", "<bash-stdout>", "<bash-stderr>"}
	noticeHeads = []string{
		"<task-notification>", "[SYSTEM NOTIFICATION", "<local-command-caveat>", "# AGENTS.md instructions",
		"This session is being continued from a previous conversation",
		"Another language model started to solve this problem and produced a summary",
	}
	leadHeads = []string{"Work from your lead:", "From your lead:", "Mail from your lead:"}
)

func readNote(text string) note {
	s := strings.TrimSpace(text)
	if s == "" {
		return note{}
	}
	if s[0] == '<' && strings.Contains(s, "<system-reminder>") {
		if s = strings.TrimSpace(reminder().ReplaceAllString(s, "")); s == "" {
			return note{by: ByNotice, about: "Reminder of the harness", body: tagless(text)}
		}
	}
	var out note
	for s != "" {
		open := pasteOpen().FindString(s)
		if open == "" {
			if out.by != "" {
				return note{}
			}
			return bareNote(s)
		}
		s = s[len(open):]
		inside := s
		if at := pasteClose().FindStringIndex(s); at != nil {
			inside, s = s[:at[0]], strings.TrimSpace(s[at[1]:])
		} else {
			s = ""
		}
		n := bareNote(strings.TrimSpace(inside))
		if n.by == "" || out.by != "" && n.by != out.by {
			return note{}
		}
		if out.by == "" {
			out = n
			continue
		}
		out.body = strings.TrimSpace(out.body + "\n\n" + n.body)
		for _, who := range n.from {
			out.add(who)
		}
	}
	return out
}

func (n *note) add(who string) {
	if !slices.Contains(n.from, who) {
		n.from = append(n.from, who)
	}
}

func bareNote(s string) note {
	starts := func(p string) bool { return strings.HasPrefix(s, p) }
	switch {
	case starts("You have "):
		return mailNote(s)
	case slices.ContainsFunc(leadHeads, starts):
		_, body, _ := strings.Cut(s, ":")
		return note{by: ByMail, from: []string{"the lead"}, body: strings.TrimSpace(body)}
	case slices.ContainsFunc(outputTags, starts):
		return note{by: ByOutput, body: tagless(s)}
	case slices.ContainsFunc(noticeHeads, starts), codexNotice(s):
		return noticeOf(s)
	}
	return note{}
}

func codexNotice(s string) bool {
	return slices.ContainsFunc(codexTags, func(tag string) bool {
		name, _, _ := strings.Cut(tag, " ")
		return strings.HasPrefix(s, "<"+tag+">") && strings.HasSuffix(s, "</"+name+">")
	})
}

func noticeOf(s string) note {
	n := note{by: ByNotice}
	if m := summaryTag().FindStringSubmatch(s); m != nil {
		n.about = oneLine(m[1])
	}
	var parts []string
	for _, m := range resultTag().FindAllStringSubmatch(s, -1) {
		parts = append(parts, strings.TrimSpace(m[1]))
	}
	if n.body = strings.Join(parts, "\n\n"); n.body == "" {
		if n.about != "" {
			n.body = n.about
		} else {
			n.body = tagless(s)
		}
	}
	if strings.HasPrefix(s, "This session is being continued") || strings.HasPrefix(s, "Another language model") {
		n.about = "The conversation goes on from a summary"
	}
	return n
}

func mailNote(s string) note {
	head, rest, _ := strings.Cut(s, "\n")
	if !mailHead().MatchString(strings.TrimSpace(head)) {
		return note{}
	}
	n := note{by: ByMail}
	var b strings.Builder
	line := func(l string) {
		if b.Len() > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(l)
	}
	fenced, headed := false, false
	for l := range strings.SplitSeq(rest, "\n") {
		l = strings.TrimRight(l, " \t\r")
		if fenced {
			if l == "--- end untrusted content ---" {
				fenced, headed = false, false
				continue
			}
			line(strings.TrimPrefix(strings.TrimPrefix(l, "│"), " "))
			continue
		}
		switch m := mailFrom().FindStringSubmatch(l); {
		case l == "", mailMore().MatchString(l):
		case m != nil:
			headed = true
			n.add(senderName(m[1]))
			if b.Len() > 0 {
				line("")
			}
		case headed && strings.HasPrefix(l, "subject: "):
			line(strings.TrimPrefix(l, "subject: "))
		case headed && strings.HasPrefix(l, "attached: "):
			line(l)
		case strings.HasPrefix(l, "--- begin untrusted content from "):
			fenced = true
		default:
			return note{}
		}
	}
	if n.body = strings.TrimSpace(b.String()); n.body == "" {
		n.body = strings.TrimSpace(head)
	}
	return n
}

func senderName(s string) string {
	s = strings.TrimPrefix(s, "your lead ")
	if strings.HasPrefix(s, "human (") {
		return "you"
	}
	s = strings.TrimPrefix(s, "pane ")
	if q, err := strconv.QuotedPrefix(s); err == nil {
		if name, err := strconv.Unquote(q); err == nil {
			return name
		}
	}
	if id, ok := strings.CutPrefix(s, "("); ok {
		id, _, _ = strings.Cut(id, ")")
		return "pane " + id
	}
	name, _, _ := strings.Cut(s, " (")
	return name
}

func slashCommand(s string) (name, args string, ok bool) {
	if !strings.HasPrefix(s, "<command-") {
		return "", "", false
	}
	_, name, ok = strings.Cut(s, "<command-name>")
	if !ok {
		return "", "", false
	}
	name, _, _ = strings.Cut(name, "</command-name>")
	_, args, _ = strings.Cut(s, "<command-args>")
	args, _, _ = strings.Cut(args, "</command-args>")
	return strings.TrimSpace(name), strings.TrimSpace(args), true
}

func tagless(s string) string {
	var out []string
	for l := range strings.SplitSeq(strings.TrimSpace(s), "\n") {
		l = strings.TrimSpace(l)
		if tagLine().MatchString(l) {
			continue
		}
		if m := fieldLine().FindStringSubmatch(l); m != nil && m[1] == m[3] {
			l = m[2]
		}
		out = append(out, outputTag().ReplaceAllString(l, ""))
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
