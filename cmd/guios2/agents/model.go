package agents

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// AskSettle is the brief delay before a newly shown question accepts a one-step
// answer click or number key, matching the phone app's accident guard.
const AskSettle = 700 * time.Millisecond

// Row is one agent in the Agents list across local and linked machines.
type Row struct {
	Key       string
	Host      string
	Machine   string
	Session   string
	Window    string
	Workspace int
	Name      string
	Harness   string
	Group     appui.Group
	State     string
	StateAt   int64
	Preview   string
	Item      *dc.AttentionItem
	Prompt    *dc.Prompt
	Agent     dc.Agent
}

type listItem struct {
	header string
	count  int
	group  appui.Group
	row    *Row
}

func (li listItem) key() string {
	if li.row == nil {
		return "g:" + strconv.Itoa(int(li.group))
	}
	return li.row.Key
}

type machineConn struct {
	host   string
	name   string
	remote *dc.Remote
	model  *appui.Model
	cancel context.CancelFunc
}

// Controller manages the Agents view state across the local daemon and any
// linked remote machines discovered via internal/federation.
type Controller struct {
	Open               *ui.Signal[bool]
	Selected           *ui.Signal[string]
	Query              *ui.Signal[string]
	Filter             *ui.Signal[string]
	GroupBy            *ui.Signal[string]
	Marked             *ui.Signal[[]string]
	SubagentsOpen      *ui.Signal[bool]
	ActiveTab          *ui.Signal[string]
	ViewMode           *ui.Signal[string]
	ChangesCount       *ui.Signal[int]
	Rows               *ui.Signal[[]Row]
	NeedsCount         *ui.Signal[int]
	Blocks             *ui.Signal[[]appui.Block]
	SelectedOption     *ui.Signal[int]
	ReplyText          *ui.Signal[string]
	ReplyFocusSeq      *ui.Signal[int]
	MentionSuggestions *ui.Signal[[]string]
	Attachments        *ui.Signal[[]string]
	AttachOpen         *ui.Signal[bool]
	AttachDraft        *ui.Signal[string]
	Artifacts          *ui.Signal[[]Artifact]
	ArtifactsLoading   *ui.Signal[bool]
	ArtifactsErr       *ui.Signal[string]
	MailItems          *ui.Signal[[]HumanMail]
	MailLoading        *ui.Signal[bool]
	MailErr            *ui.Signal[string]
	MailReply          *ui.Signal[string]
	StatusText         *ui.Signal[string]
	StatusErr          *ui.Signal[bool]
	Sending            *ui.Signal[bool]

	LocalName     string
	MonoFont      string
	Notify        func(text string)
	OnBack        func()
	OnOpenPane    func(Row)
	OnNew         func()
	OnReview      func()
	OnCheckpoints func()
	OnChange      func()

	post            func(func())
	localSocket     string
	shownQuestionID string
	replyTail       chan struct{}

	mu       sync.Mutex
	machines map[string]*machineConn
	convs    map[string]*appui.Conversation
	prompts  map[string]*dc.Prompt
	answered map[string]bool
	marks    map[string]uint64
	loading  map[string]bool
	snoozed  map[string]time.Time
	readDone map[string]bool
}

// New creates a Controller whose signal writes marshal onto the UI goroutine
// through post.
func New(localName string, post func(func())) *Controller {
	if localName == "" {
		localName = "This machine"
	}
	if post == nil {
		post = func(fn func()) { fn() }
	}
	return &Controller{
		Open:               ui.NewSignal(false),
		Selected:           ui.NewSignal(""),
		Query:              ui.NewSignal(""),
		Filter:             ui.NewSignal("all"),
		GroupBy:            ui.NewSignal("state"),
		Marked:             ui.NewSignalFunc[[]string](nil, slices.Equal),
		SubagentsOpen:      ui.NewSignal(false),
		ActiveTab:          ui.NewSignal("conversation"),
		ViewMode:           ui.NewSignal("list"),
		ChangesCount:       ui.NewSignal(0),
		Rows:               ui.NewSignalFunc[[]Row](nil, sameRows),
		NeedsCount:         ui.NewSignal(0),
		Blocks:             ui.NewSignalFunc[[]appui.Block](nil, sameBlocks),
		SelectedOption:     ui.NewSignal(0),
		ReplyText:          ui.NewSignal(""),
		ReplyFocusSeq:      ui.NewSignal(0),
		MentionSuggestions: ui.NewSignalFunc[[]string](nil, slices.Equal),
		Attachments:        ui.NewSignalFunc[[]string](nil, func(a, b []string) bool { return slices.Equal(a, b) }),
		AttachOpen:         ui.NewSignal(false),
		AttachDraft:        ui.NewSignal(""),
		Artifacts:          ui.NewSignalFunc[[]Artifact](nil, func(a, b []Artifact) bool { return false }),
		ArtifactsLoading:   ui.NewSignal(false),
		ArtifactsErr:       ui.NewSignal(""),
		MailItems:          ui.NewSignalFunc[[]HumanMail](nil, func(a, b []HumanMail) bool { return false }),
		MailLoading:        ui.NewSignal(false),
		MailErr:            ui.NewSignal(""),
		MailReply:          ui.NewSignal(""),
		StatusText:         ui.NewSignal(""),
		StatusErr:          ui.NewSignal(false),
		Sending:            ui.NewSignal(false),
		LocalName:          localName,
		MonoFont:           "JetBrainsMono Nerd Font Mono",
		post:               post,
		machines:           map[string]*machineConn{},
		convs:              map[string]*appui.Conversation{},
		prompts:            map[string]*dc.Prompt{},
		answered:           map[string]bool{},
		marks:              map[string]uint64{},
		loading:            map[string]bool{},
		snoozed:            map[string]time.Time{},
		readDone:           map[string]bool{},
	}
}

