package tray

import (
	_ "embed"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/settings"
)

// Item is one row shown in the Iris tray popover (only Needs you items and
// finished long tasks; never mail between agents).
type Item struct {
	ID         string
	RowKey     string
	QuestionID string
	Kind       EventKind
	Host       string
	Session    string
	Window     string
	Name       string
	Summary    string
	Duration   time.Duration
	Failed     bool
	Options    []Option
}

// Options configures the tray Controller.
type Options struct {
	Settings func() settings.Settings
	Send     func(mygo.NotificationOptions) error
	OnOpen   func(it Item)
	OnAnswer func(it Item, choice string, idx int) error
	OnShow   func()
	OnQuit   func()
}

// Controller drives the Iris system tray, its popover view, and its filtered
// OS notifier.
type Controller struct {
	Notifier  *Notifier
	Items     *ui.Signal[[]Item]
	Selected  *ui.Signal[string]
	Loading   *ui.Signal[bool]
	ErrText   *ui.Signal[string]
	Status    *ui.Signal[string]
	StatusErr *ui.Signal[bool]

	opts Options
	tray *mygo.Tray
	ctx  *ui.Context
}

// New creates a tray Controller with the strict notification policy.
func New(opts Options) *Controller {
	return &Controller{
		Notifier:  NewNotifier(opts.Settings, opts.Send),
		Items:     ui.NewSignalFunc[[]Item](nil, sameItems),
		Selected:  ui.NewSignal(""),
		Loading:   ui.NewSignal(false),
		ErrText:   ui.NewSignal(""),
		Status:    ui.NewSignal(""),
		StatusErr: ui.NewSignal(false),
		opts:      opts,
	}
}

func sameItems(a, b []Item) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].RowKey != b[i].RowKey || a[i].QuestionID != b[i].QuestionID || a[i].Kind != b[i].Kind ||
			a[i].Host != b[i].Host || a[i].Session != b[i].Session || a[i].Window != b[i].Window ||
			a[i].Name != b[i].Name || a[i].Summary != b[i].Summary ||
			a[i].Duration != b[i].Duration || a[i].Failed != b[i].Failed ||
			!slices.Equal(a[i].Options, b[i].Options) {
			return false
		}
	}
	return true
}

func itemFromEvent(ev Event) Item {
	name := ev.Agent
	if name == "" {
		name = ev.Title
	}
	opts := slices.Clone(ev.Options)
	if len(opts) == 0 && ev.Kind == EventNeedsYou && ev.IsApproval {
		opts = OptionsFromAgent(nil, true)
	}
	return Item{
		ID:         ev.ID,
		RowKey:     ev.RowKey,
		QuestionID: ev.QuestionID,
		Kind:       ev.Kind,
		Host:       ev.Host,
		Session:    ev.Session,
		Window:     ev.Window,
		Name:       name,
		Summary:    ev.Body,
		Duration:   ev.Duration,
		Failed:     ev.Failed,
		Options:    opts,
	}
}

// Ingest applies a daemon event through the policy: if allowed, it dispatches
// a notification and appends the item to the tray feed. Inter-agent mail is
// always dropped.
func (c *Controller) Ingest(ev Event) bool {
	if !c.Notifier.Policy.ShouldShowInTray(ev) {
		return false
	}
	notified := c.Notifier.Handle(ev)
	cur := slices.Clone(c.Items.Peek())
	item := itemFromEvent(ev)
	replaced := false
	for i := range cur {
		if cur[i].ID == item.ID && item.ID != "" {
			cur[i] = item
			replaced = true
			break
		}
	}
	if !replaced {
		cur = append([]Item{item}, cur...)
	}
	c.Items.Set(cur)
	if c.Selected.Peek() == "" && len(cur) > 0 {
		c.Selected.Set(cur[0].ID)
	}
	c.RefreshCount()
	return notified
}

// SetItems replaces the tray items after filtering through Policy.
func (c *Controller) SetItems(events []Event) {
	var kept []Item
	for _, ev := range events {
		if !c.Notifier.Policy.ShouldShowInTray(ev) {
			continue
		}
		kept = append(kept, itemFromEvent(ev))
	}
	c.Items.Set(kept)
	if len(kept) > 0 && c.Selected.Peek() == "" {
		c.Selected.Set(kept[0].ID)
	}
	c.RefreshCount()
}

