package session

import (
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/Gaurav-Gosain/tuios/internal/agentproto"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/lazyre"
	"github.com/Gaurav-Gosain/tuios/internal/procinfo"
)

const mailHeldLook = time.Minute

const agentStartSlack = time.Second

const (
	mailHeldPrompt = "the agent waits on a prompt"
	mailHeldScreen = "the screen shows a prompt"
	mailHeldTyping = "the person types in the pane"
	mailHeldKey    = "the person pressed a key, so the text is in the prompt box and is not sent"
	mailHeldOther  = "another sender typed in the pane, so the text is in the prompt box and is not sent"
	mailHeldDialog = "a prompt opened, so the text is typed and is not sent"
	mailHeldGone   = "the agent is not in front in the pane"
	mailHeldDraft  = "the prompt box holds text"
	mailHeldBox    = "tuios cannot see the prompt box"
	mailHeldSmall  = "the pane is too small to show the prompt box"
	mailHeldCut    = "the pane is too small to show all of the prompt box, and the person typed in the pane, so there can be text that tuios cannot see"
	mailHeldDisk   = "tuios cannot save to the disk"
	mailHeldKeys   = "the person typed in the pane, and tuios cannot read the prompt box of this agent"
)

func mailUnproven(why string) bool {
	switch why {
	case mailHeldGone, mailHeldDraft, mailHeldBox, mailHeldSmall, mailHeldCut, mailHeldKeys, mailHeldDisk:
		return true
	}
	return false
}

const mailBoxRows = 8

func mailHeldAdvice(why string) string {
	switch why {
	case mailHeldSmall, mailHeldCut:
		return "Make the pane larger: it needs " + strconv.Itoa(mailBoxRows) + " rows or more inside its border. tuios then sends the mail."
	case mailHeldDraft, mailHeldKey, mailHeldOther:
		return "Ask the person to send or delete the text in the prompt box. tuios does not send mail over it."
	case mailHeldKeys:
		return "Ask the person to look at the prompt box and to send the text in it, or tell the agent to read its mail."
	case mailHeldBox:
		return "The agent can show a menu or a dialog. Close it, and tuios then sends the mail."
	case mailHeldDialog:
		return "Answer the prompt, then look at the prompt box: the text of the mail can be in it."
	case mailHeldGone:
		return "Start the agent again in the pane, or stop the program that is in front of it."
	}
	return ""
}

type inputUse uint8

const (
	inputMail inputUse = iota
	inputAsk
	inputLaunch
	inputQueued
	inputRaw
	inputKeys
	inputResume
	inputOwn
	inputResumeEnded
	inputSubmit
)

type mailProof struct {
	afterEnter uint64
	pty        *PTY
	keyAt      int64
	stamp      int64
	harness    string
	conv       string
	front      bool
	rest       bool
	unseen     bool
	guarded    bool
	protocol   string
	prompt     string
	typed      string
}