func sameRows(a, b []Row) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if !sameRow(&a[i], &b[i]) {
			return false
		}
	}
	return true
}

func sameRow(a, b *Row) bool {
	if a.Key != b.Key || a.Host != b.Host || a.Machine != b.Machine ||
		a.Session != b.Session || a.Window != b.Window || a.Workspace != b.Workspace ||
		a.Name != b.Name || a.Harness != b.Harness || a.Group != b.Group ||
		a.State != b.State || a.StateAt != b.StateAt || a.Preview != b.Preview {
		return false
	}
	if (a.Item == nil) != (b.Item == nil) || (a.Prompt == nil) != (b.Prompt == nil) {
		return false
	}
	if a.Item != nil && (a.Item.ID != b.Item.ID || a.Item.RequestID != b.Item.RequestID ||
		a.Item.Summary != b.Item.Summary || a.Item.Kind != b.Item.Kind || !slices.Equal(a.Item.Options, b.Item.Options)) {
		return false
	}
	if a.Prompt != nil && (a.Prompt.PromptID != b.Prompt.PromptID || a.Prompt.Message != b.Prompt.Message ||
		len(a.Prompt.Options) != len(b.Prompt.Options) || !slices.Equal(a.Prompt.Actions, b.Prompt.Actions)) {
		return false
	}
	return a.Agent.State == b.Agent.State && a.Agent.Message == b.Agent.Message && a.Agent.StateAt == b.Agent.StateAt
}

func sameBlocks(a, b []appui.Block) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].Key != b[i].Key || a[i].Signature != b[i].Signature {
			return false
		}
	}
	return true
}

// AttachLocal connects the controller to the local daemon socket and starts
// watching it and any linked federation hosts that come up.
func (c *Controller) AttachLocal(socketPath string) {
	c.mu.Lock()
	c.localSocket = socketPath
	c.mu.Unlock()
	c.AttachMachine("", c.LocalName, LocalTransport(c.LocalName, socketPath))
}

// AttachMachine connects one machine ("" for local, or a host name) using tr
// and starts its appui.Model watch loop.
func (c *Controller) AttachMachine(host, displayName string, tr dc.Transport) {
	if displayName == "" {
		if host == "" {
			displayName = c.LocalName
		} else {
			displayName = host
		}
	}
	remote := dc.NewRemote(tr, client.Version)
	ctx, cancel := context.WithCancel(context.Background())
	mc := &machineConn{
		host:   host,
		name:   displayName,
		remote: remote,
		cancel: cancel,
	}
	mc.model = appui.NewModel(remote, func() { c.onMachineChanged(host) })
	c.mu.Lock()
	if old := c.machines[host]; old != nil {
		old.cancel()
		_ = old.remote.Close()
	}
	c.machines[host] = mc
	c.mu.Unlock()
	go func() {
		_ = mc.model.Refresh()
		mc.model.Watch(ctx)
	}()
}

// RefreshNow refreshes every connected machine synchronously and rebuilds the
// merged rows. Useful in tests and after actions.
func (c *Controller) RefreshNow() {
	c.mu.Lock()
	list := make([]*machineConn, 0, len(c.machines))
	for _, mc := range c.machines {
		list = append(list, mc)
	}
	c.mu.Unlock()
	for _, mc := range list {
		_ = mc.model.Refresh()
	}
	c.rebuild()
}

// Remote returns the active daemonclient.Remote for host ("" for local).
func (c *Controller) Remote(host string) *dc.Remote {
	c.mu.Lock()
	defer c.mu.Unlock()
	if mc := c.machines[host]; mc != nil {
		return mc.remote
	}
	return nil
}

// Close stops every machine watcher and closes its transport.
func (c *Controller) Close() {
	c.mu.Lock()
	all := c.machines
	c.machines = map[string]*machineConn{}
	c.mu.Unlock()
	for _, mc := range all {
		mc.cancel()
		_ = mc.remote.Close()
	}
}

func (c *Controller) onMachineChanged(host string) {
	if host == "" {
		c.syncLinkedHosts()
	}
	c.rebuild()
}

