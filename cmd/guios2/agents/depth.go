package agents

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

// Artifact is one entry returned by the daemon's artifact-list verb.
type Artifact struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Title   string          `json:"title"`
	At      int64           `json:"at"`
	Surface string          `json:"surface"`
	Open    bool            `json:"open"`
	Reason  string          `json:"reason"`
	Value   json.RawMessage `json:"value"`
	Doc     json.RawMessage `json:"doc"`
	Path    string          `json:"path"`
	Format  string          `json:"format"`
}

// HumanMail is one message addressed to the human in a session's mailbox.
type HumanMail struct {
	ID        uint64      `json:"id"`
	Host      string      `json:"-"`
	Machine   string      `json:"-"`
	Session   string      `json:"-"`
	From      string      `json:"from"`
	FromLabel string      `json:"from_label"`
	To        string      `json:"to"`
	ToLabel   string      `json:"to_label"`
	ReplyTo   uint64      `json:"reply_to"`
	Thread    uint64      `json:"thread"`
	Subject   string      `json:"subject"`
	Text      string      `json:"text"`
	SentAt    int64       `json:"sent_at"`
	ReadAt    int64       `json:"read_at"`
	Replies   []HumanMail `json:"-"`
}

// OpenViewMode switches the Agents workspace between "list", "board", "mail",
// and "archive".
func (c *Controller) OpenViewMode(mode string) {
	if mode == "" {
		mode = "list"
	}
	if c.ViewMode.Peek() == mode && mode != "list" {
		c.ViewMode.Set("list")
		return
	}
	c.ViewMode.Set(mode)
	if mode == "mail" {
		c.LoadHumanMail()
	}
}

// SnoozeRow hides a waiting agent for dur (default 15 minutes).
func (c *Controller) SnoozeRow(key string, dur time.Duration) {
	if key == "" {
		return
	}
	if dur <= 0 {
		dur = 15 * time.Minute
	}
	c.mu.Lock()
	c.snoozed[key] = time.Now().Add(dur)
	c.mu.Unlock()
	c.rebuild()
	c.StatusErr.Set(false)
	c.StatusText.Set("Snoozed for 15 minutes.")
}

// UnsnoozeRow restores a snoozed agent back to the main list.
func (c *Controller) UnsnoozeRow(key string) {
	c.mu.Lock()
	delete(c.snoozed, key)
	c.mu.Unlock()
	c.rebuild()
}

// MarkAllDoneRead marks all completed rows as read in the local archive.
func (c *Controller) MarkAllDoneRead() {
	rows := c.Rows.Peek()
	c.mu.Lock()
	count := 0
	for _, r := range rows {
		if r.Group == appui.GroupDone {
			c.readDone[r.Key] = true
			count++
		}
	}
	c.mu.Unlock()
	c.StatusErr.Set(false)
	c.StatusText.Set(fmt.Sprintf("Marked %d done agents as read.", count))
}

// MarkSelectedDoneRead marks the currently selected agent as read.
func (c *Controller) MarkSelectedDoneRead() {
	row, ok := c.SelectedRow()
	if !ok {
		return
	}
	c.mu.Lock()
	c.readDone[row.Key] = true
	c.mu.Unlock()
	c.StatusErr.Set(false)
	c.StatusText.Set("Marked " + row.Name + " as read.")
}

// SelectNextInGroup selects the next agent row matching grp after the current
// selection, wrapping around.
func (c *Controller) SelectNextInGroup(grp appui.Group) (Row, bool) {
	rows := c.Rows.Peek()
	var matching []Row
	for _, r := range rows {
		if r.Group == grp {
			matching = append(matching, r)
		}
	}
	if len(matching) == 0 {
		return Row{}, false
	}
	cur := c.Selected.Peek()
	idx := 0
	for i, r := range matching {
		if r.Key == cur {
			idx = (i + 1) % len(matching)
			break
		}
	}
	chosen := matching[idx]
	c.Select(chosen.Key)
	return chosen, true
}