func (d *Daemon) agentInput(sess *Session, window string, use inputUse) (string, mailProof) {
	sess.stateMu.RLock()
	target, ok := findWindowState(sess.state, window)
	claim := sess.agentClaims[window]
	sess.stateMu.RUnlock()
	if !ok {
		return "the window is gone", mailProof{}
	}
	pty := sess.GetPTY(target.PTYID)
	if pty == nil || pty.IsExited() {
		return mailHeldGone, mailProof{}
	}
	hid := firstNonEmpty(target.AgentHarness, claim.harness)
	p := mailProof{pty: pty, keyAt: pty.humanKeyAt.Load(), harness: hid, conv: target.AgentSessionID}
	if p.keyAt > 0 && time.Since(time.Unix(0, p.keyAt)) < queueTypingQuiet {
		return mailHeldTyping, p
	}
	if use == inputResumeEnded {
		return "", p
	}
	if use == inputResume {
		if hid == "" && target.AgentLaunch != nil {
			hid = target.AgentLaunch.Harness
		}
		if box := d.readMailBox(sess, window, pty, hid); box.Form {
			return mailHeldScreen, p
		} else if box.Draft {
			return mailHeldDraft, p
		}
		return "", p
	}
	p.protocol = d.paneProtocol(window)
	if use == inputSubmit && p.protocol == "" && !d.agentMatcher.registry.HasBoxRule(hid) {
		return mailHeldBox, p
	}
	p.guarded = use == inputMail || use == inputSubmit || use == inputOwn
	if hid == "" && !p.guarded {
		return "", p
	}
	if use == inputQueued || use == inputLaunch {
		if info, running := d.foregroundResolver(sess)(target.PTYID); running && info.atShell() && plainShell(info) {
			if use == inputLaunch {
				return mailHeldGone, p
			}
			p.harness = ""
			return "", p
		}
	}
	rest := fanReadyStates[target.AgentState.Name()]
	if target.AgentState == AgentStateNeedsInput || p.guarded && !rest {
		return mailHeldPrompt, p
	}
	if use == inputRaw || use == inputKeys {
		if info, running := d.foregroundResolver(sess)(target.PTYID); running && info.atShell() && plainShell(info) {
			p.harness = ""
			return "", p
		}
	}
	p.rest = rest
	pid, front := d.agentInFront(sess, target)
	p.front = front && use != inputLaunch && use != inputQueued
	if !front && (p.guarded || use == inputAsk) {
		return mailHeldGone, p
	}
	if p.guarded && p.protocol != "" {
		box := protocolBox(pty)
		switch {
		case box.Form:
			return mailHeldScreen, p
		case box.Draft:
			return mailHeldDraft, p
		case !box.Known:
			return mailHeldBox, p
		}
		return "", p
	}
	reg := d.agentMatcher.registry
	if v, blocked := screenBlocked(pty, hid, reg); blocked {
		return mailHeldScreen, p
	} else if p.guarded && v.ok && !fanReadyStates[v.state.Name()] {
		return "the agent is not at rest", p
	}
	reported := rest && (claim.source == AgentSourceProgram ||
		claim.source == AgentSourceReport && (target.AgentState == AgentStateDone || target.AgentSessionID != ""))
	typed := p.keyAt > 0 && !(reported && p.keyAt <= target.AgentStateAt && pty.humanDraftAt.Load() < p.keyAt) && !keyBeforeStart(p.keyAt, pid)
	typed = typed && front
	direct := !p.guarded && use != inputQueued
	p.unseen = !front || !typed && (use == inputLaunch || reported && direct)
	if p.protocol != "" || !reg.HasBoxRule(hid) {
		unsent := pty.humanDraftAt.Load() >= p.keyAt && p.keyAt > target.AgentStateAt
		if typed && (use != inputQueued || unsent) {
			return mailHeldKeys, p
		}
		return "", p
	}
	box := d.readMailBox(sess, window, pty, hid)
	if use == inputQueued && pty.hasSeenBox(hid) {
		p.unseen = false
	}
	switch {
	case box.Form:
		return mailHeldScreen, p
	case box.Draft && (use == inputKeys || use == inputOwn) && pty.ownText.Load() == p.keyAt+1:
		return "", p
	case box.Draft:
		return mailHeldDraft, p
	case !box.Known && !p.unseen:
		if _, rows := pty.Size(); rows < mailBoxRows {
			return mailHeldSmall, p
		}
		return mailHeldBox, p
	case box.Cut && (typed || use == inputSubmit):
		return mailHeldCut, p
	}
	return "", p
}

func (d *Daemon) sameDraft(sess *Session, window string, proof mailProof, text string) bool {
	pty := proof.pty
	if proof.protocol != "" || !pty.ownsText() || pty.ownTextAt.Load() != proof.stamp {
		return false
	}
	if proof.afterEnter != 0 && proof.afterEnter != pty.typedSeq.Load() {
		return false
	}
	why, now := d.agentInput(sess, window, inputOwn)
	if why != "" || now.pty != pty || now.keyAt != proof.keyAt || now.harness != proof.harness || now.protocol != "" {
		return false
	}
	if proof.conv != "" && proof.conv != now.conv {
		return false
	}
	proof.prompt = text
	box := d.inspectPromptBox(sess, window, proof, true)
	return box.Known && box.Draft && !box.Cut && !box.Form && !box.Blocked &&
		(box.single || box.wrapped) && box.line != "" && box.line == text
}

