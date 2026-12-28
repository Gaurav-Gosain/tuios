package phone

import (
	"errors"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	promptEvery = 5 * time.Second
	askSettle   = 700 * time.Millisecond
	askDone     = 15 * time.Second
	askNote     = 6 * time.Second
	askSlow     = 200 * time.Millisecond
)

type asking struct {
	asks      map[string]*askView
	risk      string
	holds     map[string]hold
	dismissed map[string]int64
	wantAsk   *wanted
	away      *ui.Signal[bool]
	foot      *ui.Signal[float32]
	askLift   *ui.Signal[trayLift]
	// askCover is how much of the top of a pane the line of a question covers.
	askCover *ui.Signal[trayLift]
	writing  *ui.Signal[bool]
	replying *ui.Signal[bool]
	// saysWhy is the request for which the person opened the field for a
	// reason. The field is open again when the card is built again.
	saysWhy string
	rescued map[string]rescue
	first   *ui.Memo[string]
}

func newAsking() asking {
	return asking{asks: map[string]*askView{}, dismissed: map[string]int64{}, away: ui.NewSignal(false), foot: ui.NewSignal(float32(0)), askLift: ui.NewSignal(trayLift{}), askCover: ui.NewSignal(trayLift{}), writing: ui.NewSignal(false), replying: ui.NewSignal(false)}
}

type askView struct {
	sig     string
	turn    int
	busy    bool
	loaded  bool
	prompt  *dc.Prompt
	held    *dc.Approval
	err     string
	readErr string
	cool    bool
	flying  string
	done    string
	stuck   string
	mail    itemMail
	failed  func()
}

func (a *App) tidy() {
	a.noteHolds()
	a.rescueDrafts()
	a.dropAsks()
	a.openWanted()
}

// SetAway says that the app is out of sight. It then reads nothing by itself. It
// is safe on any goroutine.
func (a *App) SetAway(away bool) {
	a.later(func() {
		a.away.Set(away)
		if away {
			if a.draftsOff != nil {
				a.flushDrafts(draftRetry)
			}
			a.unarm(a.risk)
		}
		a.stayAwake()
	})
}

func askSig(r Row) string {
	if r.Item == nil {
		return ""
	}
	it := r.Item
	return strings.Join([]string{r.Machine, it.ID, it.Kind, it.RequestID, it.Summary, it.PlanSHA}, "\x00")
}

func (a *App) askOf(r Row) *askView {
	k, sig := r.Key(), askSig(r)
	v := a.asks[k]
	if v == nil || v.sig != sig {
		v = &askView{sig: sig}
		a.asks[k] = v
	}
	return v
}

func (v *askView) mark() string {
	id := ""
	if v.prompt != nil {
		id = v.prompt.PromptID
	}
	return v.sig + "\x00" + strconv.Itoa(v.turn) + "\x00" + id
}

func (a *App) dropAsks() {
	open := map[string]bool{}
	up := map[string]bool{}
	for _, m := range a.snap.Machines {
		up[m.Name] = m.Up() && m.State.Fresh()
		for i := range m.State.Items {
			open[seenKey(m.Name, m.State.Items[i].ID)] = true
		}
	}
	for k, v := range a.asks {
		machine, rest, _ := strings.Cut(v.sig, "\x00")
		id, _, _ := strings.Cut(rest, "\x00")
		if v.sig != "" && up[machine] && !open[seenKey(machine, id)] && v.flying == "" {
			delete(a.asks, k)
		}
	}
}

func (a *App) readAsk(r Row) {
	m := a.machineOf(r.Machine)
	if !waitsForAnswer(r.Item) || m == nil || !m.Up() {
		return
	}
	v := a.askOf(r)
	if v.busy || v.flying != "" || v.done != "" || v.loaded && heldItem(r.Item) {
		return
	}
	it := *r.Item
	if !asksInPane(&it) && (!heldItem(&it) || isAsk(&it)) {
		return
	}
	v.busy = true
	type request struct {
		prompt dc.Prompt
		held   dc.Approval
	}
	fetch(a, r.Machine, func() (q request, err error) {
		if heldItem(&it) {
			q.held, err = a.B.Approval(r.Machine, it.RequestID)
		} else {
			q.prompt, err = a.B.Prompt(r.Machine, it.Session, it.Window)
		}
		return q, err
	}, func(q request, err error) {
		v.busy = false
		if err != nil {
			if !v.loaded {
				v.readErr = "The app cannot read this request. " + answerWords(r.Machine, err)
			}
			return
		}
		v.loaded, v.readErr = true, ""
		if heldItem(&it) {
			v.held = &q.held
			return
		}
		if v.prompt == nil || v.prompt.PromptID != q.prompt.PromptID {
			if v.prompt != nil {
				v.turn++
			}
			v.stuck, v.err = "", ""
		}
		v.prompt = &q.prompt
	})
}