// StepSelection moves agent selection forward or backward across all rows.
func (c *Controller) StepSelection(delta int) (Row, bool) {
	rows := c.Rows.Peek()
	if len(rows) == 0 {
		return Row{}, false
	}
	cur := c.Selected.Peek()
	idx := 0
	for i, r := range rows {
		if r.Key == cur {
			idx = i
			break
		}
	}
	next := (idx + delta) % len(rows)
	if next < 0 {
		next += len(rows)
	}
	chosen := rows[next]
	c.Select(chosen.Key)
	return chosen, true
}

// SelectLatestMessage selects the agent with the newest activity timestamp.
func (c *Controller) SelectLatestMessage() (Row, bool) {
	rows := c.Rows.Peek()
	if len(rows) == 0 {
		return Row{}, false
	}
	best := rows[0]
	for _, r := range rows[1:] {
		if r.StateAt > best.StateAt {
			best = r
		}
	}
	c.Select(best.Key)
	return best, true
}

// CycleSort cycles the agents list filter view.
func (c *Controller) CycleSort() string {
	order := []string{"all", "needs", "working", "done"}
	cur := c.Filter.Peek()
	next := order[0]
	for i, v := range order {
		if v == cur {
			next = order[(i+1)%len(order)]
			break
		}
	}
	c.Filter.Set(next)
	return next
}

// StepGrouping cycles how agents are grouped (state, session, machine).
func (c *Controller) StepGrouping() string {
	order := []string{"state", "session", "machine"}
	cur := c.GroupBy.Peek()
	next := order[0]
	for i, v := range order {
		if v == cur {
			next = order[(i+1)%len(order)]
			break
		}
	}
	c.GroupBy.Set(next)
	c.StatusErr.Set(false)
	c.StatusText.Set("Grouped by " + next + ".")
	return next
}

// ToggleMarkSelected toggles bulk-selection mark on the selected agent row.
func (c *Controller) ToggleMarkSelected() int {
	row, ok := c.SelectedRow()
	if !ok {
		return len(c.Marked.Peek())
	}
	cur := slices.Clone(c.Marked.Peek())
	if i := slices.Index(cur, row.Key); i >= 0 {
		cur = slices.Delete(cur, i, i+1)
	} else {
		cur = append(cur, row.Key)
	}
	c.Marked.Set(cur)
	c.StatusErr.Set(false)
	if len(cur) == 0 {
		c.StatusText.Set("Cleared marked agents.")
	} else {
		c.StatusText.Set(fmt.Sprintf("%d marked.", len(cur)))
	}
	return len(cur)
}

// ToggleMarkAll marks all visible agents for bulk actions, or clears all marks
// when every visible agent is already marked.
func (c *Controller) ToggleMarkAll() int {
	rows := c.Rows.Peek()
	cur := c.Marked.Peek()
	allMarked := len(rows) > 0
	for _, r := range rows {
		if !slices.Contains(cur, r.Key) {
			allMarked = false
			break
		}
	}
	if allMarked {
		c.Marked.Set(nil)
		c.StatusErr.Set(false)
		c.StatusText.Set("Cleared marked agents.")
		return 0
	}
	next := make([]string, 0, len(rows))
	for _, r := range rows {
		next = append(next, r.Key)
	}
	c.Marked.Set(next)
	c.StatusErr.Set(false)
	c.StatusText.Set(fmt.Sprintf("%d marked.", len(next)))
	return len(next)
}

// ClearMarks clears all bulk-marked agents.
func (c *Controller) ClearMarks() {
	c.Marked.Set(nil)
	c.StatusText.Set("")
}