type promptBox struct {
	harness.Box
	line    string
	content string
	single  bool
	wrapped bool
	literal string
}

func (b promptBox) changed(p mailProof) bool {
	if p.prompt == "" || !b.Draft || b.literal != "" {
		return false
	}
	if b.line == "" {
		return !b.Cut
	}
	text := strings.TrimRight(p.prompt, " \t\n")
	if b.line == text {
		return false
	}
	if p.harness == "opencode" && strings.HasPrefix(b.line, "[Pasted ~") {
		return b.line != "[Pasted ~"+strconv.Itoa(strings.Count(p.prompt, "\n")+1)+" lines]"
	}
	if count, ok := strings.CutPrefix(b.line, "[Pasted Content "); ok {
		if number, ok := strings.CutSuffix(count, " chars]"); ok {
			if chars, err := strconv.Atoi(number); err == nil {
				return chars != utf8.RuneCountInString(p.prompt)
			}
		}
	}
	if strings.HasSuffix(b.line, "]") && (strings.HasPrefix(b.line, "[Pasted Content ") || strings.HasPrefix(b.line, "[Pasted text #")) {
		return len(text) <= len(b.line) && !strings.Contains(text, "\n")
	}
	return true
}

type draftLayout struct {
	wrapped   bool
	text      string
	width     int
	positions []int
}

func (l draftLayout) wraps(line, rest, part string) bool {
	if end := strings.IndexFunc(part, unicode.IsSpace); end >= 0 {
		part = part[:end]
	}
	if part == "" || l.width <= 3 {
		return false
	}
	room := l.width - 3 - ansi.StringWidth(line)
	spaces := len(rest) - len(strings.TrimLeft(rest, " "))
	if spaces == 0 && room > 3 {
		return false
	}
	if spaces > 0 {
		room -= 2
	}
	return spaces+ansi.StringWidth(part) > room
}

func (l draftLayout) continuation(line string, shown []string, start int) int {
	rest, ok := strings.CutPrefix(l.text, line)
	if !ok || line == "" {
		return 0
	}
	for i := start + 1; i < len(shown) && rest != ""; i++ {
		gap := l.positions[i] - l.positions[i-1]
		part := strings.TrimPrefix(shown[i], "  ")
		if trimmed := strings.TrimLeft(rest, " "); strings.HasPrefix(trimmed, "\n") {
			for range gap {
				rest = strings.TrimLeft(rest, " ")
				if rest, ok = strings.CutPrefix(rest, "\n"); !ok {
					return 0
				}
			}
		} else if gap == 1 && l.width > 0 && ansi.StringWidth(shown[i-1]) == l.width {
			part = shown[i]
		} else {
			if gap != 1 || !l.wraps(line, rest, part) {
				return 0
			}
			rest = strings.TrimLeft(rest, " ")
		}
		if rest, ok = strings.CutPrefix(rest, part); !ok || part == "" {
			return 0
		}
		if rest == "" {
			return i - start
		}
		line = part
	}
	return 0
}

func (l draftLayout) codexLastPage(shown []string, below int) bool {
	if below > 1 || len(shown) < mailBoxRows || l.positions[0] > 3 || !strings.HasPrefix(shown[0], "› ") {
		return false
	}
	rest := l.text
	for i := len(shown) - 1; i >= 0; i-- {
		if l.positions[i] != len(l.positions)-below-len(shown)+i {
			return false
		}
		prefix := "  "
		if i == 0 {
			prefix = "› "
		}
		line, ok := strings.CutPrefix(shown[i], prefix)
		if !ok || line == "" {
			return false
		}
		rest, ok = strings.CutSuffix(rest, "\n"+line)
		if !ok {
			return false
		}
	}
	return rest != ""
}

