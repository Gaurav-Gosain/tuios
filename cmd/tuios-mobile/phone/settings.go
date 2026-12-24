//go:build mygo0

package phone

import (
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func (a *App) settings(c *ui.Context, s *Style, compact bool) {
	a.screenTitle(c, s, "Settings", nil)
	ui.Scroll(c.Key("settings")).Grow(1).Basis(0).Children(func() {
		body := ui.Column(c).Padding(0, appui.PhoneMargin, 24, appui.PhoneMargin)
		w, _ := c.Size()
		wide := !compact && a.lay.Second.Empty() && w >= 1000 && a.top() == nil
		if wide {
			body.Row().AlignItems(ui.Start).Gap(24)
		}
		body.Children(func() {
			column := func(content func()) {
				if !wide {
					content()
					return
				}
				ui.Column(c).Grow(1).Basis(0).MinWidth(0).Children(content)
			}
			column(func() {
				s.Section(c, "Look", 0)
				a.group(c, s, func() {
					a.choice(c, s, "Appearance", []string{"System", "Dark", "Light"}, int(a.Set.Appearance), func(i int) {
						a.Set.Appearance = Appearance(i)
					})
				})
				s.Section(c, "Keys", 0)
				a.group(c, s, func() {
					a.choice(c, s, "Key bar", []string{"When needed", "Always"}, int(a.Set.KeyBar), func(i int) {
						a.Set.KeyBar = KeyBarMode(i)
					})
					a.note(c, s, "Select “When needed” to hide the key bar when you connect a keyboard.")
					a.keyOrder(c, s)
					a.hardwareShortcuts(c, s)
				})
				s.Section(c, "Panes", 0)
				a.group(c, s, func() {
					a.toggle(c, s, "Fit panes to this device", "The device that you use sets the size of a pane. Another device gets it back when you use that one.", &a.Set.FitPanes)
				})
			})
			column(func() {
				s.Section(c, "Notifications", 0)
				a.group(c, s, func() {
					was := a.Set.Notifications
					a.toggle(c, s, "Agents that need you", "A notification for each request that is not on the screen.", &a.Set.Notifications)
					if a.Set.Notifications && !was {
						a.askNotify()
					}
					if a.Set.Notifications && a.Set.NotifyAsked && a.Hooks.NotifyBlocked != nil && a.Hooks.NotifyBlocked() {
						a.note(c, s, "The device blocks notifications from tuios.")
						if a.Hooks.NotifySettings != nil && s.WrapPill(c.Key("notify-settings"), "Open the device settings", btnSecondary).AlignSelf(ui.Start).Margin(0, 16, 14, 16).Clicked() {
							a.Hooks.NotifySettings()
						}
					}
					if a.Hooks.PushStatus != nil {
						wasPush := a.Set.PushClosed
						a.toggle(c, s, "Also while the app is closed", "Each machine sends the notification encrypted for this device, through a UnifiedPush app such as ntfy.", &a.Set.PushClosed)
						if a.Set.PushClosed && !wasPush {
							a.askNotify()
						}
						if st := a.Hooks.PushStatus(); st != "" {
							a.note(c, s, st)
						}
					}
				})
				s.Section(c, "This device", 0)
				a.group(c, s, func() {
					ui.Column(c).Padding(14, 16).Gap(8).Children(func() {
						s.Txt(c, "Public key", s.Type.RowName, s.Text)
						s.Mono(c, a.B.PublicKey(), appui.Font{Size: 12, Line: 18, Weight: 400}, s.Text2).Wrap().Selectable()
						if s.Pill(c.Key("copy"), "Copy the key", btnSecondary, 48).AlignSelf(ui.Start).Clicked() && a.Hooks.Copy != nil {
							a.Hooks.Copy(a.B.PublicKey())
							a.Toast("Copied the key.")
						}
					})
				})
				s.Section(c, "About", 0)
				a.group(c, s, func() {
					a.field(c, s, "Version", a.Hooks.Version)
				})
			})
		})
	})
}

func (a *App) askNotify() {
	if a.Set.NotifyAsked || !a.Set.Notifications || a.Hooks.AskNotify == nil {
		return
	}
	a.Set.NotifyAsked = true
	a.save()
	a.Hooks.AskNotify()
}

func (a *App) save() {
	if a.Hooks.SaveSettings != nil {
		a.Hooks.SaveSettings(a.Set)
	}
}

const (
	segTrack = 48
	segInset = 4
)

func (a *App) choice(c *ui.Context, s *Style, label string, opts []string, cur int, set func(int)) {
	ui.Column(c.Key("c-"+label)).Padding(14, 16).Gap(10).Children(func() {
		s.Txt(c, label, s.Type.RowName, s.Text)
		ui.Row(c.Key("track")).Height(segTrack).Radius(segTrack / 2).Background(s.Fill).Children(func() {
			for i, o := range opts {
				b := ui.ButtonBase(c.Key(o)).Grow(1).Basis(0).Height(segTrack).Padding(segInset).Label(o).Children(func() {
					clr := s.Text2
					pill := ui.Box(c.Key("pill")).Grow(1).Basis(0).Height(segTrack - 2*segInset).Radius(segTrack/2 - segInset).Center()
					if i == cur {
						clr = s.Text
						if s.Dark {
							pill.Background(s.Fill2)
						} else {
							pill.Background(s.Raised).Shadow(0, 1, 3, 0, ui.RGBA(20, 20, 30, 0.12))
						}
					}
					pill.Children(func() {
						s.Txt(c, o, appui.Font{Size: 14, Line: 18, Weight: 500}, clr).SingleLine()
					})
				})
				s.press(b)
				if b.Clicked() && i != cur {
					set(i)
					a.save()
				}
			}
		})
	})
}

func (a *App) toggle(c *ui.Context, s *Style, label, sub string, v *bool) {
	if switchRow(c, s, label, sub, *v) {
		*v = !*v
		a.save()
	}
}

func switchRow(c *ui.Context, s *Style, label, sub string, on bool) bool {
	row := ui.Row(c.Key("t-"+label)).Padding(14, 16).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Column(c).Grow(1).Basis(0).Gap(2).Children(func() {
			s.Txt(c, label, s.Type.RowName, s.Text)
			if sub != "" {
				s.Txt(c, sub, s.Type.Meta, s.Text2).Wrap()
			}
		})
		bg := s.Fill2
		knob := float32(3)
		if on {
			bg, knob = s.Ok, 23
		}
		ui.Box(c).Size(48, 28).Radius(14).Background(bg).Children(func() {
			ui.Box(c).Absolute().Top(3).Left(knob).Size(22, 22).Radius(11).Background(ui.RGB(255, 255, 255))
		})
	})
	s.press(row)
	return row.Clicked()
}

