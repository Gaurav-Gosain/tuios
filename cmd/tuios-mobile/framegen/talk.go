package main

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	draw2 "image/draw"
	"image/png"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

// talkOf opens the conversation of agent i of the first machine.
func talkOf(i int, more ...func(b *phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
	return func(a *phone.App, b *phonetest.Backend) {
		for _, fn := range more {
			fn(b)
		}
		m := &b.Machines[0]
		a.OpenAlert(phone.Row{Machine: m.Name, Agent: &m.State.Agents[i], State: m.State.Agents[i].State})
	}
}

// loaded waits for the conversation, which comes on a goroutine.
func loaded(act ...func(*ui.Tester)) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		for range 40 {
			tt.Advance(20 * time.Millisecond)
			time.Sleep(2 * time.Millisecond)
		}
		for _, fn := range act {
			fn(tt)
			tt.Advance(400 * time.Millisecond)
			time.Sleep(5 * time.Millisecond)
		}
	}
}

// wait lets work that is not on the main thread end.
func wait(tt *ui.Tester) {
	for range 40 {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(2 * time.Millisecond)
	}
}

func typed(name, text string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		click(name)(tt)
		tt.Type(text)
	}
}

func talkShots() []shot {
	many := func(b *phonetest.Backend) { b.Talks["w4"] = appui.Page{Entries: phonetest.LongTalk(), Cursor: "c1"} }
	queue := func(b *phonetest.Backend) {
		b.Waiting = []phone.Queued{
			{ID: "q1", Preview: "When the tests pass, commit it with a short message.", State: "waiting"},
			{ID: "q2", Preview: "Then look at the refund path. It has the same bug, and the test for it does not run on CI because of the build tag.", State: "waiting"},
		}
	}
	crew := func(n int) func(b *phonetest.Backend) { return func(b *phonetest.Backend) { b.AddCrew(n) } }
	onlyCrew := func(b *phonetest.Backend) {
		st := &b.Machines[0].State
		st.Items = slices.DeleteFunc(st.Items, func(it dc.AttentionItem) bool { return !strings.HasPrefix(it.ID, "crew") })
		st.Inbox = appui.BuildInbox(st.Agents, st.Items)
	}
	kinds := func(entries func() []appui.Entry, state string, more ...func(b *phonetest.Backend)) func(*phone.App, *phonetest.Backend) {
		return talkOf(2, append(more, func(b *phonetest.Backend) {
			b.Talks["w4"] = appui.Page{Entries: entries(), Cursor: "c1"}
			m := &b.Machines[0]
			m.State.Agents[2].State = state
			m.State.Items = nil
			m.State.Inbox = appui.BuildInbox(m.State.Agents, nil)
		})...)
	}
	device := func(h *phone.Hooks) {
		h.Pick = func(int) ([][]byte, error) { return nil, nil }
		h.Dictate = func() (string, error) { return "", nil }
		h.SharePicture = func(string, []byte) error { return nil }
		h.SavePicture = func(string, []byte) (bool, error) { return true, nil }
	}
	near := func(b *phonetest.Backend) {
		used := 82
		b.Machines[0].State.Agents[2].Context = &dc.AgentContext{Percent: &used}
		b.AddHelpers()
	}
	top := func(tt *ui.Tester) { tt.Scroll(ui.Point{X: 250, Y: 450}, 0, -5000) }
	var store *phonetest.Files
	took := func(f *phonetest.Files) {
		store = f
		f.Picked = []files.Taken{{Name: "crash report from the night build.log", Path: "/tmp/1", Size: 48_000}, {Name: "invoice-2026-12.pdf", Path: "/tmp/2", Size: 2_400_000}}
		const api = "/home/me/src/api"
		f.Tree[api] = []files.Entry{phonetest.Entry(api+"/docs", -1, 26*time.Hour), phonetest.Entry(api+"/internal", -1, 4*time.Minute), phonetest.Entry(api+"/payments", -1, 3*time.Minute),
			phonetest.Entry(api+"/README.md", 6200, 26*time.Hour), phonetest.Entry(api+"/go.mod", 830, 9*24*time.Hour), phonetest.Entry(api+"/schema.png", 412_000, time.Hour)}
	}
	whole := func(h *phone.Hooks) {
		device(h)
		h.Pick = func(int) ([][]byte, error) { return [][]byte{sample()}, nil }
		h.Shoot = func() ([]byte, error) { return sample(), nil }
		h.Clip = func() phone.ClipKind { return phone.ClipPicture }
		h.Paste = func() ([][]byte, []files.Taken, error) { return [][]byte{sample()}, nil, nil }
	}
	const plus = "Add pictures or files"
	takes := func(b *phonetest.Backend) {
		if b.On == nil {
			b.On = map[string]func(string, map[string]any) (any, error){}
		}
		b.On["queue-prompt"] = func(string, map[string]any) (any, error) { return map[string]any{"Images": true}, nil }
	}
	filled := []func(*ui.Tester){click(plus), click("Photos"), wait, click(plus), startsWith("Files, "), wait}
	going := func(done float64, state, code string) func(*ui.Tester) {
		return func(tt *ui.Tester) { wait(tt); store.Copied(done, state, code); wait(tt) }
	}
	return []shot{
		{name: "plus-menu", hooks: whole, files: took, prep: kinds(phonetest.DoneTalk, "done", takes), act: loaded(click(plus), wait)},
		{name: "plus-chips", hooks: whole, files: took, prep: kinds(phonetest.DoneTalk, "done", takes), act: loaded(filled...)},
		{name: "plus-machine", hooks: whole, files: took, prep: kinds(phonetest.DoneTalk, "done", takes), act: loaded(click(plus), startsWith("From devbox"), wait)},
		{name: "plus-going", hooks: whole, files: took, prep: kinds(phonetest.DoneTalk, "done", takes), act: loaded(append(slices.Clone(filled[3:]), click("Send"), going(0.4, "running", ""))...)},
		{name: "plus-failed", hooks: whole, files: took, prep: kinds(phonetest.DoneTalk, "done", takes), act: loaded(append(slices.Clone(filled[3:]), click("Send"), going(0.4, "failed", session.ErrVerbDiskFull), click("1 message waits"), wait)...)},
		{name: "plus-new", hooks: whole, files: took, prep: func(_ *phone.App, b *phonetest.Backend) { b.AnswerStarts() }, act: loaded(append([]func(*ui.Tester){click("New"), wait}, filled...)...)},
		{name: "plus-new-menu", hooks: whole, files: took, prep: func(_ *phone.App, b *phonetest.Backend) { b.AnswerStarts() }, act: loaded(click("New"), wait, click(plus), wait)},
		{name: "talk-now", hooks: device, prep: kinds(phonetest.NowTalk, dc.AgentWorking), act: loaded()},
		{name: "talk-now-full", hooks: device, prep: kinds(phonetest.NowTalk, dc.AgentWorking), act: loaded(startsWith("Ran the tests, "), func(tt *ui.Tester) {
			tt.Scroll(ui.Point{X: 700, Y: 600}, 0, 260)
			tt.Scroll(ui.Point{X: 250, Y: 600}, 0, 260)
		}, click("All output"))},
		{name: "talk-answer", hooks: device, prep: kinds(phonetest.DoneTalk, "done"), act: loaded()},
		{name: "talk-kinds", hooks: device, prep: kinds(phonetest.DoneTalk, "done"), act: loaded(top, startsWith("Worked"), top)},
		{name: "talk-open", hooks: device, prep: kinds(phonetest.OpenTalk, "done"), act: loaded(top, startsWith("Changed pay.go"), startsWith("Ran go build ./payments"), startsWith("Searched for NewInvoice"), top)},
		{name: "talk-review", hooks: device, prep: kinds(phonetest.DoneTalk, "done"), act: loaded(startsWith("Review "))},
		{name: "talk-other", hooks: device, prep: kinds(phonetest.OtherTalk, dc.AgentWorking, near), act: loaded()},
		{name: "talk-picture", hooks: device, prep: kinds(phonetest.PictureTalk, "done", drawn), act: loaded(startsWith("Worked"), top)},
		{name: "talk-notes", hooks: device, prep: kinds(phonetest.NoteTalk, "done"), act: loaded()},
		{name: "talk-notes-open", hooks: device, prep: kinds(phonetest.NoteTalk, "done"), act: loaded(func(tt *ui.Tester) { tt.Scroll(ui.Point{X: 220, Y: 400}, 0, -520) }, startsWith("Mail from docs"))},
		{name: "talk-picture-large", hooks: device, prep: kinds(phonetest.PictureTalk, "done", drawn), act: loaded(startsWith("Worked"), top, click("Picture. Open"))},
		{name: "talk-picture-lost", hooks: device, prep: func(a *phone.App, b *phonetest.Backend) {
			kinds(phonetest.PictureTalk, "done", drawn)(a, b)
			lose = func() { b.Change(func() { b.Fail, b.Picture = errors.New("lost"), nil }) }
		}, act: loaded(startsWith("Worked"), top, func(*ui.Tester) { lose() }, click("Picture. Open"))},
		{name: "talk-hold", hooks: device, prep: kinds(phonetest.PictureTalk, "done", drawn), act: loaded(held("Make the header look like this."))},
		{name: "talk-hold-code", hooks: device, prep: kinds(phonetest.PictureTalk, "done", drawn), act: loaded(held("go"))},
		{name: "talk-select", hooks: device, prep: kinds(phonetest.PictureTalk, "done", drawn), act: loaded(held("Make the header look like this."), click("Select"))},
		{name: "talk-limit", hooks: device, prep: kinds(phonetest.LimitTalk, dc.AgentErrored), act: loaded(click("Open the conversation"))},
		{name: "talk-work", prep: talkOf(2), act: loaded()},
		{name: "talk-crew-1", prep: talkOf(2, crew(1)), act: loaded()},
		{name: "talk-crew-15", prep: talkOf(2, crew(15)), act: loaded()},
		{name: "talk-crew-60", prep: talkOf(2, crew(60)), act: loaded()},
		{name: "talk-crew-later", prep: talkOf(2, crew(15), onlyCrew), act: loaded(startsWith("invoice-schema-2 asks"), click("Later: invoice-schema-2"), startsWith("invoice-schema asks"), click("Later: invoice-schema"))},
		{name: "talk-crew-sheet-1", prep: talkOf(2, crew(1)), act: loaded(startsWith("Helper parser-tests"))},
		{name: "talk-crew-sheet-15", prep: talkOf(2, crew(15)), act: loaded(startsWith("15 helpers, "))},
		{name: "talk-crew-sheet-60", prep: talkOf(2, crew(60)), act: loaded(startsWith("60 helpers, "))},
		{name: "talk-queue-sheet", prep: talkOf(2, queue), act: loaded(click("2 messages wait"))},
		{name: "talk-work-plan", prep: talkOf(2), act: loaded(click("Plan, 3 of 4, Move payments to their own package"))},
		{name: "talk-work-typed", prep: talkOf(2), act: loaded(typed("Add a message", "Keep the old name as an alias, and say so in the changelog. Do not touch the API of the payments package before I looked at it."))},
		{name: "talk-work-queue", prep: talkOf(2, queue), act: loaded()},
		{name: "talk-menu", prep: talkOf(2), act: loaded(click("Conversation menu"))},
		{name: "talk-asks", prep: talkOf(0), act: loaded()},
		{name: "talk-done", prep: talkOf(3), act: loaded()},
		{name: "talk-done-open", prep: talkOf(3), act: loaded(top, startsWith("Worked"), startsWith("Changed "))},
		{name: "talk-long", prep: talkOf(2, many), act: loaded(func(tt *ui.Tester) { tt.Scroll(ui.Point{X: 220, Y: 400}, 0, -900) })},
		{name: "talk-none", prep: talkOf(4), act: loaded()},
		{name: "talk-closed", prep: func(a *phone.App, b *phonetest.Backend) {
			talkOf(2)(a, b)
			shut = func() {
				b.Change(func() {
					st := &b.Machines[0].State
					w := st.Agents[2].Window
					st.Agents = slices.Delete(slices.Clone(st.Agents), 2, 3)
					st.Up, st.Read = true, st.Opened
					st.Gone, st.Ended = map[string]bool{w: true}, map[string]bool{w: true}
				})
				a.Redraw()
			}
		}, act: loaded(typed("Add a message", "Then look at the refund path too."), func(tt *ui.Tester) { shut() })},
		{name: "talk-no-file", prep: talkOf(4, func(b *phonetest.Backend) { b.Unread = phonetest.NoTranscript() }), act: loaded()},
		{name: "talk-no-right", prep: talkOf(4, func(b *phonetest.Backend) { b.Unread = phonetest.NoGrant() }), act: loaded()},
		{name: "talk-away", prep: talkOf(2, func(b *phonetest.Backend) { b.Machines[0] = phonetest.Down(b.Machines[0]) }), act: loaded()},
		{name: "talk-lost", prep: func(a *phone.App, b *phonetest.Backend) {
			talkOf(2)(a, b)
			lose = func() { b.Machines[0].Status = dc.TransportStatus{State: dc.TransportDown}; a.Redraw() }
		}, act: loaded(func(*ui.Tester) { lose() }, typed("Add a message", "Stop after the tests, I want to look at it first."), click("Send"))},
		{name: "talk-long-names", prep: talkOf(2, long), act: loaded()},
	}
}

