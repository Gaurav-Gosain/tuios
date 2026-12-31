package phone

import (
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/internal/feedback"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/livecard"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

var grantWords = map[string]string{
	"list":        "see terminals and agents",
	"mail":        "send messages to agents",
	"open":        "start programs",
	"write":       "type in terminals or change them",
	"respond":     "answer agents",
	"files":       "copy files",
	"preview":     "open pages",
	"transcripts": "read conversations",
}

const (
	reconnecting = "Reconnecting"
	howToAllow   = "How to allow"
	rightsWait   = 2 * time.Minute
	rightsPoll   = 4 * time.Second
)

func deniedTitle(machine string, missing []string) string {
	var may []string
	for _, m := range missing {
		if m == "list" {
			may = append(may, "see terminals")
		} else if w := grantWords[m]; w != "" {
			may = append(may, w)
		}
	}
	if len(may) == 0 {
		return machine + " does not let this device do this."
	}
	return machine + " does not let this device " + strings.Join(may, " or ") + "."
}

func quotedGrants(missing []string) string {
	return "\"" + strings.Join(missing, "\" and \"") + "\""
}

func grantLine(machine string, g appui.Grant) string {
	where := "the allow list of this device"
	if g.Table != "" {
		where = "allow in " + g.Table
	}
	return "Add " + quotedGrants(g.Missing) + " to " + where + " in the config of tuios on " + machine + ". Then run tuios config apply there."
}

// Refused says in plain words why machine did not do what the app asked for.
// grant is the access that the call needs, for an answer that names none.
func Refused(machine, grant string, err error) string { return refusedWords(machine, grant, err) }

func forbiddenWords(machine, grant string, err error) string {
	g := appui.MissingGrant(err)
	if len(g.Missing) == 0 {
		g.Missing = []string{grant}
	}
	return deniedTitle(machine, g.Missing) + " " + grantLine(machine, g)
}

// Alert is what a notification says about a request, in the words of the
// screens, and the answers it takes.
type Alert struct {
	Title, Body string
	Actions     []AlertAction
	// Denied says that the machine does not let this device answer.
	Denied string
	// News says that nothing waits for the person.
	News bool
}

// AlertAction is a button of an Alert.
type AlertAction struct {
	ID, Label string
	// Hint is set when the button takes text. It says what to write.
	Hint string
	// Refuses marks an answer that refuses the request.
	Refuses bool
	// Unlocked marks an answer that a locked screen takes without an unlock.
	Unlocked bool
}

const (
	alertAllow  = "allow"
	alertDeny   = "deny"
	alertReason = "reason"
	alertText   = "text"
	alertAsk    = "ask-"
	alertChoose = "choose-"

	alertButtons = 3
)

// Alerts reports whether an Inbox item gets a notification: it waits for the
// person to answer an agent.
func Alerts(it *dc.AttentionItem) bool {
	return it != nil && appui.NeedsItem(it) &&
		slices.Contains([]string{dc.AttentionApproval, dc.AttentionPlan, dc.AttentionAsk, dc.AttentionQuestion}, it.Kind)
}

// AlertReads reports whether AlertFor needs the prompt of the item's pane.
func AlertReads(it *dc.AttentionItem) bool { return asksInPane(it) }

// AlertFor is the notification about r. p is the prompt of its pane, nil when
// the app did not read it. cut says that the request came shortened, so that
// the notification cannot offer to allow it. A risky, long or shortened
// request is refused from the notification and allowed only in the app.
func AlertFor(r Row, p *dc.Prompt, cut bool) Alert {
	it := r.Item
	title, cmd := Decision(it)
	al := Alert{Title: r.Name() + " asks", Body: strings.TrimSpace(it.Summary)}
	add := func(id, label, hint string, refuses bool) {
		al.Actions = append(al.Actions, AlertAction{ID: id, Label: label, Hint: hint, Refuses: refuses})
	}
	say := func(line string) { al.Body = strings.TrimSpace(al.Body + "\n" + line) }
	refuse := func() {
		add(alertDeny, "Reject", "", true)
		add(alertReason, "Reject with reason", "Reject and say why", true)
	}
	if al.news(r) {
		return al
	}
	look := cut || reviewFirst(it)
	switch {
	case appui.AnsweredThere(it):
		say("Answer this on " + r.Machine + ".")
	case isPlan(it):
		al.Title = r.Name() + ": approve this plan?"
		say("Open tuios to approve it.")
		add(alertDeny, "Keep planning", "", true)
		add(alertReason, "Keep planning with reason", "Keep planning and say why", true)
	case isAsk(it):
		if len(it.Options) > alertButtons {
			say("Open tuios to see the " + itoa(len(it.Options)) + " answers.")
			break
		}
		for i, o := range it.Options {
			add(alertAsk+itoa(i), o, "", false)
		}
	case heldItem(it) && it.Kind == dc.AttentionApproval:
		al.Title, al.Body = r.Name()+": "+title, cmd
		switch {
		case len(ruleNames(it)) > 0:
			say("This matches a risk rule: " + strings.Join(ruleNames(it), ", ") + ". Open tuios to allow it.")
		case isHeldEdit(it):
			say("Open tuios to see the change and allow it.")
		case look:
			say("Open tuios to see all of it and allow it.")
		case len(it.Options) == 0 || slices.Contains(it.Options, dc.DecideOnce):
			add(alertAllow, "Allow once", "", false)
		}
		refuse()
	case asksInPane(it):
		al.paneAlert(r, p, look, title, cmd, say, add)
	default:
		say(openPaneToAnswer + ".")
	}
	return al
}

// HeldTo is al on a machine that gives this device rights. It has no buttons
// when the device may not answer there, and says so.
func (al Alert) HeldTo(machine string, rights Rights) Alert {
	if missing := rights.Missing("respond"); len(al.Actions) > 0 && len(missing) > 0 {
		al.Actions, al.Denied = nil, deniedTitle(machine, missing)
		al.Body = strings.TrimSpace(al.Body + "\n" + al.Denied)
	}
	return al
}

func (al *Alert) paneAlert(r Row, p *dc.Prompt, look bool, title, cmd string, say func(string), add func(id, label, hint string, refuses bool)) {
	it := r.Item
	question := it.Kind == dc.AttentionQuestion
	if !question {
		al.Title, al.Body = r.Name()+": "+title, cmd
	}
	if p == nil {
		return
	}
	if !p.Found || p.PromptID == "" {
		say(openPaneToAnswer + ".")
		return
	}
	if !question {
		switch {
		case len(ruleNames(it)) > 0:
			say("This matches a risk rule: " + strings.Join(ruleNames(it), ", ") + ". Open tuios to allow it.")
		case look:
			say("Open tuios to see all of it and allow it.")
		case p.Offers(answerApprove):
			add(alertAllow, "Allow once", "", false)
		}
		if p.Offers(answerDeny) {
			add(alertDeny, "Reject", "", true)
		}
		if len(al.Actions) == 0 && !look {
			say(openPaneToAnswer + ".")
		}
		return
	}
	if m := strings.TrimSpace(p.Message); m != "" {
		al.Body = m
	}
	text := p.Offers(answerText)
	var opts []dc.PromptOption
	if p.Offers(answerChoose) {
		for _, o := range p.Options {
			if !text || !strings.HasPrefix(strings.ToLower(o.Label), "write-in") {
				opts = append(opts, o)
			}
		}
	}
	room := alertButtons
	if text {
		room--
	}
	switch {
	case len(ruleNames(it)) > 0:
		say("This matches a risk rule: " + strings.Join(ruleNames(it), ", ") + ". Open tuios to answer.")
		return
	case risky(it):
		say("Open tuios to see all of it and answer.")
		return
	case len(opts) > room:
		say("Open tuios to see the " + itoa(len(opts)) + " answers.")
	default:
		for _, o := range opts {
			add(alertChoose+strconv.Itoa(o.N), o.Label, "", false)
		}
	}
	if text {
		add(alertText, "Answer", "Answer "+r.Name(), false)
	}
	if len(opts) == 0 && !text {
		say(openPaneToAnswer + ".")
	}
}

// AnswerAlert sends the answer of the button id of AlertFor(r, p, cut). It
// sends nothing that the notification did not offer.
func AnswerAlert(b Backend, r Row, p *dc.Prompt, cut bool, id, text string) error {
	al := AlertFor(r, p, cut)
	i := slices.IndexFunc(al.Actions, func(x AlertAction) bool { return x.ID == id })
	text = strings.TrimSpace(text)
	if i < 0 || al.Actions[i].Hint != "" && text == "" {
		return ErrOpenPane
	}
	it := *r.Item
	switch {
	case heldItem(&it) && isAsk(&it):
		return b.AnswerAsk(r.Machine, it, al.Actions[i].Label)
	case heldItem(&it):
		d := dc.ApprovalReply{Decision: dc.DecideDeny, Instance: r.Daemon}
		switch id {
		case alertAllow:
			d.Decision = dc.DecideOnce
		case alertReason:
			d.Message = text
		}
		return b.Decide(r.Machine, it, d)
	}
	ans := dc.PromptAnswer{PromptID: p.PromptID, Risk: it.Risk, Instance: r.Daemon}
	switch {
	case id == alertAllow:
		ans.Action = answerApprove
	case id == alertDeny:
		ans.Action = answerDeny
	case id == alertText:
		ans.Action, ans.Value = answerText, text
	default:
		ans.Action, ans.Value = answerChoose, strings.TrimPrefix(id, alertChoose)
	}
	res, err := b.Answer(r.Machine, r.Session(), r.Window(), ans)
	if err == nil && res.Stuck() {
		return ErrOpenPane
	}
	return err
}

const viewMark = "\x01"

func seenKey(machine, id string) string { return machine + "\x00" + id }

type routeKind int

const (
	routePane routeKind = iota
	routeSession
	routeThread
	routePair
	routeAdd
	routeMachine
	routeCheckpoints
	routeCheckpoint
	routeTalk
	routeReview
	routeWorkers
	routePreview
	routePreviewPage
)

// Route is a screen on the stack over a tab.
type Route struct {
	Kind                     routeKind
	Machine, Session, Window string
	Title, Harness           string
	// N and Label name a checkpoint, for routeCheckpoint, and the port and
	// the name of a web server, for routePreviewPage. N is 0 for
	// routeReview, the changes as they are now.
	N     int
	Label string
}

func (r Route) key() string { return r.Machine + "\x00" + r.Session + "\x00" + r.Window }

// Appearance is the person's choice of light or dark.
type Appearance int

// KeyBarMode says when the key bar shows.
type KeyBarMode int

// Settings are what the Settings screen changes.
type Settings struct {
	ReadAnswers   bool     `json:",omitempty"`
	VoicePack     bool     `json:",omitempty"`
	VoiceDesign   int      `json:",omitempty"`
	VoiceLanguage int      `json:",omitempty"`
	SpokenLines   bool     `json:",omitempty"`
	SendVoice     bool     `json:",omitempty"`
	OnlyTerminals bool     `json:",omitempty"`
	PhonePreview  bool     `json:",omitempty"`
	Commands      []string `json:",omitempty"`
	ChooseMode    bool     `json:"-"`
	// HomeView is the view of Home, one of homeViews. Empty is the first.
	HomeView string `json:"home_view,omitempty"`
	// HomeAsked is set once the person saw the views of Home.
	HomeAsked bool `json:",omitempty"`

	Appearance Appearance
	// Grey picks the set of colours without a hue.
	Grey   bool `json:"grey,omitempty"`
	KeyBar KeyBarMode
	// FitPanes gives each pane on the screen the size of its room there,
	// while the person uses this device.
	FitPanes      bool
	TerminalScale float32 `json:",omitempty"`
	// Notifications is the switch for an agent that needs an answer.
	Notifications bool
	// NotifyFinished is the switch for a finished turn that the person asked
	// for, and NotifyProblems the one for an agent that stopped.
	NotifyFinished bool `json:",omitempty"`
	NotifyProblems bool `json:",omitempty"`
	// Muted are the agents without notifications on this device: their names by
	// machine and pane. Read it with Mutes.
	Muted map[string]string `json:",omitempty"`
	// NotifyAsked is set once the app asked the system to let it show
	// notifications. It asks only once.
	NotifyAsked bool
	// NotifyLater is set once the person said Not now to notifications. The app
	// does not offer them again.
	NotifyLater bool `json:",omitempty"`
	// PushClosed registers the phone for pushes with each computer, through
	// a UnifiedPush app, so that notifications come also while the app is
	// closed.
	PushClosed bool

	DisabledShortcuts map[string]bool
	// KeyOrder is the order of the keys of the key bar, as BarKey.Entry
	// names them. Nil is the order of the app.
	KeyOrder []string `json:",omitempty"`
	// NoLiveCard turns off the card about the agents that work while the app
	// is not on the screen.
	NoLiveCard bool `json:",omitempty"`
	// LiveCardLook is how that card looks. Empty lets the app choose.
	LiveCardLook livecard.Look `json:"live_card_look,omitempty"`
	// NoHaptics turns off what the hand feels.
	NoHaptics bool `json:",omitempty"`
	// NoAwake lets the screen turn off also while an agent in front works.
	NoAwake bool `json:",omitempty"`
	// Lock is what a locked screen shows of a request and lets a person do.
	Lock LockRule `json:",omitzero"`
}

const (
	answerApprove = "approve"
	answerAlways  = "approve_always"
	answerDeny    = "deny"
	answerSkip    = "skip"
	answerChoose  = "choose"
	answerText    = "text"
)

const (
	openPaneToAnswer = "Open the terminal to answer"
	pressAgain       = "Press again to allow"
)

func heldItem(it *dc.AttentionItem) bool { return it != nil && it.RequestID != "" }

func asksInPane(it *dc.AttentionItem) bool {
	return it != nil && it.RequestID == "" && it.Window != "" && it.Host == "" && it.SnoozedUntil == 0 &&
		(it.Kind == dc.AttentionApproval || it.Kind == dc.AttentionQuestion)
}

func isHeldEdit(it *dc.AttentionItem) bool { return heldItem(it) && it.HeldEdit }

func isPlan(it *dc.AttentionItem) bool { return heldItem(it) && it.Kind == dc.AttentionPlan }

func isAsk(it *dc.AttentionItem) bool {
	return heldItem(it) && it.Kind == dc.AttentionAsk && !appui.AnsweredThere(it)
}

func waitsForAnswer(it *dc.AttentionItem) bool {
	return it != nil && it.SnoozedUntil == 0 && !appui.AnsweredThere(it) && (heldItem(it) || asksInPane(it))
}

var errStuck = errors.New("The prompt is still on the screen.")

// ErrOpenPane says that a prompt takes no such answer from the app.
var ErrOpenPane = errors.New("Open the terminal to answer.")

// CanRetry reports whether an answer that gave err certainly did not reach its
// machine, so that the same answer may go again.
func CanRetry(err error) bool {
	if err == nil || dc.VerbReplyLost(err) || errors.Is(err, dc.ErrAnswerChanged) || errors.Is(err, dc.ErrMessageLate) || errors.Is(err, dc.ErrOtherDaemon) || errors.Is(err, dc.ErrNotPerson) || errors.Is(err, ErrOpenPane) || errors.Is(err, errStuck) {
		return false
	}
	if _, ok := errors.AsType[*dc.AnsweredError](err); ok {
		return false
	}
	return dc.VerbNotSent(err) || dc.VerbErrCode(err) == ""
}

// TooLate reports whether an answer did not go because the request closed or
// changed before it came.
func TooLate(err error) bool {
	if _, ok := errors.AsType[*dc.AnsweredError](err); ok {
		return true
	}
	ve, _ := errors.AsType[*dc.VerbCallError](err)
	code := dc.VerbErrCode(err)
	return code == "prompt_changed" || errors.Is(err, dc.ErrMessageLate) || errors.Is(err, dc.ErrAnswerChanged) || errors.Is(err, dc.ErrOtherDaemon) ||
		code == "invalid_params" && ve != nil && ve.Hint != nil && ve.Hint.Param == "request_id"
}

// AnswerWords says in plain words why an answer did not go.
func AnswerWords(machine string, err error) string { return answerWords(machine, err) }

func answerWords(machine string, err error) string {
	if done, ok := errors.AsType[*dc.AnsweredError](err); ok {
		return "Another device answered first: " + answeredWord(done.Answer) + "."
	}
	ve, _ := errors.AsType[*dc.VerbCallError](err)
	switch {
	case errors.Is(err, errStuck):
		return errStuck.Error()
	case dc.VerbErrCode(err) == "prompt_changed", errors.Is(err, dc.ErrAnswerChanged):
		return "The question changed. Read it again. Nothing was sent."
	case errors.Is(err, dc.ErrOtherDaemon):
		return "tuios on " + machine + " started again. Nothing was sent."
	case dc.VerbNotSent(err) && ve == nil:
		return "The app did not send your answer. Check the connection and try again."
	case dc.VerbReplyLost(err):
		return machine + " did not confirm the answer. Look at the terminal before you answer again."
	case dc.VerbErrCode(err) == "risk_unacknowledged":
		return "The request matches one more risk rule now. Read it again. Nothing was sent."
	case dc.VerbErrCode(err) == "invalid_params" && ve.Hint != nil && ve.Hint.Param == "request_id":
		return "The agent does not wait for this answer now. Look at the terminal."
	}
	return refusedWords(machine, "respond", err)
}

func answeredWord(d string) string {
	switch d {
	case dc.DecideOnce:
		return "allowed once"
	case dc.DecideAlways:
		return "always allowed"
	case dc.DecideDeny:
		return "rejected"
	}
	return d
}

type replyComment struct{ Quote, Text string }

func commentMessage(comments []replyComment, text string) string {
	if len(comments) == 0 {
		return text
	}
	var b strings.Builder
	for _, n := range comments {
		quote := strings.ReplaceAll(strings.ReplaceAll(n.Quote, "\r\n", "\n"), "\r", "\n")
		b.WriteString("> ")
		b.WriteString(strings.ReplaceAll(quote, "\n", "\n> "))
		b.WriteString("\n\n")
		if n.Text != "" {
			b.WriteString(n.Text)
			b.WriteString("\n\n")
		}
	}
	b.WriteString(text)
	return strings.TrimSpace(b.String())
}

func meta(session, machine string) string {
	switch {
	case session == "":
		return machine
	case machine == "":
		return session
	}
	return session + " · " + machine
}

const (
	cardLines = 6
	cardBytes = 140
)

func reviewFirst(it *dc.AttentionItem) bool {
	if it == nil {
		return false
	}
	_, cmd := Decision(it)
	cut := strings.HasSuffix(cmd, "\u2026")
	return risky(it) || cut || len(it.Summary) > cardBytes || strings.Count(cmd, "\n") > 1
}

func risky(it *dc.AttentionItem) bool { return it != nil && len(it.Risk) > 0 }

func onWord(session, machine string) string {
	switch {
	case session == "":
		return machine
	case machine == "":
		return session
	}
	return session + " on " + machine
}

type snoozeChoice struct {
	label, words string
	params       func(now time.Time) map[string]any
}

var snoozeChoices = []snoozeChoice{
	{"15 minutes", "for 15 minutes", func(time.Time) map[string]any {
		return map[string]any{"for_ms": (15 * time.Minute).Milliseconds()}
	}},
	{"1 hour", "for an hour", func(time.Time) map[string]any {
		return map[string]any{"for_ms": time.Hour.Milliseconds()}
	}},
	{"Tomorrow 9:00", "until 9:00 tomorrow", func(now time.Time) map[string]any {
		y, mo, d := now.Date()
		return map[string]any{"until": time.Date(y, mo, d+1, 9, 0, 0, 0, now.Location()).UnixMilli()}
	}},
	{"Until it changes", "until it changes", func(time.Time) map[string]any {
		return map[string]any{"until_change": true}
	}},
}

type undoOffer struct {
	text string
	at   time.Time
	run  func() error
}

func canDismiss(it *dc.AttentionItem) bool {
	return it != nil && (!heldItem(it) || isAsk(it)) && it.Kind != dc.AttentionOutbox
}

func stateKey(machine, session, window string) string {
	return machine + "\x00" + session + "\x00" + window
}

func snoozedWords(now time.Time, until int64) string {
	if until < 0 {
		return "Snoozed until it changes"
	}
	t := time.Unix(0, until).In(now.Location())
	y, m, d := now.Date()
	ty, tm, td := t.Date()
	if y == ty && m == tm && d == td {
		return "Snoozed until " + t.Format("15:04")
	}
	return "Snoozed until " + t.Format("Mon 15:04")
}

type sendState string

const (
	sendDraft   sendState = "draft"
	sendWaits   sendState = "waits"
	sendGoing   sendState = "going"
	sendUnsure  sendState = "unsure"
	sendAsks    sendState = "asks"
	sendRefused sendState = "refused"
	sendOther   sendState = "other"
)

// Unsent is a message that did not reach its agent yet, as far as the app
// knows. The app keeps it on the device until the machine confirms it.
type Unsent struct {
	Comments []replyComment `json:"comments,omitempty"`
	Images   [][]byte       `json:"images,omitempty"`
	Files    []sentFile     `json:"files,omitempty"`
	ID       string         `json:"id"`
	Machine  string         `json:"machine"`
	Session  string         `json:"session"`
	Window   string         `json:"window"`
	Title    string         `json:"title"`
	Harness  string         `json:"harness,omitempty"`
	// Talk is the conversation of the agent as the person wrote, or empty when
	// it was not known.
	Talk   string    `json:"talk,omitempty"`
	Text   string    `json:"text"`
	At     int64     `json:"at"`
	State  sendState `json:"state"`
	Daemon string    `json:"daemon,omitempty"`
	SentAt int64     `json:"sent_at,omitempty"`
	Why    string    `json:"why,omitempty"`
	Mail   bool      `json:"mail,omitempty"`
	// Starts is set for the first message of an agent that just started.
	Starts bool `json:"starts,omitempty"`
}

func (u Unsent) message() string { return commentMessage(u.Comments, u.Text) }

func (u Unsent) key() string {
	return Route{Machine: u.Machine, Session: u.Session, Window: u.Window}.key()
}

func (u Unsent) route() Route {
	return Route{Kind: routeTalk, Machine: u.Machine, Session: u.Session, Window: u.Window, Title: u.Title, Harness: u.Harness}
}

var errNotKept = errors.New("the message is not in the list any more")

type outbox struct {
	mu      sync.Mutex
	view    sync.Mutex
	list    []Unsent
	keep    func([]byte) error
	stopped map[string]bool
}

func (o *outbox) load(data []byte) {
	o.mu.Lock()
	defer o.mu.Unlock()
	var list []Unsent
	if json.Unmarshal(data, &list) != nil {
		return
	}
	for i := range list {
		if list[i].State == sendGoing {
			list[i].State = sendUnsure
		}
	}
	o.publish(list)
}

func (o *outbox) all() []Unsent {
	return slices.DeleteFunc(o.records(), func(u Unsent) bool { return u.State == sendDraft })
}

func (o *outbox) publish(list []Unsent) {
	o.view.Lock()
	o.list = list
	o.view.Unlock()
}

func (o *outbox) records() []Unsent {
	o.view.Lock()
	defer o.view.Unlock()
	return slices.Clone(o.list)
}

func (o *outbox) store(list []Unsent) error {
	if o.keep != nil {
		data, err := json.Marshal(list)
		if err == nil {
			err = o.keep(data)
		}
		if err != nil {
			return err
		}
	}
	o.publish(list)
	return nil
}

func (o *outbox) add(u Unsent) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.store(append(slices.Clone(o.list), u))
}

