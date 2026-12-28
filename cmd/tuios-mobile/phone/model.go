package phone

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/appui/arrange"
	"github.com/Gaurav-Gosain/tuios/internal/appui/termview"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// Machine is one computer the phone knows, as the screens show it.
type Machine struct {
	// Name is the computer's name, as the pairing code gave it.
	Name string
	// Addrs are the addresses the phone knows for it, the one that worked
	// last first: ssh addresses or a tuios:// URI.
	Addrs []string
	// Via names the transport in use, "tuios://" or "SSH", and Addr the
	// address in use. Both are empty while the phone is not connected.
	Via, Addr string
	// Way says how the packets go, in plain words: direct, through Tailscale,
	// or relayed by it. It is empty when it is not known.
	Way string
	// Inside is whether the packets go through the Tailscale of the app.
	Inside bool
	Status dc.TransportStatus
	// Advice says what to do about a failed connection, in plain words.
	Advice string
	State  appui.State
	Rights Rights
	// Seen is when the machine last answered, or zero when it never did.
	Seen time.Time
	// NoRoute is set when no address of the machine answers: it is off,
	// asleep or on another network. Advice says what to do.
	NoRoute bool
	// SignIn is set when a sign-in with Tailscale in this app may reach it.
	SignIn bool
	// PairAgain is set when the machine refuses the key of this device, or
	// is not the one it was.
	PairAgain bool
}

// Rights are what the computer lets this device do: the names of the allow
// list of the device.
type Rights struct {
	// May holds true for a right the device has and false for one it lacks.
	// A right that is not in it is not known.
	May map[string]bool
	// Table is the config table that holds the allow list, as [hosts.tab].
	Table string
}

func (s Snapshot) machine(name string) *Machine {
	for i := range s.Machines {
		if s.Machines[i].Name == name {
			return &s.Machines[i]
		}
	}
	return nil
}

// Missing returns the rights of want that the device lacks.
func (r Rights) Missing(want ...string) []string {
	var out []string
	for _, w := range want {
		if may, known := r.May[w]; known && !may {
			out = append(out, w)
		}
	}
	return out
}

// Up reports whether the phone is connected to the machine.
func (m Machine) Up() bool { return m.Status.State == dc.TransportUp }

// Over is the transport and the address in use, or empty.
func (m Machine) Over() string {
	if !m.Up() || m.Via == "" {
		return ""
	}
	if m.Addr == "" {
		return m.Via
	}
	return m.Via + ", " + strings.TrimPrefix(m.Addr, "tuios://")
}

func (m Machine) wayWords() string {
	switch {
	case m.Via == "":
		return ""
	case m.Via != "SSH" && m.Way == "":
		return "direct"
	case m.Via != "SSH":
		return m.Way
	case m.Way == "" || m.Way == "direct":
		return "over SSH"
	}
	return m.Way + " over SSH"
}

// ErrNameInUse says that the computer has another device of this name.
var ErrNameInUse = errors.New("Another device has this name on the machine. Give this device another name.")

