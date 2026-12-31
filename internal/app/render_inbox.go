package app

import (
	"image/color"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/x/ansi"
	"tuios.dev/cellstr"

	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/harness"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/kitpanel"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/sortx"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const inboxWidth = 72

var (
	defaultInboxKeysOnce sync.Once
	defaultInboxKeysVal  *config.KeybindRegistry
)

func defaultInboxKeys() *config.KeybindRegistry {
	defaultInboxKeysOnce.Do(func() {
		defaultInboxKeysVal = config.NewKeybindRegistry(config.DefaultConfig())
	})
	return defaultInboxKeysVal
}

func (m *OS) inboxKey(action string) string {
	reg := m.KeybindRegistry
	if reg == nil {
		reg = defaultInboxKeys()
	}
	for _, k := range reg.GetInboxKeys(action) {
		switch k = strings.TrimSpace(k); k {
		case "":
			continue
		case "enter":
			return overlay.EnterGlyph
		default:
			return k
		}
	}
	return ""
}

//go:noinline
func (m *OS) inboxKeyOr(action, fallback string) string {
	if k := m.inboxKey(action); k != "" {
		return k
	}
	return fallback
}

func (m *OS) pressFor(action, fallback string) string {
	reg := m.KeybindRegistry
	if reg == nil {
		reg = defaultInboxKeys()
	}
	if presses := config.PressesByAction(reg)[action]; len(presses) > 0 {
		return presses[0]
	}
	return fallback
}

//go:noinline
func (m *OS) keyHints(pairs ...string) []overlay.Hint {
	var hints []overlay.Hint
	for i := 0; i+1 < len(pairs); i += 2 {
		if key := m.inboxKey(pairs[i]); key != "" {
			h := overlay.Hint{Key: key, Label: pairs[i+1]}
			if pairs[i] == config.ActionInboxClose || pairs[i] == config.ActionInboxEscape {
				h.Priority = overlay.HintEssential
			}
			hints = append(hints, h)
		}
	}
	return hints
}

const inboxPeekMaxLines = 14

func (m *OS) renderInboxPeek(p *inboxPeek, now time.Time, room, height int) (string, overlay.Geometry, []overlayRowHit) {
	pal := m.overlayUI()
	bg := pal.Surface
	width := min(m.panelWidth(inboxWidth), max(room-4, 1))
	textW := max(width-2, 1)
	it := p.Item
	pk := p.Peek

	var body []string
	add := func(ink color.Color, s string) {
		for _, l := range wrapPlain(s, textW) {
			body = append(body, overlay.Text(bg, ink, "  "+l))
		}
	}

	since := it.Since
	if pk != nil && pk.Blocked && pk.StateAt > 0 {
		since = pk.StateAt
	}
	what := inboxKindWords(it)
	if pk != nil && !pk.Blocked {
		what = "is " + sidebarStateWords(pk.State) + " now, not waiting on a prompt"
	}
	add(pal.Fg, inboxWho(it)+" in "+m.inboxWhere(it)+" "+what+sepWord()+"waited "+units.Waited(since, now))
	header := len(body)
	if it.Host == "" && !directMenu(pk) && (pk == nil || len(pk.Actions) > 0) {
		if facts := m.agentFactsLine(it.Session, it.Window, it.Harness); facts != "" {
			add(pal.FgDim, facts)
		}
		for _, l := range programStatusLines(m.paneProgramStatus(it.Session, it.Window)) {
			add(pal.FgDim, l)
		}
		for _, l := range subagentDetailLines(m.paneSubagentList(it.Session, it.Window)) {
			add(pal.FgDim, l)
		}
	}
	noteStart := len(body)
	if p.Note != "" {
		add(pal.Warning, p.Note)
	}
	noteEnd := len(body)

	bar := "│ "
	if chromekit.UseASCII() {
		bar = "| "
	}
	hints := []overlay.Hint{}
	switch {
	case pk == nil && p.Loading:
		if overlay.ShowLoading(p.LoadingSince, now) {
			body = append(body, "")
			add(pal.FgDim, "Reading the prompt...")
		}
	case pk == nil:
	case !pk.Found:
		body = append(body, "")
		add(pal.FgDim, "Open the pane to answer")
	default:
		body = append(body, "")
		approval := it.Kind == session.AttentionApproval
		lines := pk.Lines
		detail := directMenu(pk) && len(pk.Detail) > 0
		if detail {
			lines = pk.Detail
		}
		if len(pk.Actions) == 0 && p.Err != "" {
			lines = nil
		}
		partial := pk.Partial && !slices.Contains(pk.Detail, partialPromptWords)
		complete := !pk.Partial && len(lines) > 0 && !p.Loading && !p.Composing
		if approval || detail {
			var wrapped []string
			for _, line := range lines {
				if !invisible.Printable(line) {
					complete = false
					line = peekBodyLine(line)
				}
				wrapped = append(wrapped, cellstr.Wrap(line, max(textW-2, 1), cellstr.WrapOptions{Hard: true})...)
			}
			lines = wrapped
		}
		if len(lines) > inboxPeekMaxLines {
			lines = lines[len(lines)-inboxPeekMaxLines:]
			partial = true
			complete = false
		}
		for _, l := range lines {
			if !approval {
				l = peekBodyLine(l)
			}
			body = append(body, overlay.Text(bg, pal.FgMute, "  "+bar)+
				overlay.Text(bg, pal.FgDim, overlay.Truncate(l, max(textW-2, 1))))
		}
		if partial && len(lines) > 0 {
			add(pal.Warning, partialPromptWords)
		}
		if pk.Offers(harness.ActionChoose) && len(pk.Options) > 0 {
			body = append(body, "")
			for _, o := range pk.Options {
				key := strconv.Itoa(o.N)
				body = append(body, overlay.BoldText(bg, pal.AccentBright, true, "  "+key)+
					overlay.Text(bg, pal.Fg, "  "+overlay.Truncate(printableTitle(o.Label), max(textW-len(key)-2, 1))))
			}
		}
		if len(pk.Actions) == 0 && p.Err == "" {
			body = append(body, "")
			add(pal.FgDim, "Open the pane to answer")
		}
		if approval && complete {
			boxed := kitpanel.Boxed(pal)
			chrome := kitpanel.Chrome(true, false, false, true, boxed)
			if m.InboxPeekAskOpen() && len(body)-header+chrome > height {
				body = slices.Delete(body, noteStart, noteEnd)
			}
			if len(body)+chrome > height {
				body = body[header:]
			}
			if len(body)+kitpanel.BodyY(true, false, false, boxed) <= height {
				m.noteInboxShown(&it, "peek", pk, now)
			}
		}
		if !approval || m.inboxOnScreen(&it) {
			hints = m.inboxPeekHints(pk)
		} else if pk.Offers(harness.ActionDeny) {
			hints = m.keyHints(config.ActionPeekDeny, "reject")
		}
	}

	if p.Composing {
		body = append(body, "")
		add(pal.FgDim, "Answer:")
		for _, l := range p.Answer.Render(max(textW-2, 8), composerStyles(*pal), bg) {
			body = append(body, overlay.PlainText(bg, "  ")+l)
		}
		hints = []overlay.Hint{{Key: overlay.EnterKey(), Label: "send"}, {Key: "esc", Label: "cancel"}}
	}
	switch {
	case p.Sending:
		body = append(body, "")
		add(pal.FgDim, "Answering, and waiting for the pane to move on...")
	case p.Loading && pk != nil && overlay.ShowLoading(p.LoadingSince, now):
		body = append(body, "")
		add(pal.FgDim, "Reading the prompt again...")
	}
	if p.Err != "" {
		body = append(body, "")
		add(pal.Warn, p.Err)
	}
	if ask := m.Inbox.approvals.answer.peekAsk; ask != nil && it.Kind == session.AttentionApproval {
		hints = []overlay.Hint{{Key: overlay.EnterKey(), Label: ask.label()}, {Key: "esc", Label: "cancel"}}
	} else if !p.Composing {
		hints = append(hints, m.keyHints(
			config.ActionPeekGo, "go to pane",
			config.ActionPeekReadAgain, "read again",
			config.ActionPeekBack, "back")...)
	}

	title := "Prompt"
	if pk != nil && pk.Kind != "" {
		title = inboxGroupTitle(inboxKindForPrompt(pk.Kind))
		title = strings.TrimSuffix(title, "s")
	}
	panel := kitpanel.Panel{Title: title + ": " + inboxWho(it), Width: width, Body: len(body), Hints: hints, Boxed: kitpanel.Boxed(pal)}
	p.footerHints = nil
	if _, rows := panel.Size(); rows > height && it.Kind == session.AttentionApproval && m.inboxOnScreen(&it) {
		p.footerHints, panel.Hints = panel.Hints, nil
	}
	content, geo := kitpanel.Render(panel, pal, !m.Settings.NerdFontsOff(), body)
	return content, geo, nil
}

func peekBodyLine(l string) string {
	ascii := chromekit.UseASCII()
	var b strings.Builder
	b.Grow(len(l))
	for _, r := range l {
		switch {
		case printableRune(r, ascii):
			b.WriteRune(r)
		case strings.ContainsRune(harness.OptionCursors, r):
			if ascii {
				b.WriteByte('>')
			} else {
				b.WriteRune(r)
			}
		default:
			if w := ansi.StringWidth(string(r)); w > 0 {
				b.WriteString(strings.Repeat(" ", w))
			}
		}
	}
	return b.String()
}

func inboxKindForPrompt(kind string) string {
	if kind == harness.PromptKindQuestion || kind == harness.PromptKindAuth {
		return session.AttentionQuestion
	}
	return session.AttentionApproval
}

func sepWord() string {
	if chromekit.UseASCII() {
		return ", "
	}
	return " · "
}

func optionKeys(options []harness.Option) string {
	options = sortx.DeleteFunc(slices.Clone(options), func(o harness.Option) bool { return o.N < 1 || o.N > 9 })
	if len(options) == 0 {
		return ""
	}
	key := strconv.Itoa(options[0].N)
	if options[len(options)-1].N-options[0].N+1 != len(options) {
		for _, option := range options[1:] {
			key += "," + strconv.Itoa(option.N)
		}
	} else if last := options[len(options)-1].N; last != options[0].N {
		key += "-" + strconv.Itoa(last)
	}
	return key
}

func (m *OS) inboxPeekHints(pk *session.PromptPeek) []overlay.Hint {
	var hints []overlay.Hint
	if key := optionKeys(pk.Options); pk.Offers(harness.ActionChoose) && key != "" {
		hints = append(hints, overlay.Hint{Key: key, Label: "choose"})
	} else {
		once, always := "approve", "always"
		if directMenu(pk) {
			once, always = "allow once", "allow in this chat"
		}
		if pk.Offers(harness.ActionApprove) {
			hints = append(hints, m.keyHints(config.ActionPeekApprove, once)...)
		}
		if pk.Offers(harness.ActionApproveAlways) {
			hints = append(hints, m.keyHints(config.ActionPeekApproveAlways, always)...)
		}
		if pk.Offers(harness.ActionDeny) {
			hints = append(hints, m.keyHints(config.ActionPeekDeny, "reject")...)
		}
	}
	if pk.Offers(harness.ActionSkip) {
		hints = append(hints, m.keyHints(config.ActionPeekDeny, "skip")...)
	}
	if pk.Offers(harness.ActionText) {
		label := "type"
		if directMenu(pk) && pk.Kind == harness.PromptKindApproval {
			label = "reject with reason"
		}
		hints = append(hints, m.keyHints(config.ActionPeekType, label)...)
	}
	return hints
}

var inboxAnswerOrder = []struct{ key, decision, label string }{
	{"1", session.ApprovalOnce, "allow"},
	{"2", session.ApprovalAlways, "always"},
	{"3", session.ApprovalDeny, "reject"},
}

func inboxAnswerKeys(it session.AttentionItem) string {
	if it.RequestID == "" || it.Access != nil {
		return ""
	}
	if it.Kind == session.AttentionAsk {
		return inboxAskKeys(it)
	}
	var keys []string
	for _, a := range inboxAnswerOrder {
		if inboxOffers(&it, a.decision) {
			keys = append(keys, a.key)
		}
	}
	return strings.Join(keys, "/")
}

func inboxApprovalDetail(it session.AttentionItem, width int) []string {
	width = max(width-2, 8)
	if !inboxPrintable(&it) {
		return wrapPlain("  This prompt has characters this terminal cannot show, so it is not answered here. Enter answers it in the pane.", width)
	}
	var lines []string
	for _, l := range wrapPlain(it.Summary, width) {
		lines = append(lines, "  "+l)
	}
	if inboxIsEdit(it) {
		words := inboxEditWords
		if keys := inboxAnswerKeys(it); keys != "" {
			words += " " + keys + " rejects it."
		}
		for _, l := range wrapPlain(words, width) {
			lines = append(lines, "  "+l)
		}
		return lines
	}
	if slices.Contains(it.Options, session.ApprovalAlways) && len(it.AlwaysScope) > 0 {
		for _, l := range wrapPlain("2 (always) also allows from now on:", width) {
			lines = append(lines, "  "+l)
		}
		for _, rule := range it.AlwaysScope {
			for _, l := range wrapPlain(rule, width-2) {
				lines = append(lines, "    "+l)
			}
		}
	}
	return lines
}

func inboxPrintable(it *session.AttentionItem) bool {
	lines := append([]string{it.Summary}, it.AlwaysScope...)
	if it.Kind == session.AttentionAsk {
		lines = append(lines, it.Options...)
	}
	for _, line := range lines {
		if !invisible.Printable(line) || strings.TrimSpace(line) != line || (it.Kind != session.AttentionApproval && printableTitle(line) != line) {
			return false
		}
	}
	return true
}

func inboxAskKeys(it session.AttentionItem) string {
	switch n := min(len(it.Options), 9); n {
	case 0:
		return ""
	case 1:
		return "1"
	default:
		return "1-" + strconv.Itoa(n)
	}
}

func inboxAskDetail(it session.AttentionItem, width int, ready bool) []string {
	width = max(width-2, 8)
	if !inboxPrintable(&it) {
		return wrapPlain("  This question has characters this terminal cannot show, so it is not answered here.", width)
	}
	var lines []string
	for _, l := range wrapPlain(it.Summary, width) {
		lines = append(lines, "  "+l)
	}
	if it.Access != nil {
		if it.Access.Reason != "" {
			for _, l := range wrapPlain("The agent says: “"+printableTitle(it.Access.Reason)+"”", width) {
				lines = append(lines, "  "+l)
			}
		}
		return lines
	}
	for i, o := range it.Options {
		if i >= 9 {
			break
		}
		key := " "
		if ready {
			key = strconv.Itoa(i + 1)
		}
		for _, l := range wrapPlain(key+"  "+printableTitle(o), width-2) {
			lines = append(lines, "    "+l)
		}
	}
	return lines
}
