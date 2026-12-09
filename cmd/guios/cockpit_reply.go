package main

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/daemonclient"

	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/session"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

const ckMaxImages = 8

const ckImageMax = 8 << 20

type ckReply struct {
	drafts    map[string]*ckDraft
	box       ui.Handle
	queued    map[string][]ckQueued
	asked     map[string]bool
	focusNext bool
	boxAgent  client.Agent
	boxDraft  *ckDraft
	boxMail   bool
	toEnd     bool
	full      bool
	asMail    map[string]bool
	texts     map[string]string
}

type ckDraft struct {
	text    string
	last    string
	images  []ckImage
	sending bool
}

type ckImage struct {
	name string
	data []byte
	bm   *ui.Bitmap
	n    int
}

type ckQueued struct {
	ID     string `json:"id"`
	Window string `json:"window"`
	Text   string `json:"preview"`
	By     string `json:"by"`
	State  string `json:"state"`
}

func (a *App) draftFor(ag client.Agent) *ckDraft {
	r := &a.ck.reply
	if r.drafts == nil {
		r.drafts = map[string]*ckDraft{}
	}
	d := r.drafts[ag.Key()]
	if d == nil {
		d = &ckDraft{}
		r.drafts[ag.Key()] = d
	}
	return d
}

func (a *App) ckFocusReply() { a.ck.reply.box.Focus() }

func (a *App) replyBox(c *ui.Context, pal *palette, ag client.Agent) {
	if ag.Window == "" || ag.Host != "" {
		return
	}
	r := &a.ck.reply
	d := a.draftFor(ag)
	if r.asked == nil {
		r.asked = map[string]bool{}
	}
	if !r.asked[ag.Key()] {
		r.asked[ag.Key()] = true
		a.fetchQueued(ag)
	}
	col := ui.Column(c.Key("reply")).Shrink(0)
	if r.full {
		col.Grow(1).MinHeight(0)
	}
	col.Margin(10, a.ckSide(20), 20, a.ckSide(20)).Gap(8).Children(func() {
		cardWaits := a.ckCardWaits(ag)
		queued := r.queued[ag.Key()]
		if len(queued) == 0 {
			a.replyBoxBody(c, pal, ag, d)
			return
		}
		ui.Scroll(c.Key("queue")).Shrink(0).MaxHeight(ckQueueMaxH).Children(func() {
			ui.Column(c).Gap(8).Children(func() {
				a.queuedRows(c, pal, ag, queued, cardWaits)
			})
		})
		a.replyBoxBody(c, pal, ag, d)
	})
}

const ckQueueMaxH = 128

func (a *App) queuedRows(c *ui.Context, pal *palette, ag client.Agent, queued []ckQueued, cardWaits bool) {
	r := &a.ck.reply
	for _, q := range queued {
		ui.Row(c.Key("q-"+q.ID)).Gap(8).AlignItems(ui.Center).Padding(6, 10).Radius(rControl).Background(ckGround(pal)).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				oneLine(c, q.Text, fsBody, 0).TextColor(pal.text)
				why := ckQueuedWhy(q.State)
				if cardWaits {
					why = locales.CockpitWaitsForAnswer()
				}
				oneLine(c, why, fsSmall, 0).TextColor(pal.textMuted)
			})
			if full, ok := r.texts[q.ID]; ok && q.State != "delivering" && !cardWaits {
				if sizedButton(c, "now", locales.CockpitSendNowButton(), "", true, hControlSm, rControl, pal) {
					a.sendQueuedNow(ag, q.ID, full)
				}
			}
			if sizedButton(c, "cancel", locales.CockpitCancelQueued(), "", false, hControlSm, rControl, pal) {
				a.cancelQueued(ag, q.ID)
			}
		})
	}
}