func (o *outbox) change(id string, fn func(u *Unsent)) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	i := slices.IndexFunc(o.list, func(u Unsent) bool { return u.ID == id })
	if i < 0 {
		return errNotKept
	}
	list := slices.Clone(o.list)
	fn(&list[i])
	return o.store(list)
}

func (o *outbox) settle(id string, fn func(u *Unsent)) {
	o.mu.Lock()
	defer o.mu.Unlock()
	i := slices.IndexFunc(o.list, func(u Unsent) bool { return u.ID == id })
	if i < 0 {
		return
	}
	list := slices.Clone(o.list)
	fn(&list[i])
	if o.store(list) != nil {
		o.publish(list)
	}
}

func (o *outbox) drop(id string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.store(slices.DeleteFunc(slices.Clone(o.list), func(u Unsent) bool { return u.ID == id }))
}

func (o *outbox) take(id string) (Unsent, bool) {
	o.mu.Lock()
	defer o.mu.Unlock()
	i := slices.IndexFunc(o.list, func(u Unsent) bool { return u.ID == id })
	if i < 0 || o.list[i].State == sendGoing {
		return Unsent{}, false
	}
	u := o.list[i]
	return u, o.store(slices.Delete(slices.Clone(o.list), i, i+1)) == nil
}

func (o *outbox) hold(id string) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	i := slices.IndexFunc(o.list, func(u Unsent) bool { return u.ID == id })
	if i < 0 || o.list[i].State == sendGoing {
		return false
	}
	o.view.Lock()
	defer o.view.Unlock()
	if o.stopped == nil {
		o.stopped = map[string]bool{}
	}
	o.stopped[id] = true
	return true
}

