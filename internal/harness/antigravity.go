package harness

import (
	"slices"
	"strconv"
	"strings"
)

type agentMenu struct {
	subject                             string
	moveApprove, moveChoice, moveSubmit string
	submit                              int
	beforeText                          []byte
	editing                             bool
}

func (p Prompt) SameMenu(other Prompt) bool {
	return p.menu != nil && other.menu != nil && p.Kind == other.Kind && p.menu.subject == other.menu.subject
}

func (p Prompt) TextEditor() bool {
	return p.menu != nil && p.menu.editing
}

func (p *Prompt) readAntigravityMenu(lines []string, first int) {
	a := p.answers
	p.answers = nil
	if first < 1 || len(p.Options) < 2 || len(p.Options) > 9 {
		return
	}
	opts := p.Options
	last := opts[len(opts)-1]
	cursor, end, count := 0, first, 0
	for i, line := range lines[first:] {
		n, _, ok := parseOptionLine(line)
		if !ok {
			continue
		}
		count++
		if n != count || n > last.N {
			return
		}
		end = first + i
		if strings.HasPrefix(strings.TrimSpace(line), "> ") {
			if cursor != 0 {
				return
			}
			cursor = n
		}
	}
	if cursor == 0 {
		return
	}
	var footer []string
	for _, line := range lines[end+1:] {
		if s := strings.TrimSpace(line); s != "" {
			footer = append(footer, s)
		}
	}
	if len(footer) > 0 && strings.HasPrefix(footer[len(footer)-1], "esc to cancel") {
		footer = footer[:len(footer)-1]
	}
	if len(footer) == 0 {
		return
	}
	hint := footer[len(footer)-1]
	editing := strings.HasPrefix(hint, "enter Submit")
	if !editing && (!strings.Contains(hint, "Navigate") || len(footer) != 1) {
		return
	}
	var before []byte
	heading := "Question"
	switch p.Kind {
	case PromptKindQuestion:
		if last.Label != "Write-in..." || last.N < 3 {
			return
		}
		if editing {
			if cursor != last.N || !strings.Contains(hint, "esc Back") {
				return
			}
		} else {
			if !strings.Contains(hint, "enter Select") {
				return
			}
			before = []byte(strconv.Itoa(last.N))
		}
		p.Options = opts[:len(opts)-1]
	case PromptKindApproval:
		heading = "Command"
		if opts[0].Label == "Yes, accept this change" {
			heading = "Pending edit"
			if last.N != 2 || !editing && last.Label != "No, reject this change" {
				return
			}
		} else if opts[0].Label != "Yes, run command" || !strings.HasPrefix(opts[1].Label, "Yes, and always allow in this conversation") || !editing && last.Label != "No, cancel" {
			return
		}
		if editing {
			if cursor != last.N || last.Label != "No, and tell Antigravity CLI what to do differently" {
				return
			}
		} else {
			before = []byte(strings.Repeat("\x1b[B", last.N-cursor) + "\t")
		}
	default:
		return
	}
	start := first - 1
	for start >= 0 && strings.TrimSpace(lines[start]) != heading {
		start--
	}
	if start < 0 {
		return
	}
	p.Lines = slices.Clone(lines[start:])
	var parts []string
	for _, line := range lines[start+1 : first] {
		if s := strings.TrimSpace(line); s != "" {
			parts = append(parts, s)
		}
	}
	if len(parts) < 2 || !strings.HasPrefix(parts[0], "───") {
		return
	}
	parts = parts[1:]
	switch heading {
	case "Command":
		if len(parts) < 3 || parts[0] != "Requesting permission for:" || parts[len(parts)-1] != "Run this command?" {
			return
		}
		parts = parts[1 : len(parts)-1]
	case "Pending edit":
		if len(parts) < 3 || parts[len(parts)-1] != "Accept this file edit?" || !strings.HasPrefix(parts[len(parts)-2], "shift+tab") {
			return
		}
		parts = parts[:len(parts)-2]
	case "Question":
		if !strings.HasPrefix(parts[0], "Question ") {
			return
		}
	}
	p.Detail = parts
	subject := strings.Join(parts, " ")
	p.Message = CleanPromptLine(subject)
	p.menu = &agentMenu{subject: subject, beforeText: before, editing: editing}
	if editing && !(len(footer) == 2 && (footer[0] == "Your answer:" || footer[0] == ">")) {
		return
	}
	p.answers = a
}