func (a *App) note(c *ui.Context, s *Style, text string) {
	s.Txt(c, text, s.Type.Meta, s.Text3).Wrap().Padding(0, 16, 14, 16)
}

func (a *App) hardwareShortcuts(c *ui.Context, s *Style) {
	row := ui.Row(c.Key("hardware")).Padding(14, 16).AlignItems(ui.Center)
	open := ui.Local(row, "expanded", func() bool { return false })
	s.press(row)
	if row.Clicked() {
		*open = !*open
	}
	row.Children(func() {
		s.Txt(c, "Hardware shortcuts", s.Type.RowName, s.Text).Grow(1)
		icon := "chevron-down"
		if *open {
			icon = "chevron-up"
		}
		Icon(c, icon, 18, s.Text2)
	})
	if !*open {
		return
	}
	a.note(c, s, "Turn off a shortcut to send its keys to the terminal.")
	for _, item := range []struct{ id, label string }{
		{actionNextWindow, "Next pane"}, {actionPrevWindow, "Previous pane"},
		{actionNextSession, "Next session"}, {actionPrevSession, "Previous session"},
		{actionCopy, "Copy"}, {actionPaste, "Paste"},
		{actionKeyBar, "Show or hide the key bar"},
		{actionFontBigger, "Larger text"}, {actionFontSmaller, "Smaller text"}, {actionFontReset, "Reset text size"},
		{actionInbox, "Open Inbox"}, {actionAttention, "Next request"}, {actionSettings, "Open Settings"},
	} {
		for _, k := range appui.DefaultChords[item.id] {
			parts := strings.Split(k, "+")
			for i, p := range parts {
				parts[i] = strings.ToUpper(p[:1]) + p[1:]
			}
			if switchRow(c, s, item.label, strings.Join(parts, "+"), !a.Set.DisabledShortcuts[k]) {
				if a.Set.DisabledShortcuts == nil {
					a.Set.DisabledShortcuts = make(map[string]bool)
				}
				if a.Set.DisabledShortcuts[k] {
					delete(a.Set.DisabledShortcuts, k)
				} else {
					a.Set.DisabledShortcuts[k] = true
				}
				a.save()
			}
		}
	}
}