func (c *Controller) syncLinkedHosts() {
	c.mu.Lock()
	socket := c.localSocket
	local := c.machines[""]
	c.mu.Unlock()
	if socket == "" || local == nil {
		return
	}
	st := local.model.State()
	up := map[string]bool{}
	for _, h := range st.Hosts {
		if h.Host != "" && h.Status == dc.HostUp {
			up[h.Host] = true
		}
	}
	c.mu.Lock()
	var toAdd []string
	for name := range up {
		if _, ok := c.machines[name]; !ok {
			toAdd = append(toAdd, name)
		}
	}
	c.mu.Unlock()
	for _, name := range toAdd {
		c.AttachMachine(name, name, HostTransport(socket, name))
	}
}

func (c *Controller) rebuild() {
	c.mu.Lock()
	connectedHosts := map[string]bool{}
	conns := make([]*machineConn, 0, len(c.machines))
	for h, mc := range c.machines {
		if h != "" {
			connectedHosts[h] = true
		}
		conns = append(conns, mc)
	}
	prompts := make(map[string]*dc.Prompt, len(c.prompts))
	for k, v := range c.prompts {
		prompts[k] = v
	}
	answered := make(map[string]bool, len(c.answered))
	for k, v := range c.answered {
		answered[k] = v
	}
	now := time.Now()
	snoozed := make(map[string]bool, len(c.snoozed))
	for k, until := range c.snoozed {
		if now.Before(until) {
			snoozed[k] = true
		}
	}
	c.mu.Unlock()

	sort.Slice(conns, func(i, j int) bool {
		if conns[i].host == "" || conns[j].host == "" {
			return conns[i].host == ""
		}
		return conns[i].host < conns[j].host
	})

	var rows []Row
	seenKeys := map[string]bool{}
	needsTotal := 0

	for _, mc := range conns {
		st := mc.model.State()
		for _, ag := range st.Agents {
			host := mc.host
			if host == "" && ag.Host != "" {
				if connectedHosts[ag.Host] {
					continue
				}
				host = ag.Host
			}
			key := rowKey(host, ag.Session, ag.Window)
			if seenKeys[key] {
				continue
			}
			seenKeys[key] = true
			item := matchItem(st.Items, ag, host, answered)
			if ag.Harness == "" && item == nil && ag.State != dc.AgentWorking && ag.State != dc.AgentNeedsInput && ag.State != dc.AgentErrored {
				continue
			}
			grp := appui.GroupOf(ag, item)
			if snoozed[key] && grp == appui.GroupNeeds {
				grp = appui.GroupQuiet
			}
			if grp == appui.GroupNeeds {
				needsTotal++
			}
			machine := mc.name
			if host != "" && mc.host == "" {
				machine = host
			}
			name := proto.AgentDisplayName(ag.Name, ag.Harness, ag.Cwd)
			r := Row{
				Key:       key,
				Host:      host,
				Machine:   machine,
				Session:   ag.Session,
				Window:    ag.Window,
				Workspace: ag.Workspace,
				Name:      name,
				Harness:   ag.Harness,
				Group:     grp,
				State:     ag.State,
				StateAt:   ag.StateAt,
				Preview:   rowPreview(ag, item),
				Item:      item,
				Prompt:    prompts[key],
				Agent:     ag,
			}
			rows = append(rows, r)
		}
		for i := range st.Items {
			it := st.Items[i]
			host := mc.host
			if host == "" && it.Host != "" {
				if connectedHosts[it.Host] {
					continue
				}
				host = it.Host
			}
			if !appui.NeedsItem(&it) || answered[answeredKey(host, it.ID)] {
				continue
			}
			if it.Window == "" {
				continue
			}
			key := rowKey(host, it.Session, it.Window)
			if seenKeys[key] {
				continue
			}
			seenKeys[key] = true
			grp := appui.GroupNeeds
			if snoozed[key] {
				grp = appui.GroupQuiet
			} else {
				needsTotal++
			}
			machine := mc.name
			if host != "" && mc.host == "" {
				machine = host
			}
			name := proto.AgentDisplayName(it.Name, it.Harness, "")
			itemCopy := it
			rows = append(rows, Row{
				Key:     key,
				Host:    host,
				Machine: machine,
				Session: it.Session,
				Window:  it.Window,
				Name:    name,
				Harness: it.Harness,
				Group:   grp,
				State:   dc.AgentNeedsInput,
				StateAt: it.Since,
				Preview: it.Summary,
				Item:    &itemCopy,
				Prompt:  prompts[key],
			})
		}
	}

	sort.SliceStable(rows, func(i, j int) bool {
		if rows[i].Group != rows[j].Group {
			return rows[i].Group < rows[j].Group
		}
		return rows[i].StateAt > rows[j].StateAt
	})

	c.post(func() {
		c.Rows.Set(rows)
		c.NeedsCount.Set(needsTotal)
		sel := c.Selected.Peek()
		found := false
		for _, r := range rows {
			if r.Key == sel {
				found = true
				break
			}
		}
		if !found && len(rows) > 0 {
			c.Select(rows[0].Key)
		} else if found {
			c.ensureConversation(sel)
		}
		if c.OnChange != nil {
			c.OnChange()
		}
	})
}