func (o *outbox) letGo(id string) {
	o.view.Lock()
	defer o.view.Unlock()
	delete(o.stopped, id)
}

func (o *outbox) held(id string) bool {
	o.view.Lock()
	defer o.view.Unlock()
	return o.stopped[id]
}

func (o *outbox) sent(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(o.list), func(u Unsent) bool { return u.ID == id })
	if o.store(list) != nil {
		o.publish(list)
	}
}

func (o *outbox) has(id string) bool {
	return slices.ContainsFunc(o.all(), func(u Unsent) bool { return u.ID == id })
}

func refusedWords(machine, grant string, err error) string {
	for _, known := range []error{errEnded, errClosed, errCard, errRetryExpired, errFileName, errMoved, errAsks, errNotSaved, appui.ErrStartUnsure} {
		if errors.Is(err, known) {
			return known.Error()
		}
	}
	if errors.Is(err, dc.ErrNotPerson) || dc.VerbErrCode(err) == dc.ErrVerbNotHuman {
		return machine + " cannot tell that this device is yours. Update tuios on " + machine + " and start its daemon again."
	}
	if errors.Is(err, dc.ErrOtherDaemon) {
		return "tuios on " + machine + " started again."
	}
	switch dc.VerbErrCode(err) {
	case "window_not_found", "session_not_found", "pty_not_found":
		return "The pane is closed."
	case "disk_full":
		return "The disk is full. Free some room, then try again."
	case "queue_full":
		return "Too many messages wait for this agent."
	case "forbidden":
		return forbiddenWords(machine, grant, err)
	}
	switch {
	case feedback.Older(dc.VerbErrCode(err), err.Error()):
		return feedback.Update
	case isOther(err):
		return "The program in this pane changed. Check the pane and try again."
	case dc.VerbReplyLost(err):
		return "The machine did not confirm the change. Check the result before you try again."
	case dc.VerbErrCode(err) == "invalid_params":
		return "The machine refused the request. Check your choices and try again."
	case strings.Contains(strings.ToLower(err.Error()), "not in a git repo"):
		return "This folder is not in a Git repository. Choose another folder."
	}
	return "The request failed. Check the connection and try again."
}

