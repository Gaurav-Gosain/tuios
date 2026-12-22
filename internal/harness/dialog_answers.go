package harness

import (
	"slices"
	"strconv"
	"strings"

	"tuios.dev/harness"
)

func (p *Prompt) readDialog(id string, lines []string, first int) {
	if len(lines) == 0 || !p.Answerable() {
		return
	}
	switch id {
	case "antigravity":
		if !p.FolderTrust {
			p.readAntigravityMenu(lines, first)
		}
	case "codex":
		if p.answers.Choose == ChooseDigit {
			if p.Kind == PromptKindQuestion {
				footer := strings.ReplaceAll(strings.Join(p.Lines, ""), " ", "")
				if !strings.HasSuffix(footer, "esctointerrupt") {
					p.answers = nil
					return
				}
			}
			if first < 1 || menuCursor(lines[first:], "›", len(p.Options)) == 0 {
				p.answers = nil
				return
			}
			p.Message = CleanPromptLine(lines[first-1])
			p.menu = &agentMenu{subject: strings.Join(lines[max(0, first-2):first], "\n")}
		}
	case "claude-code":
		switch {
		case p.answers.Text && p.answers.Choose == ChooseDigit:
			p.readClaudeQuestion(lines, first)
		case p.Asks == harness.AsksTool && p.answers.Choose == ChooseDigit:
			p.Options = slices.DeleteFunc(p.Options, func(o Option) bool {
				return o.Label != "Yes" && !strings.HasPrefix(o.Label, "Yes, allow all edits during this session") && o.Label != "No" && !strings.HasPrefix(o.Label, "No,")
			})
		case p.answers.Approve != nil && p.Kind == PromptKindQuestion && len(lines) >= 4:
			row := strings.TrimSpace(lines[len(lines)-2])
			if strings.Contains(row, "Decline") && strings.Contains(row, "Accept") {
				if !strings.HasSuffix(strings.TrimSpace(lines[len(lines)-4]), "requests your input") {
					p.answers = nil
					return
				}
				p.menu = &agentMenu{subject: strings.Join(lines[len(lines)-4:len(lines)-2], "\n")}
				p.Message = CleanPromptLine(lines[len(lines)-3])
				if strings.HasSuffix(row, "❯ Decline") {
					p.menu.moveApprove = "\x1b[D"
				} else if !strings.HasPrefix(row, "❯ Accept") {
					p.answers = nil
				}
			}
		}
	}
}

func menuCursor(lines []string, mark string, n int) int {
	if n < 1 || n > 9 {
		return 0
	}
	cursor := 0
	for _, line := range lines {
		s := strings.TrimSpace(line)
		if !strings.HasPrefix(s, mark) {
			continue
		}
		if cursor != 0 {
			return 0
		}
		row, _, ok := parseOptionLine(s)
		if !ok || row > n {
			return 0
		}
		cursor = row
	}
	return cursor
}

func (p *Prompt) readClaudeQuestion(lines []string, first int) {
	a := *p.answers
	p.answers = nil
	if first < 2 || len(p.Options) < 2 || len(p.Options) > 8 {
		return
	}
	start := first - 1
	for start >= 0 && !strings.HasPrefix(strings.TrimSpace(lines[start]), "Ask ") {
		start--
	}
	if start < 0 || start == first-1 {
		return
	}
	header := lines[start:first]
	p.Lines = slices.Clone(lines[start:])
	p.Message = CleanPromptLine(strings.Join(header[1:], " "))
	last := p.Options[len(p.Options)-1]
	end := len(lines) - 1
	multi := strings.HasPrefix(last.Label, "[ ] ") || strings.HasPrefix(last.Label, "[✔] ")
	submit := false
	if multi {
		end--
		submit = strings.TrimSpace(lines[end]) == "❯    Submit"
		if !submit && strings.TrimSpace(lines[end]) != "Submit" {
			return
		}
	}
	cursor := menuCursor(lines[first:end], "❯", last.N)
	if submit {
		if cursor != 0 {
			return
		}
		cursor = last.N + 1
	} else if cursor == 0 {
		return
	}
	menu := &agentMenu{subject: strings.Join(header, "\n")}
	a.Text = false
	switch {
	case p.Options[0].Label == "Submit answers" && last.N == 2 && last.Label == "Cancel":
	case multi:
		if last.Label != "[ ] Type something else" {
			return
		}
		p.Options = p.Options[:last.N-1]
		for _, o := range p.Options {
			if !strings.HasPrefix(o.Label, "[ ] ") && !strings.HasPrefix(o.Label, "[✔] ") {
				return
			}
			menu.subject += "\n" + o.Label
		}
		if strings.Contains(menu.subject, "[✔] ") {
			menu.submit = last.N + 1
			p.Options = append(p.Options, Option{N: menu.submit, Label: "Submit"})
		}
		if cursor >= last.N {
			menu.moveChoice = strings.Repeat("\x1b[A", cursor-last.N+1)
		}
		if !submit {
			menu.moveSubmit = "\x1b[B"
			if cursor < last.N {
				menu.moveSubmit = "\x1b[C"
			}
		}
	default:
		menu.editing = cursor == last.N && strings.Contains(lines[end], "enter to submit")
		if last.Label != "Type something else" && !menu.editing {
			return
		}
		p.Options = p.Options[:last.N-1]
		if menu.editing {
			menu.moveChoice = "\x1b[A"
		} else {
			menu.beforeText = []byte(strconv.Itoa(last.N))
		}
		a.Text = last.Label == "Type something else"
	}
	p.menu = menu
	if menu.editing && !a.Text {
		return
	}
	p.answers = &a
}