// DeviceName makes a name for a device out of s, such as its model: letters,
// digits, dot, dash and underscore, with a letter or a digit first.
func DeviceName(s string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		alnum := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9'
		switch {
		case b.Len() >= 32:
		case alnum, b.Len() > 0 && (r == '.' || r == '_' || r == '-'):
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.TrimRight(b.String(), "-._")
}

// Snapshot is what the screens show, read once a frame.
type Snapshot struct {
	Machines []Machine
	// Keyboard is set while a hardware keyboard is attached (FF1).
	Keyboard bool
	// Pointer is set while a mouse or trackpad is present.
	Pointer bool
	// Fold is the posture and the hinge (FF2).
	Fold Fold
}

// Fold is what the posture module reports.
type Fold struct {
	Posture    appui.Posture
	Hinge      appui.Rect
	Separating bool
}

// Backend gives the screens their data and runs what the person asks. The
// app's own backend holds the links to the computers; tests give fixtures.
// Calls that reach a computer may block: the screens call them off the
// main thread.
type Backend interface {
	Snapshot() Snapshot
	// Decide answers a held approval, plan or edit.
	Decide(machine string, it dc.AttentionItem, reply dc.ApprovalReply) error
	// AnswerAsk answers a question an agent put to the person with one of
	// the item's options.
	AnswerAsk(machine string, it dc.AttentionItem, answer string) error
	// Approval reads what a held approval asks for, whole.
	Approval(machine, requestID string) (dc.Approval, error)
	// Prompt reads the prompt a pane waits on, without answering it.
	Prompt(machine, session, window string) (dc.Prompt, error)
	// Answer answers the prompt a pane waits on.
	Answer(machine, session, window string, answer dc.PromptAnswer) (dc.PromptResult, error)
	// Mail sends a message to the mailbox of a pane.
	Mail(machine, session, window, text string) error
	// Transcript reads a page of an agent's conversation: the newest page,
	// or the one after or before a cursor of an earlier page.
	Transcript(machine, session, window, after, before string) (appui.Page, error)
	// TranscriptImage reads the bytes of an image in an agent's
	// conversation. id is the ID of the image's entry.
	TranscriptImage(machine, session, window, id string) ([]byte, error)
	// Thread reads an agent's messages, the oldest first.
	Thread(machine, session string) ([]dc.Message, error)
	// Call runs a daemon verb on a computer and decodes its reply into out.
	Call(machine, verb string, params map[string]any, out any) error
	// CallAs is Call for the run of the daemon that t names. Another run gives
	// dc.ErrOtherDaemon, and nothing is sent.
	CallAs(t Target, verb string, params map[string]any, out any) error
	// Conditions says whether the run of the daemon that t names compares the
	// if_ parameters when it makes a change. One look serves a whole run.
	Conditions(t Target) (bool, error)
	// Windows lists the panes of a session.
	Windows(machine, session string) ([]dc.WindowRow, error)
	// Layout reads the tiled layout of a session's workspace.
	Layout(machine, session string) (*Tree, error)
	// SetLayout writes a session's layout back, after a resize.
	SetLayout(machine, session string, t *Tree) error
	// OpenPane starts showing a pane. changed runs after each change of
	// its screen.
	OpenPane(machine, session, window string, changed func()) Pane
	// Pair adds a computer from a tuios://pair link. name is the name of
	// this device there, and empty takes DeviceName. It returns the machine
	// once it is saved, which can be before it connects. ErrNameInUse asks
	// for another name, and a PairError says what to do next.
	Pair(ctx context.Context, link, name string, progress func(PairStep)) (Paired, error)
	// DeviceName is the name this device gives itself.
	DeviceName() string
	// Retry connects to a computer again now.
	Retry(machine string)
	// Add adds a computer by address and user, for a key added by hand. It
	// saves the computer only when it connects, and returns its name.
	Add(ctx context.Context, addr, user string) (string, error)
	// Mark changes an Inbox item or an agent for the person, as the
	// mark-attention verb does: params name the item by id, or the agent by
	// session and window, and the action: snooze, wake, restore, settle or
	// unsettle. It returns the id the computer gives back: with settle, the
	// finished turn it closed, which unsettle takes to put it back.
	Mark(machine string, params map[string]any) (string, error)
	// Dismiss closes an Inbox item for the person.
	Dismiss(machine, id string) error
	// Forget removes a computer.
	Forget(machine string) error
	// AskRights asks the computer for the rights of this device again and
	// waits for the answer.
	AskRights(machine string) Rights
	// Refresh reads every list again.
	Refresh()
	// PublicKey is this phone's public key line.
	PublicKey() string
	// Do runs a daemon verb on a computer and returns its result.
	Do(machine, verb string, params map[string]any) (map[string]any, error)
	// Queue queues a message, typed as a prompt when the agent comes to
	// rest. It never answers a prompt. It returns the queue entry's id.
	Queue(machine string, q dc.QueuedPrompt) (string, error)
	// Queued lists the messages waiting in a pane's queue. It, Unqueue and
	// SendNow give dc.ErrOtherDaemon, as CallAs does.
	Queued(t Target) ([]Queued, error)
	// Unqueue drops a message from a pane's queue. It stays, with
	// dc.ErrVerbConditionFailed, when the pane is not as x says.
	Unqueue(t Target, id string, x dc.Expect) error
	// SendNow types text into the pane at once and submits it, while the pane is
	// as x says.
	SendNow(t Target, text string, x dc.Expect) error
}

// Queued is a message that waits in a pane's queue.
type Queued struct {
	ID      string `json:"id"`
	Preview string `json:"preview"`
	By      string `json:"by"`
	State   string `json:"state"`
	// Daemon names the run of the daemon that gave ID, or is empty when it is
	// not known. Each run counts its messages from one.
	Daemon string `json:"-"`
}

// key names the message, also after the daemon counted from one again.
func (q Queued) key() string { return q.Daemon + "/" + q.ID }

// same reports whether x is the same message as q, and not another one that
// got its number.
func (q Queued) same(x Queued) bool {
	return q.ID == x.ID && q.Daemon == x.Daemon && q.Preview == x.Preview
}

// Pane is a pane the phone shows.
type Pane interface {
	Term() *termview.Term
	// Send writes bytes to the pane's program.
	Send(b []byte)
	// Err is why the pane stopped, or empty.
	Err() string
	// Closed says that the pane is gone from the computer, or that its
	// program ended.
	Closed() bool
	// Refusal is why the machine did not take the last typing, or nil. The
	// pane still shows its program.
	Refusal() error
	// Fit asks the computer to show the pane at cols by rows, the grid
	// that fits its room on the screen. The device that a person used last
	// decides the size (Used). Zero gives the size back.
	Fit(cols, rows int)
	// Used says that a person opened or touched the pane here. Keys that
	// Send types say so too.
	Used()
	// Unsent counts the bytes typed while the pane was not connected: those
	// that go out when it connects, and those that are too old or too many
	// and wait for SendUnsent or DropUnsent.
	Unsent() (waiting, late int)
	SendUnsent()
	DropUnsent()
	Close()
}

// Tree is a session's tiled layout.
type Tree = arrange.Tree

// Row is one line of a list: an agent, an Inbox item, or both.
type Row struct {
	Machine string
	Agent   *dc.Agent
	Item    *dc.AttentionItem
	State   string
	// Since is when the row's state began, unix nanoseconds.
	Since int64
	// Daemon names the run of the daemon that an answer from a notification or
	// the live card is for. It is empty when it is not known.
	Daemon string
}

// Name is what to call the row.
func (r Row) Name() string {
	switch {
	case r.Agent != nil && r.Agent.Name != "" && !defaultTitle(r.Agent.Name, r.Agent.Window):
		return r.Agent.Name
	case r.Item != nil && r.Item.Name != "" && !isPaneID(r.Item):
		return r.Item.Name
	case r.Harness() != "":
		return programName(r.Harness())
	case r.Session() != "":
		return r.Session()
	case r.Item != nil && r.Item.Kind == dc.AttentionMail:
		return "Mail"
	}
	return "Agent"
}

// isPaneID reports whether the name of it is only the id of its pane, which says
// nothing to a person.
func isPaneID(it *dc.AttentionItem) bool {
	if len(it.Window) < 8 {
		return false
	}
	at, id, ok := strings.Cut(it.Name, "/")
	if !ok {
		at, id = "", it.Name
	}
	return (at == "" || at == it.Session) && len(id) >= 8 && strings.HasPrefix(it.Window, id)
}

// Session is the row's session.
func (r Row) Session() string {
	if r.Agent != nil {
		return r.Agent.Session
	}
	if r.Item != nil {
		return r.Item.Session
	}
	return ""
}

// Window is the row's pane.
func (r Row) Window() string {
	if r.Agent != nil {
		return r.Agent.Window
	}
	if r.Item != nil {
		return r.Item.Window
	}
	return ""
}

// Harness is the agent's harness id.
func (r Row) Harness() string {
	if r.Agent != nil && r.Agent.Harness != "" {
		return r.Agent.Harness
	}
	if r.Item != nil {
		return r.Item.Harness
	}
	return ""
}

var silentReasons = []string{"no_output", "no_state", "sign_in_pending", "silent"}

// Line is the row's second line: the question, the error, or the activity.
func (r Row) Line() string {
	if r.Item != nil && r.Item.Summary != "" {
		if r.Item.Kind == dc.AttentionApproval {
			return "Allow " + summary(r.Item)
		}
		if r.Item.Kind == dc.AttentionResume {
			return appui.TextOf(r.Machine, r.Name(), r.Item).Body
		}
		return r.Item.Summary
	}
	if r.Agent != nil {
		if r.Agent.Message != "" {
			return r.Agent.Message
		}
		if !slices.Contains(silentReasons, r.Agent.Reason) {
			return r.Agent.Reason
		}
	}
	return ""
}

// Key tells rows apart across machines.
func (r Row) Key() string {
	k := r.Machine + "\x00" + r.Session() + "\x00" + r.Window()
	if r.Item != nil {
		k += "\x00" + r.Item.ID
	}
	return k
}

// Match reports whether every word of q is in the row's name, session,
// machine, harness or line, without regard to case. An empty q matches.
func (r Row) Match(q string) bool {
	words := strings.Fields(strings.ToLower(q))
	if len(words) == 0 {
		return true
	}
	hay := strings.ToLower(strings.Join([]string{r.Name(), r.Session(), r.Machine, r.Harness(), r.Line()}, "\n"))
	for _, w := range words {
		if !strings.Contains(hay, w) {
			return false
		}
	}
	return true
}

// Search keeps the rows of b that match q (Row.Match). The decision is
// the oldest approval that matches.
func (b Inbox) Search(q string) Inbox {
	if strings.TrimSpace(q) == "" {
		return b
	}
	keep := func(rows []Row) []Row {
		var out []Row
		for _, r := range rows {
			if r.Match(q) {
				out = append(out, r)
			}
		}
		return out
	}
	var out Inbox
	need := b.Waiting
	if b.Decision != nil {
		need = append([]Row{*b.Decision}, b.Waiting...)
	}
	need = keep(need)
	first := -1
	for i, r := range need {
		if appui.Answerable(r.Item) {
			out.Approvals++
			if first < 0 {
				first = i
			}
		}
	}
	if first >= 0 {
		d := need[first]
		out.Decision = &d
		need = slices.Delete(need, first, first+1)
	}
	out.Waiting = need
	out.Working = keep(b.Working)
	out.Failed = keep(b.Failed)
	out.Done, out.Ready = keep(b.Done), keep(b.Ready)
	out.Snoozed = keep(b.Snoozed)
	return out
}

// Without drops the rows hide reports, from every section but Snoozed.
func (b Inbox) Without(hide func(Row) bool) Inbox {
	drop := func(rows []Row) []Row {
		return slices.DeleteFunc(slices.Clone(rows), hide)
	}
	out := b
	out.Waiting, out.Working, out.Failed, out.Done, out.Ready = drop(b.Waiting), drop(b.Working), drop(b.Failed), drop(b.Done), drop(b.Ready)
	if b.Decision != nil && hide(*b.Decision) {
		out.Decision = nil
		out.Approvals--
		if i := slices.IndexFunc(out.Waiting, func(r Row) bool { return appui.Answerable(r.Item) }); i >= 0 {
			d := out.Waiting[i]
			out.Decision = &d
			out.Waiting = slices.Delete(out.Waiting, i, i+1)
		}
	}
	return out
}

// Inbox is the Inbox of every machine, merged.
type Inbox struct {
	Decision *Row
	// Of says where the decision sits among the approvals: "1 of 2".
	Approvals int
	Waiting   []Row
	Working   []Row
	Failed    []Row
	// Done are the agents that finished a turn the person has not seen, the
	// last one first. They are not in Count.
	Done []Row
	// Ready are the other agents: they wait for their next task. The last one
	// used is first.
	Ready []Row
	// Snoozed are the items the person snoozed, the soonest to wake first.
	// They are not in Count.
	Snoozed []Row
	// Notices are what a machine says about itself, as that its memory is low.
	// No agent waits, so they are not in Count.
	Notices []Row
}

// Count is how many things wait for the person.
func (b Inbox) Count() int {
	n := len(b.Waiting) + len(b.Failed)
	if b.Decision != nil {
		n++
	}
	return n
}

func (b Inbox) blank() bool {
	return b.Count() == 0 && len(b.Working) == 0
}

// BuildInbox merges the Inbox of each machine the filter lets through
// (empty: all).
func BuildInbox(ms []Machine, filter string) Inbox {
	var b Inbox
	var decisions []Row
	for _, m := range ms {
		if filter != "" && m.Name != filter {
			continue
		}
		st := m.State
		in := st.Inbox
		asleep := map[string]bool{}
		for i := range st.Items {
			if it := st.Items[i]; it.SnoozedUntil != 0 && it.Window != "" && it.Host == "" {
				asleep[it.Session+"\x00"+it.Window] = true
			}
		}
		awake := func(n appui.Need) bool {
			if n.Item != nil || n.Agent < 0 || n.Agent >= len(st.Agents) {
				return true
			}
			ag := st.Agents[n.Agent]
			return ag.Host != "" || !asleep[ag.Session+"\x00"+ag.Window]
		}
		row := func(n appui.Need) Row {
			r := Row{Machine: m.Name, Item: n.Item, Since: n.Since}
			if n.Agent >= 0 && n.Agent < len(st.Agents) {
				ag := st.Agents[n.Agent]
				r.Agent, r.State = &ag, ag.State
			}
			return r
		}
		if in.Decision != nil {
			decisions = append(decisions, row(*in.Decision))
		}
		for _, n := range in.Waiting {
			if !awake(n) {
				continue
			}
			r := row(n)
			if appui.Answerable(n.Item) {
				decisions = append(decisions, r)
				continue
			}
			b.Waiting = append(b.Waiting, r)
		}
		for _, n := range in.Failed {
			switch r := row(n); {
			case !awake(n):
			case r.Agent == nil && r.Item != nil && r.Item.Harness == "":
				r.Item = m.namesPanes(r.Item)
				b.Notices = append(b.Notices, r)
			default:
				b.Failed = append(b.Failed, r)
			}
		}
		for _, i := range in.Working {
			ag := st.Agents[i]
			b.Working = append(b.Working, Row{Machine: m.Name, Agent: &ag, State: dc.AgentWorking, Since: ag.StateAt})
		}
		b.Done = append(b.Done, doneRows(m)...)
		b.Notices = append(b.Notices, noticeRows(m)...)
		for i := range st.Items {
			it := st.Items[i]
			if it.SnoozedUntil == 0 || it.Kind == dc.AttentionFinished || it.Kind == dc.AttentionOutbox {
				continue
			}
			r := Row{Machine: m.Name, Item: &it, Since: it.Since}
			for j := range st.Agents {
				if ag := st.Agents[j]; ag.Session == it.Session && ag.Window == it.Window && it.Window != "" && ag.Host == it.Host {
					r.Agent, r.State = &ag, ag.State
				}
			}
			b.Snoozed = append(b.Snoozed, r)
		}
	}
	b.Ready = readyRows(ms, filter, b, decisions)
	slices.SortStableFunc(b.Snoozed, func(x, y Row) int { return cmp64(wakeAt(x.Item), wakeAt(y.Item)) })
	slices.SortStableFunc(decisions, func(x, y Row) int { return cmp64(x.Item.Since, y.Item.Since) })
	b.Approvals = len(decisions)
	if len(decisions) > 0 {
		d := decisions[0]
		b.Decision = &d
		b.Waiting = append(decisions[1:], b.Waiting...)
	}
	slices.SortStableFunc(b.Working, func(x, y Row) int { return cmp64(x.Since, y.Since) })
	slices.SortStableFunc(b.Done, func(x, y Row) int { return cmp64(y.Since, x.Since) })
	return b
}

// readyRows are the agents that no other section of b has.
func readyRows(ms []Machine, filter string, b Inbox, decisions []Row) []Row {
	taken := map[string]bool{}
	for _, rows := range [][]Row{decisions, b.Waiting, b.Working, b.Failed, b.Done, b.Snoozed} {
		for _, r := range rows {
			taken[rowPane(r)] = true
		}
	}
	var out []Row
	for _, m := range ms {
		if filter != "" && m.Name != filter {
			continue
		}
		for _, ag := range m.State.Agents {
			if isAgent(ag) && !taken[paneKey(m.Name, ag.Session, ag.Window)] {
				out = append(out, Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt})
			}
		}
	}
	slices.SortStableFunc(out, func(x, y Row) int { return cmp64(y.Since, x.Since) })
	return out
}