func (a *App) replyBoxBody(c *ui.Context, pal *palette, ag client.Agent, d *ckDraft) {
	r := &a.ck.reply
	open := r.full || r.box.FocusWithin(c) || strings.TrimSpace(d.text) != "" || len(d.images) > 0 || r.asMail[ag.Key()]
	box := ui.Column(c.Key("reply-box")).Radius(22).Padding(0, 6, 0, 16).MinHeight(44).Justify(ui.Center).Gap(8).Background(pal.rowHover)
	if open {
		box.Radius(16).Padding(10, 6, 8, 16)
	}
	if r.full {
		box.Grow(1).MinHeight(0)
	}
	if r.box.FocusWithin(c) {
		ring(box, pal.edgeHigh)
	}
	if files := box.DroppedFiles(); len(files) > 0 {
		a.addImageFiles(d, files)
	}
	if box.FileDragOver() {
		box.Background(pal.accent.Alpha(0.08))
	}
	box.Children(func() {
		mail := r.asMail[ag.Key()]
		if open {
			ui.Row(c.Key("send-as")).Gap(6).AlignItems(ui.Center).Padding(0, 10, 0, 0).Children(func() {
				ui.Text(c, locales.CockpitSendAs()).FontSize(fsSmall).TextColor(pal.textMuted).SingleLine().Shrink(0)
				ui.Row(c).Gap(2).Padding(2).Radius(rControl).Background(pal.chip).Shrink(0).Children(func() {
					a.sendAsChip(c, pal, ag, false, locales.CockpitSendAsPrompt())
					a.sendAsChip(c, pal, ag, true, locales.CockpitSendAsMail())
				})
				ui.Spacer(c)
				note := locales.CockpitNextTurn()
				if r, ok := a.ckSelected(); ok && r.item != nil && ckHeld(*r.item) &&
					(r.item.Kind == daemonclient.AttentionApproval || r.item.Kind == daemonclient.AttentionPlan) {
					note = locales.CockpitWaitsAtPromptShort()
				}
				if mail {
					note = locales.CockpitMailInbox(ag.Name)
					if m := a.ck.tabs.mail; m != nil && m.replyTo != 0 {
						note = locales.CockpitMailReplyTo(ag.Name)
					}
				}
				oneLine(c, note, fsSmall, 0).TextColor(pal.textMuted).Shrink(2)
			})
		}
		if len(d.images) > 0 {
			ui.Row(c).Gap(8).Wrap().Children(func() {
				for i := range d.images {
					a.imageChip(c, pal, d, i)
				}
			})
		}
		r.boxAgent, r.boxDraft, r.boxMail = ag, d, mail
		hint := locales.CockpitReplyPlaceholder()
		if a.ckCardWaits(ag) && !a.ckCardAsks(ag) {
			hint = locales.CockpitTellInstead(ag.Name)
		}
		var in ui.Element
		ui.Row(c.Key("input-row")).Gap(12).AlignItems(ui.Center).Children(func() {
			in = ui.TextAreaBase(c.Key("text-"+ag.Key()), &d.text).Bind(&r.box).Lines(1, a.replyRows(8)).Grow(1).MinWidth(0).
				FontSize(fsBody).LineHeight(1.5).TextColor(pal.text).Placeholder(hint).PlaceholderColor(pal.textFaint).ReadOnly(d.sending)
			if r.full {
				in.Lines(2, config.ReplyRowsMax).MinHeight(0)
			}
			clip := ui.ButtonBase(c.Key("clip")).Size(28, 28).Radius(14).Center().Shrink(0).TextColor(pal.textFaint).
				Label(locales.CockpitPasteImage()).Tooltip(locales.CockpitPasteImage() + " (" + keyName("CmdOrCtrl+V") + ")")
			if clip.Hovered() {
				clip.TextColor(pal.text)
			}
			clip.Children(func() { ui.Icon(c, lucideClip).Size(16, 16) })
			if clip.Clicked() {
				a.pasteImageInto(d)
			}
			send := ui.ButtonBase(c.Key("send-round")).Size(32, 32).Radius(16).Center().Shrink(0).Background(pal.control).TextColor(pal.textMuted).
				Label(locales.CockpitSend()).Tooltip(locales.CockpitSend() + " (↵)")
			if strings.TrimSpace(d.text) != "" || len(d.images) > 0 {
				send.Background(pal.primBg).TextColor(pal.primFg)
			} else if send.Hovered() {
				send.Background(pal.controlHover)
			}
			send.Children(func() { ui.Icon(c, lucideArrowUp).Size(16, 16) })
			if send.Clicked() {
				a.sendBox(ag, d, mail)
			}
		})
		if in.Shortcut(ui.Alt, ui.KeyM) {
			r.full = !r.full
			c.Invalidate()
		}
		if r.focusNext {
			r.focusNext = false
			r.box.Focus()
		}
		if r.toEnd {
			r.toEnd = false
			n := utf8.RuneCountInString(d.text)
			in.SetTextSelection(n, n)
		}
		in.OnPaste(func(text string) bool {
			if text != "" {
				return false
			}
			return a.pasteImageInto(d)
		})
		in.OnTextKey(func(k ui.TextKey) bool {
			if fullHeightKey(k.Mods, k.Key) {
				r.full = !r.full
				a.update(func() {})
				return true
			}
			text := k.Text()
			took, set := a.replyKey(ag, d, mail, k.Mods, k.Key, &text)
			if set {
				k.SetText(text)
			}
			return took
		})
		if !open {
			return
		}
		ui.Row(c.Key("reply-hints")).Gap(sp3).AlignItems(ui.Center).Padding(0, 10, 0, 0).Children(func() {
			ui.Row(c).Gap(sp3).AlignItems(ui.Center).Grow(1).MinWidth(0).Clip().Children(func() {
				keyHint(c, pal, keyName("CmdOrCtrl+V"), locales.CockpitHintImage())
				keyHint(c, pal, "⇧↵", locales.CockpitHintNewLine())
				switch {
				case strings.TrimSpace(d.text) == "" && len(d.images) == 0:
				case a.ckCardWaits(ag):
					keyHint(c, pal, keyName("CmdOrCtrl+Enter"), locales.CockpitHintQueue())
				default:
					keyHint(c, pal, keyName("CmdOrCtrl+Enter"), locales.CockpitHintSendNow())
				}
			})
		})
	})
}