func (l draftLayout) content(reg *harness.Registry, hid string, tail, shown []string, below int, sent []string) string {
	if hid == "opencode" {
		return openCodeText(tail)
	}
	for i := len(shown) - 1; i >= 0; i-- {
		row := strings.TrimSpace(shown[i])
		sign, n := utf8.DecodeRuneInString(row)
		if !strings.ContainsRune("›»❯>", sign) || len(row) == n {
			continue
		}
		empty := []string{shown[i][:strings.IndexRune(shown[i], sign)+n]}
		for end := i + 1; end <= len(shown); end++ {
			box := reg.ReadMailBox(hid, slices.Concat(tail[:i], empty, tail[end:]), slices.Concat(shown[:i], empty, shown[end:]), below, sent...)
			if box.Known && !box.Draft && !box.Cut && !box.Form {
				return row[n:] + "\n" + strings.Join(shown[i+1:end], "\n")
			}
		}
		if hid == "codex" || hid == "claude-code" {
			return ""
		}
	}
	return ""
}

func openCodeText(tail []string) string {
	for end, row := range slices.Backward(tail) {
		if edge := strings.TrimLeft(row, " "); !strings.HasPrefix(edge, "╹▀▀▀") || end < 4 {
			continue
		}
		start := end - 2
		for start > 0 && strings.HasPrefix(strings.TrimLeft(tail[start-1], " "), "┃") {
			start--
		}
		return strings.Join(tail[start:end-2], "\n")
	}
	return ""
}

func (l draftLayout) openCodeBoxStart(tail []string) int {
	for end, row := range slices.Backward(tail) {
		if !strings.HasPrefix(strings.TrimLeft(row, " "), "╹▀▀▀") {
			continue
		}
		for i := end - 1; i > 0; i-- {
			if !strings.HasPrefix(strings.TrimLeft(tail[i], " "), "┃") {
				break
			}
			if l.positions[i]-l.positions[i-1] > 1 {
				return i
			}
		}
		break
	}
	return 0
}

func (l draftLayout) openCodeDraft(tail []string) (string, bool) {
	for end, row := range slices.Backward(tail) {
		edge := strings.TrimLeft(row, " ")
		if !strings.HasPrefix(edge, "╹▀▀▀") || end < 4 {
			continue
		}
		margin := strings.TrimSuffix(row, edge)
		bar := margin + "┃"
		if tail[end-2] != bar {
			return "", false
		}
		start := end - 3
		for start > 0 && strings.HasPrefix(tail[start-1], bar) {
			start--
		}
		if tail[start] != bar || start >= end-3 {
			return "", false
		}
		pad := 2
		if margin == " " {
			pad = 1
		}
		prefix := bar + strings.Repeat(" ", pad)
		var lines []string
		for _, line := range tail[start+1 : end-2] {
			part, ok := strings.CutPrefix(line, prefix)
			if !ok {
				return "", false
			}
			lines = append(lines, "  "+part)
		}
		first := lines[0][2:]
		if len(lines) == 1 {
			return first, true
		}
		l.width = ansi.StringWidth(edge) - 2*pad + 2
		l.positions = l.positions[start+1 : end-2]
		if l.continuation(first, lines, 0) == len(lines)-1 {
			return l.text, false
		}
		return "", false
	}
	return "", false
}

func (l *draftLayout) draftLine(reg *harness.Registry, hid string, tail, shown []string, below int, sent []string) (string, bool) {
	if hid == "opencode" {
		return l.openCodeDraft(tail)
	}
	if hid == "codex" {
		n := len(tail)
		if n >= 3 && strings.HasSuffix(tail[n-1], " · f2 to view") && strings.Contains(tail[n-1], "⚠") &&
			strings.Contains(tail[n-2], " · ") && l.positions[n-2]-l.positions[n-3] > 1 {
			tail, shown = tail[:n-1], shown[:n-1]
		}
		if l.codexLastPage(shown, below) {
			return l.text, false
		}
	}
	for i := len(shown) - 1; i >= 0; i-- {
		row := strings.TrimSpace(shown[i])
		sign, n := utf8.DecodeRuneInString(row)
		closing := ""
		if hid == "omp" && strings.HasPrefix(row, "╰─") {
			n = len("╰─")
			if i > 0 && strings.HasPrefix(shown[i-1], "╭") && strings.HasSuffix(shown[i-1], "╮") && strings.HasSuffix(row[n:], "─╯") {
				closing = "─╯"
			}
		} else if !strings.ContainsRune("›»❯>┃", sign) {
			continue
		}
		if len(row) == n {
			continue
		}
		raw, visible := tail[i], shown[i]
		empty := visible[:strings.IndexRune(visible, sign)+n] + closing
		tail[i], shown[i] = empty, empty
		box := reg.ReadMailBox(hid, tail, shown, below, sent...)
		tail[i], shown[i] = raw, visible
		line := strings.TrimRight(strings.TrimSuffix(row[n:], closing), " ")
		if gap, size := utf8.DecodeRuneInString(line); gap == ' ' || gap == '\xa0' {
			line = line[size:]
		}
		if box.Known && !box.Draft && !box.Cut && !box.Form {
			return line, true
		}
		if rows := l.continuation(line, shown, i); rows > 0 {
			end := i + 1 + rows
			rawBox := slices.Concat(tail[:i], []string{empty}, tail[end:])
			visibleBox := slices.Concat(shown[:i], []string{empty}, shown[end:])
			box = reg.ReadMailBox(hid, rawBox, visibleBox, below, sent...)
			if box.Known && !box.Draft && !box.Cut && !box.Form {
				l.wrapped = hid == "codex"
				return l.text, false
			}
		}
		if hid == "codex" && (sign == '›' || sign == '»') || hid == "claude-code" && sign == '❯' {
			return "", false
		}
	}
	return "", false
}