// PairStep is how far a pairing is.
type PairStep struct {
	// Machine is the name of the machine in the code.
	Machine string
	// Check is the code that the machine shows too, for the person to
	// compare.
	Check string
}

// Paired is a machine that a pairing saved.
type Paired struct {
	// Name is the name of the machine in the app.
	Name string
	// Was is the name the app had for the same machine before, or empty.
	Was string
	// Waits is true when the machine holds back a part of what this device may
	// do, until tuios config apply runs there.
	Waits bool
}

// PairFault is the class of a failed pairing. It decides what the screen
// offers next.
type PairFault int

// The faults.
const (
	// PairFailed is a failure with no class of its own.
	PairFailed PairFault = iota
	// PairNotACode is text that is not a link of tuios pair.
	PairNotACode
	// PairUnreachable is a machine that no address of the code reaches. The
	// code can still work.
	PairUnreachable
	// PairUsed is a code that was used, or whose time ran out.
	PairUsed
	// PairRejected is a person who did not accept this device.
	PairRejected
)

// PairError is why a pairing failed: what happened, and what to do next.
type PairError struct {
	Fault      PairFault
	Text, Next string
	Machine    string
}

func (e *PairError) Error() string {
	if e.Next == "" {
		return e.Text
	}
	return e.Text + " " + e.Next
}