// SnoozeMarked snoozes every marked agent for 15 minutes and clears marks.
func (c *Controller) SnoozeMarked() {
	keys := slices.Clone(c.Marked.Peek())
	if len(keys) == 0 {
		return
	}
	c.mu.Lock()
	until := time.Now().Add(15 * time.Minute)
	for _, k := range keys {
		c.snoozed[k] = until
	}
	c.mu.Unlock()
	c.Marked.Set(nil)
	c.rebuild()
	c.StatusErr.Set(false)
	c.StatusText.Set(fmt.Sprintf("Snoozed %d marked agents.", len(keys)))
}

// FocusReply requests keyboard focus on the agent reply input field.
func (c *Controller) FocusReply() {
	c.ReplyFocusSeq.Set(c.ReplyFocusSeq.Peek() + 1)
}

// LoadMentionSuggestions reads up to 8 file names from dir for inline @mention
// suggestions in the composer.
func (c *Controller) LoadMentionSuggestions(dir string) {
	if dir == "" {
		c.MentionSuggestions.Set(nil)
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		c.MentionSuggestions.Set(nil)
		return
	}
	var out []string
	for _, e := range entries {
		name := e.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		out = append(out, name)
		if len(out) >= 8 {
			break
		}
	}
	c.MentionSuggestions.Set(out)
}

// AddAttachment attaches a file or image path to the next reply.
func (c *Controller) AddAttachment(filePath string) {
	filePath = strings.TrimSpace(filePath)
	if filePath == "" {
		return
	}
	cur := append([]string(nil), c.Attachments.Peek()...)
	for _, p := range cur {
		if p == filePath {
			return
		}
	}
	cur = append(cur, filePath)
	c.Attachments.Set(cur)
	c.AttachDraft.Set("")
}

// RemoveAttachment removes an attached file path from the reply draft.
func (c *Controller) RemoveAttachment(filePath string) {
	cur := c.Attachments.Peek()
	next := make([]string, 0, len(cur))
	for _, p := range cur {
		if p != filePath {
			next = append(next, p)
		}
	}
	c.Attachments.Set(next)
}

// InsertMention inserts an @file reference into the reply box.
func (c *Controller) InsertMention(ref string) {
	ref = strings.TrimSpace(strings.TrimPrefix(ref, "@"))
	if ref == "" {
		return
	}
	cur := c.ReplyText.Peek()
	if cur != "" && !strings.HasSuffix(cur, " ") {
		cur += " "
	}
	c.ReplyText.Set(cur + "@" + ref + " ")
	c.AttachDraft.Set("")
}

// LoadArtifacts fetches artifacts for the currently selected agent across local
// or remote daemons via artifact-list.
func (c *Controller) LoadArtifacts(r Row) {
	if r.Window == "" {
		c.Artifacts.Set(nil)
		return
	}
	rem := c.Remote(r.Host)
	if rem == nil {
		c.ArtifactsErr.Set("Daemon is not connected. Start the tuios daemon and try again.")
		return
	}
	c.ArtifactsLoading.Set(true)
	c.ArtifactsErr.Set("")
	go func() {
		var out struct {
			Artifacts []Artifact `json:"artifacts"`
		}
		err := rem.Call("artifact-list", map[string]any{"window": r.Window}, &out)
		c.post(func() {
			c.ArtifactsLoading.Set(false)
			if err != nil {
				c.ArtifactsErr.Set(err.Error())
				c.Artifacts.Set(nil)
				return
			}
			c.ArtifactsErr.Set("")
			c.Artifacts.Set(out.Artifacts)
		})
	}()
}