// isAgent reports whether a pane of a machine has an agent. A shell that nothing
// is known of has none.
func isAgent(ag dc.Agent) bool {
	return ag.Host == "" && (ag.Harness != "" || ag.State != "" && ag.State != "none" && ag.State != dc.AgentIdle)
}

func doneRows(m Machine) []Row {
	open := map[string]bool{}
	for _, it := range m.State.Items {
		if it.Kind != dc.AttentionFinished && !appui.IsNotice(&it) && it.Window != "" && it.Host == "" {
			open[it.Session+"\x00"+it.Window] = true
		}
	}
	var out []Row
	for _, ag := range m.State.Agents {
		if ag.Host == "" && !open[ag.Session+"\x00"+ag.Window] && appui.GroupOf(ag, nil) == appui.GroupDone {
			out = append(out, Row{Machine: m.Name, Agent: &ag, State: ag.State, Since: ag.StateAt})
		}
	}
	return out
}

func noticeRows(m Machine) []Row {
	var out []Row
	for i := range m.State.Items {
		if it := m.State.Items[i]; appui.IsNotice(&it) && it.SnoozedUntil == 0 && it.Host == "" {
			out = append(out, Row{Machine: m.Name, Item: m.namesPanes(&it), Since: it.Since})
		}
	}
	return out
}