// CameraState says whether the app can scan a code.
type CameraState int

// Offline is what Pane.Err returns while the link of an open pane is down.
const Offline = "Offline."

// WebAnswer is what a port of a machine says when the app asks it for a
// page.
type WebAnswer struct {
	// Web is set when the port speaks HTTP.
	Web bool
	// Title is the title of its first page, or empty.
	Title string
}

// PageState is how a page the app shows is now.
type PageState struct {
	// Path is the path of the page on the server, such as /checkout.
	Path string
	// Title is the page's own title, or empty.
	Title   string
	Loading bool
	CanBack bool
	// Away is the site that the page tried to open last, which a preview
	// does not open, or empty.
	Away string
	// WantsFile is set while a file input of the page waits for AnswerFile.
	WantsFile bool
	// Stopped is set while the server does not answer.
	Stopped bool
	// Err is why the app cannot show the page, or nil.
	Err error
}

// PageSite is an address outside its server that a page tried to load from.
type PageSite struct {
	// Host is its name, with the port when that is not the usual one.
	Host string
	// Can is set when Allow opens it.
	Can bool
}

// PageElement is the part of a page that the person tapped. Every field but
// the sizes is text of the page: it can say anything.
type PageElement struct {
	Role     string `json:"role"`
	Words    string `json:"words"`
	Selector string `json:"selector"`
	Path     string `json:"path"`
	// Width and Height are the size of the page's window, in CSS pixels.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Box is where the element is: left, top, right and bottom, as parts
	// of the width and the height of the view, 0 to 1.
	Box [4]float64 `json:"box"`
}