// LoadHumanMail reads unread and recent messages addressed to human across all
// connected sessions on local and linked machines, attaching human replies.
func (c *Controller) LoadHumanMail() {
	rows := c.Rows.Peek()
	type target struct{ host, machine, sess string }
	seen := map[[2]string]bool{}
	var targets []target
	for _, r := range rows {
		key := [2]string{r.Host, r.Session}
		if r.Session != "" && !seen[key] {
			seen[key] = true
			targets = append(targets, target{host: r.Host, machine: r.Machine, sess: r.Session})
		}
	}
	c.MailLoading.Set(true)
	c.MailErr.Set("")
	go func() {
		var all []HumanMail
		for _, t := range targets {
			rem := c.Remote(t.host)
			if rem == nil {
				continue
			}
			var out struct {
				Messages []HumanMail `json:"messages"`
			}
			if err := rem.Call("read-agent-messages", map[string]any{
				"session": t.sess,
				"peek":    true,
			}, &out); err != nil {
				continue
			}
			var inbox []HumanMail
			byID := map[uint64]int{}
			var replies []HumanMail
			for _, m := range out.Messages {
				m.Host = t.host
				m.Machine = t.machine
				m.Session = t.sess
				if m.To == "human" {
					byID[m.ID] = len(inbox)
					inbox = append(inbox, m)
				} else if m.From == "human" {
					replies = append(replies, m)
				}
			}
			for _, rep := range replies {
				if rep.ReplyTo != 0 {
					if idx, ok := byID[rep.ReplyTo]; ok {
						inbox[idx].Replies = append(inbox[idx].Replies, rep)
						continue
					}
				}
				matched := false
				for i := len(inbox) - 1; i >= 0; i-- {
					if (rep.Thread != 0 && inbox[i].Thread == rep.Thread) || inbox[i].From == rep.To {
						inbox[i].Replies = append(inbox[i].Replies, rep)
						matched = true
						break
					}
				}
				if !matched && len(inbox) > 0 {
					inbox[len(inbox)-1].Replies = append(inbox[len(inbox)-1].Replies, rep)
				}
			}
			all = append(all, inbox...)
		}
		c.post(func() {
			c.MailLoading.Set(false)
			c.MailItems.Set(all)
		})
	}()
}

// SendHumanMailReply sends a reply to a mail sender through send-agent-message.
func (c *Controller) SendHumanMailReply(host, sess, to, body string) {
	c.SendHumanMailReplyTo(host, sess, to, 0, body)
}

// SendHumanMailReplyTo sends a threaded reply to a specific mail message ID.
func (c *Controller) SendHumanMailReplyTo(host, sess, to string, replyTo uint64, body string) {
	body = strings.TrimSpace(body)
	if body == "" || sess == "" {
		return
	}
	rem := c.Remote(host)
	if rem == nil {
		c.MailErr.Set("Daemon is not connected. Start the tuios daemon and try again.")
		return
	}
	go func() {
		params := map[string]any{
			"session": sess,
			"from":    "human",
			"text":    body,
		}
		if to != "" {
			params["to"] = to
		}
		if replyTo != 0 {
			params["reply_to"] = replyTo
		}
		err := rem.CallHuman("send-agent-message", params, nil)
		c.post(func() {
			if err != nil {
				c.MailErr.Set(err.Error())
				return
			}
			c.MailReply.Set("")
			c.MailErr.Set("")
			c.StatusErr.Set(false)
			c.StatusText.Set("Sent mail reply.")
			c.LoadHumanMail()
		})
	}()
}

func sameBoardRow(a, b Row) bool {
	if a.Key != b.Key || a.Host != b.Host || a.Machine != b.Machine ||
		a.Session != b.Session || a.Name != b.Name || a.Group != b.Group ||
		a.State != b.State || a.Preview != b.Preview {
		return false
	}
	al, as := RowState(a)
	bl, bs := RowState(b)
	return al == bl && as == bs
}

type boardIndex struct {
	rows []Row
	idx  map[string]int
}

func (bi boardIndex) row(key string) Row {
	if i, ok := bi.idx[key]; ok && i >= 0 && i < len(bi.rows) {
		return bi.rows[i]
	}
	return Row{}
}

type boardCardMatch string

