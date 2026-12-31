package phone_test

import (
	"runtime"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
)

func busyHome(b *phonetest.Backend) {
	for i := range b.Machines {
		m := &b.Machines[i].State
		m.Items, m.Inbox = nil, appui.Inbox{Working: m.Inbox.Working}
	}
	b.Talks["w4"] = appui.Page{Entries: phonetest.CountedTalk(300), Cursor: "c1"}
}

func billingHeading(t *testing.T, r *rig) ui.Rect {
	t.Helper()
	h, ok := r.AccessByRole(ui.RoleHeading, "billing-split")
	if !ok {
		t.Fatal("missing conversation title")
	}
	return h.Bounds
}

func TestConversationLandsBeforeHistory(t *testing.T) {
	hold := make(chan struct{})
	r := open(t, thePhone, busyHome, func(b *phonetest.Backend) { b.Hold = hold })
	r.ClickAt(r.starts("billing-split,").Bounds.Center())
	r.Advance(190 * time.Millisecond)
	close(hold)
	before := billingHeading(t, r)
	r.until("message history", func() bool { return len(r.lines()) > 0 })
	after := billingHeading(t, r)
	if before != after {
		t.Errorf("title moved as the history opened from %v to %v", before, after)
	}
}

func TestConversationOpensWithoutNewCount(t *testing.T) {
	hold := make(chan struct{})
	r := open(t, thePhone, busyHome, func(b *phonetest.Backend) {
		b.Hold = hold
		p := b.Talks["w4"]
		p.Entries = p.Entries[:300]
		p.Entries[299].Text = phonetest.Counted + "300."
		b.Talks["w4"] = p
	})
	r.ClickAt(r.starts("billing-split,").Bounds.Center())
	r.settle()
	close(hold)
	for until := r.Now().Add(3 * time.Second); r.Now().Before(until); {
		runtime.Gosched()
		r.Frame()
		if !r.HasText(phonetest.Counted + "300.") {
			continue
		}
		first := r.Image()
		r.settle()
		rest := r.Image()
		field, ok := r.Find(talkField)
		if !ok {
			t.Fatal("missing composer")
		}
		mid := int(thePhone.w / 2)
		for y := int(field.Center().Y) - 78; y < int(field.Center().Y)-60; y++ {
			for x := mid - 50; x <= mid+50; x++ {
				if first.RGBAAt(x, y).R > 170 && rest.RGBAAt(x, y).R < 80 {
					t.Fatal("the first frame shows a transient label above the composer")
				}
			}
		}
		return
	}
	t.Fatal("missing message history")
}

func TestConversationLeavesAnswerOnHome(t *testing.T) {
	r := open(t, thePhone)
	r.Advance(phone.AskSettle)
	r.tap("Allow once")
	const receipt = "Allowed once for auth-refresh"
	r.until("receipt", func() bool { return r.HasText(receipt) })
	r.b.Change(func() { busyHome(r.b) })
	r.a.Redraw()
	r.settle()
	r.ClickAt(r.starts("billing-split,").Bounds.Center())
	r.Advance(240 * time.Millisecond)
	if r.HasText(receipt) {
		t.Error("the answer to auth-refresh covers billing-split")
	}
}

func TestConversationCentersTitleWhileReading(t *testing.T) {
	r := calmTalk(t, thePhone, 1, false)
	before := billingHeading(t, r)
	r.Scroll(ui.Point{X: 200, Y: 420}, 0, -180)
	r.settle()
	if !r.a.Reading() {
		t.Fatal("the header did not shrink")
	}
	head := billingHeading(t, r)
	if diff := head.Center().Y - (thePhone.top + 28); diff < -1 || diff > 1 {
		t.Errorf("title center %v, expected %v", head.Center().Y, thePhone.top+28)
	}
	r.tap("Jump to the latest message")
	if after := billingHeading(t, r); after != before {
		t.Errorf("title did not return from %v to %v", after, before)
	}
}

func TestHomeKeepsShortSessionBesideLongName(t *testing.T) {
	r := open(t, thePhone, func(b *phonetest.Backend) {
		m := &b.Machines[0].State
		m.Items = nil
		m.Agents = m.Agents[2:3]
		m.Agents[0].Session = "web"
		m.Agents[0].Name = "restore-session-after-wifi-disconnect"
		m.Inbox = appui.BuildInbox(m.Agents, nil)
	})
	box, ok := r.Find("web")
	if !ok || box.W < 32 {
		t.Errorf("web has only %.1f points beside the agent", box.W)
	}
}

func TestConversationStaysCompactThroughFlick(t *testing.T) {
	r := calmTalk(t, thePhone, 1, false)
	end := ui.Point{X: 190, Y: 510}
	r.drag(ui.Point{X: 190, Y: 270}, end, 15)
	if !r.a.Reading() {
		t.Fatal("the drag did not shrink the header")
	}
	r.FingerUp(end)
	if !r.a.Reading() {
		t.Error("lifting the finger expanded the header during a flick")
	}
}

func TestConversationFollowsLastPicture(t *testing.T) {
	hold := make(chan struct{})
	r := open(t, thePhone, busyHome, func(b *phonetest.Backend) {
		b.Hold = hold
		b.Picture = phonetest.NewFiles().Views["/home/me/src/web/login-screen.png"].Image
		history := phonetest.CountedTalk(300)
		last := history[299]
		last.Text = "The tests pass on both devices.\n\n| Device | Passed | Skipped |\n| --- | ---: | ---: |\n| Phone | 128 | 0 |\n| Tablet | 126 | 2 |"
		entries := append(history[:293:293], phonetest.DoneTalk()...)
		entries = append(entries, phonetest.PictureTalk()...)
		b.Talks["w4"] = appui.Page{Entries: append(entries, last), Cursor: "c1"}
	})
	r.SetScale(2)
	r.ClickAt(r.starts("billing-split,").Bounds.Center())
	r.Advance(180 * time.Millisecond)
	close(hold)
	for until := r.Now().Add(3 * time.Second); r.Now().Before(until); {
		r.Frame()
		for _, i := range r.AccessAll() {
			if i.Name == "Picture. Open" && i.UnclippedBounds.H > 215 {
				r.settle()
				if r.named("Jump to the latest message") {
					t.Fatal("the conversation left the end when the picture grew")
				}
				return
			}
		}
		runtime.Gosched()
	}
	t.Fatal("missing picture")
}

func TestConversationTracksSystemKeyboard(t *testing.T) {
	for _, d := range []device{thePhone, {"tablet", 1024, 768, 24, 0, 20, 0}} {
		t.Run(d.name, func(t *testing.T) {
			r := openBilling(t, d, 1)
			if err := r.Focus(talkField); err != nil {
				t.Fatal(err)
			}
			r.settle()
			for _, edges := range [][2]float32{{d.bottom, 342}, {342, d.bottom}} {
				for n := 1; n <= 20; n++ {
					bottom := edges[0] + (edges[1]-edges[0])*float32(n)/20
					r.SetInsets(d.top, 0, bottom, 0)
					field, ok := r.AccessNamed(talkField)
					if !ok || field.Bounds.H < field.UnclippedBounds.H-1 || field.UnclippedBounds.Y+field.UnclippedBounds.H > d.h-bottom+1 {
						t.Fatalf("field %v, visible %v, keyboard begins at %v", field.UnclippedBounds, field.Bounds, d.h-bottom)
					}
				}
			}
		})
	}
}