// drawn gives every picture of a conversation a plain look.
func drawn(b *phonetest.Backend) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for _, x := range []struct {
		at image.Rectangle
		c  color.RGBA
	}{
		{img.Bounds(), color.RGBA{240, 238, 246, 255}},
		{image.Rect(0, 0, 640, 56), color.RGBA{94, 72, 190, 255}},
		{image.Rect(40, 96, 420, 120), color.RGBA{60, 56, 84, 255}},
		{image.Rect(40, 144, 600, 156), color.RGBA{190, 186, 208, 255}},
		{image.Rect(40, 172, 540, 184), color.RGBA{190, 186, 208, 255}},
	} {
		draw2.Draw(img, x.at, image.NewUniform(x.c), image.Point{}, draw2.Src)
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		log.Fatal(err)
	}
	b.Picture = out.Bytes()
}

// held presses a text for as long as a menu needs.
func held(text string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		at, ok := tt.Find(text)
		if !ok {
			log.Printf("%q does not show", text)
			return
		}
		p := ui.Point{X: at.X + at.W/2, Y: at.Y + at.H/2}
		tt.FingerDown(p)
		tt.Advance(900 * time.Millisecond)
		tt.FingerUp(p)
	}
}

// ifShown does act on the part with this name, if this size of screen has it.
func ifShown(name string, act func(string) func(*ui.Tester)) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		_, named := tt.AccessNamed(name)
		if _, text := tt.Find(name); named || text {
			act(name)(tt)
		}
	}
}

// heldTab holds a finger on the first tab of a pane.
func heldTab(tt *ui.Tester) {
	for _, n := range tt.AccessAll() {
		if n.Role == ui.RoleTab && n.Bounds.Y > 60 && n.Bounds.Y < 200 {
			p := ui.Point{X: n.Bounds.X + 40, Y: n.Bounds.Y + n.Bounds.H/2}
			tt.FingerDown(p)
			tt.Advance(900 * time.Millisecond)
			tt.FingerUp(p)
			return
		}
	}
	log.Print("no tab shows")
}

// startsWith touches the first part whose name starts with name.
func startsWith(name string) func(*ui.Tester) {
	return func(tt *ui.Tester) {
		for _, x := range tt.Texts() {
			if strings.HasPrefix(x, name) {
				click(x)(tt)
				return
			}
		}
		log.Printf("nothing starts with %q: %q", name, tt.Texts())
	}
}

var lose, shut func()