func (p mailProof) boxHolds(box promptBox) string {
	switch {
	case box.changed(p) && otherText(box.line+box.content, p.prompt):
		return mailHeldDraft
	case box.Form || box.Blocked && !p.unseen, !box.Known && !p.unseen && !p.shownIn():
		return mailHeldDialog
	}
	return ""
}

func (p mailProof) shownIn() bool {
	typed := firstNonEmpty(p.prompt, p.typed)
	want := []rune(boxText(typed))
	if len(want) == 0 {
		return false
	}
	_, rows := p.pty.Size()
	tail, _, _ := p.pty.tailShownBelow(rows)
	n := min(len(want), 24)
	last, whole := lastRowOf(tail, string(want[len(want)-n:])), true
	if last < 0 {
		last, whole = lastRowOf(tail, string(want[:n])), false
	}
	folded := len(want) > 200 || strings.Contains(typed, "\n")
	for i, row := range tail {
		if i > last && (foldedPaste().MatchString(row) || folded && foldedRows().MatchString(row)) {
			last, whole = i, true
		}
	}
	return last >= 0 && !slices.ContainsFunc(tail[last+1:], func(row string) bool {
		return questionRow().MatchString(row) && (whole || !strings.Contains(string(want), boxText(row)))
	})
}

func lastRowOf(rows []string, want string) int {
	short := utf8.RuneCountInString(want) < 6
	var text strings.Builder
	ends := make([]int, len(rows))
	for i, row := range rows {
		letters := boxText(row)
		if short && letters != want {
			letters = " "
		}
		text.WriteString(letters)
		ends[i] = text.Len()
	}
	at := strings.LastIndex(text.String(), want)
	if at < 0 {
		return -1
	}
	return slices.IndexFunc(ends, func(end int) bool { return end >= at+len(want) })
}

var (
	questionRow = lazyre.New(`(?i)[\[(]y(?:es)?\s*/\s*no?[\])]|(?:^|[^-\pL])(?:allow|approve|deny|reject|proceed|confirm)\b|[\pL\pN]\?\s*$`)
	foldedPaste = lazyre.New(`(?i)\[(?:pasted|image)\b[^\]\n]*\]`)
	foldedRows  = lazyre.New(`(?i)\b[0-9]+\s+(?:more\s+)?(?:lines?|chars|characters)\b`)
	bracketMark = lazyre.New(`(?i)\[[^\]\n]*\]|\b[0-9]+\s+(?:more\s+)?(?:lines?|chars|characters)\b`)
)

func boxText(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) {
			return r
		}
		return -1
	}, s)
}

func otherText(line, prompt string) bool {
	if strings.Contains(boxText(prompt), boxText(line)) {
		return false
	}
	bare := boxText(bracketMark().ReplaceAllString(line, ""))
	return !strings.Contains(boxText(bracketMark().ReplaceAllString(prompt, "")), bare)
}

