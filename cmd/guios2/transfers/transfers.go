// Package transfers is the transfers panel of the guios2 sidebar: the
// copies the daemon runs between machines, with their progress, and the
// messages a finished copy shows.
package transfers

import (
	"cmp"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
)

// Source is the daemon connection the copies come from.
type Source interface {
	Transfers() ([]client.Transfer, error)
	StartTransfer(src, dst client.Endpoint) (client.Transfer, error)
	CancelTransfer(id string) error
	ClearTransfers() error
}

// Shown is how many copies the panel lists.
const Shown = 3

// Model holds the copies, newest first. Its signals change on the UI
// thread.
type Model struct {
	// Rows are the copies, newest first.
	Rows *ui.Signal[[]client.Transfer]
	// Notify shows a short message.
	Notify func(text string)

	mu    sync.Mutex
	src   Source
	c     *ui.Context
	told  map[string]bool
	known bool
}

// NewModel makes an empty model.
func NewModel() *Model {
	return &Model{Rows: ui.NewSignalFunc[[]client.Transfer](nil, func(a, b []client.Transfer) bool { return slices.EqualFunc(a, b, same) })}
}

// Attach reads the copies from src now and on each Refresh. Call it on
// the UI thread.
func (m *Model) Attach(c *ui.Context, src Source) {
	m.mu.Lock()
	m.src, m.c = src, c
	m.mu.Unlock()
	m.Refresh()
}

// Detach stops the reads until the next Attach.
func (m *Model) Detach() {
	m.mu.Lock()
	m.src = nil
	m.mu.Unlock()
}

func (m *Model) source() (Source, *ui.Context) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.src, m.c
}

// Refresh asks the daemon for the copies again. It is safe from any
// goroutine.
func (m *Model) Refresh() {
	src, c := m.source()
	if src == nil || c == nil {
		return
	}
	go func() {
		rows, err := src.Transfers()
		if err != nil {
			return
		}
		c.Post(func() { m.apply(src, rows) })
	}()
}

func (m *Model) apply(src Source, rows []client.Transfer) {
	if cur, _ := m.source(); cur != src {
		return
	}
	slices.SortStableFunc(rows, func(x, y client.Transfer) int { return cmp.Compare(y.Created, x.Created) })
	if m.told == nil {
		m.told = map[string]bool{}
	}
	for _, r := range rows {
		if !Ended(r.State) || m.told[r.ID] {
			continue
		}
		m.told[r.ID] = true
		if !m.known {
			continue
		}
		switch r.State {
		case "done":
			m.notify(locales.TransferDone(r.Name, Place(r.Dst.Host)))
		case "failed":
			m.notify(locales.TransferFailed(r.Name, r.Error))
		}
	}
	m.known = true
	m.Rows.Set(rows)
}

func (m *Model) notify(text string) {
	if m.Notify != nil {
		m.Notify(text)
	}
}

// Ended tells whether a copy in state stopped.
func Ended(state string) bool {
	return state == "done" || state == "failed" || state == "cancelled"
}

// Place names a machine for the user: "" is this computer.
func Place(host string) string {
	if host == "" {
		return locales.HostThisComputer()
	}
	return host
}

// CopyTo copies the path src on the machine from to the receive folder
// of the machine to. "" names this computer.
func (m *Model) CopyTo(from, src, to string) {
	cl, c := m.source()
	if cl == nil {
		return
	}
	name := path.Base(strings.ReplaceAll(src, "\\", "/"))
	go func() {
		if to == "" {
			if home, err := os.UserHomeDir(); err == nil && home != "" {
				_ = os.MkdirAll(filepath.Join(home, "Downloads", "tuios"), 0o750)
			}
		}
		_, err := cl.StartTransfer(client.Endpoint{Host: from, Path: src}, client.Endpoint{Host: to})
		c.Post(func() {
			if err != nil {
				m.notify(locales.TransferFailed(name, err.Error()))
				return
			}
			m.notify(locales.HostCopyStarted(name, Place(to)))
			m.Refresh()
		})
	}()
}

// Cancel stops the copy id.
func (m *Model) Cancel(id string) {
	cl, c := m.source()
	if cl == nil {
		return
	}
	go func() {
		err := cl.CancelTransfer(id)
		c.Post(func() {
			if err != nil {
				m.notify(err.Error())
			}
			m.Refresh()
		})
	}()
}

// Clear forgets the copies that ended.
func (m *Model) Clear() {
	cl, c := m.source()
	if cl == nil {
		return
	}
	go func() {
		_ = cl.ClearTransfers()
		c.Post(m.Refresh)
	}()
}

var (
	header   = s.Of(s.Direction(s.Horizontal), s.Height(26), s.Padding(0, 4, 0, 10), s.Gap(6), s.Align(s.Center), s.NoShrink(true))
	headText = s.Of(s.FontSize(12), s.FontWeight(s.Medium), s.SingleLine(true))
	count    = s.Of(s.FontSize(12), s.SingleLine(true), s.FontFeatures("tnum"), s.Grow(1))
	clearBtn = s.Of(s.Height(20), s.Padding(0, 6), s.Radius(5), s.Align(s.Center), s.FontSize(11.5), s.SingleLine(true), s.Cursor(s.CursorPointer),
		s.Hover(s.Background(s.Palette.SurfacePressed), s.TextColor(s.Palette.Text)))
	rowBox  = s.Of(s.Width(s.Fill), s.Padding(5, 8, 6, 10), s.Gap(4), s.Radius(8))
	top     = s.Of(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center), s.Height(20))
	name    = s.Of(s.FontSize(12.5), s.SingleLine(true), s.Ellipsis("…"), s.MinWidth(0), s.Shrink(1))
	dest    = s.Of(s.FontSize(11.5), s.SingleLine(true), s.NoShrink(true), s.Grow(1))
	state   = s.Of(s.FontSize(11.5), s.SingleLine(true), s.NoShrink(true), s.FontFeatures("tnum"))
	cancel  = s.Of(s.Height(20), s.Padding(0, 6), s.Radius(5), s.Align(s.Center), s.FontSize(11.5), s.SingleLine(true), s.Cursor(s.CursorPointer), s.NoShrink(true))
	barBox  = s.Of(s.Height(3), s.Width(s.Fill))
	bottom  = s.Of(s.Padding(0, 0, 4, 0), s.Width(s.Fill))
	padding = s.Of(s.Padding(4, 2, 0, 2), s.Width(s.Fill), s.NoShrink(true))
)