func (el PageElement) label() string {
	role := roleWord(el.Role)
	role = strings.ToUpper(role[:1]) + role[1:]
	if words := oneLine(el.Words, 80); words != "" {
		return role + " “" + words + "”"
	}
	return role
}

func roleWord(role string) string {
	if role == "" || len(role) > 24 || strings.Trim(role, "abcdefghijklmnopqrstuvwxyz0123456789") != "" {
		return "element"
	}
	return role
}

func oneLine(text string, n int) string {
	text = strings.Join(strings.Fields(strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case r == utf8.RuneError || !unicode.IsPrint(r):
			return -1
		}
		return r
	}, text)), " ")
	if utf8.RuneCountInString(text) > n {
		text = string([]rune(text)[:n-1]) + "…"
	}
	return text
}

func canSwipe(r Row) bool {
	return r.Item != nil && appui.Answerable(r.Item) && !reviewFirst(r.Item)
}

type paneID struct{ machine, window string }

func (r Route) paneID() paneID { return paneID{strings.ToLower(r.Machine), r.Window} }

// PreviewPage is a page of a machine's web server, shown in the app. Close
// ends the page and the forward under it.
type PreviewPage interface {
	View() ui.Element
	State() PageState
	Reload()
	Back()
	// Pick finds the part of the page at x and y, which are parts of the
	// width and the height of the view, 0 to 1. It calls found on any
	// goroutine, with false when nothing is there. The page gets no tap.
	Pick(x, y float64, found func(PageElement, bool))
	// Sites are the addresses that the page tried to load from and did not
	// get.
	Sites() []PageSite
	// Allow lets the page load from host until Close, and loads it again.
	Allow(host string)
	// AnswerFile opens the file picker of the system for the file input of
	// WantsFile, or leaves the input as it is.
	AnswerFile(open bool)
	Close()
}