func (d *Daemon) agentTyping(cs *connState, sess *Session, window string, use inputUse, allowBlocked bool) (mailProof, *verbError) {
	if use == inputSubmit {
		why, proof := d.agentInput(sess, window, use)
		if why == "" {
			proof.pty.ownText.Store(0)
			sess.talked.Store(window, d.mayActAsHuman(cs))
		}
		return proof, inputHeld(why)
	}
	pty, _ := d.resolvePTYForTarget(sess, window)
	if pty != nil {
		pty.deliveryHold.wait()
	}
	if use != inputAsk && d.mayActAsHuman(cs) {
		if pty != nil {
			pty.ownText.Store(0)
			sess.talked.Store(pty.windowID, true)
		}
		return mailProof{}, nil
	}
	if w, ok := findWindowStateByTarget(sess, window); ok && w.AgentHarness == "" && d.reportFromOwnPane(cs, sess, window) {
		return mailProof{}, nil
	}
	why, proof := d.agentInput(sess, window, use)
	if allowBlocked && (why == mailHeldPrompt || why == mailHeldScreen) {
		return mailProof{}, nil
	}
	if why == "" && use != inputKeys {
		proof.stamp = proof.pty.noteOwnText(proof.keyAt)
		sess.talked.Store(proof.pty.windowID, false)
	}
	return proof, inputHeld(why)
}

func (d *Daemon) typingLost(sess *Session, window string, p mailProof) *verbError {
	if p.pty == nil {
		return nil
	}
	return inputHeld(d.mailProofLost(sess, window, p))
}

func (d *Daemon) beforePaste(sess *Session, window string, use inputUse, p mailProof) string {
	if p.pty == nil {
		return ""
	}
	why, now := d.agentInput(sess, window, use)
	switch {
	case why != "":
		return why
	case p.pty != now.pty || p.harness != now.harness || p.protocol != now.protocol || p.front && !now.front:
		return mailHeldGone
	case now.keyAt != p.keyAt:
		return mailHeldTyping
	}
	return ""
}

func inputHeld(why string) *verbError {
	switch why {
	case "":
		return nil
	case mailHeldSmall:
		return newVerbError(ErrVerbAgentBlocked, "Input held because the pane is too small to show the prompt box. Make the pane larger and check the prompt box.")
	case mailHeldBox:
		return newVerbError(ErrVerbAgentBlocked, "Input held because tuios cannot see the prompt box. If the pane is too small, make it larger. Check for an open menu or dialog.")
	case mailHeldDraft:
		why = "the input box contains a draft"
	case mailHeldTyping:
		why = "the person pressed a key in the last three seconds"
	}
	return newVerbError(ErrVerbAgentBlocked, "Input held because "+why+". Check the pane before you try again.")
}

func (d *Daemon) mailProofLost(sess *Session, window string, p mailProof) string {
	sess.stateMu.RLock()
	target, ok := findWindowState(sess.state, window)
	claim := sess.agentClaims[window]
	sess.stateMu.RUnlock()
	if !ok || target.PTYID != p.pty.ID || p.pty.IsExited() {
		return mailHeldGone
	}
	if p.pty.humanKeyAt.Load() != p.keyAt {
		return mailHeldKey
	}
	if p.stamp != 0 && (!p.pty.ownsText() || p.pty.ownTextAt.Load() != p.stamp) {
		return mailHeldDraft
	}
	if p.harness == "" && !p.front {
		return ""
	}
	if p.harness != firstNonEmpty(target.AgentHarness, claim.harness) || target.AgentState == AgentStateNeedsInput {
		return mailHeldDialog
	}
	if p.guarded && p.protocol != d.paneProtocol(window) {
		return mailHeldGone
	}
	if p.guarded && p.protocol != "" {
		box := protocolBox(p.pty)
		if !fanReadyStates[target.AgentState.Name()] || box.Form {
			return mailHeldDialog
		}
		if box.Draft && p.prompt != "" {
			width, _ := p.pty.Size()
			text := agentproto.PromptText(p.prompt, width)
			if strings.Contains(text, "\t") {
				text = diffview.ExpandTabs("> "+text, nil)[2:]
			}
			if box.line != strings.TrimRight(text, " \t") && otherText(box.line, text) {
				return mailHeldDraft
			}
		}
		if _, front := d.agentInFront(sess, target); !front {
			return mailHeldGone
		}
		return ""
	}
	reg := d.agentMatcher.registry
	if _, blocked := screenBlocked(p.pty, p.harness, reg); blocked {
		return mailHeldDialog
	}
	echo := !reg.HasBoxRule(p.harness) && (claim.source == AgentSourceDetect || claim.source == AgentSourceScreen)
	if d.paneProtocol(window) == "" && reg.HasBoxRule(p.harness) {
		box := d.inspectPromptBox(sess, window, p, p.prompt != "")
		if why := p.boxHolds(box); why != "" {
			return why
		}
		echo = (box.Draft || !box.Known) && claim.source == AgentSourceDetect && target.AgentState == AgentStateWorking
	}
	if p.rest && !echo && !fanReadyStates[target.AgentState.Name()] {
		return mailHeldDialog
	}
	if p.front {
		if _, front := d.agentInFront(sess, target); !front {
			return mailHeldGone
		}
	}
	return ""
}