// NeedsCount returns the number of items waiting on the person.
func (c *Controller) NeedsCount() int {
	n := 0
	for _, it := range c.Items.Get() {
		if it.Kind == EventNeedsYou {
			n++
		}
	}
	return n
}

//go:embed tray-template.png
var macTemplate []byte

func trayOptions(osName, placement string) (mygo.TrayOptions, bool) {
	o := mygo.TrayOptions{ID: "tuios-guios", ToolTip: "guios"}
	if osName == "darwin" {
		o.Icon, o.IconIsTemplate = macTemplate, true
		return o, placement != "dock"
	}
	return o, true
}

// AttachSystemTray applies the current icon placement and count.
func (c *Controller) AttachSystemTray() error {
	placement := c.Notifier.Settings().AppIcon
	opts, show := trayOptions(runtime.GOOS, placement)
	if show && c.tray == nil {
		t, err := mygo.NewTray(opts)
		if err != nil {
			return err
		}
		c.tray = t
		if c.opts.OnShow != nil {
			t.OnClick(c.opts.OnShow)
		}
	}
	if runtime.GOOS == "darwin" {
		policy := mygo.ActivationPolicyRegular
		if placement == "menubar" {
			policy = mygo.ActivationPolicyAccessory
		}
		if mygo.App.ActivationPolicy() != policy {
			mygo.App.SetActivationPolicy(policy)
		}
	}
	if !show {
		c.Close()
	}
	c.RefreshCount()
	return nil
}

// Close destroys the OS tray icon if created.
func (c *Controller) Close() {
	if c.tray != nil {
		c.tray.Destroy()
		c.tray = nil
	}
}

// RefreshCount updates the count on the tray icon.
func (c *Controller) RefreshCount() {
	if c.tray == nil {
		return
	}
	needs := 0
	for _, it := range c.Items.Peek() {
		if it.Kind == EventNeedsYou {
			needs++
		}
	}
	cfg := settings.Default()
	if c.opts.Settings != nil {
		cfg = c.opts.Settings()
	}
	if cfg.TrayCounts && needs > 0 {
		c.tray.SetTitle(strconv.Itoa(needs))
		c.tray.SetToolTip(fmt.Sprintf("guios - %d waiting", needs))
	} else {
		c.tray.SetTitle("")
		c.tray.SetToolTip("guios")
	}
}

func (c *Controller) answerItem(item Item, opt Option, idx int) {
	if c.opts.OnAnswer == nil {
		c.StatusErr.Set(true)
		c.Status.Set("Daemon is not connected. Start the tuios daemon and try again.")
		return
	}
	fn := c.opts.OnAnswer
	ctx := c.ctx
	finish := func(err error) {
		if err != nil {
			c.StatusErr.Set(true)
			c.Status.Set(err.Error())
			return
		}
		cur := c.Items.Peek()
		next := make([]Item, 0, len(cur))
		for _, it := range cur {
			if it.ID != item.ID {
				next = append(next, it)
			}
		}
		c.Items.Set(next)
		c.StatusErr.Set(false)
		c.Status.Set("Sent " + opt.Label + " to " + item.Name + ".")
		c.RefreshCount()
	}
	if ctx == nil {
		finish(fn(item, opt.Value, idx))
		return
	}
	go func() {
		err := fn(item, opt.Value, idx)
		ctx.Post(func() { finish(err) })
	}()
}

func (c *Controller) stepSelection(delta int) {
	items := c.Items.Peek()
	if len(items) == 0 {
		return
	}
	cur := c.Selected.Peek()
	idx := 0
	for i, it := range items {
		if it.ID == cur {
			idx = i
			break
		}
	}
	next := min(max(idx+delta, 0), len(items)-1)
	c.Selected.Set(items[next].ID)
}

func (c *Controller) openSelected() {
	cur := c.Selected.Peek()
	for _, it := range c.Items.Peek() {
		if it.ID == cur {
			if c.opts.OnOpen != nil {
				c.opts.OnOpen(it)
			}
			c.StatusErr.Set(false)
			c.Status.Set("Opened " + it.Name + ".")
			return
		}
	}
}

