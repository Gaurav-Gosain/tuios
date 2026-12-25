package harness

import (
	"slices"
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"tuios.dev/harness"
)

type agentMenu struct {
	subject     string
	moveApprove string
	moveDeny    string
	moveChoice  string
	moveSubmit  string
	moveText    string
	cursor      int
	submit      int
	next        int
	beforeText  []byte
	editing     bool
}

func (p Prompt) SameMenu(other Prompt) bool {
	return p.menu != nil && other.menu != nil && p.Kind == other.Kind && p.menu.subject == other.menu.subject && slices.Equal(p.Options, other.Options)
}

func (p Prompt) TextEditor() bool {
	return p.menu != nil && p.menu.editing
}

func (p *Prompt) readDialog(id string, lines []string, first int, screen []string) {
	if len(lines) == 0 {
		p.answers = nil
		return
	}
	if id == "goose" && p.Kind == PromptKindApproval {
		p.readGoose(lines)
		return
	}
	if p.FolderTrust && (id == "antigravity" || id == "claude-code" && (p.answers == nil || p.answers.Choose == "")) {
		yes := []string{"Yes, I trust this folder"}
		if id == "claude-code" {
			yes = append(yes, "Yes, I trust this repository")
		}
		p.readTrust(id, lines, "No, exit", yes)
		return
	}
	if id == "claude-code" && slices.ContainsFunc(lines, func(s string) bool { return strings.TrimSpace(s) == "Adding a new directory:" }) {
		p.readTrust(id, lines, "No, start without it", []string{"Yes, add it"})
		return
	}
	if !p.Answerable() {
		return
	}
	switch id {
	case "qwen", "gemini-cli", "letta", "copilot":
		if p.answers.Approve != nil && p.answers.Approve.Option != "" {
			mark := "❯"
			if id == "gemini-cli" || id == "qwen" {
				mark = "●"
			}
			if first < 1 || menuCursor(lines[first:], mark, len(p.Options)) == 0 {
				p.answers = nil
			}
		}
	case "kilo":
		if p.answers.Choose == ChooseDigit {
			p.readKiloQuestion(lines, first)
		}
	case "pi", "cline":
		if p.answers.Choose != "" {
			p.readSelector(id, lines, screen)
		}
	case "kimi", "hermes", "vibe":
		if p.Kind == PromptKindQuestion && p.answers.Choose == ChooseDigit {
			other := map[string]string{"kimi": "Other", "hermes": "Other (type your answer)", "vibe": "Type your answer..."}[id]
			limit := 9
			if id == "kimi" {
				limit = 7
			}
			if len(p.Options) < 2 || len(p.Options) > limit || !strings.HasPrefix(p.Options[len(p.Options)-1].Label, other) || strings.Contains(strings.Join(p.Lines, " "), "newline") {
				p.answers = nil
				return
			}
			p.Options = p.Options[:len(p.Options)-1]
			if first > 0 {
				p.Message = CleanPromptLine(lines[first-1])
			}
			for i, o := range p.Options {
				label, _, _ := strings.Cut(o.Label, "│")
				p.Options[i].Label = strings.TrimSpace(label)
			}
		}
	case "goose":
		if len(lines) <= 3 || clippedOperation(lines[len(lines)-4]) {
			p.answers = nil
		} else {
			p.Lines = slices.Clone(lines[len(lines)-4:])
		}
	case "antigravity":
		p.readAntigravityMenu(lines, first)
	case "codex":
		if p.Asks == harness.AsksStartup && (p.FolderTrust || p.answers.Approve != nil) {
			if first < 1 {
				p.answers = nil
				return
			}
			cursor := menuCursor(lines[first:], "›", len(p.Options))
			if cursor == 0 {
				p.answers = nil
				return
			}
			rows := slices.Clone(lines)
			for i := first; i < len(rows); i++ {
				rows[i] = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(rows[i]), "›"))
			}
			p.menu = &agentMenu{subject: strings.Join(rows, "\n"), cursor: cursor}
		}
		if p.Asks == harness.AsksTool && !p.codexTool(lines, first) {
			p.answers = nil
			return
		}
		if p.answers.Choose != "" || p.answers.Text {
			p.readCodexDialog(lines, first)
		} else if a := p.answers.ApproveAlways; a != nil && a.Option == "yes, and don't ask again" {
			for _, o := range p.Options {
				label := strings.ToLower(o.Label)
				if strings.HasPrefix(label, a.Option) && !strings.HasSuffix(label, "(a)") {
					answers := *p.answers
					answers.ApproveAlways = nil
					p.answers = &answers
					break
				}
			}
		}
	case "claude-code":
		switch {
		case p.answers.Text && p.answers.Choose == ChooseDigit:
			p.readClaudeQuestion(lines, first)
		case p.Asks == harness.AsksTool && p.answers.Choose == ChooseDigit:
			if first < 1 || menuCursor(lines[first:], "❯", len(p.Options)) == 0 || !strings.HasPrefix(strings.TrimSpace(lines[first-1]), "Do you want") {
				p.answers = nil
				return
			}
			if strings.TrimSpace(lines[first-1]) == "Do you want to proceed?" && (first < 2 || clippedOperation(lines[first-2]) || strings.TrimSpace(lines[first-2]) == "Bash command") {
				p.answers = nil
				return
			}
			p.Options = sortx.DeleteFunc(p.Options, func(o Option) bool {
				return o.Label != "Yes" && !strings.HasPrefix(strings.ToLower(o.Label), "yes, ") && o.Label != "No" && !strings.HasPrefix(o.Label, "No,")
			})
		case p.answers.Approve != nil && p.Kind == PromptKindQuestion:
			if len(lines) < 4 {
				p.answers = nil
				return
			}
			row := strings.TrimSpace(lines[len(lines)-2])
			if !strings.Contains(row, "Decline") || !strings.Contains(row, "Accept") {
				p.answers = nil
				return
			}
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

func clippedOperation(line string) bool {
	s := strings.TrimSpace(line)
	return s == "" || strings.HasSuffix(s, "…") || strings.HasSuffix(s, "...") && !strings.HasSuffix(s, "/...") || strings.Contains(s, "lines hidden") || strings.Contains(s, "lines omitted")
}

func (p *Prompt) codexTool(lines []string, first int) bool {
	if first < 1 || menuCursor(lines[first:], "›", len(p.Options)) == 0 {
		return false
	}
	found := false
	for _, o := range p.Options {
		if strings.HasPrefix(strings.ToLower(o.Label), "yes,") {
			found = true
			break
		}
	}
	if !found {
		return true
	}
	command := false
	for i := first - 1; i >= 0; i-- {
		s := strings.TrimSpace(lines[i])
		if clippedOperation(s) {
			return false
		}
		if strings.HasPrefix(s, "$ ") {
			command = true
		}
		if strings.HasPrefix(s, "Would you like to ") {
			return command || !strings.Contains(s, "following command")
		}
	}
	return false
}

func (p *Prompt) readTrust(id string, lines []string, no string, yes []string) {
	p.answers = nil
	mark := "> "
	if id == "claude-code" {
		mark = "❯ "
	}
	noIdx, yesIdx, curIdx := -1, -1, -1
	for i, line := range lines {
		s := strings.TrimSpace(line)
		if s == "" {
			continue
		}
		label, active := strings.CutPrefix(s, mark)
		if active {
			if curIdx >= 0 {
				return
			}
			curIdx = i
		}
		switch {
		case label == no:
			if noIdx >= 0 {
				return
			}
			noIdx = i
		case slices.Contains(yes, label):
			if yesIdx >= 0 {
				return
			}
			yesIdx = i
		}
	}
	if noIdx < 0 || yesIdx < 0 || curIdx < 0 {
		return
	}
	lo, hi := min(noIdx, yesIdx, curIdx), max(noIdx, yesIdx, curIdx)
	rows := slices.Clone(lines)
	cursorRow, yesRow, noRow, n := 0, 0, 0, 0
	for i := lo; i <= hi; i++ {
		s := strings.TrimSpace(rows[i])
		if s == "" {
			continue
		}
		n++
		if n > 9 {
			return
		}
		label, _ := strings.CutPrefix(s, mark)
		rows[i] = label
		if i == curIdx {
			cursorRow = n
		}
		if i == yesIdx {
			yesRow = n
		}
		if i == noIdx {
			noRow = n
		}
	}
	enter := &harness.Answer{Keys: []string{"enter"}}
	deny := enter
	moveDeny := rowMovement(cursorRow, noRow)
	if id == "claude-code" && no == "No, exit" {
		deny = &harness.Answer{Keys: []string{"esc"}}
		moveDeny = ""
	}
	p.menu = &agentMenu{
		subject:     strings.Join(rows, "\n"),
		moveApprove: rowMovement(cursorRow, yesRow),
		moveDeny:    moveDeny,
	}
	p.answers = &harness.Answers{Approve: enter, Deny: deny}
}

func menuCursor(lines []string, mark string, n int) int {
	if n < 1 || n > 9 {
		return 0
	}
	cursor := 0
	for _, line := range lines {
		s := strings.TrimLeft(strings.TrimSpace(line), "│ ")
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
		if cursor != 0 || strings.Contains(strings.Join(lines[first:end], "\n"), "❯") {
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
		for _, o := range p.Options {
			menu.subject += "\n" + o.Label
		}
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

func rowMovement(from, to int) string {
	if from < to {
		return strings.Repeat("\x1b[B", to-from)
	}
	return strings.Repeat("\x1b[A", from-to)
}

func (p *Prompt) readSelector(id string, lines, rows []string) {
	a := p.answers
	p.answers = nil
	p.Options = nil
	mark, indent, footer := " → ", "   ", "↑↓ navigate  enter select  escape/ctrl+c cancel"
	if id == "cline" {
		mark, indent, footer = "  ❯ ", "    ", "↑/↓ navigate, Enter to select, 1-"
	}
	end := len(lines) - 1
	for end >= 0 && !strings.HasPrefix(strings.TrimSpace(lines[end]), footer) {
		end--
	}
	if end < 2 {
		return
	}
	hint := strings.TrimSpace(lines[end])
	if id == "cline" {
		end--
		if strings.TrimSpace(lines[end]) != "Type a response..." {
			return
		}
	}
	start := end
	for start > 0 && (strings.HasPrefix(lines[start-1], mark) || strings.HasPrefix(lines[start-1], indent)) {
		start--
	}
	if id == "pi" {
		for i := len(rows) - 1; i >= 0; i-- {
			line := rows[i]
			if !strings.HasPrefix(strings.TrimSpace(line), footer) {
				continue
			}
			j := i
			for j > 0 && strings.TrimSpace(rows[j-1]) == "" {
				j--
			}
			k := j
			for k > 0 && strings.TrimSpace(rows[k-1]) != "" {
				k--
			}
			if k > 0 && j-k <= end-start {
				start = end - (j - k)
			} else {
				for start < end && !strings.HasPrefix(lines[start], mark) {
					start++
				}
			}
			break
		}
	}
	if start == 0 || end-start < 1 || end-start > 9 {
		return
	}
	if id == "cline" && hint != footer+strconv.Itoa(end-start)+" to pick" {
		return
	}
	cursor := 0
	var options []Option
	subject := strings.Join(lines[:start], "\n")
	for i, line := range lines[start:end] {
		if strings.HasPrefix(line, mark) {
			if cursor != 0 {
				return
			}
			cursor = i + 1
			line = strings.TrimPrefix(line, mark)
		}
		label := strings.TrimSpace(line)
		if label == "" {
			return
		}
		subject += "\n" + label
		options = append(options, Option{N: i + 1, Label: label})
	}
	if cursor == 0 {
		return
	}
	p.Message = CleanPromptLine(lines[start-1])
	p.Options = options
	p.menu = &agentMenu{subject: subject, cursor: cursor}
	p.answers = a
}

func (p *Prompt) readGoose(lines []string) {
	p.answers = nil
	end := len(lines) - 1
	if p.question == nil || strings.TrimSpace(lines[end]) != "└" {
		return
	}
	start := end
	for start > 0 && strings.HasPrefix(strings.TrimSpace(lines[start-1]), "│") {
		start--
	}
	if start < 2 || !strings.HasPrefix(strings.TrimSpace(lines[start-1]), "◆") || clippedOperation(lines[start-2]) {
		return
	}
	if end-start < 2 || end-start > 9 {
		return
	}
	cursor, allowRow, denyRow := 0, 0, 0
	labels := make([]string, 0, end-start)
	for i, line := range lines[start:end] {
		row := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "│"))
		if strings.HasPrefix(row, "● ") {
			if cursor != 0 {
				return
			}
			cursor = i + 1
		} else if !strings.HasPrefix(row, "○ ") {
			return
		}
		_, label, _ := strings.Cut(row, " ")
		label, _, _ = strings.Cut(label, " (")
		label = strings.TrimSpace(label)
		if label == "" {
			return
		}
		switch label {
		case "Allow":
			if allowRow != 0 {
				return
			}
			allowRow = i + 1
		case "Deny":
			if denyRow != 0 {
				return
			}
			denyRow = i + 1
		}
		labels = append(labels, label)
	}
	if cursor == 0 || allowRow == 0 || denyRow == 0 {
		return
	}
	p.menu = &agentMenu{subject: strings.Join(lines[:start], "\n") + strings.Join(labels, "\n"), moveApprove: rowMovement(cursor, allowRow), moveDeny: rowMovement(cursor, denyRow)}
	enter := &harness.Answer{Keys: []string{"enter"}}
	p.answers = &harness.Answers{Approve: enter, Deny: enter}
}

func (p *Prompt) readCodexDialog(lines []string, first int) {
	a := p.answers
	p.answers = nil
	if first < 1 || len(p.Options) < 2 {
		return
	}
	end := len(lines)
	if a.Text {
		for end > first && !strings.HasPrefix(strings.TrimSpace(lines[end-1]), "───") {
			end--
		}
		if end < first+4 || !strings.HasPrefix(strings.TrimSpace(lines[end-3]), "───") {
			return
		}
		end -= 3
	}
	cursor := menuCursor(lines[first:end], "›", len(p.Options))
	if cursor == 0 {
		return
	}
	p.Message = CleanPromptLine(lines[first-1])
	subject := strings.Join(lines[:first], "\n")
	for _, o := range p.Options {
		subject += "\n" + o.Label
	}
	p.menu = &agentMenu{subject: subject, cursor: cursor}
	switch {
	case a.Text:
		p.menu.editing = true
		p.menu.subject += "\n" + strconv.Itoa(cursor)
		p.Message = CleanPromptLine("Add notes to " + p.Options[cursor-1].Label)
		if strings.TrimSpace(lines[end+1]) != "› Add notes" {
			return
		}
	case a.Choose == harness.ChooseCursor:
		if len(p.Options) != 2 || !strings.HasPrefix(p.Options[0].Label, "Proceed ") || !strings.HasPrefix(p.Options[1].Label, "Go back ") {
			return
		}
		p.Message = "Submit with unanswered questions?"
	case p.Kind == PromptKindQuestion:
		footer := strings.ReplaceAll(strings.Join(p.Lines, ""), " ", "")
		if !strings.HasSuffix(footer, "esctointerrupt") {
			return
		}
	}
	p.answers = a
}

func (p *Prompt) readKiloQuestion(lines []string, first int) {
	a := p.answers
	p.answers = nil
	if first < 1 || len(p.Options) < 2 || len(p.Options) > 9 {
		return
	}
	end := len(lines) - 2
	n, label, ok := parseOptionLine(lines[end])
	if !ok || n != len(p.Options) {
		return
	}
	multi := strings.Contains(lines[end+1], "enter toggle")
	p.Options = p.Options[:n-1]
	if multi {
		if label != "[ ] Type your own answer" || !strings.Contains(lines[end+1], "⇆ tab") {
			return
		}
		p.menu = &agentMenu{subject: strings.Join(lines[first-1:end], "\n"), next: n}
		p.Options = append(p.Options, Option{N: n, Label: "Next page"})
	} else if label != "Type your own answer" {
		return
	}
	p.Message = CleanPromptLine(lines[first-1])
	p.answers = a
}