type btnKind int

const (
	btnPrimary btnKind = iota
	btnSecondary
	btnGhost
	btnRisky
)

func (k btnKind) look() look {
	switch k {
	case btnSecondary:
		return lookPlain
	case btnGhost:
		return lookQuiet
	case btnRisky:
		return lookDanger
	}
	return lookMain
}

type askButton struct {
	id, label string
	n         string
	kind      btnKind
	run       func()
}

func (a *App) askButtons(r Row, v *askView) []askButton {
	it := r.Item
	reply := func(id, label, words string, kind btnKind, d dc.ApprovalReply) askButton {
		return askButton{id: id, label: label, kind: kind, run: func() { a.decide(r, v, id, d, words, nil) }}
	}
	once, deny := dc.ApprovalReply{Decision: dc.DecideOnce}, dc.ApprovalReply{Decision: dc.DecideDeny}
	always := dc.ApprovalReply{Decision: dc.DecideAlways}
	offers := func(d string) bool {
		return len(it.Options) == 0 && d != dc.DecideAlways || slices.Contains(it.Options, d)
	}
	var out []askButton
	switch {
	case isAsk(it):
		for i, o := range it.Options {
			out = append(out, askButton{id: "ask-" + itoa(i), label: o, n: itoa(i + 1), kind: btnSecondary, run: func() {
				a.answer(r, v, "ask-"+itoa(i), "Answered "+r.Name(), nil, func() error { return a.B.AnswerAsk(r.Machine, *it, o) })
			}})
		}
	case isPlan(it):
		if v.held != nil {
			once.PlanSHA, always.PlanSHA = v.held.PlanSHA, v.held.PlanSHA
			out = append(out, reply("once", "Approve", "Approved the plan of "+r.Name(), btnPrimary, once))
			if offers(dc.DecideAlways) && !risky(it) {
				out = append(out, reply("always", "Approve, accept edits", "Approved the plan of "+r.Name(), btnSecondary, always))
			}
		}
		out = append(out, reply("deny", "Keep planning", r.Name()+" keeps planning", btnSecondary, deny))
	case isHeldEdit(it):
		if v.held != nil && v.held.Edit != nil && offers(dc.DecideOnce) {
			once.EditSHA = v.held.EditSHA
			out = append(out, reply("once", "Allow once", "Allowed once for "+r.Name(), btnPrimary, once))
		}
		out = append(out, reply("deny", "Reject", "Rejected the request from "+r.Name(), btnSecondary, deny))
	case appui.Answerable(it):
		if offers(dc.DecideOnce) {
			out = append(out, reply("once", "Allow once", "Allowed once for "+r.Name(), btnPrimary, once))
		}
		if offers(dc.DecideAlways) && len(it.AlwaysScope) > 0 && !risky(it) {
			out = append(out, reply("always", alwaysLabel(it.AlwaysScope), "Allowed matching commands for "+r.Name(), btnSecondary, always))
		}
		out = append(out, reply("deny", "Reject", "Rejected the request from "+r.Name(), btnSecondary, deny))
	case asksInPane(it) && v.prompt != nil && v.prompt.Found && v.stuck == "":
		out = a.promptButtons(r, v)
	}
	if risky(it) {
		for i := range out {
			if out[i].kind == btnPrimary {
				out[i].kind = btnRisky
			}
		}
	}
	return out
}

func (a *App) promptButtons(r Row, v *askView) []askButton {
	p := *v.prompt
	who := r.Name()
	var out []askButton
	add := func(action, value, label, words string, kind btnKind) {
		if !p.Offers(action) {
			return
		}
		id := action + value
		b := askButton{id: id, label: label, kind: kind, run: func() {
			a.press(r, v, id, dc.PromptAnswer{Action: action, Value: value, PromptID: p.PromptID}, words, nil)
		}}
		if action == answerChoose {
			b.n = value
		}
		out = append(out, b)
	}
	if r.Item.Kind == dc.AttentionQuestion && p.Offers(answerChoose) {
		for _, o := range p.Options {
			if p.Offers(answerText) && strings.HasPrefix(strings.ToLower(o.Label), "write-in") {
				continue
			}
			n := strconv.Itoa(o.N)
			add(answerChoose, n, o.Label, "Chose option "+n+" for "+who, btnSecondary)
		}
	} else {
		label, words := "Always allow", "Allowed matching commands for "+who
		if p.Harness == "antigravity" {
			label, words = "Allow in this chat", "Allowed matching commands in this chat for "+who
		}
		add(answerApprove, "", "Allow once", "Allowed once for "+who, btnPrimary)
		if !risky(r.Item) {
			add(answerAlways, "", label, words, btnSecondary)
		}
		add(answerDeny, "", "Reject", "Rejected the request from "+who, btnSecondary)
	}
	add(answerSkip, "", "Skip", "Skipped the question from "+who, btnGhost)
	return out
}