func (c *Controller) boardCard(key string, group appui.Group, index *ui.Memo[boardIndex]) {
	row := ui.NewMemoFunc(func() Row { return index.Get().row(key) }, sameBoardRow)
	ui.Box().Style(s.Width(s.Fill), s.Padding(0, 0, 8, 0)).Children(func() {
		ui.Row().Style(s.Direction(s.Horizontal), s.Width(s.Fill), s.Radius(9), s.Background(theme.Pane),
			s.BorderWidth(1), s.BorderColor(theme.Line), s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
			theme.MotionCardMoveStyle(boardCardMatch(key))).
			Role(ui.RoleButton).Label(func() string { return "Board card " + row.Get().Name }).
			OnClick(func() {
				c.Select(key)
				c.ViewMode.Set("list")
			}).Children(func() {
			if group == appui.GroupNeeds {
				ui.Box().Style(s.Width(3), s.Height(s.Fill), s.NoShrink(true), s.Background(func() s.Color {
					_, st := RowState(row.Get())
					if st == proto.Failed {
						return theme.Err()
					}
					return theme.Need()
				}))
			}
			ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(10, 12), s.Gap(5)).Children(func() {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
					ui.Text(func() string { return row.Get().Name }).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
					ui.Show(func() bool { return row.Get().Machine != "" }, func() {
						ui.Row().Style(s.Padding(1, 6), s.Radius(4), s.NoShrink(true), s.Background(func() s.Color {
							if row.Get().Host != "" {
								return theme.AccentSoft()
							}
							return theme.Fill()
						})).Children(func() {
							ui.Text(func() string { return row.Get().Machine }).Style(s.FontSize(10.5), s.FontWeight(s.Medium), s.SingleLine(true), s.TextColor(func() s.Color {
								if row.Get().Host != "" {
									return theme.AccentText()
								}
								return theme.Text3()
							}))
						})
					})
				})
				ui.Text(func() string { return row.Get().Session }).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
				ui.Show(func() bool { return row.Get().Preview != "" }, func() {
					ui.Text(func() string { return row.Get().Preview }).Style(s.FontSize(12), s.LineHeight(1.38), s.TextColor(theme.Text2), s.MaxLines(2), s.Ellipsis("…"))
				})
			})
		})
	})
}

func (c *Controller) boardView() {
	byKey := ui.NewMemoFunc(func() boardIndex {
		rows := c.Rows.Get()
		idx := make(map[string]int, len(rows))
		for i, r := range rows {
			idx[r.Key] = i
		}
		return boardIndex{rows: rows, idx: idx}
	}, func(_, _ boardIndex) bool { return false })
	cols := []struct {
		title string
		empty string
		group appui.Group
		col   func() s.Color
	}{
		{"Needs you", "No agents need you", appui.GroupNeeds, theme.Need},
		{"Working", "No active agents", appui.GroupWorking, theme.AccentText},
		{"Done", "No finished agents", appui.GroupDone, theme.Ok},
	}
	ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(detailHead, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(icBoard).Style(s.Width(17), s.Height(17), s.TextColor(theme.AccentText))
			ui.Text("Agents board").Style(detailTitle, s.TextColor(theme.Text), s.Grow(1))
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Back to list").OnClick(func() { c.ViewMode.Set("list") }).
				Children(func() { ui.Text("List view") })
		})
		ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(16), s.Gap(12)).Children(func() {
			for _, col := range cols {
				grp := col
				keys := ui.NewMemoFunc(func() []string {
					rows := c.Rows.Get()
					var out []string
					for _, r := range rows {
						if r.Group == grp.group {
							out = append(out, r.Key)
						}
					}
					return out
				}, slices.Equal)
				ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Radius(10),
					s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Padding(12), s.Gap(10), s.Overflow(s.Clip)).Children(func() {
					ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(8), s.NoShrink(true), s.MinWidth(0)).Children(func() {
						ui.Box().Style(s.Width(7), s.Height(7), s.Radius(3.5), s.NoShrink(true), s.Background(grp.col))
						ui.Text(grp.title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
						theme.CountBadge(func() string { return strconv.Itoa(len(keys.Get())) }, theme.Fill, theme.Text2)
					})
					ui.List(keys, func(k string) string { return k }, func(k string, _ ui.ListRow) {
						c.boardCard(k, grp.group, byKey)
					}).EstimatedRowHeight(96).Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Label(grp.title + " board").Children(func() {
						ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Padding(20, 12), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
							ui.Text(grp.empty).Style(s.FontSize(12), s.TextColor(theme.Text3), s.TextAlign(s.Center))
						})
					})
				})
			}
		})
	})
}