// Section lists the newest copies above the sidebar footer. It shows
// nothing while the daemon holds no copy.
func Section(m *Model) {
	ids := ui.NewMemoFunc(func() []string {
		rows := m.Rows.Get()
		out := make([]string, 0, min(len(rows), Shown))
		for _, r := range rows[:min(len(rows), Shown)] {
			out = append(out, r.ID)
		}
		return out
	}, slices.Equal)
	total := ui.NewMemo(func() int { return len(m.Rows.Get()) })
	ended := ui.NewMemo(func() bool {
		return slices.ContainsFunc(m.Rows.Get(), func(r client.Transfer) bool { return Ended(r.State) })
	})
	ui.Show(func() bool { return total.Get() > 0 }, func() {
		ui.Column().Style(padding).Children(func() {
			ui.Row().Style(header).Children(func() {
				ui.Text(locales.TransfersTitle()).Style(headText, s.TextColor(theme.Text3))
				ui.Text(func() string { return strconv.Itoa(total.Get()) }).Style(count, s.TextColor(theme.Text4))
				ui.Show(ended.Get, func() {
					ui.Row().Style(clearBtn, s.TextColor(theme.Text4)).Focusable().Role(ui.RoleButton).Label(locales.TransferClear()).
						OnClick(m.Clear).Children(func() { ui.Text(locales.TransferClear()) })
				})
			})
			ui.Column().Style(bottom).Children(func() {
				ui.For(ids, func(id string) string { return id }, func(id string) { row(m, id) })
			})
		})
	})
}

func row(m *Model, id string) {
	r := ui.NewMemoFunc(func() client.Transfer {
		for _, x := range m.Rows.Get() {
			if x.ID == id {
				return x
			}
		}
		return client.Transfer{ID: id}
	}, same)
	running := ui.NewMemo(func() bool { return !Ended(r.Get().State) })
	hovered := ui.NewSignal(false)
	ui.Column().Style(rowBox, s.Background(func() s.Color {
		if hovered.Get() {
			return theme.Fill()
		}
		return s.Transparent
	})).OnHover(hovered.Set).
		Tooltip(func() string {
			x := r.Get()
			tip := x.Src.String() + " → " + Place(x.Dst.Host) + ":" + x.Final
			if x.Error != "" {
				tip += "\n" + x.Error
			}
			return tip
		}).
		Children(func() {
			ui.Row().Style(top).Children(func() {
				ui.Text(func() string { return r.Get().Name }).Style(name, s.TextColor(theme.Text))
				ui.Text(func() string { return "→ " + Place(r.Get().Dst.Host) }).Style(dest, s.TextColor(theme.Text4))
				ui.Text(func() string { return stateText(r.Get()) }).Style(state, s.TextColor(func() s.Color { return stateColor(r.Get()) })).
					Hidden(func() bool { return hovered.Get() && running.Get() })
				ui.Show(func() bool { return hovered.Get() && running.Get() }, func() {
					ui.Row().Style(cancel, s.Background(theme.Fill2), s.TextColor(theme.Text)).Focusable().Role(ui.RoleButton).Label(locales.TransferCancel()).
						OnClick(func() { m.Cancel(id) }).Children(func() { ui.Text(locales.TransferCancel()) })
				})
			})
			bar := ui.Box().Style(barBox).Hidden(func() bool { return !running.Get() })
			bar.Draw(func(p *ui.Painter, rect ui.Rect) {
				x := r.Peek()
				frac := float32(0)
				if x.Size > 0 {
					frac = min(float32(x.Done)/float32(x.Size), 1)
				}
				l, d := theme.Palettes(theme.Hue.Peek())
				p.Fill(rect, s.LightDark(l.Fill2, d.Fill2), 1.5)
				done := rect
				done.W = rect.W * frac
				if done.W > 0 {
					p.Fill(done, s.LightDark(l.Accent, d.Accent), 1.5)
				}
			})
			ui.Effect(func() {
				x := r.Get()
				_, _, _ = x.Done, x.Size, theme.Hue.Get()
				bar.Repaint()
			})
		})
}

func stateText(r client.Transfer) string {
	switch r.State {
	case "running":
		if r.Size > 0 {
			return fmt.Sprintf("%d%%", r.Done*100/r.Size)
		}
	case "done":
		return "✓"
	}
	return r.State
}

func stateColor(r client.Transfer) s.Color {
	switch r.State {
	case "failed":
		return theme.Err()
	case "done":
		return theme.Ok()
	case "waiting", "conflict", "paused":
		return theme.AccentText()
	}
	return theme.Text4()
}

func same(a, b client.Transfer) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Src == b.Src && a.Dst == b.Dst && a.Final == b.Final &&
		a.State == b.State && a.Size == b.Size && a.Done == b.Done && a.Error == b.Error
}