func (a *App) press(r Row, v *askView, id string, ans dc.PromptAnswer, words string, draft *ui.Signal[string]) bool {
	if r.Item != nil {
		ans.Risk = r.Item.Risk
	}
	sess, win := r.Session(), r.Window()
	return a.answer(r, v, id, words, draft, func() error {
		res, err := a.B.Answer(r.Machine, sess, win, ans)
		if err == nil && res.Stuck() {
			return errStuck
		}
		return err
	})
}

func (a *App) decide(r Row, v *askView, id string, d dc.ApprovalReply, words string, draft *ui.Signal[string]) bool {
	it := *r.Item
	return a.answer(r, v, id, words, draft, func() error { return a.B.Decide(r.Machine, it, d) })
}

func (a *App) answer(r Row, v *askView, id, words string, draft *ui.Signal[string], send func() error) bool {
	if v.flying != "" || v.done != "" || v.cool {
		return false
	}
	a.change(func() { v.flying, v.err, v.stuck, a.risk = id, "", "", "" })
	text := ""
	if draft != nil {
		text = draft.Peek()
	}
	release := func() {}
	if a.Hooks.KeepRunning != nil {
		release = a.Hooks.KeepRunning("Sending an answer")
	}
	go func() {
		err := send()
		release()
		a.later(func() {
			failed := v.failed
			v.flying, v.failed = "", nil
			if err == nil {
				v.done = words
				a.after(askDone, func() { a.change(func() { v.done = "" }) })
				a.say(words, nil)
				a.feel(FeelDone)
				if draft != nil && draft.Peek() == text {
					draft.Set("")
					a.keepDrafts()
				}
				return
			}
			if failed != nil {
				failed()
			}
			a.feel(FeelWrong)
			why := answerWords(r.Machine, err)
			if errors.Is(err, errStuck) {
				v.stuck = errStuck.Error()
			} else {
				v.err = why
			}
			v.cool = true
			a.after(askSettle, func() { v.cool = false })
			live, ok := a.liveRow(r)
			if !ok || askSig(live) != v.sig {
				a.say(why, nil)
			} else {
				a.readAsk(live)
			}
		})
		a.B.Refresh()
	}()
	return true
}

func menuLine(l string) bool {
	l = strings.TrimLeft(l, " \t│|❯›>▶→*")
	n := 0
	for n < len(l) && l[n] >= '0' && l[n] <= '9' {
		n++
	}
	return n > 0 && n < 3 && n < len(l) && (l[n] == '.' || l[n] == ')')
}

func promptText(p *dc.Prompt, question bool) string {
	lines := p.Detail
	if len(lines) == 0 {
		if question && len(p.Options) > 0 {
			return ""
		}
		lines = p.Lines
	}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if question && menuLine(l) {
			continue
		}
		out = append(out, strings.TrimRight(l, " "))
	}
	return strings.Trim(strings.Join(out, "\n"), "\n")
}

func askTitle(r Row, v *askView) string {
	it := r.Item
	switch {
	case it == nil:
		return questionTitle(r)
	case isPlan(it):
		return "Approve this plan?"
	case it.Kind == dc.AttentionApproval:
		title, _ := Decision(it)
		return title
	case it.Kind == dc.AttentionQuestion && v.prompt != nil && v.prompt.Found && strings.TrimSpace(v.prompt.Message) != "" && !keyHint(v.prompt.Message):
		return strings.TrimSpace(v.prompt.Message)
	}
	return questionTitle(r)
}

func keyHint(line string) bool {
	line = strings.ToLower(line)
	return strings.Contains(line, "to select") && strings.Contains(line, "to navigate") || strings.Contains(line, "esc to cancel")
}

func questionTitle(r Row) string {
	if t := itemText(r).Title; t != "" {
		return t
	}
	if r.Item.Kind == dc.AttentionMail {
		return "Mail from " + r.Name()
	}
	if s := strings.TrimSpace(r.Item.Summary); s != "" {
		return s
	}
	return r.Name() + " needs you"
}