func (a *App) sendAsChip(c *ui.Context, pal *palette, ag client.Agent, mail bool, label string) {
	r := &a.ck.reply
	on := r.asMail[ag.Key()] == mail
	b := ui.ButtonBase(c.Key(label)).Height(20).Padding(0, 8).Radius(rRow).AlignItems(ui.Center).Shrink(0).Label(label)
	switch {
	case on:
		fill := pal.control
		if pal.dark {
			fill = pal.controlHover
		}
		chosen(b.Background(fill), pal)
	case b.Hovered():
		b.Background(pal.rowHover)
	}
	b.Children(func() {
		col := pal.textMuted
		if on {
			col = pal.text
		}
		ui.Text(c, label).FontSize(fsSmall).FontWeight(wMedium).TextColor(col).SingleLine()
	})
	if b.Clicked() {
		c.Invalidate()
		a.ckSendAs(ag, mail)
		r.box.Focus()
	}
}

func (a *App) ckSendAs(ag client.Agent, mail bool) {
	r := &a.ck.reply
	if r.asMail == nil {
		r.asMail = map[string]bool{}
	}
	r.asMail[ag.Key()] = mail
}

func (a *App) sendBox(ag client.Agent, d *ckDraft, mail bool) {
	if !mail {
		a.sendReply(ag, d, false)
		return
	}
	cl := a.cockpitClient()
	text := strings.TrimSpace(d.text)
	if cl == nil || d.sending || text == "" {
		return
	}
	if len(d.images) > 0 {
		a.toast(locales.CockpitMailNoImages())
		return
	}
	p := map[string]any{"session": ag.Session, "to": ag.Window, "text": text, "from": "human"}
	m := a.ck.tabs.mail
	if m != nil && m.replyTo != 0 && m.replySess == ag.Session {
		p["reply_to"] = m.replyTo
	}
	d.sending = true
	go func() {
		_, err := cl.Verb("send-agent-message", p, true)
		a.update(func() {
			d.sending = false
			if err != nil {
				a.toast(err.Error())
				return
			}
			d.last = text
			d.text = ""
			var id int64
			if m != nil {
				id = m.replyTo
				m.replyTo = 0
			}
			a.mailAnswered(ag.Session, ag.Window, ag.Name)
			a.ckAdvanceAfter(ag)
			if id != 0 {
				a.mailReplied(m, ag.Session, id)
			}
		})
	}()
}

func (a *App) ckCardWaits(ag client.Agent) bool {
	for _, it := range a.ck.items {
		if it.Session != ag.Session || it.Window != ag.Window || it.Host != ag.Host {
			continue
		}
		switch it.Kind {
		case daemonclient.AttentionApproval, daemonclient.AttentionPlan, daemonclient.AttentionQuestion, daemonclient.AttentionAsk:
			return true
		}
	}
	return false
}

func (a *App) ckCardAsks(ag client.Agent) bool {
	for _, it := range a.ck.items {
		if it.Session == ag.Session && it.Window == ag.Window && it.Host == ag.Host && ckIsQuestion(it) {
			return true
		}
	}
	return false
}

func keyName(keys string) string {
	keys = strings.Replace(keys, "Enter", "↵", 1)
	if rest, ok := strings.CutPrefix(keys, "CmdOrCtrl+"); ok {
		if runtime.GOOS == "darwin" {
			return "⌘" + rest
		}
		return "Ctrl+" + rest
	}
	return keys
}