// Task is what the agent works on: the question or the error while it
// waits, else what it does now, else the prompt it got last.
func (r Row) Task() string {
	if r.Item != nil && r.Item.SnoozedUntil == 0 || r.State == dc.AgentErrored {
		if line := r.Line(); line != "" {
			return line
		}
	}
	if r.Agent == nil {
		return ""
	}
	prompt, _ := r.Agent.Meta["prompt"].(string)
	prompt = strings.Join(strings.Fields(transcriptview.PersonLine(prompt)), " ")
	if r.State == dc.AgentWorking || prompt == "" {
		if m := strings.TrimSpace(r.Agent.Message); m != "" {
			return m
		}
	}
	return prompt
}

// The states of the camera.
const (
	// CameraOn can scan.
	CameraOn CameraState = iota
	// CameraAsk is a camera the person was not asked for yet.
	CameraAsk
	// CameraOff is a camera the person did not allow.
	CameraOff
	// CameraNone is a device without a camera.
	CameraNone
)

// The appearances.
const (
	AppearanceSystem Appearance = iota
	AppearanceDark
	AppearanceLight
)

// The key bar modes.
const (
	// KeyBarAuto shows the bar only without a hardware keyboard.
	KeyBarAuto KeyBarMode = iota
	// KeyBarAlways shows it with a keyboard too.
	KeyBarAlways
)

func shortPath(p string) string {
	if parts := strings.SplitN(p, "/", 4); len(parts) > 2 && parts[0] == "" && (parts[1] == "home" || parts[1] == "Users") {
		p = strings.Join(append([]string{"~"}, parts[3:]...), "/")
	}
	parts := strings.Split(strings.TrimRight(p, "/"), "/")
	if len(parts) > 4 {
		start := parts[0]
		if start == "" {
			start = "/" + parts[1]
		}
		return start + "/.../" + strings.Join(parts[len(parts)-2:], "/")
	}
	return p
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return itoa(n) + " " + many
}

func itemOf(items []dc.AttentionItem, ag dc.Agent) *dc.AttentionItem {
	var snoozed *dc.AttentionItem
	for i := range items {
		it := &items[i]
		if it.Session != ag.Session || it.Window != ag.Window || it.Host != ag.Host {
			continue
		}
		if appui.NeedsItem(it) && it.Kind != dc.AttentionMail {
			return it
		}
		if it.SnoozedUntil != 0 {
			snoozed = it
		}
	}
	return snoozed
}