func armsFirst(r Row, id string) bool {
	return risky(r.Item) && (strings.HasPrefix(id, "once") || strings.HasPrefix(id, answerApprove) || strings.HasPrefix(id, answerChoose))
}

func (a *App) needsPane(r Row, v *askView) bool {
	it := r.Item
	switch {
	case it == nil || r.Window() == "":
		return false
	case v.stuck != "":
		return true
	case asksInPane(it):
		return v.loaded && !v.prompt.Offers(answerText) && len(a.promptButtons(r, v)) == 0 || !v.loaded && v.readErr != ""
	case heldItem(it):
		return !isAsk(it) && it.Kind != dc.AttentionApproval && it.Kind != dc.AttentionPlan
	}
	return false
}

func (a *App) answerRight(r Row, v *askView) string {
	if a.needsPane(r, v) {
		return "write"
	}
	return "respond"
}

func (a *App) mayAnswer(r Row, v *askView) bool {
	return len(a.grantOf(r.Machine, a.answerRight(r, v)).Missing) == 0
}

func (a *App) connected(machine string) bool {
	m := a.machineOf(machine)
	return m != nil && m.Up()
}

func (a *App) textAnswer(r Row, v *askView) bool {
	return asksInPane(r.Item) && a.connected(r.Machine) && v.prompt != nil && v.prompt.Found && v.prompt.Offers(answerText) && v.done == "" && v.stuck == ""
}

func (a *App) agentRow(to Route) (Row, bool) {
	for _, r := range questions(a.inbox.Peek()) {
		if r.Machine == to.Machine && r.Session() == to.Session && r.Window() == to.Window && waitsForAnswer(r.Item) {
			return r, true
		}
	}
	return Row{}, false
}

const replyMark = "sheet-"

func replyDraft(r Row) string { return replyMark + r.Key() }

func boundDraft(r Row, v *askView) string {
	h := fnv.New64a()
	_, _ = h.Write([]byte(v.sig + "\x00"))
	if v.prompt != nil {
		_, _ = h.Write([]byte(v.prompt.PromptID))
	}
	return replyDraft(r) + "\x00" + strconv.FormatUint(h.Sum64(), 36)
}

func (a *App) leftWords(r Row, now string) []*ui.Signal[string] {
	base := replyDraft(r)
	var out []*ui.Signal[string]
	for _, k := range slices.Sorted(maps.Keys(a.drafts)) {
		if k != now && (k == base || strings.HasPrefix(k, base+"\x00")) && strings.TrimSpace(a.drafts[k].Peek()) != "" {
			out = append(out, a.drafts[k])
		}
	}
	return out
}

// rescue is a reason that went to the message box because its request closed.
type rescue struct{ words, was, now string }

// giveBack returns the words of a request that is open again, when nobody
// changed the message box since.
func (a *App) giveBack() {
	for k, moved := range a.rescued {
		p := strings.Split(strings.TrimPrefix(k, replyMark), "\x00")
		m := a.machineOf(p[0])
		if m == nil || !m.Up() || !m.State.Fresh() {
			continue
		}
		if _, open := a.liveRow(Row{Machine: p[0], Item: &dc.AttentionItem{ID: p[3]}}); !open {
			continue
		}
		delete(a.rescued, k)
		box := a.draft(talkDraft + Route{Machine: p[0], Session: p[1], Window: p[2]}.key())
		if d := a.draft(k); box.Peek() == moved.now && d.Peek() == "" {
			d.Set(moved.words)
			box.Set(moved.was)
			a.keepDrafts()
		}
	}
}

func (a *App) rescueDrafts() {
	a.giveBack()
	for k, d := range a.drafts {
		rest, ok := strings.CutPrefix(k, replyMark)
		if !ok || strings.TrimSpace(d.Peek()) == "" {
			continue
		}
		p := strings.Split(rest, "\x00")
		if len(p) < 4 || p[2] == "" {
			continue
		}
		m := a.machineOf(p[0])
		if v := a.asks[strings.Join(p[:4], "\x00")]; m == nil || !m.Up() || !m.State.Fresh() || v != nil && (v.flying != "" || v.done != "") {
			continue
		}
		if _, open := a.liveRow(Row{Machine: p[0], Item: &dc.AttentionItem{ID: p[3]}}); open {
			continue
		}
		to := a.draft(talkDraft + Route{Machine: p[0], Session: p[1], Window: p[2]}.key())
		moved := rescue{d.Peek(), to.Peek(), joinWords(d.Peek(), to.Peek())}
		if a.rescued == nil {
			a.rescued = map[string]rescue{}
		}
		a.rescued[k] = moved
		to.Set(moved.now)
		d.Set("")
		a.keepDrafts()
	}
}
