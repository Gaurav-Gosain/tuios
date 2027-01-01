package harness

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"tuios.dev/harness"
)

func (p *Prompt) readAntigravityMenu(lines []string, first int) {
	a := p.answers
	if p.Kind == PromptKindQuestion && a.Skip != nil && *a == (harness.Answers{Skip: a.Skip}) && slices.Equal(a.Skip.Keys, []string{"0"}) {
		for i := len(lines) - 1; i >= max(0, len(lines)-4); i-- {
			if strings.Contains(strings.ToLower(lines[i]), "the cli experience") {
				end := i + 1
				for end < len(lines) && !strings.Contains(strings.ToLower(lines[end-1]), "skip") {
					end++
				}
				p.Lines = slices.Clone(lines[i:end])
				p.Options = nil
				p.Whole = true
				return
			}
		}
	}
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
	cancel := len(footer) > 0 && strings.HasPrefix(footer[len(footer)-1], "esc to cancel")
	if cancel {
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
	var move string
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
		if last.N == 3 && opts[1].Label == "Yes, and always allow non-workspace access" {
			if cancel && !editing {
				p.readOutsideFile(lines, first, hint, a)
			}
			return
		}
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
			if heading == "Command" {
				p.Options[last.N-1].Label = "No, cancel"
			} else {
				p.Options[last.N-1].Label = "No, reject this change"
			}
		} else {
			move = rowMovement(cursor, last.N)
			before = []byte("\t")
		}
	default:
		return
	}
	start := slices.Index(lines[:first], heading)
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
	subject := heading + "\n" + strings.Join(parts, "\n")
	p.Message = CleanPromptLine(strings.Join(parts, " "))
	p.menu = &agentMenu{subject: subject, beforeText: before, moveText: move, editing: editing}
	if editing && !(len(footer) == 2 && (footer[0] == "Your answer:" || footer[0] == ">")) {
		return
	}
	p.answers = a
}

var createdFileRow = lazyre.New(`^(?:~|/|[A-Za-z]:\\).*  \+[0-9]+$`)

func (p *Prompt) readOutsideFile(lines []string, first int, hint string, answers *harness.Answers) {
	if first < 5 || strings.TrimSpace(lines[first-2]) != "Reason: outside workspace" {
		return
	}
	var heading, yes, no string
	switch strings.TrimSpace(lines[first-1]) {
	case "Allow creation of this file?":
		heading, yes, no = "Create file", "Yes, allow creation", "No, deny creation"
	case "Accept this file edit?":
		heading, yes, no = "Pending edit", "Yes, accept this change", "No, reject this change"
	case "Allow access to this file?":
		heading, yes, no = "File access", "Yes, allow access", "No, deny access"
	default:
		return
	}
	if p.Options[0].Label != yes || p.Options[2].Label != no {
		return
	}
	if heading == "File access" && hint != "↑/↓ Navigate" || heading != "File access" && hint != "↑/↓ Navigate · f full diff" {
		return
	}
	start := slices.Index(lines[:first-2], heading)
	body := start + 2
	if start < 0 && heading == "Create file" && createdFileRow().MatchString(lines[0]) && strings.HasPrefix(strings.TrimSpace(lines[1]), "1  +") {
		start, body = 0, 0
	} else if start < 0 || !strings.HasPrefix(strings.TrimSpace(lines[start+1]), "───") {
		return
	}
	var detail []string
	for _, line := range lines[body : first-2] {
		if s := strings.TrimSpace(line); s != "" {
			detail = append(detail, s)
		}
	}
	if len(detail) == 0 || heading == "File access" && !strings.HasPrefix(detail[0], "Read: ") {
		return
	}
	if heading != "File access" && (len(detail) < 2 || !strings.Contains(detail[0], "  +")) {
		return
	}
	a := *answers
	a.Text = false
	p.answers = &a
	p.Lines = slices.Clone(lines[start:])
	p.Detail = append([]string{heading}, detail...)
	p.Message = CleanPromptLine(heading + " " + detail[0])
}