var (
	trIcQuestion = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="M9.5 9.2a2.7 2.7 0 0 1 5.1.9c0 1.8-2.6 2.2-2.6 3.7"/><line x1="12" x2="12.01" y1="17" y2="17"/></svg>`))
	trIcCheck    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><path d="m9 12 2 2 4-4"/></svg>`))
	trIcAlert    = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><line x1="12" x2="12" y1="8" y2="12"/><line x1="12" x2="12.01" y1="16" y2="16"/></svg>`))
	trIcServer   = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round"><rect width="20" height="8" x="2" y="2" rx="2"/><rect width="20" height="8" x="2" y="14" rx="2"/><line x1="6" x2="6.01" y1="6" y2="6"/><line x1="6" x2="6.01" y1="18" y2="18"/></svg>`))
)

var (
	trCard = s.Of(s.Width(380), s.Height(s.Fill), s.Radius(14), s.BorderWidth(1), s.Overflow(s.Clip))
	trHead = s.Of(s.Direction(s.Horizontal), s.Height(50), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.NoShrink(true))
	trRow  = s.Of(s.Margin(4, 10), s.Padding(12, 14), s.Gap(6), s.Radius(10), s.Cursor(s.CursorPointer))
	trBtn  = s.Of(s.Height(28), s.Padding(0, 12), s.Radius(7), s.BorderWidth(1), s.Align(s.Center), s.Justify(s.Center), s.FontSize(12.5), s.FontWeight(s.Medium), s.Cursor(s.CursorPointer), s.NoShrink(true))
	trFoot = s.Of(s.Direction(s.Horizontal), s.Height(44), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.NoShrink(true))
)

// View renders the Iris Dusk tray popover (dark and light aware).
func (c *Controller) View() {
	c.ctx = ui.Current()
	box := ui.Column().Style(trCard, s.Background(theme.Pane), s.BorderColor(theme.Line2)).
		Focusable().AutoFocus().Label("Tray inbox").OnKey(func(ev ui.KeyEvent) bool {
		if ev.Mods != 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyDown, ui.KeyJ:
			c.stepSelection(1)
			return true
		case ui.KeyUp, ui.KeyK:
			c.stepSelection(-1)
			return true
		case ui.KeyEnter:
			c.openSelected()
			return true
		}
		return false
	})
	box.Children(func() {
		ui.Row().Style(trHead, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
			ui.Text("Inbox").Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
			ui.Show(func() bool { return c.NeedsCount() > 0 }, func() {
				theme.CountBadge(func() string { return strconv.Itoa(c.NeedsCount()) }, theme.NeedSoft, theme.Need)
			})
			ui.Box().Style(s.Grow(1))
			if c.opts.OnShow != nil {
				ui.ButtonBase().Style(trBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line), s.TextColor(theme.Text)).
					Label("Open guios").OnClick(c.opts.OnShow).Children(func() { ui.Text("Open guios") })
			}
		})
		ui.Dynamic(func() {
			switch {
			case c.Loading.Get():
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10)).Children(func() {
					ui.Spinner()
					ui.Text("Checking agents…").Style(s.FontSize(13), s.TextColor(theme.Text3))
				})
			case c.ErrText.Get() != "":
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(6), s.Padding(24)).Children(func() {
					ui.Text("Could not reach the daemon").Style(s.FontSize(14), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
					ui.Text(c.ErrText).Style(s.FontSize(12.5), s.TextColor(theme.Text2), s.TextAlign(s.Center))
					ui.Text("Start the tuios daemon, then try again.").Style(s.FontSize(12), s.TextColor(theme.Text3), s.TextAlign(s.Center))
				})
			case len(c.Items.Get()) == 0:
				ui.Column().Style(s.Grow(1), s.Align(s.Center), s.Justify(s.Center), s.Gap(10), s.Padding(24)).Children(func() {
					ui.Text("No agents need you.").Style(s.FontSize(13.5), s.FontWeight(s.Medium), s.TextColor(theme.Text2))
					if c.opts.OnShow != nil {
						ui.ButtonBase().Style(trBtn, theme.ButtonHover(), s.Background(theme.Fill), s.BorderColor(theme.Line2), s.TextColor(theme.Text)).
							Label("Open Agents").OnClick(c.opts.OnShow).Children(func() { ui.Text("Open Agents") })
					}
				})
			default:
				c.itemsList()
			}
		})
		ui.Row().Style(trFoot, s.Background(theme.PaneHdr), s.BorderColor(theme.Line)).Children(func() {
			ui.Text(func() string {
				if st := c.Status.Get(); st != "" {
					return st
				}
				return "Only needs-you and long tasks notify."
			}).Style(s.FontSize(12), s.Grow(1), s.SingleLine(true), s.Ellipsis("…"), s.TextColor(func() s.Color {
				if c.StatusErr.Get() {
					return theme.Err()
				}
				return theme.Text3()
			}))
			if c.opts.OnQuit != nil {
				ui.ButtonBase().Style(s.Height(26), s.Padding(0, 8), s.Radius(6), s.Align(s.Center), s.FontSize(12), s.TextColor(theme.Text3), s.Cursor(s.CursorPointer), theme.RowHover()).
					Label("Quit").OnClick(c.opts.OnQuit).Children(func() { ui.Text("Quit") })
			}
		})
	})
}