func (d *Daemon) agentInFront(sess *Session, w WindowState) (pid int, front bool) {
	info, running := d.foregroundResolver(sess)(w.PTYID)
	if !running {
		return 0, false
	}
	if v, ok := d.protocolPanes.Load(w.ID); ok {
		own := info.atShell()
		if child, manual := v.(shellProtocol); manual {
			own = child.pid == info.pid
		}
		return info.pid, own && len(info.argv) >= 2 && info.argv[1] == "agent-proto"
	}
	if plainShell(info) {
		return 0, false
	}
	det, known := d.agentMatcher.identifyDetail(info)
	if w.AgentHarness != "" {
		return det.proc.pid, known && det.harness == w.AgentHarness
	}
	return info.pid, !info.atShell()
}

func keyBeforeStart(keyAt int64, pid int) bool {
	at, ok := procinfo.StartedAt(pid)
	return ok && time.Unix(0, keyAt).Before(at.Add(agentStartSlack))
}

func (d *Daemon) readMailBox(sess *Session, window string, pty *PTY, hid string) harness.Box {
	return d.readPromptBox(sess, window, mailProof{pty: pty, harness: hid})
}

func (d *Daemon) readPromptBox(sess *Session, window string, p mailProof) harness.Box {
	return d.inspectPromptBox(sess, window, p, false).Box
}

func (d *Daemon) inspectPromptBox(sess *Session, window string, p mailProof, compare bool) promptBox {
	pty, hid := p.pty, p.harness
	if d.paneProtocol(window) != "" {
		return protocolBox(pty)
	}
	width, rows := pty.Size()
	var layout draftLayout
	if hid == "opencode" || compare {
		layout = draftLayout{text: strings.TrimRight(p.prompt, " \t\n"), width: width, positions: make([]int, rows)}
	}
	tail, shown, below := pty.tailShownAt(rows, layout.positions)
	if hid == "codex" && codexCancelling(tail) {
		return promptBox{Box: harness.Box{Form: true}}
	}
	if hid == "antigravity" {
		if visible, _ := harness.AntigravityRating(tail); visible {
			return promptBox{Box: harness.Box{Form: true}}
		}
	}
	reg := d.agentMatcher.registry
	sent := d.activity.prompts(sess.ID, window)
	box := promptBox{Box: reg.ReadMailBox(hid, tail, shown, below, sent...)}
	if hid == "opencode" && box.Draft && !box.Form {
		if top := layout.openCodeBoxStart(tail); top > 0 {
			tail, shown = tail[top:], shown[top:]
			layout.positions = layout.positions[top:]
			box.Box = reg.ReadMailBox(hid, tail, shown, below, sent...)
		}
	}
	if compare && box.Draft && !box.Cut {
		box.line, box.single = layout.draftLine(reg, hid, tail, shown, below, sent)
		box.wrapped = layout.wrapped
		if box.line == "" {
			box.content = layout.content(reg, hid, tail, shown, below, sent)
		}
	}
	if box.Known {
		pty.noteBoxSeen(hid)
		at := pty.humanDraftAt.Load()
		typed := at != 0 && at == pty.humanKeyAt.Load()
		stalled := pty.stalledHint.Load()
		if !box.Draft && (typed || p.prompt != "" || stalled != nil) {
			hint := visibleBoxHint(hid, shown)
			if hint != "" && hint == strings.TrimSpace(p.prompt) {
				box.literal = hint
			}
			if stalled != nil && *stalled != hint && !box.Cut {
				pty.stalledHint.CompareAndSwap(stalled, nil)
			}
			box.Draft = hint != "" && (typed || box.literal != "" || stalled != nil && *stalled == hint)
		}
	}
	return box
}