func (c *Controller) mailView() {
	ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(detailHead, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(icMail).Style(s.Width(17), s.Height(17), s.TextColor(theme.AccentText))
			ui.Text("Mail").Style(detailTitle, s.TextColor(theme.Text), s.Grow(1))
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Refresh mail").OnClick(c.LoadHumanMail).
				Children(func() { ui.Text("Refresh") })
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Back to list").OnClick(func() { c.ViewMode.Set("list") }).
				Children(func() { ui.Text("List view") })
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				if c.MailLoading.Get() {
					ui.Column().Style(s.Padding(28), s.Align(s.Center), s.Gap(8)).Children(func() {
						ui.Spinner()
						ui.Text("Loading mail…").Style(s.FontSize(13), s.TextColor(theme.Text3))
					})
					return
				}
				if errMsg := c.MailErr.Get(); errMsg != "" {
					ui.Text(errMsg).Style(s.Padding(20), s.FontSize(13), s.TextColor(theme.Err))
				}
				msgs := c.MailItems.Get()
				if len(msgs) == 0 {
					ui.Column().Style(s.Padding(32), s.Gap(6)).Children(func() {
						ui.Text("No mail for you").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
						ui.Text("Messages sent to human from local or remote agents appear here.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
					})
					return
				}
				ui.Column().Style(s.Padding(18, 24), s.Gap(12), s.Width(s.Fill)).Children(func() {
					for _, m := range msgs {
						msg := m
						draft := ui.NewSignal("")
						ui.Column().Style(s.Padding(14, 16), s.Gap(8), s.Radius(10), s.Background(theme.Well),
							s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
							sender := msg.FromLabel
							if sender == "" {
								sender = msg.From
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(sender).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
								meta := msg.Session
								if msg.Machine != "" {
									meta = msg.Session + " · " + msg.Machine
								}
								ui.Text(meta).Style(s.FontSize(12), s.TextColor(theme.Text3))
								ui.Box().Style(s.Grow(1))
								if len(msg.Replies) > 0 {
									ui.Row().Style(s.Padding(2, 8), s.Radius(99), s.Background(theme.OkSoft)).Children(func() {
										ui.Text("Replied").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.Ok))
									})
								} else {
									ui.Row().Style(s.Padding(2, 8), s.Radius(99), s.Background(theme.AccentSoft)).Children(func() {
										ui.Text("Awaiting reply").Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
									})
								}
								if ts := formatClock(msg.SentAt); ts != "" {
									ui.Text(ts).Style(s.FontSize(12), s.FontFeatures("tnum"), s.TextColor(theme.Text4))
								}
							})
							if msg.Subject != "" {
								ui.Text(msg.Subject).Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
							}
							ui.Text(msg.Text).Style(s.FontSize(13), s.LineHeight(1.48), s.TextColor(theme.Text2))
							for _, rep := range msg.Replies {
								r := rep
								ui.Row().Style(s.Direction(s.Horizontal), s.Margin(4, 0, 0, 10), s.Radius(8), s.Overflow(s.Clip),
									s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
									ui.Box().Style(s.Width(3), s.Height(s.Fill), s.Background(theme.Accent), s.NoShrink(true))
									ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Padding(8, 12), s.Gap(4)).Children(func() {
										ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
											ui.Text("You").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.AccentText))
											ui.Text("replied").Style(s.FontSize(11.5), s.TextColor(theme.Text3))
											ui.Box().Style(s.Grow(1))
											if ts := formatClock(r.SentAt); ts != "" {
												ui.Text(ts).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(theme.Text4))
											}
										})
										ui.Text(r.Text).Style(s.FontSize(12.5), s.LineHeight(1.45), s.TextColor(theme.Text))
									})
								})
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Margin(4, 0, 0, 0)).Children(func() {
								ui.TextInputBase(draft).
									Placeholder("Reply to "+sender+"…").
									Style(s.Grow(1), s.MinWidth(0), s.Padding(6, 10), s.Radius(7),
										s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line2),
										s.FontSize(12.5), s.TextColor(theme.Text))
								ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.AccentText)).
									Label("Reply mail " + msg.From).
									OnClick(func() {
										body := strings.TrimSpace(draft.Peek())
										if body == "" {
											body = strings.TrimSpace(c.MailReply.Peek())
										}
										c.SendHumanMailReplyTo(msg.Host, msg.Session, msg.From, msg.ID, body)
										draft.Set("")
									}).
									Children(func() { ui.Text("Reply") })
							})
						})
					}
				})
			})
		})
	})
}

