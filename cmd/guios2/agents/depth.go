package agents

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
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
	Path    string          `json:"path"`
	Format  string          `json:"format"`
}

// HumanMail is one message addressed to the human in a session's mailbox.
type HumanMail struct {
	ID        uint64 `json:"id"`
	Host      string `json:"-"`
	Session   string `json:"-"`
	From      string `json:"from"`
	FromLabel string `json:"from_label"`
	Subject   string `json:"subject"`
	Text      string `json:"text"`
	SentAt    int64  `json:"sent_at"`
	ReadAt    int64  `json:"read_at"`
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
		c.ArtifactsErr.Set("Daemon is not connected.")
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
// connected sessions on local and linked machines.
func (c *Controller) LoadHumanMail() {
	rows := c.Rows.Peek()
	type target struct{ host, sess string }
	seen := map[target]bool{}
	var targets []target
	for _, r := range rows {
		t := target{r.Host, r.Session}
		if r.Session != "" && !seen[t] {
			seen[t] = true
			targets = append(targets, t)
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
				"to":      "human",
				"peek":    true,
			}, &out); err != nil {
				continue
			}
			for _, m := range out.Messages {
				m.Host = t.host
				m.Session = t.sess
				all = append(all, m)
			}
		}
		c.post(func() {
			c.MailLoading.Set(false)
			c.MailItems.Set(all)
		})
	}()
}

// SendHumanMailReply sends a reply to a mail sender through send-agent-message.
func (c *Controller) SendHumanMailReply(host, sess, to, body string) {
	body = strings.TrimSpace(body)
	if body == "" || sess == "" {
		return
	}
	rem := c.Remote(host)
	if rem == nil {
		c.MailErr.Set("Daemon is not connected.")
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

func (c *Controller) boardView() {
	ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(detailHead, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(icBoard).Style(s.Width(17), s.Height(17), s.TextColor(theme.AccentText))
			ui.Text("Agents board").Style(detailTitle, s.TextColor(theme.Text), s.Grow(1))
			ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
				Label("Back to list").OnClick(func() { c.ViewMode.Set("list") }).
				Children(func() { ui.Text("List view") })
		})
		ui.Dynamic(func() {
			rows := c.Rows.Get()
			cols := []struct {
				title string
				group appui.Group
				col   func() s.Color
			}{
				{"Needs you", appui.GroupNeeds, theme.Need},
				{"Working", appui.GroupWorking, theme.AccentText},
				{"Done", appui.GroupDone, theme.Ok},
			}
			ui.Row().Style(s.Direction(s.Horizontal), s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(16), s.Gap(12)).Children(func() {
				for _, col := range cols {
					grp := col
					var items []Row
					for _, r := range rows {
						if r.Group == grp.group {
							items = append(items, r)
						}
					}
					ui.Column().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Radius(10),
						s.Background(theme.Well), s.BorderWidth(1), s.BorderColor(theme.Line), s.Padding(12), s.Gap(8)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(6)).Children(func() {
							ui.Text(grp.title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(grp.col), s.Grow(1))
							ui.Text(strconv.Itoa(len(items))).Style(s.FontSize(12), s.TextColor(theme.Text3))
						})
						ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
							if len(items) == 0 {
								ui.Text("None").Style(s.FontSize(12), s.TextColor(theme.Text4))
								return
							}
							ui.Column().Style(s.Gap(8), s.Width(s.Fill)).Children(func() {
								for _, item := range items {
									r := item
									ui.Column().Style(s.Padding(10, 12), s.Gap(4), s.Radius(9), s.Background(theme.Pane),
										s.BorderWidth(1), s.BorderColor(theme.Line), s.Cursor(s.CursorPointer)).
										Role(ui.RoleButton).Label("Board card " + r.Name).
										OnClick(func() {
											c.Select(r.Key)
											c.ViewMode.Set("list")
										}).Children(func() {
										ui.Text(r.Name).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.SingleLine(true), s.Ellipsis("…"))
										ui.Text(r.Session+" · "+r.Machine).Style(s.FontSize(11.5), s.TextColor(theme.Text3), s.SingleLine(true), s.Ellipsis("…"))
										if r.Preview != "" {
											ui.Text(r.Preview).Style(s.FontSize(12), s.TextColor(theme.Text2), s.MaxLines(2), s.Ellipsis("…"))
										}
									})
								}
							})
						})
					})
				}
			})
		})
	})
}

