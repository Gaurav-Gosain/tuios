package phone

import (
	"cmp"
	"crypto/rand"
	"errors"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/ui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

const maxPictures = 8

type pictureCheck struct {
	ready   bool
	why     string
	harness string
}

type promptMedia struct {
	id           string
	images       [][]byte
	comments     []replyComment
	thumbs       []*ui.Bitmap
	check        *pictureCheck
	busy, notice string
	consent      bool
}

func (a *App) mediaFor(r Route) *promptMedia {
	k := r.key()
	if a.media[k] == nil {
		a.media[k] = &promptMedia{}
	}
	return a.media[k]
}

func (m *promptMedia) load(u Unsent) {
	m.id, m.images, m.comments, m.thumbs, m.check, m.notice = u.ID, u.Images, u.Comments, nil, nil, ""
}

// Pictures and comments share one durable draft. Sending changes this
// record in place, so a restart cannot leave both a draft and a retry.
func (a *App) storeAttachments(r Route, id string, images [][]byte, comments []replyComment) (Unsent, error) {
	u := Unsent{ID: id, Machine: r.Machine, Session: r.Session, Window: r.Window, Title: r.Title, Harness: r.Harness, Images: images, Comments: comments, State: sendDraft}
	switch {
	case len(images) == 0 && len(comments) == 0:
		if _, ok := a.out.take(id); !ok {
			return Unsent{}, errNotKept
		}
		return Unsent{}, nil
	case id == "":
		u.ID = "phone-" + rand.Text()
		return u, a.out.add(u)
	default:
		return u, a.out.change(id, func(old *Unsent) { *old = u })
	}
}

func (a *App) savePictures(r Route, m *promptMedia, images [][]byte) {
	id, comments := m.id, m.comments
	m.busy = "Saving pictures…"
	go func() {
		u, err := a.storeAttachments(r, id, images, comments)
		a.pending <- func() {
			m.busy = ""
			if err != nil {
				m.notice = "The device cannot save this change. Free some space and try again."
				return
			}
			m.load(u)
			a.draftsDue = true
		}
		a.redraw()
	}()
}

func (a *App) thumbnails(m *promptMedia) {
	m.busy = "Loading pictures…"
	images := m.images
	go func() {
		thumbs := make([]*ui.Bitmap, len(images))
		for i, data := range images {
			thumbs[i], _ = ui.DecodeBitmapScaled(data, 160)
		}
		a.pending <- func() { m.thumbs, m.busy = thumbs, "" }
		a.redraw()
	}()
}

func (a *App) editAttachments(r Route, u Unsent) {
	m := a.mediaFor(r)
	if m.id != "" || m.busy != "" {
		m.notice = "Finish this draft before you edit another message."
		return
	}
	u.State, u.Why, u.Daemon = sendDraft, "", ""
	text := u.Text
	u.Text = ""
	if a.out.change(u.ID, func(old *Unsent) { *old = u }) != nil {
		m.notice = "The device cannot save this draft. Try again."
		return
	}
	m.load(u)
	a.returnDraft(r, text)
	a.draftsDue = true
}

func (a *App) sendAttachments(r Route, ag *dc.Agent, m *promptMedia, text string) bool {
	if m.busy != "" {
		return false
	}
	harness := r.Harness
	if ag != nil {
		harness = ag.Harness
	}
	if len(m.images) > 0 {
		if m.check == nil || !m.check.ready || !a.connected(r.Machine) {
			return false
		}
		harness = m.check.harness
	}
	if len(m.comments) > 0 {
		text = strings.TrimSpace(text)
	}
	if len(commentMessage(m.comments, text))+len(m.images)*280 > 16<<10 {
		m.notice = "The message is too long. Shorten it and try again."
		return false
	}
	if a.out.change(m.id, func(u *Unsent) {
		// An edited message is a new request. Retries keep this ID.
		if len(u.Comments) > 0 {
			u.ID = "phone-" + rand.Text()
		}
		u.Text, u.State, u.At, u.Harness = text, sendWaits, a.now().UnixNano(), harness
		u.Mail = harness == ""
	}) != nil {
		m.notice = "The device cannot save the message. Free some space and try again."
		return false
	}
	m.load(Unsent{})
	a.draftsDue = true
	return true
}

func (a *App) pick(r Route, m *promptMedia) {
	if m.busy != "" {
		return
	}
	if len(m.images) >= maxPictures {
		m.notice = "Remove a picture before you add another. Each message takes up to eight."
		return
	}
	pick := a.Hooks.Pick
	limit := maxPictures - len(m.images)
	m.busy, m.notice, m.consent = "Adding pictures…", "", false
	go func() {
		images, err := pick(limit)
		a.pending <- func() {
			m.busy = ""
			if err != nil || len(images) > limit {
				m.notice = "The app could not add the selection. Try one picture at a time."
				return
			}
			if len(images) > 0 {
				a.savePictures(r, m, append(slices.Clone(m.images), images...))
			}
		}
		a.redraw()
	}()
}

func (a *App) dictate(m *promptMedia, d *string) {
	if m.busy != "" {
		return
	}
	dictate := a.Hooks.Dictate
	m.consent, m.busy, m.notice = false, "Listening…", ""
	go func() {
		words, err := dictate()
		a.pending <- func() {
			m.busy = ""
			words = strings.TrimSpace(words)
			if err != nil || words == "" {
				m.notice = "No speech recorded. Type instead."
				return
			}
			if *d != "" && !strings.HasSuffix(*d, " ") && !strings.HasSuffix(*d, "\n") {
				*d += " "
			}
			*d += words
			a.draftsDue = true
		}
		a.redraw()
	}()
}

func (a *App) checkPictures(r Route) string {
	var out struct{ Images bool }
	err := a.B.Call(r.Machine, "queue-prompt", map[string]any{"session": r.Session, "window": r.Window, "check_images": true}, &out)
	if err == nil && out.Images {
		return ""
	}
	if dc.VerbErrCode(err) == "forbidden" {
		return r.Machine + " blocks pictures. Allow files and write access for this device."
	}
	if ve, ok := errors.AsType[*dc.VerbCallError](err); ok && ve.Hint != nil && ve.Hint.Param == "parts" {
		return "This agent cannot take pictures. Remove them to send text."
	}
	return "This machine cannot confirm picture support. Check the connection and the tuios version."
}

func (a *App) pictureStatus(r Route, ag *dc.Agent, m *promptMedia) string {
	if !a.connected(r.Machine) {
		m.check = nil
		return "Connect to " + r.Machine + " to check picture support."
	}
	if ag == nil || ag.Harness == "" {
		m.check = nil
		return "This agent cannot take pictures. Remove them to send text."
	}
	if m.check == nil || m.check.harness != ag.Harness {
		check := &pictureCheck{harness: ag.Harness}
		m.check = check
		go func() {
			why := a.checkPictures(r)
			a.pending <- func() { check.why, check.ready = why, why == "" }
			a.redraw()
		}()
	}
	if m.check.ready {
		return ""
	}
	if m.check.why != "" {
		return m.check.why
	}
	return "Checking picture support…"
}

func (a *App) mediaRows(c *ui.Context, s *Style, r Route, ag *dc.Agent, m *promptMedia, d *string) bool {
	if len(m.images) > 0 && m.thumbs == nil && m.busy == "" {
		a.thumbnails(m)
	}
	can := m.busy == "" && !m.consent
	if len(m.thumbs) > 0 {
		remove := -1
		ui.ScrollHorizontal(c.Key("pictures")).Height(68).Shrink(0).Margin(8, 12, 0, 12).Gap(8).Children(func() {
			for i, bm := range m.thumbs {
				ui.Row(c.Key(itoa(i))).Padding(6).AlignItems(ui.Center).Radius(18).Background(s.Well).Shrink(0).Children(func() {
					if bm != nil {
						ui.Image(c, bm).Size(64, 56).Fit(ui.Cover).Radius(12)
					} else {
						s.Txt(c, "Unreadable", s.Type.Meta, s.Err)
						can = false
					}
					if s.IconButton(c.Key("remove"), "x", "Remove picture "+itoa(i+1), 48, false).Clicked() && m.busy == "" {
						remove = i
					}
				})
			}
		})
		if remove >= 0 {
			a.savePictures(r, m, slices.Delete(slices.Clone(m.images), remove, remove+1))
			c.Invalidate()
			return false
		}
		if why := a.pictureStatus(r, ag, m); why != "" {
			can = false
			ui.Row(c.Key("support")).AlignItems(ui.Center).Margin(8, 16, 0, 20).Gap(8).Shrink(0).Children(func() {
				s.Txt(c, why, s.Type.Meta, s.Text2).Wrap().Grow(1).Basis(0)
				if m.check != nil && m.check.why != "" && s.Pill(c.Key("retry"), "Retry", btnSecondary, 48).Clicked() {
					m.check = nil
					c.Invalidate()
				}
			})
		}
	}
	if m.consent {
		ui.Column(c.Key("speech")).Margin(8, 16, 0, 20).Gap(4).Shrink(0).Children(func() {
			s.Txt(c, "Your speech service may send audio off this device.", s.Type.Meta, s.Text2).Wrap()
			ui.Row(c).Justify(ui.End).Gap(8).Children(func() {
				if s.Pill(c.Key("cancel"), "Cancel", btnGhost, 48).Clicked() {
					m.consent = false
				}
				if s.Pill(c.Key("start"), "Speak", btnSecondary, 48).Clicked() {
					a.dictate(m, d)
				}
			})
		})
	} else if note := cmp.Or(m.busy, m.notice); note != "" {
		s.Txt(c, note, s.Type.Meta, s.Text2).Wrap().Margin(8, 20, 0, 20).Shrink(0)
	}
	return can
}

func (a *App) pictureRefused(u Unsent, why string) {
	if u.State == sendUnsure {
		_ = a.out.change(u.ID, func(v *Unsent) { v.State = sendAsks })
		return
	}
	m := a.mediaFor(u.route())
	if m.id == "" && m.busy == "" && *a.draft("thread-" + u.key()) == "" {
		a.editAttachments(u.route(), u)
		if m.id == u.ID {
			m.check = &pictureCheck{why: why, harness: u.Harness}
			return
		}
	}
	_ = a.out.change(u.ID, func(v *Unsent) { v.State, v.Why = sendRefused, why })
}