func (a *App) imageChip(c *ui.Context, pal *palette, d *ckDraft, i int) {
	img := d.images[i]
	ui.Row(c.Key(fmt.Sprint("img", img.n))).Gap(8).AlignItems(ui.Center).Padding(4, 6, 4, 4).Radius(rControl).Background(pal.chip).Children(func() {
		if img.bm != nil {
			ui.Image(c, img.bm).Size(36, 28).Fit(ui.Cover).Radius(rChip)
		}
		ui.Column(c).Gap(1).Children(func() {
			oneLine(c, img.name, fsSmall, 0).TextColor(pal.text).MaxWidth(160)
			info := humanSize(len(img.data))
			if img.bm != nil {
				w, h := img.bm.Size()
				info = fmt.Sprintf("%d × %d · %s", w, h, info)
			}
			ui.Text(c, info).FontSize(fsCaption).TextColor(pal.textFaint).FontFeatures("tnum")
		})
		x := ui.ButtonBase(c.Key("x")).Size(18, 18).Radius(9).Center().Label(locales.CockpitRemoveImage()).Tooltip(locales.CockpitRemoveImage())
		if x.Hovered() {
			x.Background(pal.rowHover)
		}
		x.Children(func() { ui.Icon(c, closeIcon).Size(12, 12).TextColor(pal.textMuted) })
		if x.Clicked() {
			c.Invalidate()
			d.images = append(d.images[:i:i], d.images[i+1:]...)
		}
	})
}

func humanSize(n int) string {
	switch {
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%d KB", n>>10)
	}
	return fmt.Sprintf("%d B", n)
}

func (a *App) pasteImageInto(d *ckDraft) bool {
	data, err := mygo.Clipboard.Read()
	if err != nil {
		return false
	}
	f, ok := imageToPaste(data)
	if !ok {
		return false
	}
	img, err := data.Read(f)
	if err != nil || len(img) == 0 {
		a.toast(locales.ToastPasteClipboardUnreadable())
		return true
	}
	a.addImage(d, locales.CockpitPastedImage(len(d.images)+1), img)
	return true
}

func (a *App) addImageFiles(d *ckDraft, files []string) {
	for _, f := range files {
		ext := strings.ToLower(filepath.Ext(f))
		if !isPasteExt(ext) {
			a.toast(locales.CockpitNotImage(filepath.Base(f)))
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			a.toast(err.Error())
			continue
		}
		a.addImage(d, filepath.Base(f), b)
	}
}

func (a *App) addImage(d *ckDraft, name string, b []byte) {
	if len(d.images) >= ckMaxImages {
		a.toast(locales.CockpitTooManyImages(ckMaxImages))
		return
	}
	if len(b) > ckImageMax {
		a.toast(locales.CockpitImageTooBig(name))
		return
	}
	n := 1
	for _, im := range d.images {
		n = max(n, im.n+1)
	}
	bm, _ := ui.DecodeBitmap(b)
	d.images = append(d.images, ckImage{name: name, data: b, bm: bm, n: n})
}

func (a *App) sendReply(ag client.Agent, d *ckDraft, now bool) {
	cl := a.cockpitClient()
	text := strings.TrimSpace(d.text)
	if cl == nil || d.sending || text == "" && len(d.images) == 0 {
		return
	}
	if now && len(d.images) > 0 {
		a.toast(locales.CockpitNowNoImages())
		return
	}
	forCard := now && a.ckCardWaits(ag)
	if forCard {
		now = false
	}
	var verb string
	var p map[string]any
	if now {
		verb = "send-text"
		p = map[string]any{"session": ag.Session, "window": ag.Window, "text": text, "submit": true}
	} else {
		parts := []map[string]any{}
		if text != "" {
			parts = append(parts, map[string]any{"kind": "text", "text": text})
		}
		for _, im := range d.images {
			parts = append(parts, map[string]any{"kind": "image", "data": base64.StdEncoding.EncodeToString(im.data), "n": im.n})
		}
		verb = "queue-prompt"
		p = map[string]any{"session": ag.Session, "window": ag.Window, "text": text, "parts": parts,
			"client_id": fmt.Sprintf("guios-%d", time.Now().UnixNano())}
	}
	d.sending = true
	go func() {
		raw, err := cl.Verb(verb, p, !now)
		a.update(func() {
			d.sending = false
			if err != nil {
				a.toast(ckQueueError(err, ag.Name))
				return
			}
			var q struct {
				ID string `json:"id"`
			}
			if !now && jsonUnmarshal(raw, &q) == nil && q.ID != "" && len(d.images) == 0 {
				r := &a.ck.reply
				if r.texts == nil {
					r.texts = map[string]string{}
				}
				r.texts[q.ID] = text
			}
			d.last = text
			d.text, d.images = "", nil
			switch {
			case now:
				a.toast(locales.CockpitSentNow(ag.Name))
			case forCard:
				a.toast(locales.CockpitQueuedAnswerFirst(ag.Name))
			default:
				a.toast(locales.CockpitQueuedFor(ag.Name))
			}
			a.fetchQueued(ag)
			a.ckAdvanceAfter(ag)
		})
	}()
}

