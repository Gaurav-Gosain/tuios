package phone

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const (
	keptUnsent = "unsent"
	keptDrafts = "drafts"
)

type sendState string

const (
	sendDraft   sendState = "draft"
	sendWaits   sendState = "waits"
	sendGoing   sendState = "going"
	sendUnsure  sendState = "unsure"
	sendAsks    sendState = "asks"
	sendRefused sendState = "refused"
)

// Unsent is a message that did not reach its agent yet, as far as the app
// knows. The app keeps it on the device until the machine confirms it.
type Unsent struct {
	Comments []replyComment `json:"comments,omitempty"`
	Images   [][]byte       `json:"images,omitempty"`
	ID       string         `json:"id"`
	Machine  string         `json:"machine"`
	Session  string         `json:"session"`
	Window   string         `json:"window"`
	Title    string         `json:"title"`
	Harness  string         `json:"harness,omitempty"`
	Text     string         `json:"text"`
	At       int64          `json:"at"`
	State    sendState      `json:"state"`
	Daemon   string         `json:"daemon,omitempty"`
	SentAt   int64          `json:"sent_at,omitempty"`
	Why      string         `json:"why,omitempty"`
	Mail     bool           `json:"mail,omitempty"`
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
	mu   sync.Mutex
	view sync.Mutex
	list []Unsent
	keep func([]byte) error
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

func (o *outbox) sent(id string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	list := slices.DeleteFunc(slices.Clone(o.list), func(u Unsent) bool { return u.ID == id })
	if o.store(list) != nil {
		o.publish(list)
	}
}

func (a *App) loadKept() {
	a.out = &outbox{}
	if a.Hooks.Keep != nil {
		a.out.keep = func(data []byte) error { return a.Hooks.Keep(keptUnsent, data) }
	}
	if a.Hooks.Kept == nil {
		return
	}
	a.out.load(a.Hooks.Kept(keptUnsent))
	for _, u := range a.out.records() {
		if u.State == sendDraft {
			a.mediaFor(u.route()).load(u)
		}
	}
	a.loadNotes()
	a.loadTalks()
	var drafts map[string]string
	if json.Unmarshal(a.Hooks.Kept(keptDrafts), &drafts) == nil {
		for k, v := range drafts {
			a.drafts[k] = &v
		}
	}
	a.keptDrafts = drafts
}

const (
	draftSettle = 500 * time.Millisecond
	sendAgain   = 5 * time.Second
	sureFor     = 24 * time.Hour
)

func (a *App) draftsNow() map[string]string {
	out := map[string]string{}
	for k, d := range a.drafts {
		if strings.TrimSpace(*d) != "" {
			out[k] = *d
		}
	}
	for k, words := range a.flying {
		out[k] = joinWords(words, out[k])
	}
	return out
}

func joinWords(first, then string) string {
	switch {
	case strings.TrimSpace(first) == "":
		return then
	case strings.TrimSpace(then) == "":
		return first
	}
	return first + "\n" + then
}

func (a *App) keepDrafts(c *ui.Context) {
	if a.Hooks.Keep == nil {
		return
	}
	now := a.draftsNow()
	same := len(now) == len(a.keptDrafts)
	for k, v := range now {
		same = same && a.keptDrafts[k] == v
	}
	if same {
		a.draftsAt = time.Time{}
		return
	}
	if a.draftsAt.IsZero() {
		a.draftsAt = c.Now()
	}
	if left := draftSettle - c.Now().Sub(a.draftsAt); left > 0 && !a.draftsDue {
		c.After(left)
		return
	}
	data, err := json.Marshal(now)
	if err == nil && a.Hooks.Keep(keptDrafts, data) == nil {
		a.keptDrafts = now
	}
	a.draftsAt, a.draftsDue = time.Time{}, false
}

func (a *App) returnDraft(r Route, text string) {
	d := a.draft("thread-" + r.key())
	*d = joinWords(text, *d)
}

func (a *App) rescueDrafts() {
	for k, d := range a.drafts {
		rest, ok := strings.CutPrefix(k, "sheet-")
		if !ok || strings.TrimSpace(*d) == "" {
			continue
		}
		p := strings.Split(rest, "\x00")
		if len(p) != 4 || p[2] == "" {
			continue
		}
		m := a.machineOf(p[0])
		if m == nil || !m.Up() || a.sheet != nil && a.sheet.Key() == rest {
			continue
		}
		if slices.ContainsFunc(m.State.Items, func(it dc.AttentionItem) bool { return it.ID == p[3] }) {
			continue
		}
		a.returnDraft(Route{Machine: p[0], Session: p[1], Window: p[2]}, *d)
		delete(a.drafts, k)
	}
}

func (o *outbox) has(id string) bool {
	return slices.ContainsFunc(o.all(), func(u Unsent) bool { return u.ID == id })
}

func (a *App) sendText(r Route, ag *dc.Agent, text string) bool {
	return a.sendTextAs("phone-"+rand.Text(), r, ag, text)
}

func (a *App) sendTextAs(id string, r Route, ag *dc.Agent, text string) bool {
	text = strings.TrimSpace(text)
	if text == "" {
		return false
	}
	u := Unsent{ID: id, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness,
		Text: text, At: a.now().UnixNano(), State: sendWaits}
	if ag != nil {
		u.Harness = ag.Harness
	}
	u.Mail = u.Harness == ""
	if err := a.out.add(u); err != nil {
		a.toast, a.toastAt = "Not sent: the device cannot save the message. Your text stays in the message box.", a.now()
		return false
	}
	a.draftsDue = true
	return true
}

func (a *App) pump(c *ui.Context) {
	held := map[string]bool{}
	for _, u := range a.out.all() {
		k := u.key()
		if held[k] || u.State == sendRefused {
			continue
		}
		held[k] = true
		m := a.machineOf(u.Machine)
		if m == nil || !m.Up() || u.State != sendWaits && u.State != sendUnsure {
			continue
		}
		if u.State == sendUnsure && (u.Mail || u.Daemon == "" || a.now().Sub(time.Unix(0, u.SentAt)) > sureFor) {
			_ = a.out.change(u.ID, func(u *Unsent) { u.State = sendAsks })
			c.Invalidate()
			continue
		}
		if left := a.sendAfter[u.ID].Sub(a.now()); left > 0 {
			c.After(left)
			continue
		}
		a.sendNow(u)
	}
}

func (a *App) sendNow(u Unsent) {
	unsure := u.State == sendUnsure
	if a.out.change(u.ID, func(u *Unsent) { u.State, u.Why = sendGoing, "" }) != nil {
		return
	}
	tried := false
	going := func(daemon string) error {
		tried = true
		return a.out.change(u.ID, func(u *Unsent) { u.Daemon, u.SentAt = daemon, time.Now().UnixNano() })
	}
	go func() {
		var id string
		var err error
		if len(u.Images) > 0 {
			if why := a.checkPictures(u.route()); why != "" {
				a.pending <- func() { a.pictureRefused(u, why) }
				a.redraw()
				return
			}
		}
		if u.Mail {
			if err = going(""); err == nil {
				err = a.B.Mail(u.Machine, u.Session, u.Window, u.message())
			}
		} else {
			q := dc.QueuedPrompt{Session: u.Session, Window: u.Window, Text: u.message(), Images: u.Images, ID: u.ID, Sending: going}
			if unsure {
				q.Instance = u.Daemon
			}
			id, err = a.B.Queue(u.Machine, q)
		}
		if err == nil {
			a.out.sent(u.ID)
		}
		a.pending <- func() { a.sendDone(u, unsure, tried, id, err) }
		a.redraw()
	}()
}

func (a *App) sendDone(u Unsent, unsure, tried bool, id string, err error) {
	set := func(st sendState, why string) {
		_ = a.out.change(u.ID, func(u *Unsent) { u.State, u.Why = st, why })
	}
	code := dc.VerbErrCode(err)
	switch {
	case err == nil:
		delete(a.sendAfter, u.ID)
		if t := a.talks[u.key()]; t != nil {
			t.queue.loaded = false
		}
		a.queueGen++
		if id != "" && len(u.Images) == 0 {
			a.queuedText[id] = u.message()
		}
		words := "Queued for " + u.Title
		if u.Mail {
			words = "Sent to " + u.Title
		}
		if top := a.top(); top == nil || top.key() != u.key() {
			a.toast, a.toastAt = words, a.now()
		}
	case errors.Is(err, dc.ErrOtherDaemon):
		set(sendAsks, "")
	case dc.VerbReplyLost(err), tried && code == "" && !dc.VerbNotSent(err):
		set(sendUnsure, "")
		a.sendAfter[u.ID] = a.now().Add(sendAgain)
	case dc.VerbNotSent(err), code == dc.ErrVerbTooManyConnections, code == "" && !errors.Is(err, dc.ErrNotPerson):
		back := sendWaits
		if unsure {
			back = sendUnsure
		}
		set(back, "")
		a.sendAfter[u.ID] = a.now().Add(sendAgain)
	case unsure:
		set(sendAsks, "")
	default:
		why := refusedWords(u.Machine, "write", err)
		if len(u.Comments) > 0 {
			m := a.mediaFor(u.route())
			if m.id == "" && m.busy == "" && *a.draft("thread-" + u.key()) == "" {
				a.editAttachments(u.route(), u)
				if m.id == u.ID {
					m.notice = "Not sent. " + why
					return
				}
			}
		}
		set(sendRefused, why)
	}
}

func refusedWords(machine, grant string, err error) string {
	if errors.Is(err, dc.ErrNotPerson) || dc.VerbErrCode(err) == dc.ErrVerbNotHuman {
		return machine + " cannot tell that this device is yours. Update tuios on " + machine + " and start its daemon again."
	}
	switch dc.VerbErrCode(err) {
	case "window_not_found", "session_not_found", "pty_not_found":
		return "The pane is closed."
	case "queue_full":
		return "Too many messages wait for this agent."
	case "forbidden":
		missing := appui.MissingGrant(err).Missing
		if len(missing) > 0 {
			grant = strings.Join(missing, "\" and \"")
		}
		return machine + " does not let this device do this. Add \"" + grant + "\" to the allow list of the device on " + machine + "."
	}
	if ve, ok := errors.AsType[*dc.VerbCallError](err); ok {
		return ve.Message
	}
	return err.Error()
}

func (a *App) unsentFor(r Route) []Unsent {
	k := r.key()
	return slices.DeleteFunc(a.out.all(), func(u Unsent) bool { return u.key() != k })
}

func (a *App) unsentWhy(u Unsent, first bool) string {
	m := a.machineOf(u.Machine)
	switch {
	case u.State == sendGoing:
		return "Sending"
	case u.State == sendRefused:
		return "Not sent. " + u.Why
	case u.State == sendAsks:
		return u.Machine + " did not confirm this message. " + u.Title + " can have it already. Check before you send it again."
	case m == nil:
		return u.Machine + " is not paired with this device."
	case u.State == sendUnsure && !m.Up():
		return u.Machine + " did not confirm this message. The app checks when " + u.Machine + " connects."
	case u.State == sendUnsure:
		return "Checking that " + u.Machine + " has this message"
	case !m.Up():
		return "Waits until " + u.Machine + " connects"
	case !first:
		return "Waits for the message above"
	}
	return "Not sent yet. The app tries again."
}

func (a *App) unsentRows(c *ui.Context, s *Style, r Route) {
	list := a.unsentFor(r)
	if len(list) == 0 {
		return
	}
	_, h := c.Size()
	share := float32(0.38)
	if h > 500 {
		share = 0.46
	}
	box := ui.Column(c.Key("unsent")).Margin(8, 12, 0, 12).Gap(8).Shrink(0)
	box.Children(func() {
		s.Txt(c, plural(len(list), "message is not sent", "messages are not sent"), s.Type.Meta, s.Text2).PaddingX(8)
		ui.Scroll(c.Key("list")).MaxHeight(max(120, h*share)).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				first := true
				for _, u := range list {
					a.unsentRow(c.Key(u.ID), s, r, u, first)
					first = first && u.State == sendRefused
				}
			})
		})
	})
}

