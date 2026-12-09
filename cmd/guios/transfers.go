package main

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type transfers struct {
	rows  []client.Transfer
	told  map[string]bool
	known bool
}

func (a *App) watchTransfers(cl *client.Client) {
	cl.WatchTransfers(func() { a.update(a.refreshTransfers) })
	a.refreshTransfers()
}

func (a *App) refreshTransfers() {
	cl := a.local().cl
	if cl == nil {
		return
	}
	go func() {
		rows, err := cl.Transfers()
		if err != nil {
			return
		}
		a.update(func() { a.applyTransfers(rows) })
	}()
}

func (a *App) applyTransfers(rows []client.Transfer) {
	t := &a.xfer
	if t.told == nil {
		t.told = map[string]bool{}
	}
	slices.SortStableFunc(rows, func(x, y client.Transfer) int { return int(y.Created - x.Created) })
	for _, r := range rows {
		if !transferEnded(r.State) || t.told[r.ID] {
			continue
		}
		t.told[r.ID] = true
		if !t.known {
			continue
		}
		switch r.State {
		case "done":
			a.toast(locales.TransferDone(r.Name, transferPlace(r.Dst.Host)))
		case "failed":
			a.toast(locales.TransferFailed(r.Name, r.Error))
		}
	}
	t.rows, t.known = rows, true
}

func transferEnded(state string) bool {
	return state == "done" || state == "failed" || state == "cancelled"
}

func transferPlace(host string) string {
	if host == "" {
		return locales.HostThisComputer()
	}
	return host
}

func (a *App) copyTo(from *host, src string, to *host) {
	cl := a.local().cl
	if cl == nil {
		return
	}
	s := client.Endpoint{Host: from.name, Path: src}
	d := client.Endpoint{Host: to.name}
	name := path.Base(strings.ReplaceAll(src, `\`, "/"))
	go func() {
		_, err := cl.StartTransfer(s, d)
		a.update(func() {
			if err != nil {
				a.toast(locales.TransferFailed(name, err.Error()))
				return
			}
			a.toast(locales.HostCopyStarted(name, transferPlace(to.name)))
			a.refreshTransfers()
		})
	}()
}

func (a *App) copyMenu(m *ui.Menu, from *host, src string) {
	if len(a.hosts) < 2 {
		return
	}
	m.Separator()
	for _, to := range a.hosts {
		if to == from {
			continue
		}
		ready := !to.remote() || to.rep.Status == client.HostUp
		if m.Item(locales.HostCopyTo(to.label())).Disabled(!ready).Chosen() {
			to := to
			a.defer_(func() { a.copyTo(from, src, to) })
		}
	}
}

func (a *App) transfersSection(c *ui.Context, pal *palette) {
	rows := a.xfer.rows
	if len(rows) == 0 {
		return
	}
	ended := 0
	for _, r := range rows {
		if transferEnded(r.State) {
			ended++
		}
	}
	sec := ui.Column(c.Key("transfers")).Margin(4, 0, 2, 0)
	hover := sec.Hovered()
	sec.Children(func() {
		ui.Row(c.Key("xfer-hdr")).Height(28).Padding(0, 6, 0, rowInset).Gap(6).AlignItems(ui.Center).Children(func() {
			oneLine(c, locales.TransfersTitle(), fsBody, wMedium).TextColor(pal.textMuted)
			ui.Textf(c, "%d", len(rows)).FontSize(fsBody).FontWeight(wMedium).TextColor(pal.textFaint).FontFeatures("tnum").Shrink(0)
			ui.Spacer(c)
			if ended > 0 {
				b := ui.ButtonBase(c.Key("clear")).Height(22).Padding(0, 6).Radius(rControl).AlignItems(ui.Center).Label(locales.TransferClear())
				if !hover {
					b.Invisible()
				}
				col := pal.textFaint
				if b.Hovered() {
					b.Background(pal.rowHover)
					col = pal.text
				}
				b.Children(func() { ui.Text(c, locales.TransferClear()).FontSize(fsSmall).TextColor(col).SingleLine() })
				if b.Clicked() {
					a.clearTransfers()
				}
			}
		})
		for i, r := range rows {
			if i == 3 {
				break
			}
			a.transferRow(c, pal, r)
		}
	})
}

func (a *App) transferRow(c *ui.Context, pal *palette, r client.Transfer) {
	row := ui.Column(c.Key("xfer-"+r.ID)).Padding(0, 8, 0, rowInset).Radius(rRow).Justify(ui.Center).MinHeight(sbPaneH)
	hovered := row.Hovered()
	if hovered {
		row.Background(pal.rowHover)
	}
	tip := r.Src.String() + " → " + transferPlace(r.Dst.Host) + ":" + r.Final
	if r.Error != "" {
		tip += "\n" + r.Error
	}
	pointerTooltip(c, row, "tip-xfer-"+r.ID, tip)
	row.Children(func() {
		ui.Row(c).Height(sbPaneH).Gap(6).AlignItems(ui.Center).Children(func() {
			ui.Text(c, r.Name).FontSize(fsBody).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0).Shrink(1)
			ui.Text(c, "→ "+transferPlace(r.Dst.Host)).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Ellipsis("…").MinWidth(0).Shrink(2)
			ui.Spacer(c)
			if hovered && !transferEnded(r.State) {
				iconButton(c, "cancel", closeIcon, locales.TransferCancel(), pal, func() { a.cancelTransfer(r.ID) })
				return
			}
			if dot, ok := transferDot(pal, r); ok {
				ui.Box(c).Size(7, 7).Radius(3.5).Background(dot).Shrink(0)
			}
			ui.Text(c, a.transferState(r)).FontSize(fsSmall).TextColor(pal.textFaint).SingleLine().Shrink(0).FontFeatures("tnum")
		})
		if !transferEnded(r.State) {
			frac := float32(0)
			if r.Size > 0 {
				frac = float32(r.Done) / float32(r.Size)
			}
			ui.Box(c).Height(2).Radius(1).Margin(0, 0, 6, 0).Background(pal.text.Alpha(0.08)).Children(func() {
				ui.Box(c).Height(2).WidthPercent(100 * min(frac, 1)).Radius(1).Background(pal.textMuted)
			})
		}
	})
}

func (a *App) transferState(r client.Transfer) string {
	switch r.State {
	case "running":
		if r.Size > 0 {
			return fmt.Sprintf("%d%%", r.Done*100/r.Size)
		}
	case "done":
		return locales.StatusDone()
	case "failed":
		return locales.StatusFailed()
	}
	return r.State
}

func transferDot(pal *palette, r client.Transfer) (ui.Color, bool) {
	switch r.State {
	case "failed":
		return pal.danger, true
	case "waiting", "conflict", "paused":
		return pal.attention, true
	}
	return ui.Color{}, false
}

func (a *App) cancelTransfer(id string) {
	cl := a.local().cl
	if cl == nil {
		return
	}
	go func() {
		err := cl.CancelTransfer(id)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.refreshTransfers()
		})
	}()
}

func (a *App) clearTransfers() {
	cl := a.local().cl
	if cl == nil {
		return
	}
	go func() {
		_ = cl.ClearTransfers()
		time.Sleep(50 * time.Millisecond)
		a.update(a.refreshTransfers)
	}()
}