func visibleBoxHint(hid string, shown []string) string {
	for i := len(shown) - 1; i >= 0; i-- {
		row := strings.TrimSpace(shown[i])
		switch hid {
		case "claude-code":
			if rest, ok := strings.CutPrefix(row, "❯"); ok {
				return strings.TrimSpace(rest)
			}
		case "crush", "antigravity":
			if rest, ok := strings.CutPrefix(row, ">"); ok {
				return strings.TrimSpace(rest)
			}
		case "codex", "letta":
			if strings.HasPrefix(row, "›") || strings.HasPrefix(row, "»") {
				return strings.TrimSpace(strings.TrimLeft(row, "›»"))
			}
		case "omp":
			if len(shown)-i > 3 {
				return ""
			}
			if strings.Contains(row, " to change thinking effort") || strings.Contains(row, " to see ") && strings.Contains(row, " running agent") {
				return strings.TrimSpace(strings.Trim(row, "╰─╯❯▐▌▎"))
			}
		case "opencode":
			if len(shown)-i > 7 {
				return ""
			}
			if rest, ok := strings.CutPrefix(row, "┃"); ok && strings.HasPrefix(strings.TrimSpace(rest), "Ask anything…") {
				return strings.TrimSpace(rest)
			}
		default:
			return ""
		}
	}
	return ""
}

func protocolBox(pty *PTY) promptBox {
	tail, shown, _ := pty.tailShownBelow(1)
	if len(tail) != 1 {
		return promptBox{}
	}
	switch {
	case strings.HasPrefix(tail[0], "answer>"):
		return promptBox{Box: harness.Box{Form: true}}
	case tail[0] == "> type a prompt" && shown[0] == ">":
		return promptBox{Box: harness.Box{Known: true}}
	case strings.HasPrefix(shown[0], "> "):
		return promptBox{Box: harness.Box{Known: true, Draft: true}, line: shown[0][2:]}
	}
	return promptBox{}
}

func readBox(pty *PTY, hid string, reg *harness.Registry) harness.Box {
	tail, shown, below := pty.tailShownBelow(reg.ScreenLines(hid))
	box := reg.ReadBox(hid, tail, shown, below)
	if box.Known {
		pty.noteBoxSeen(hid)
	}
	return box
}

func (d *Daemon) mailHeldLocked(e *queueEntry) bool {
	if !e.mailWake || e.told {
		return false
	}
	if e.heldAt.IsZero() {
		e.heldAt = time.Now()
	}
	e.told = time.Since(e.heldAt) >= d.mailWake.gapFor()
	return e.told
}

func (d *Daemon) tellMailHeld(sess *Session, w *WindowState, why string) {
	if w.StartedBy == nil || w.AgentLink == nil {
		return
	}
	sum, _ := d.agents.unannounced(sess.ID, w.ID)
	if sum.unread == 0 {
		return
	}
	name := QuotedAgentName(windowNameOrID(*w), 40)
	messages := "1 unread message"
	if sum.unread != 1 {
		messages = strconv.Itoa(sum.unread) + " unread messages"
	}
	if advice := mailHeldAdvice(why); advice != "" {
		why += ". " + advice
	}
	d.mailParent(*w.StartedBy, "", sess, *w, "Your agent "+name+" did not get its mail",
		name+" has "+messages+". tuios did not send the mail to the agent: "+strings.TrimSuffix(why, ".")+".\n\n"+
			"Look at the pane with: tuios capture-pane -s "+sess.Name()+" -w "+w.ID, "", "")
}