func rowKey(host, session, window string) string {
	return host + "\x00" + session + "\x00" + window
}

func answeredKey(host, itemID string) string {
	return host + "\x00" + itemID
}

func matchItem(items []dc.AttentionItem, ag dc.Agent, host string, answered map[string]bool) *dc.AttentionItem {
	for i := range items {
		it := &items[i]
		if !appui.NeedsItem(it) || answered[answeredKey(host, it.ID)] {
			continue
		}
		if it.Session == ag.Session && it.Window == ag.Window && (it.Host == ag.Host || (host != "" && it.Host == "")) {
			cp := *it
			return &cp
		}
	}
	return nil
}

func rowPreview(ag dc.Agent, it *dc.AttentionItem) string {
	if it != nil && strings.TrimSpace(it.Summary) != "" {
		return strings.TrimSpace(it.Summary)
	}
	if strings.TrimSpace(ag.Message) != "" {
		return strings.TrimSpace(ag.Message)
	}
	if ag.Meta != nil {
		if s, ok := ag.Meta["now"].(string); ok && strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	switch ag.State {
	case dc.AgentNeedsInput:
		return "Waiting for your answer."
	case dc.AgentWorking:
		return "Working on the task."
	case dc.AgentErrored:
		return "Stopped with an error."
	default:
		return "Ready for the next step."
	}
}

// Select focuses an agent row, resets the option selection, and fetches its
// conversation and prompt.
func (c *Controller) Select(key string) {
	c.Selected.Set(key)
	c.SelectedOption.Set(0)
	c.StatusText.Set("")
	c.mu.Lock()
	conv := c.convs[key]
	var blocks []appui.Block
	if conv != nil {
		blocks = conv.Blocks()
	}
	c.mu.Unlock()
	c.Blocks.Set(blocks)
	c.ensureConversation(key)
}

// SelectedRow returns the currently selected Row, if any.
func (c *Controller) SelectedRow() (Row, bool) {
	key := c.Selected.Get()
	for _, r := range c.Rows.Get() {
		if r.Key == key {
			return r, true
		}
	}
	return Row{}, false
}

func (c *Controller) selectedRowPeek() (Row, bool) {
	key := c.Selected.Peek()
	for _, r := range c.Rows.Peek() {
		if r.Key == key {
			return r, true
		}
	}
	return Row{}, false
}

// SetSeedConversation sets preloaded conversation entries for an agent key.
// Used when rendering or testing without waiting on a disk transcript file.
func (c *Controller) SetSeedConversation(key string, entries []appui.Entry) {
	c.mu.Lock()
	conv := c.convs[key]
	if conv == nil {
		conv = &appui.Conversation{}
		c.convs[key] = conv
	}
	conv.Take(appui.Page{Entries: entries, Reset: true})
	blocks := conv.Blocks()
	c.mu.Unlock()
	if c.Selected.Peek() == key {
		c.Blocks.Set(blocks)
	}
}

func (c *Controller) ensureConversation(key string) {
	row, ok := c.findRowPeek(key)
	if !ok {
		return
	}
	c.mu.Lock()
	mc := c.machines[row.Host]
	if mc == nil {
		mc = c.machines[""]
	}
	if mc == nil || c.loading[key] {
		c.mu.Unlock()
		return
	}
	st := mc.model.State()
	mark := st.Mark(row.Window)
	conv := c.convs[key]
	if conv != nil && conv.Loaded() && mark != 0 && c.marks[key] == mark {
		c.mu.Unlock()
		return
	}
	after := ""
	if conv != nil && conv.Loaded() {
		after = conv.Cursor()
	}
	c.loading[key] = true
	c.mu.Unlock()

	go func() {
		page, err := mc.model.Transcript(row.Session, row.Window, after, "")
		var pk *dc.Prompt
		if row.Group == appui.GroupNeeds && (row.Item == nil || row.Item.RequestID == "") {
			if p, perr := mc.remote.Peek(row.Session, row.Window); perr == nil && p.Found {
				pk = &p
			}
		}
		c.mu.Lock()
		c.loading[key] = false
		if err == nil {
			cv := c.convs[key]
			if cv == nil {
				cv = &appui.Conversation{}
				c.convs[key] = cv
			}
			if len(page.Entries) > 0 || !cv.Loaded() {
				cv.Take(page)
			}
			c.marks[key] = mark
		}
		if pk != nil {
			c.prompts[key] = pk
		}
		var blocks []appui.Block
		if cv := c.convs[key]; cv != nil {
			blocks = cv.Blocks()
		}
		c.mu.Unlock()

		c.post(func() {
			if c.Selected.Peek() == key {
				c.Blocks.Set(blocks)
			}
			if pk != nil {
				c.rebuild()
			}
		})
	}()
}

func (c *Controller) findRowPeek(key string) (Row, bool) {
	for _, r := range c.Rows.Peek() {
		if r.Key == key {
			return r, true
		}
	}
	return Row{}, false
}

// QuestionOptions returns the choices for a pending question or approval card.
func QuestionOptions(r Row) []string {
	if r.Item != nil {
		if len(r.Item.Options) > 0 {
			return r.Item.Options
		}
		if r.Item.RequestID != "" && (r.Item.Kind == dc.AttentionApproval || r.Item.Kind == dc.AttentionPlan) {
			return []string{"once", "always", "deny"}
		}
	}
	if r.Prompt != nil && len(r.Prompt.Options) > 0 {
		out := make([]string, len(r.Prompt.Options))
		for i, o := range r.Prompt.Options {
			out[i] = o.Label
		}
		return out
	}
	if r.Prompt != nil && len(r.Prompt.Actions) > 0 {
		return r.Prompt.Actions
	}
	return nil
}

// OptionLabel turns an approval or ask option token into simple English.
func OptionLabel(opt string) string {
	switch opt {
	case "once", "approve":
		return "Allow once"
	case "always", "approve_always":
		return "Allow always"
	case "deny":
		return "Deny"
	}
	return opt
}

// ErrQuestionChanged is returned when the question or approval on the daemon
// changed between what the person saw and when they clicked to answer.
var ErrQuestionChanged = errors.New("This question changed. Look at it again.")

// QuestionID returns a stable identifier for the pending approval, ask, or
// prompt currently shown on r, or empty when none is pending.
func QuestionID(r Row) string {
	if r.Item != nil && r.Item.RequestID != "" {
		return "req:" + r.Item.RequestID
	}
	if r.Prompt != nil && r.Prompt.PromptID != "" {
		return "prompt:" + r.Prompt.PromptID
	}
	if r.Item != nil && r.Item.ID != "" {
		return "item:" + r.Item.ID
	}
	return ""
}

// QuestionMultiChoice reports whether a pending question accepts multiple
// selected options before submission.
func QuestionMultiChoice(r Row) bool {
	if r.Item != nil && strings.Contains(strings.ToLower(r.Item.Kind), "multi") {
		return true
	}
	if r.Prompt != nil && strings.Contains(strings.ToLower(r.Prompt.Kind), "multi") {
		return true
	}
	return false
}

// QuestionAcceptsFreeText reports whether a pending question accepts a free
// text answer instead of fixed choice buttons.
func QuestionAcceptsFreeText(r Row, opts []string) bool {
	if len(opts) > 0 {
		return false
	}
	if r.Item != nil && r.Item.Kind == dc.AttentionAsk && r.Item.RequestID != "" {
		return true
	}
	return r.Prompt != nil && r.Prompt.Answerable && len(r.Prompt.Options) == 0 && len(r.Prompt.Actions) == 0
}

func validateAnswer(row Row, choice string, idx int) (string, int, error) {
	opts := QuestionOptions(row)
	isApproval := row.Item != nil && (row.Item.Kind == dc.AttentionApproval || row.Item.Kind == dc.AttentionPlan)
	if len(opts) > 0 {
		if QuestionMultiChoice(row) && strings.TrimSpace(choice) != "" {
			return strings.TrimSpace(choice), idx, nil
		}
		if choice != "" {
			found := slices.Index(opts, choice)
			if found < 0 {
				return "", -1, fmt.Errorf("unknown answer option %q", choice)
			}
			return choice, found, nil
		}
		if idx < 0 || idx >= len(opts) {
			return "", -1, fmt.Errorf("answer option index %d is out of range", idx)
		}
		return opts[idx], idx, nil
	}
	if isApproval {
		return "", -1, errors.New("approval has no valid options")
	}
	freeText := strings.TrimSpace(choice)
	if freeText == "" {
		return "", -1, errors.New("answer text is empty")
	}
	acceptsFreeText := (row.Item != nil && row.Item.Kind == dc.AttentionAsk && row.Item.RequestID != "") ||
		(row.Prompt != nil && row.Prompt.Answerable && len(row.Prompt.Options) == 0 && len(row.Prompt.Actions) == 0)
	if !acceptsFreeText {
		return "", -1, fmt.Errorf("this question does not accept free text %q", choice)
	}
	return freeText, -1, nil
}

// OpenInbox switches Agents to the Needs-you triage list and selects the
// highest-priority waiting agent across all machines.
func (c *Controller) OpenInbox() {
	c.ViewMode.Set("list")
	c.Filter.Set("needs")
	c.Query.Set("")
	c.ActiveTab.Set("conversation")
	for _, r := range c.Rows.Peek() {
		if r.Group == appui.GroupNeeds {
			c.Select(r.Key)
			break
		}
	}
	c.Open.Set(true)
}

// OpenMachine opens Agents focused on the agents running on host.
func (c *Controller) OpenMachine(host string) {
	c.ViewMode.Set("list")
	c.Filter.Set("all")
	c.GroupBy.Set("machine")
	c.Query.Set(host)
	c.ActiveTab.Set("conversation")
	q := strings.ToLower(strings.TrimSpace(host))
	for _, r := range c.Rows.Peek() {
		if strings.EqualFold(r.Host, q) || strings.EqualFold(r.Machine, q) {
			c.Select(r.Key)
			break
		}
	}
	c.Open.Set(true)
}

// MultiMachine reports whether the current fleet spans more than one machine.
func (c *Controller) MultiMachine() bool {
	rows := c.Rows.Get()
	first := ""
	for i, r := range rows {
		m := r.Machine
		if m == "" {
			m = r.Host
		}
		if i == 0 {
			first = m
			continue
		}
		if m != first {
			return true
		}
	}
	return false
}

// AdvanceNextNeeds selects the next waiting agent other than excludeKey and
// reports whether one was found.
func (c *Controller) AdvanceNextNeeds(excludeKey string) bool {
	for _, r := range c.Rows.Peek() {
		if r.Group == appui.GroupNeeds && r.Key != excludeKey {
			c.Select(r.Key)
			return true
		}
	}
	return false
}

// AnswerSelected sends the chosen option for the selected agent's pending
// question or approval to the machine that owns the pane (local or remote).
func (c *Controller) AnswerSelected(done func(error)) {
	row, ok := c.selectedRowPeek()
	if !ok {
		if done != nil {
			done(fmt.Errorf("no agent is selected"))
		}
		return
	}
	c.mu.Lock()
	expectedID := c.shownQuestionID
	c.mu.Unlock()
	if expectedID == "" {
		expectedID = QuestionID(row)
	}
	opts := QuestionOptions(row)
	idx := c.SelectedOption.Peek()
	choice := ""
	if idx >= 0 && idx < len(opts) {
		choice = opts[idx]
	}
	c.AnswerRowWithID(row.Key, expectedID, choice, idx, done)
}

// AnswerRow sends choice (at index idx) for the agent identified by key to the
// machine that owns the pane. An unknown choice returns an error and sends
// nothing.
func (c *Controller) AnswerRow(key, choice string, idx int, done func(error)) {
	row, ok := c.findRowPeek(key)
	if !ok {
		err := errors.New("agent is no longer waiting")
		c.failAnswer(err, done)
		return
	}
	c.AnswerRowWithID(key, QuestionID(row), choice, idx, done)
}

// AnswerRowWithID sends choice for key only if the pending question or
// approval still matches expectedID. If the question changed since it was
// shown, it refuses with ErrQuestionChanged and sends nothing.
func (c *Controller) AnswerRowWithID(key, expectedID, choice string, idx int, done func(error)) {
	row, ok := c.findRowPeek(key)
	if !ok {
		err := ErrQuestionChanged
		if expectedID == "" {
			err = errors.New("agent is no longer waiting")
		}
		c.failAnswer(err, done)
		return
	}
	if expectedID != "" && QuestionID(row) != expectedID {
		c.failAnswer(ErrQuestionChanged, done)
		return
	}
	resolvedChoice, resolvedIdx, err := validateAnswer(row, choice, idx)
	if err != nil {
		c.failAnswer(err, done)
		return
	}
	c.answerRow(row, expectedID, resolvedChoice, resolvedIdx, done)
}

func (c *Controller) failAnswer(err error, done func(error)) {
	c.post(func() {
		c.StatusErr.Set(true)
		c.StatusText.Set(err.Error())
		if c.Notify != nil {
			c.Notify(err.Error())
		}
		if done != nil {
			done(err)
		}
	})
}

func (c *Controller) answerRow(row Row, expectedID, choice string, idx int, done func(error)) {
	c.mu.Lock()
	mc := c.machines[row.Host]
	if mc == nil {
		mc = c.machines[""]
	}
	c.mu.Unlock()
	if mc == nil {
		c.failAnswer(fmt.Errorf("the machine %s is not connected", row.Machine), done)
		return
	}
	c.Sending.Set(true)
	go func() {
		if expectedID != "" {
			if err := mc.model.Refresh(); err == nil {
				st := mc.model.State()
				c.mu.Lock()
				answered := make(map[string]bool, len(c.answered))
				for k, v := range c.answered {
					answered[k] = v
				}
				pk := c.prompts[row.Key]
				c.mu.Unlock()
				liveItem := matchItem(st.Items, dc.Agent{Host: row.Host, Session: row.Session, Window: row.Window}, row.Host, answered)
				liveRow := row
				liveRow.Item = liveItem
				liveRow.Prompt = pk
				if QuestionID(liveRow) != expectedID {
					c.post(func() {
						c.Sending.Set(false)
						c.StatusErr.Set(true)
						c.StatusText.Set(ErrQuestionChanged.Error())
						if c.Notify != nil {
							c.Notify(ErrQuestionChanged.Error())
						}
						c.rebuild()
						if done != nil {
							done(ErrQuestionChanged)
						}
					})
					return
				}
				row = liveRow
			}
		}

		var err error
		switch {
		case row.Item != nil && row.Item.Kind == dc.AttentionAsk && row.Item.RequestID != "":
			err = mc.remote.AnswerAsk(*row.Item, choice)
		case row.Item != nil && row.Item.RequestID != "" && (row.Item.Kind == dc.AttentionApproval || row.Item.Kind == dc.AttentionPlan):
			err = mc.remote.ReplyApproval(*row.Item, choice, "")
		case row.Prompt != nil && row.Prompt.Answerable:
			action, val := "choose", strconv.Itoa(idx+1)
			if len(row.Prompt.Options) == 0 {
				if len(row.Prompt.Actions) > 0 {
					action, val = choice, ""
				} else {
					action, val = "text", choice
				}
			}
			_, err = mc.remote.Answer(row.Session, row.Window, dc.PromptAnswer{
				Action:   action,
				Value:    val,
				PromptID: row.Prompt.PromptID,
			})
		default:
			err = ErrQuestionChanged
		}
		if err != nil {
			if errors.Is(err, dc.ErrAnswerChanged) {
				err = ErrQuestionChanged
			}
		} else {
			if row.Item != nil && row.Item.ID != "" {
				c.mu.Lock()
				c.answered[answeredKey(row.Host, row.Item.ID)] = true
				delete(c.prompts, row.Key)
				c.mu.Unlock()
			}
			_ = mc.model.Refresh()
		}
		c.post(func() {
			c.Sending.Set(false)
			if err != nil {
				c.StatusErr.Set(true)
				c.StatusText.Set(err.Error())
				if c.Notify != nil {
					c.Notify(err.Error())
				}
			} else {
				c.StatusErr.Set(false)
				inConversation := c.Open.Peek() && c.Selected.Peek() == row.Key && c.ViewMode.Peek() == "list" && c.ActiveTab.Peek() == "conversation"
				msg := answerConfirmation(row.Name, choice, idx)
				c.rebuild()
				if c.Filter.Peek() == "needs" && c.Selected.Peek() == row.Key {
					c.AdvanceNextNeeds(row.Key)
				}
				c.StatusText.Set(msg)
				if c.Notify != nil && !inConversation {
					c.Notify(msg)
				}
			}
			if done != nil {
				done(err)
			}
		})
	}()
}

// SendMessageTo delivers text directly to the agent row identified by key via
// QueuePrompt on the machine that owns the agent.
func (c *Controller) SendMessageTo(key, text string) error {
	text = strings.TrimSpace(text)
	if text == "" {
		return fmt.Errorf("note text is empty")
	}
	row, ok := c.findRowPeek(key)
	if !ok {
		return fmt.Errorf("no agent matches the target")
	}
	c.mu.Lock()
	mc := c.machines[row.Host]
	if mc == nil {
		mc = c.machines[""]
	}
	c.mu.Unlock()
	if mc == nil {
		return fmt.Errorf("the machine %s is not connected", row.Machine)
	}
	_, err := mc.remote.QueuePrompt(dc.QueuedPrompt{
		Session: row.Session,
		Window:  row.Window,
		Text:    text,
	})
	if err == nil {
		_ = mc.model.Refresh()
	}
	return err
}

// RowState returns the single canonical label and proto.Status for an agent row.
// Every view (agents list, board, sidebar, pane header, tray) reads this state.
func RowState(r Row) (string, proto.Status) {
	switch r.Group {
	case appui.GroupNeeds:
		if r.State == dc.AgentErrored {
			return "Failed", proto.Failed
		}
		return "Needs you", proto.Waiting
	case appui.GroupWorking:
		return "Working", proto.Working
	case appui.GroupDone:
		return "Done", proto.Idle
	default:
		return "Quiet", proto.Idle
	}
}

// RowForPane reactively finds the agent row owning paneID on host.
func (c *Controller) RowForPane(host, paneID string) (Row, bool) {
	if paneID == "" {
		return Row{}, false
	}
	for _, r := range c.Rows.Get() {
		if r.Window == paneID && (host == "" && r.Host == "" || host != "" && r.Host == host) {
			return r, true
		}
	}
	return Row{}, false
}

// PaneState reactively returns the canonical label and status for paneID on host.
func (c *Controller) PaneState(host, paneID string) (string, proto.Status, bool) {
	r, ok := c.RowForPane(host, paneID)
	if !ok {
		return "", proto.Idle, false
	}
	lbl, st := RowState(r)
	return lbl, st, true
}

// PaneStatus reactively returns the canonical proto.Status for paneID on host.
func (c *Controller) PaneStatus(host, paneID string) (proto.Status, bool) {
	_, st, ok := c.PaneState(host, paneID)
	return st, ok
}

// FindAgentForSession returns the first agent on that machine in that session.
func (c *Controller) FindAgentForSession(host, session string) (Row, bool) {
	rows := c.Rows.Peek()
	for _, r := range rows {
		if r.Session == session && r.Host == host {
			return r, true
		}
	}
	return Row{}, false
}

// SendReply sends the composer text to the selected agent on its machine.
func (c *Controller) SendReply(done func(error)) {
	draft := c.ReplyText.Peek()
	text := strings.TrimSpace(draft)
	atts := c.Attachments.Peek()
	if text == "" && len(atts) == 0 {
		return
	}
	if len(atts) > 0 {
		var b strings.Builder
		if text != "" {
			b.WriteString(text)
			b.WriteString("\n")
		}
		for _, p := range atts {
			b.WriteString("[Attached: ")
			b.WriteString(p)
			b.WriteString("]\n")
		}
		text = strings.TrimSpace(b.String())
	}
	row, ok := c.selectedRowPeek()
	if !ok {
		return
	}
	c.mu.Lock()
	mc := c.machines[row.Host]
	c.mu.Unlock()
	if mc == nil {
		err := errors.New("The machine is offline. Reconnect before you send the reply.")
		c.replyResult(row, draft, atts, err)
		if done != nil {
			done(err)
		}
		return
	}
	c.StatusErr.Set(false)
	c.StatusText.Set("Sending reply to " + row.Name + "…")
	c.ReplyText.Set("")
	c.Attachments.Set(nil)
	c.AttachOpen.Set(false)
	c.queueReply(func() error {
		_, err := mc.remote.QueuePrompt(dc.QueuedPrompt{
			Session: row.Session,
			Window:  row.Window,
			Text:    text,
		})
		return err
	}, func(err error) {
		c.replyResult(row, draft, atts, err)
		if done != nil {
			done(err)
		}
		if err == nil && c.replyTail == nil {
			go func() { _ = mc.model.Refresh() }()
		}
	})
}

func (c *Controller) queueReply(send func() error, done func(error)) {
	prev := c.replyTail
	tail := make(chan struct{})
	c.replyTail = tail
	c.Sending.Set(true)
	go func() {
		if prev != nil {
			<-prev
		}
		err := send()
		c.post(func() {
			if c.replyTail == tail {
				c.replyTail = nil
				c.Sending.Set(false)
			}
			done(err)
		})
		close(tail)
	}()
}

func (c *Controller) replyResult(row Row, draft string, attachments []string, err error) {
	msg := "Queued reply for " + row.Name + "."
	if err != nil {
		msg = err.Error()
	}
	selected := c.Selected.Peek() == row.Key
	if selected {
		c.StatusErr.Set(err != nil)
		c.StatusText.Set(msg)
		if err != nil && c.ReplyText.Peek() == "" && len(c.Attachments.Peek()) == 0 {
			c.ReplyText.Set(draft)
			c.Attachments.Set(attachments)
		}
	}
	if c.Notify != nil && !(selected && c.Open.Peek() && c.ViewMode.Peek() == "list" && c.ActiveTab.Peek() == "conversation") {
		c.Notify(msg)
	}
}

// FilteredItems groups the controller's rows by appui.Group after applying
// query and filter ("all", "needs", "working").
func FilteredItems(rows []Row, query, filter string) []listItem {
	q := strings.ToLower(strings.TrimSpace(query))
	var byGroup [4][]Row
	for _, r := range rows {
		if filter == "needs" && r.Group != appui.GroupNeeds {
			continue
		}
		if filter == "working" && r.Group != appui.GroupWorking {
			continue
		}
		if q != "" {
			hay := strings.ToLower(r.Name + " " + r.Session + " " + r.Machine + " " + r.Preview + " " + r.Harness)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		g := int(r.Group)
		if g < 0 || g >= len(byGroup) {
			g = int(appui.GroupQuiet)
		}
		byGroup[g] = append(byGroup[g], r)
	}
	titles := [4]string{"Needs you", "Working", "Done", "Quiet"}
	var out []listItem
	for g, list := range byGroup {
		if len(list) == 0 {
			continue
		}
		out = append(out, listItem{header: titles[g], count: len(list), group: appui.Group(g)})
		for i := range list {
			cp := list[i]
			out = append(out, listItem{group: appui.Group(g), row: &cp})
		}
	}
	return out
}

func parseTimestamp(ts int64) (time.Time, bool) {
	if ts <= 0 {
		return time.Time{}, false
	}
	var t time.Time
	switch {
	case ts < 1e12:
		t = time.Unix(ts, 0)
	case ts < 1e15:
		t = time.UnixMilli(ts)
	default:
		t = time.Unix(0, ts)
	}
	if t.Year() < 2020 {
		return time.Time{}, false
	}
	d := time.Since(t)
	if d < -24*time.Hour || d > 3650*24*time.Hour {
		return time.Time{}, false
	}
	return t, true
}

func formatAge(ts int64) string {
	t, ok := parseTimestamp(ts)
	if !ok {
		return ""
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d.Minutes())) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d.Hours())) + "h"
	default:
		return strconv.Itoa(int(d.Hours()/24)) + "d"
	}
}

func formatClock(ts int64) string {
	t, ok := parseTimestamp(ts)
	if !ok {
		return ""
	}
	return t.Format("15:04")
}

func harnessLabel(harness string) string {
	return proto.HarnessDisplayName(harness)
}

func answerConfirmation(name, choice string, idx int) string {
	if idx >= 0 {
		choice = OptionLabel(choice)
	}
	choice = strings.Join(strings.Fields(choice), " ")
	if len([]rune(choice)) > 80 {
		choice = string([]rune(choice)[:79]) + "…"
	}
	return "Sent “" + choice + "” to " + name + "."
}