func (c *Controller) archiveView() {
	ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(detailHead, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(icArchive).Style(s.Width(17), s.Height(17), s.TextColor(theme.Text2))
			ui.Text("Snoozed and done").Style(detailTitle, s.TextColor(theme.Text), s.Grow(1))
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Mark all done read").OnClick(c.MarkAllDoneRead).
				Children(func() { ui.Text("Mark all read") })
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Back to list").OnClick(func() { c.ViewMode.Set("list") }).
				Children(func() { ui.Text("List view") })
		})
		ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
			ui.Dynamic(func() {
				c.mu.Lock()
				snoozedCopy := map[string]time.Time{}
				for k, until := range c.snoozed {
					if time.Now().Before(until) {
						snoozedCopy[k] = until
					}
				}
				c.mu.Unlock()
				rows := c.Rows.Get()
				ui.Column().Style(s.Padding(16, 20), s.Gap(10), s.Width(s.Fill)).Children(func() {
					shown := 0
					for _, r := range rows {
						row := r
						_, isSnoozed := snoozedCopy[row.Key]
						if !isSnoozed && row.Group != appui.GroupDone {
							continue
						}
						shown++
						ui.Row().Style(s.Direction(s.Horizontal), s.Padding(12, 14), s.Gap(10), s.Radius(10),
							s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Align(s.Center)).Children(func() {
							ui.Column().Style(s.Grow(1), s.MinWidth(0), s.Gap(2)).Children(func() {
								ui.Text(row.Name).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
								ui.Text(row.Session+" · "+row.Machine).Style(s.FontSize(12), s.TextColor(theme.Text3))
							})
							if isSnoozed {
								ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.AccentText)).
									Label("Unsnooze " + row.Name).OnClick(func() { c.UnsnoozeRow(row.Key) }).
									Children(func() { ui.Text("Unsnooze") })
							}
						})
					}
					if shown == 0 {
						ui.Text("No snoozed or finished agents.").Style(s.FontSize(13), s.TextColor(theme.Text3))
					}
				})
			})
		})
	})
}