func (c *Controller) itemsList() {
	sel := ui.NewSelector[string](c.Selected)
	ui.List(c.Items, func(it Item) string { return it.ID }, func(it Item, _ ui.ListRow) {
		item := it
		ui.Column().Style(trRow,
			s.Background(func() s.Color {
				if sel.Is(item.ID) {
					return theme.NavActive()
				}
				return theme.Well()
			}),
		).Focusable().Role(ui.RoleButton).Label(item.Name).OnClick(func() {
			c.Selected.Set(item.ID)
			if c.opts.OnOpen != nil {
				c.opts.OnOpen(item)
			}
		}).Children(func() {
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
				switch {
				case item.Kind == EventNeedsYou:
					ui.Icon(trIcQuestion).Style(s.Width(14), s.Height(14), s.TextColor(theme.Need))
					ui.Text("Needs you").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Need))
				case item.Failed:
					ui.Icon(trIcAlert).Style(s.Width(14), s.Height(14), s.TextColor(theme.Err))
					ui.Text("Failed").Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Err))
				default:
					ui.Icon(trIcCheck).Style(s.Width(14), s.Height(14), s.TextColor(theme.Ok))
					ui.Text("Finished · "+formatDuration(item.Duration)).Style(s.FontSize(12), s.FontWeight(s.Semibold), s.TextColor(theme.Ok))
				}
				ui.Box().Style(s.Grow(1))
				if item.Host != "" {
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(4), s.Align(s.Center)).Children(func() {
						ui.Icon(trIcServer).Style(s.Width(12), s.Height(12), s.TextColor(theme.Text3))
						ui.Text(item.Host).Style(s.FontSize(11.5), s.TextColor(theme.Text3))
					})
				}
			})
			ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(item.Name).Style(s.FontSize(13.5), s.FontWeight(s.Semibold), s.TextColor(theme.Text))
				if item.Session != "" {
					ui.Text("· "+item.Session).Style(s.FontSize(12), s.TextColor(theme.Text3))
				}
			})
			if item.Summary != "" {
				ui.Text(item.Summary).Style(s.FontSize(12.5), s.TextColor(theme.Text2), s.MaxLines(2), s.Ellipsis("…"))
			}
			if len(item.Options) > 0 {
				ui.Row().Style(s.Direction(s.Horizontal), s.Gap(8), s.MarginTop(4), s.Wrap(true)).Children(func() {
					for i, opt := range item.Options {
						choice := opt
						idx := i
						bg := theme.Fill
						bd := theme.Line
						fg := theme.Text2
						if choice.Primary {
							bg = theme.Accent
							bd = func() s.Color { return s.Transparent }
							fg = theme.AccentInk
						}
						ui.ButtonBase().Style(trBtn, s.Background(bg), s.BorderColor(bd), s.TextColor(fg)).
							Label(choice.Label + " " + item.Name).
							OnClick(func() { c.answerItem(item, choice, idx) }).
							Children(func() { ui.Text(choice.Label) })
					}
				})
			}
		})
	}).Label("Tray items").Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Padding(6, 0))
}