func (c *Controller) mailView() {
	ui.Column().Style(detailPane, s.Background(theme.Pane), s.BorderColor(theme.Line)).Children(func() {
		ui.Row().Style(detailHead, s.BorderWidth(0, 0, 1, 0), s.BorderColor(theme.Line)).Children(func() {
			ui.Icon(icMail).Style(s.Width(17), s.Height(17), s.TextColor(theme.AccentText))
			ui.Text("Human mail").Style(detailTitle, s.TextColor(theme.Text), s.Grow(1))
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
				ui.Column().Style(s.Padding(16, 20), s.Gap(10), s.Width(s.Fill)).Children(func() {
					for _, m := range msgs {
						msg := m
						ui.Column().Style(s.Padding(12, 14), s.Gap(6), s.Radius(10), s.Background(theme.Well),
							s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
							sender := msg.FromLabel
							if sender == "" {
								sender = msg.From
							}
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.Text(sender).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
								ui.Text(msg.Session).Style(s.FontSize(12), s.TextColor(theme.Text3))
								ui.Box().Style(s.Grow(1))
								if ts := formatClock(msg.SentAt); ts != "" {
									ui.Text(ts).Style(s.FontSize(12), s.TextColor(theme.Text4))
								}
							})
							if msg.Subject != "" {
								ui.Text(msg.Subject).Style(s.FontSize(13), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
							}
							ui.Text(msg.Text).Style(s.FontSize(13), s.LineHeight(1.45), s.TextColor(theme.Text2))
							ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
								ui.TextInputBase(c.MailReply).
									Placeholder("Reply to "+msg.From+"…").
									Style(s.Grow(1), s.MinWidth(0), s.Padding(5, 8), s.Radius(6),
										s.Background(theme.Pane), s.BorderWidth(1), s.BorderColor(theme.Line2),
										s.FontSize(12.5), s.TextColor(theme.Text))
								ui.ButtonBase().Style(newBtn, s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.AccentText)).
									Label("Reply mail " + msg.From).
									OnClick(func() {
										c.SendHumanMailReply(msg.Host, msg.Session, msg.From, c.MailReply.Peek())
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
			ui.Column().Style(s.Padding(20, 28), s.Gap(10), s.Width(s.Fill)).Children(func() {
				for _, art := range arts {
					a := art
					title := a.Title
					if title == "" {
						title = a.Kind
					}
					ui.Column().Style(s.Padding(12, 14), s.Gap(5), s.Radius(10), s.Background(theme.Well),
						s.BorderWidth(1), s.BorderColor(theme.Line)).Children(func() {
						ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.Align(s.Center)).Children(func() {
							ui.Text(title).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.Grow(1))
							ui.Text(a.Kind).Style(s.FontSize(11.5), s.FontWeight(s.Medium), s.TextColor(theme.AccentText))
						})
						if a.Path != "" {
							ui.Text(a.Path).Style(s.Font(c.MonoFont), s.FontSize(12), s.TextColor(theme.Text3))
						}
						if len(a.Value) > 0 && string(a.Value) != "null" {
							val := string(a.Value)
							if len(val) > 300 {
								val = val[:300] + "…"
							}
							ui.Text(val).Style(s.Font(c.MonoFont), s.FontSize(12), s.TextColor(theme.Text2))
						}
					})
				}
			})
		})
	})
}