func (a *App) unsentRow(c *ui.Context, s *Style, r Route, u Unsent, first bool) {
	text := u.message()
	asks := u.State == sendAsks || u.State == sendRefused
	ui.Column(c).Padding(12, 12, 12, 16).Gap(4).Radius(appui.PhoneSelRadius).Background(s.Well).Children(func() {
		if len(u.Images) > 0 {
			s.Txt(c, plural(len(u.Images), "picture", "pictures"), s.Type.Meta, s.Text2)
		}
		if text != "" {
			s.Txt(c, text, s.Type.RowLine, s.Text).Wrap().MaxLines(3).PaddingRight(4)
		}
		ui.Row(c).Gap(8).AlignItems(ui.Start).PaddingRight(4).Children(func() {
			if asks {
				ui.Box(c).Size(8, 8).Radius(4).Background(s.Need).Margin(5, 0, 0, 0).Shrink(0)
			}
			s.Txt(c, a.unsentWhy(u, first), s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
		})
		if u.State == sendGoing {
			return
		}
		ui.Row(c).Margin(4, 0, 0, 0).Gap(8).Wrap().Justify(ui.End).Children(func() {
			drop := "Cancel"
			if asks {
				drop = "Delete"
			}
			if s.Pill(c.Key("drop"), drop, btnGhost, 48).Label(drop + ": " + text).Clicked() {
				a.out.take(u.ID)
			}
			kind := btnSecondary
			if asks {
				kind = btnGhost
			}
			if s.Pill(c.Key("edit"), "Edit", kind, 48).Label("Edit: " + text).Clicked() {
				if len(u.Images) > 0 || len(u.Comments) > 0 {
					a.editAttachments(r, u)
				} else if u, ok := a.out.take(u.ID); ok {
					a.returnDraft(r, u.Text)
				}
			}
			if asks && len(u.Images) == 0 && s.Pill(c.Key("again"), "Send again", btnSecondary, 48).Label("Send again: "+text).Clicked() {
				_ = a.out.change(u.ID, func(u *Unsent) { u.State, u.Why, u.Daemon = sendWaits, "", "" })
				c.Invalidate()
			}
		})
	})
}

func (a *App) unsentSection(c *ui.Context, s *Style) {
	var list []Unsent
	count := map[string]int{}
	for _, u := range a.out.all() {
		if a.filter != "" && a.filter != u.Machine || u.State == sendGoing {
			continue
		}
		if count[u.key()]++; count[u.key()] == 1 {
			list = append(list, u)
		}
	}
	if len(list) == 0 {
		return
	}
	total := 0
	for _, n := range count {
		total += n
	}
	s.Section(c, "Not sent", total)
	for i, u := range list {
		el := ui.ButtonBase(c.Key("unsent-"+u.key())).Row().Gap(12).Padding(12, 0, 0, 0).AlignItems(ui.Start).Label("Not sent to " + u.Title).Children(func() {
			s.Tile(c, u.Harness, appui.PhoneTile, nil, s.Ground)
			ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					s.Txt(c, u.Title, s.Type.RowName, s.Text).SingleLine().Ellipsis("...").Grow(1).Basis(0)
					s.Txt(c, Age(a.now(), u.At, false), appui.Font{Size: 14, Line: 21, Weight: 400}, s.Text3).FontFeatures("tnum")
				})
				s.Txt(c, u.message(), s.Type.RowLine, s.Text2).Wrap().MaxLines(2).TextAlign(ui.Start)
				why := a.unsentWhy(u, true)
				if n := count[u.key()]; n > 1 {
					why = itoa(n) + " messages. " + why
				}
				s.Txt(c, why, s.Type.Meta, s.Text3).Wrap().MaxLines(2).TextAlign(ui.Start)
				ui.Box(c).Height(12)
				if i < len(list)-1 {
					s.Hairline(c, 0)
				}
			})
		})
		if el.Clicked() {
			a.openTalk(u.route())
		}
	}
}