func (c *Controller) artifactsArea(r Row) {
	ui.ScrollView().Style(threadWrap).Children(func() {
		ui.Dynamic(func() {
			if c.ArtifactsLoading.Get() {
				ui.Column().Style(s.Padding(28), s.Align(s.Center), s.Gap(8)).Children(func() {
					ui.Spinner()
					ui.Text("Loading artifacts…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
				return
			}
			if errMsg := c.ArtifactsErr.Get(); errMsg != "" {
				ui.Column().Style(s.Padding(24), s.Gap(6)).Children(func() {
					ui.Text("Could not load artifacts").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
					ui.Text(errMsg).Style(s.FontSize(13), s.TextColor(theme.Text2))
				})
				return
			}
			arts := c.Artifacts.Get()
			if len(arts) == 0 {
				ui.Column().Style(s.Padding(28), s.Gap(6)).Children(func() {
					ui.Text("No artifacts yet").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
					ui.Text("Surfaces, files, and results produced by "+r.Name+" appear here.").Style(s.FontSize(12.5), s.TextColor(theme.Text3))
				})
				return
			}
			ui.Column().Style(s.Padding(20, 28), s.Gap(12), s.Width(s.Fill)).Children(func() {
				for _, art := range arts {
					a := art
					title := a.Title
					if title == "" {
						title = a.Kind
					}
					kindLabel := "Artifact"
					switch a.Kind {
					case "tml":
						kindLabel = "Interactive surface"
					case "screenshot":
						kindLabel = "Screenshot"
					default:
						if a.Kind != "" {
							kindLabel = a.Kind
						}
					}
					stateLabel := "Completed"
					stateBg, stateFg := theme.Fill, theme.Text3
					if a.Open {
						stateLabel = "Open"
						stateBg, stateFg = theme.OkSoft, theme.Ok
					} else if a.Reason != "" && a.Reason != "program" {
						stateLabel = "Closed · " + a.Reason
					}
					tsSec := a.At
					if tsSec > 1e12 {
						tsSec /= 1e9
					}
					summary := extractArtifactSummary(a.Doc)
					ui.Column().Style(s.Padding(14, 16), s.Gap(7), s.Radius(10), s.Background(theme.Well),
						s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(title).Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1), s.MinWidth(0), s.SingleLine(true), s.Ellipsis("…"))
							ui.Row().Style(s.Padding(2, 8), s.Radius(99), s.Background(theme.AccentSoft)).Children(func() {
								ui.Text(kindLabel).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
							})
							ui.Row().Style(s.Padding(2, 8), s.Radius(99), s.Background(stateBg)).Children(func() {
								ui.Text(stateLabel).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(stateFg))
							})
							if ts := formatClock(tsSec); ts != "" {
								ui.Text(ts).Style(s.FontSize(11.5), s.FontFeatures("tnum"), s.TextColor(theme.Text4))
							}
						})
						if summary != "" {
							ui.Text(summary).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(theme.Text2))
						}
						if a.Surface != "" {
							ui.Text("Surface "+a.Surface).Style(s.Font(c.MonoFont), s.FontSize(11.5), s.TextColor(theme.Text4))
						}
						if a.Path != "" {
							meta := a.Path
							if a.Format != "" {
								meta += " (" + a.Format + ")"
							}
							ui.Text(meta).Style(s.Font(c.MonoFont), s.FontSize(12), s.TextColor(theme.Text3))
						}
						if len(a.Value) > 0 && string(a.Value) != "null" {
							val := strings.Trim(string(a.Value), `"`)
							if len(val) > 300 {
								val = val[:300] + "…"
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center), s.Padding(7, 10), s.Radius(7), s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
								ui.Text("Result").Style(s.FontSize(11.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text3), s.NoShrink(true))
								ui.Text(val).Style(s.Font(c.MonoFont), s.FontSize(12), s.TextColor(theme.Text), s.Grow(1), s.MinWidth(0))
							})
						}
					})
				}
			})
		})
	})
}

func extractArtifactSummary(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var node struct {
		Text     string            `json:"text"`
		Children []json.RawMessage `json:"children"`
	}
	if err := json.Unmarshal(raw, &node); err != nil {
		return ""
	}
	if t := strings.TrimSpace(node.Text); t != "" {
		return t
	}
	for _, ch := range node.Children {
		if s := extractArtifactSummary(ch); s != "" {
			return s
		}
	}
	return ""
}