var rawID = regexp.MustCompile(`/[0-9a-f]{8}\b`)

// namesPanes writes the names of the lists into a notice. The machine puts the
// start of its id for a pane without a name.
func (m Machine) namesPanes(it *dc.AttentionItem) *dc.AttentionItem {
	words := rawID.ReplaceAllStringFunc(it.Summary, func(id string) string {
		id = id[1:]
		for i := range m.State.Agents {
			if ag := &m.State.Agents[i]; ag.Host == "" && strings.HasPrefix(ag.Window, id) {
				switch {
				case ag.Name != "" && !defaultTitle(ag.Name, ag.Window):
					return "/" + ag.Name
				case ag.Harness != "":
					return "/" + programName(ag.Harness)
				}
			}
		}
		return "/Shell"
	})
	if words == it.Summary {
		return it
	}
	out := *it
	out.Summary = words
	return &out
}

func wakeAt(it *dc.AttentionItem) int64 {
	if it.SnoozedUntil < 0 {
		return 1<<63 - 1
	}
	return it.SnoozedUntil
}

func cmp64(a, b int64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// Age is how long since unix nanoseconds t, short: "now", "2m", "4:12"
// for a live timer, "3h", "2d".
func Age(now time.Time, t int64, timer bool) string {
	if t <= 0 {
		return ""
	}
	d := now.Sub(time.Unix(0, t))
	if d < 0 {
		d = 0
	}
	if timer && d < time.Hour {
		s := int(d.Seconds())
		return itoa(s/60) + ":" + pad2(s%60)
	}
	switch {
	case d < 45*time.Second:
		return "now"
	case d < time.Hour:
		return itoa(int(d.Minutes()+0.5)) + "m"
	case d < 48*time.Hour:
		return itoa(int(d.Hours())) + "h"
	}
	return itoa(int(d.Hours()/24)) + "d"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b []byte
	neg := n < 0
	if neg {
		n = -n
	}
	for n > 0 {
		b = append([]byte{byte('0' + n%10)}, b...)
		n /= 10
	}
	if neg {
		b = append([]byte{'-'}, b...)
	}
	return string(b)
}

func pad2(n int) string {
	if n < 10 {
		return "0" + itoa(n)
	}
	return itoa(n)
}

func summary(it *dc.AttentionItem) string {
	s := strings.TrimSpace(it.Summary)
	if it.Kind == dc.AttentionApproval {
		for _, p := range []string{"approve ", "Approve ", "allow ", "Allow "} {
			s = strings.TrimPrefix(s, p)
		}
	}
	return s
}