func ckQueueError(err error, name string) string {
	var ve *session.VerbCallError
	if errors.As(err, &ve) && ve.Code == session.ErrVerbQueueFull {
		return locales.CockpitQueueFull(name)
	}
	return err.Error()
}

func (a *App) fetchQueued(ag client.Agent) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	go func() {
		var out struct {
			Entries []ckQueued `json:"entries"`
		}
		err := cl.VerbInto("list-queued", map[string]any{"session": ag.Session, "window": ag.Window}, false, &out)
		a.update(func() {
			if err != nil {
				return
			}
			r := &a.ck.reply
			if r.queued == nil {
				r.queued = map[string][]ckQueued{}
			}
			r.queued[ag.Key()] = out.Entries
		})
	}()
}

func ckQueuedWhy(state string) string {
	switch state {
	case "delivering":
		return locales.CockpitQueuedDelivering()
	case "stalled":
		return locales.CockpitQueuedStalled()
	}
	return locales.CockpitQueuedWaiting()
}

func (a *App) sendQueuedNow(ag client.Agent, id, text string) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	if a.ckCardWaits(ag) {
		a.toast(locales.CockpitWaitsForAnswer())
		return
	}
	go func() {
		_, err := cl.Verb("cancel-queued", map[string]any{"session": ag.Session, "window": ag.Window, "id": id}, true)
		if err == nil {
			_, err = cl.Verb("send-text", map[string]any{"session": ag.Session, "window": ag.Window, "text": text, "submit": true}, false)
		}
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			} else {
				delete(a.ck.reply.texts, id)
				a.toast(locales.CockpitSentNow(ag.Name))
			}
			a.fetchQueued(ag)
		})
	}()
}

func (a *App) cancelQueued(ag client.Agent, id string) {
	cl := a.cockpitClient()
	if cl == nil {
		return
	}
	go func() {
		_, err := cl.Verb("cancel-queued", map[string]any{"session": ag.Session, "window": ag.Window, "id": id}, true)
		a.update(func() {
			if err != nil {
				a.toast(err.Error())
			}
			a.fetchQueued(ag)
		})
	}()
}

func (a *App) replyKey(ag client.Agent, d *ckDraft, mail bool, mods ui.Modifiers, key ui.Key, text *string) (took, set bool) {
	switch {
	case key == ui.KeyTab && mods == ui.Shift:
		a.ck.fleetFocus.Focus()
		return true, false
	case key == ui.KeyEnter && mods == ui.Cmd && !mail && strings.TrimSpace(*text) == "" && len(d.images) == 0:
		a.ckAllowChord()
		return true, false
	case key == ui.KeyEnter && mods == ui.Cmd && !mail:
		d.text = *text
		a.sendReply(ag, d, true)
		return true, false
	case key == ui.KeyEnter && mods == 0 && strings.TrimSpace(*text) == "" && len(d.images) == 0 && !mail:
		a.goToAgent(ag)
		return true, false
	case key == ui.KeyEnter && mods == 0:
		d.text = *text
		a.sendBox(ag, d, mail)
		return true, false
	case key == ui.KeyUp && mods == 0 && *text == "" && d.last != "":
		*text = d.last
		return true, true
	case key == ui.KeyEscape:
		if m := a.ck.tabs.mail; a.ck.view == viewMail && m != nil {
			m.replyTo = 0
			m.focus.Focus()
			return true, false
		}
		a.ck.fleetFocus.Focus()
		return true, false
	}
	return false, false
}

const ckMailListMinH = 80

func fullHeightKey(mods ui.Modifiers, key ui.Key) bool {
	if key != ui.KeyM {
		return false
	}
	return mods == ui.Alt || (runtime.GOOS == "darwin" && mods == ui.Ctrl)
}
