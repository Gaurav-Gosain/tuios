package phone

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

// PairStep is how far a pairing is.
type PairStep struct {
	// Machine is the name of the machine in the code.
	Machine string
	// Check is the code that the machine shows too, for the person to
	// compare.
	Check string
}

// Paired is a machine that a pairing saved.
type Paired struct {
	// Name is the name of the machine in the app.
	Name string
	// Was is the name the app had for the same machine before, or empty.
	Was string
}

// PairFault is the class of a failed pairing. It decides what the screen
// offers next.
type PairFault int

// The faults.
const (
	// PairFailed is a failure with no class of its own.
	PairFailed PairFault = iota
	// PairNotACode is text that is not a link of tuios pair.
	PairNotACode
	// PairUnreachable is a machine that no address of the code reaches. The
	// code can still work.
	PairUnreachable
	// PairUsed is a code that was used, or whose time ran out.
	PairUsed
	// PairRejected is a person who did not accept this device.
	PairRejected
)

// PairError is why a pairing failed: what happened, and what to do next.
type PairError struct {
	Fault      PairFault
	Text, Next string
	Machine    string
}

func (e *PairError) Error() string {
	if e.Next == "" {
		return e.Text
	}
	return e.Text + " " + e.Next
}

// CameraState says whether the app can scan a code.
type CameraState int

// The states of the camera.
const (
	// CameraOn can scan.
	CameraOn CameraState = iota
	// CameraAsk is a camera the person was not asked for yet.
	CameraAsk
	// CameraOff is a camera the person did not allow.
	CameraOff
	// CameraNone is a device without a camera.
	CameraNone
)

type pairState struct {
	typed string
	link  string
	name  string
	busy  bool
	step  PairStep
	named bool
	fail  *PairError
	done  string
	note  string
	dead  string
	asked bool
	fresh bool
	stop  context.CancelFunc
	gen   int
	seen  uint64
}

const (
	cameraSide  = 380
	cameraLeast = 170
	aimSide     = 250
	aimMargin   = 44
	aboveCamera = 190
	formWidth   = 560
	pairColumns = 620
	shortWindow = 500
)

func short(c *ui.Context) bool {
	_, h := c.Size()
	return h < shortWindow
}

func isPairLink(s string) bool { return strings.HasPrefix(strings.TrimSpace(s), "tuios://pair") }

func scanSize(room, window float32) (camera, aim float32) {
	camera = min(cameraSide, room, max(window-aboveCamera, cameraLeast))
	return camera, min(aimSide, camera-aimMargin)
}

func (a *App) detailWidth(c *ui.Context) float32 {
	w, _ := c.Size()
	if a.lay.Regions > 1 {
		w -= appui.RailWidth + a.lay.List
	} else if a.lay.Nav != appui.NavTabs {
		w -= appui.RailWidth
	}
	return w
}

func (a *App) pairScreen(c *ui.Context, s *Style, alone bool) {
	a.header(c, s, "Pair a machine", "", alone, nil)
	ps := &a.pair
	if ps.seen+1 < a.frame && !ps.busy && !ps.fresh {
		ps.done, ps.note, ps.fail, ps.asked = "", "", nil, false
	}
	ps.seen, ps.fresh = a.frame, ps.fresh && ps.busy
	ui.Scroll(c.Key("pair")).Grow(1).Basis(0).Children(func() {
		body := ui.Column(c).Padding(8, appui.PhoneMargin, 24, appui.PhoneMargin).Gap(20)
		switch {
		case ps.busy:
			body.MaxWidth(formWidth).Children(func() { a.pairCompare(c.Key("compare"), s) })
		case ps.done != "":
			body.MaxWidth(formWidth).Children(func() { a.pairDone(c.Key("done"), s) })
		case ps.named:
			body.MaxWidth(formWidth).Children(func() { a.nameAgain(c.Key("name"), s) })
		case ps.fail != nil:
			body.MaxWidth(formWidth).Children(func() { a.pairFailed(c.Key("failed"), s) })
		default:
			body.Children(func() { a.pairScan(c.Key("scan"), s) })
		}
	})
}

func (a *App) camera() CameraState {
	switch {
	case a.Hooks.Scan == nil:
		return CameraNone
	case a.Hooks.Camera == nil:
		return CameraOn
	}
	return a.Hooks.Camera()
}

func (a *App) pairScan(c *ui.Context, s *Style) {
	ps := &a.pair
	cam := a.camera()
	if cam == CameraAsk && !ps.asked && a.Hooks.AskCamera != nil {
		ps.asked = true
		a.Hooks.AskCamera()
	}
	_, h := c.Size()
	room := a.detailWidth(c) - 2*appui.PhoneMargin
	steps := func() {
		ui.Column(c.Key("steps")).Gap(12).Children(func() {
			a.pairStep(c.Key("1"), s, "1", func() {
				ui.RichText(c, ui.Span{Text: "Run ", Font: UIFont}, ui.Span{Text: "tuios pair", Font: MonoFont}, ui.Span{Text: " on the machine.", Font: UIFont}).
					FontSize(fontHint.Size).FixedLineHeight(fontHint.Line).TextColor(s.Text).Grow(1).Basis(0)
			})
			words := "Point the camera at the code."
			if cam == CameraOff || cam == CameraNone {
				words = "Copy the link that it shows, and paste it here."
			}
			a.pairStep(c.Key("2"), s, "2", func() { s.Txt(c, words, fontHint, s.Text).Wrap().Grow(1).Basis(0) })
		})
	}
	if room >= pairColumns && cam != CameraNone {
		side, aim := scanSize((room-28)*0.5, h)
		ui.Row(c.Key("wide")).Gap(28).AlignItems(ui.Start).Children(func() {
			ui.Column(c).Width(side).Shrink(0).Gap(16).Children(func() {
				a.scanner(c, s, cam, side, side, aim)
				a.scanNote(c, s)
			})
			ui.Column(c).Grow(1).Basis(0).Gap(24).MaxWidth(formWidth).Children(func() {
				steps()
				a.pairOther(c, s, cam)
			})
		})
		return
	}
	if short(c) && (cam == CameraOn || cam == CameraAsk) {
		side, aim := scanSize(room, h)
		ui.Row(c.Key("short")).Gap(20).AlignItems(ui.Center).Children(func() {
			ui.Box(c).Shrink(0).Children(func() { a.scanner(c, s, cam, side, side, aim) })
			ui.Column(c).Grow(1).Basis(0).Children(steps)
		})
		a.scanNote(c, s)
		a.pairOther(c, s, cam)
		return
	}
	steps()
	if cam != CameraNone {
		side, aim := scanSize(room, h)
		ui.Column(c).AlignItems(ui.Center).Children(func() { a.scanner(c, s, cam, room, side, aim) })
	}
	a.scanNote(c, s)
	a.pairOther(c, s, cam)
}

func (a *App) pairStep(c *ui.Context, s *Style, n string, text func()) {
	ui.Row(c).Gap(12).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Size(24, 24).Radius(12).Background(s.Fill2).Center().Shrink(0).Children(func() {
			s.Txt(c, n, appui.Font{Size: 13, Line: 16, Weight: 600}, s.Text).FontFeatures("tnum")
		})
		text()
	})
}

func (a *App) scanner(c *ui.Context, s *Style, cam CameraState, room, side, aim float32) {
	if cam == CameraOff {
		ui.Column(c.Key("camera-off")).Width(min(room, cameraSide)).Padding(20).Gap(12).Radius(24).Background(s.Well).Children(func() {
			ui.Row(c).Gap(10).AlignItems(ui.Start).Children(func() {
				ui.Box(c).Margin(2, 0, 0, 0).Children(func() { Icon(c, "circle-alert", 18, s.Need) })
				s.Txt(c, "tuios is not allowed to use the camera.", s.Type.RowName, s.Text).Wrap().Grow(1).Basis(0)
			})
			s.Txt(c, "Allow the camera in the device settings, or paste the link.", s.Type.RowLine, s.Text2).Wrap()
			if a.Hooks.CameraSettings != nil && s.WrapPill(c.Key("camera-settings"), "Open the device settings", btnSecondary).AlignSelf(ui.Start).Clicked() {
				a.Hooks.CameraSettings()
			}
		})
		return
	}
	ui.Box(c.Key("camera")).Label("Camera").Size(side, side).Radius(24).Clip().Background(ui.RGB(0, 0, 0)).Children(func() {
		if cam == CameraAsk {
			ui.Box(c).Fill().Center().Children(func() {
				s.Txt(c, "Allow the camera to scan the code.", s.Type.RowLine, ui.RGBA(255, 255, 255, 0.8)).Wrap().TextAlign(ui.Center).PaddingX(24)
			})
			return
		}
		a.scanDrawn = true
		a.Hooks.Scan(c, a.scanned).Fill()
		ui.Box(c).Absolute().Top(0).Left(0).Right(0).Bottom(0).Center().Children(func() {
			ui.Box(c.Key("aim")).Size(aim, aim).Radius(24).Border(3, ui.RGBA(255, 255, 255, 0.9)).Label("Aim here")
		})
	})
}

func (a *App) scanned(code string) {
	ps := &a.pair
	if ps.busy || ps.done != "" || ps.named || ps.fail != nil {
		return
	}
	switch {
	case !isPairLink(code):
		ps.note = "This is not a code from tuios pair. Scan the code that tuios pair shows on the machine."
	case strings.TrimSpace(code) == ps.dead:
		ps.note = "This is the old code. Run tuios pair again, then scan the new code."
	default:
		a.startPair(code, "")
	}
}

func (a *App) scanNote(c *ui.Context, s *Style) {
	if a.pair.note != "" {
		a.problem(c.Key("note"), s, a.pair.note)
	}
}

func (a *App) problem(c *ui.Context, s *Style, text string) {
	ui.Row(c).Gap(10).Padding(14, 16).Radius(16).Background(s.Well).AlignItems(ui.Start).Children(func() {
		ui.Box(c).Margin(1, 0, 0, 0).Shrink(0).Children(func() { Icon(c, "circle-alert", 18, s.Need) })
		s.Txt(c, text, s.Type.RowLine, s.Text).Wrap().Grow(1).Basis(0)
	})
}

func (a *App) pairOther(c *ui.Context, s *Style, cam CameraState) {
	ps := &a.pair
	ui.Column(c.Key("other")).Gap(10).MaxWidth(formWidth).Children(func() {
		if cam == CameraOn || cam == CameraAsk {
			s.Txt(c, "Or paste the link that tuios pair shows.", s.Type.Meta, s.Text2).Wrap()
		}
		ui.Row(c).Height(56).Radius(28).Background(s.Well).Padding(4, 4, 4, 20).AlignItems(ui.Center).Gap(8).Children(func() {
			in := ui.TextInput(c.Key("link"), &ps.typed).Label("Link from tuios pair").Placeholder("tuios://pair").PlaceholderColor(s.Text3).Padding(0).Font(MonoFont).FontSize(14).
				TextColor(s.Text).Background(ui.Color{}).Border(0, ui.Color{}).Autocorrect(false).Capitalize(ui.CapitalizeNone).Keyboard(ui.KeyboardURL).Grow(1).Basis(0)
			if strings.TrimSpace(ps.typed) == "" {
				if s.Pill(c.Key("paste"), "Paste", btnSecondary, 48).Clicked() {
					a.pastePair(c)
				}
				return
			}
			if s.Pill(c.Key("go"), "Pair", btnPrimary, 48).Clicked() || in.Submitted() {
				a.pairTyped()
			}
		})
		if s.Pill(c.Key("addr"), "Type an address", btnGhost, 48).AlignSelf(ui.Center).Clicked() {
			a.Open(Route{Kind: routeAdd}, false)
		}
	})
}

func (a *App) pastePair(c *ui.Context) {
	text := strings.TrimSpace(c.ReadClipboard())
	if !isPairLink(text) {
		a.pair.note = "The clipboard has no link from tuios pair. Copy the link that starts with tuios://pair."
		return
	}
	a.pair.typed = text
	a.pairTyped()
}

func (a *App) pairTyped() {
	ps := &a.pair
	if !isPairLink(ps.typed) {
		ps.note = "This is not a link from tuios pair. The link starts with tuios://pair."
		return
	}
	a.startPair(ps.typed, "")
}

func (a *App) pairCompare(c *ui.Context, s *Style) {
	ps := &a.pair
	who := ps.step.Machine
	if who == "" {
		s.Txt(c, "Reading the code", fontHint, s.Text2)
		return
	}
	label, pad := "Code on this device", float32(24)
	if short(c) {
		label, pad = "Code for "+who+" on this device", 14
	} else {
		a.machineHead(c, s, who, nil)
	}
	s.card(c.Key("check")).Padding(pad, 20).Gap(8).Radius(appui.CardRadius).AlignItems(ui.Center).Children(func() {
		s.Txt(c, label, s.Type.Meta, s.Text2)
		s.Txt(c, checkWords(ps.step.Check), appui.Font{Size: 44, Line: 52, Weight: 600}, s.Text).FontFeatures("tnum").LetterSpacing(1).SingleLine()
	})
	ui.Column(c).Gap(12).Children(func() {
		a.pairStep(c.Key("1"), s, "1", func() {
			s.Txt(c, "Check that "+who+" shows the same code.", fontHint, s.Text).Wrap().Grow(1).Basis(0)
		})
		a.pairStep(c.Key("2"), s, "2", func() { s.Txt(c, "Accept this device on "+who+".", fontHint, s.Text).Wrap().Grow(1).Basis(0) })
	})
	ui.Row(c.Key("waits")).Gap(12).AlignItems(ui.Center).Children(func() {
		ui.Spinner(c).Size(16, 16)
		s.Txt(c, "Waiting for "+who, s.Type.RowLine, s.Text2).Wrap().Grow(1).Basis(0)
		if s.Pill(c.Key("cancel"), "Cancel", btnSecondary, 48).Clicked() {
			a.stopPair()
		}
	})
	s.Txt(c, "If the codes are different, tap Cancel and do not accept.", s.Type.Meta, s.Text3).Wrap()
}

func checkWords(code string) string {
	if len(code) != 6 {
		return code
	}
	return code[:3] + " " + code[3:]
}

func (a *App) machineHead(c *ui.Context, s *Style, name string, dot *ui.Color) {
	ui.Row(c.Key("head")).Gap(14).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Size(48, 48).Radius(appui.TileRadius(48)).Background(s.Fill2).Center().Shrink(0).Children(func() {
			Icon(c, "laptop", 24, s.Text)
			if dot != nil {
				ui.Box(c).Absolute().Top(-4).Right(-4).Size(16, 16).Radius(8).Background(*dot).Border(3, s.Ground)
			}
		})
		s.Txt(c, name, fontSheetT, s.Text).LetterSpacing(-0.5).Wrap().Grow(1).Basis(0)
	})
}

func (a *App) pairDone(c *ui.Context, s *Style) {
	ps := &a.pair
	name := ps.done
	m := a.machineOf(name)
	if m == nil {
		*ps = pairState{gen: ps.gen}
		return
	}
	up, down := m.Up(), m.Status.State == dc.TransportDown
	dot := s.Text3
	switch {
	case up:
		dot = s.Ok
	case down:
		dot = s.Err
	}
	a.machineHead(c, s, name, &dot)
	ui.Column(c).Gap(6).Children(func() {
		title, text := name+" is saved.", "Connecting"
		switch {
		case up:
			title, text = "Paired and connected.", "The agents of "+name+" show in the Inbox and in Agents."
		case down:
			title, text = name+" is saved, but it is not connected.", m.Advice
			if text == "" {
				text = m.Status.Text
			}
		}
		s.Txt(c, title, s.Type.RowName, s.Text).Wrap()
		ui.Row(c).Gap(10).AlignItems(ui.Center).Children(func() {
			if !up && !down {
				ui.Spinner(c).Size(16, 16)
			}
			s.Txt(c, text, s.Type.RowLine, s.Text2).Wrap().Grow(1).Basis(0)
		})
	})
	ui.Row(c).Gap(12).Wrap().Children(func() {
		if down && s.Pill(c.Key("retry"), "Try again", btnPrimary, 48).Clicked() {
			a.B.Retry(name)
		}
		kind, label := btnPrimary, "Open the Inbox"
		if !up {
			kind, label = btnSecondary, "Done"
		}
		if s.Pill(c.Key("ok"), label, kind, 48).Clicked() {
			*ps = pairState{gen: ps.gen}
			if up {
				a.SetTab(TabInbox)
			} else {
				a.SetTab(TabMachines)
			}
		}
	})
}

func (a *App) pairFailed(c *ui.Context, s *Style) {
	ps := &a.pair
	f := ps.fail
	if f.Machine != "" {
		a.machineHead(c, s, f.Machine, &s.Err)
	}
	ui.Column(c).Gap(6).Children(func() {
		s.Txt(c, f.Text, s.Type.RowName, s.Text).Wrap()
		if f.Next != "" {
			s.Txt(c, f.Next, s.Type.RowLine, s.Text2).Wrap()
		}
	})
	ui.Row(c).Gap(12).Wrap().Children(func() {
		again := btnPrimary
		if f.Fault == PairUnreachable {
			again = btnSecondary
			if s.Pill(c.Key("retry"), "Try again", btnPrimary, 48).Clicked() {
				a.startPair(ps.link, ps.name)
			}
		}
		label := "Scan again"
		if st := a.camera(); st == CameraOff || st == CameraNone {
			label = "Use another link"
		}
		if s.Pill(c.Key("scan"), label, again, 48).Clicked() {
			ps.fail, ps.note, ps.name = nil, "", ""
		}
		if s.Pill(c.Key("addr"), "Type an address", btnSecondary, 48).Clicked() {
			a.Open(Route{Kind: routeAdd}, false)
		}
	})
}

func (a *App) nameAgain(c *ui.Context, s *Style) {
	ps := &a.pair
	a.machineHead(c, s, ps.step.Machine, nil)
	s.Txt(c, ErrNameInUse.Error(), fontHint, s.Text).Wrap()
	ui.Column(c).Gap(8).Children(func() {
		a.input(c, s, "Name of this device", &ps.name, "tablet", ui.KeyboardDefault)
		s.Txt(c, "The code still works. You do not need to run tuios pair again.", s.Type.Meta, s.Text3).Wrap()
	})
	ui.Row(c).Gap(12).Wrap().Children(func() {
		name := DeviceName(ps.name)
		if s.Pill(c.Key("again"), "Try again", btnPrimary, 48).Disabled(name == "").Clicked() {
			a.startPair(ps.link, name)
		}
		if s.Pill(c.Key("other"), "Use another code", btnSecondary, 48).Clicked() {
			*ps = pairState{gen: ps.gen}
		}
	})
}

func nextName(name string) string {
	if i := strings.LastIndexByte(name, '-'); i > 0 {
		if n, err := strconv.Atoi(name[i+1:]); err == nil && n > 1 && n < 99 {
			return name[:i+1] + strconv.Itoa(n+1)
		}
	}
	return name + "-2"
}

func (a *App) stopPair() {
	ps := &a.pair
	if ps.stop != nil {
		ps.stop()
	}
	ps.gen++
	ps.busy, ps.step, ps.dead = false, PairStep{}, strings.TrimSpace(ps.link)
}

func (a *App) startPair(link, name string) {
	ps := &a.pair
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Minute)
	ps.gen++
	gen := ps.gen
	ps.busy, ps.step, ps.fail, ps.note, ps.named, ps.done = true, PairStep{}, nil, "", false, ""
	ps.fresh = true
	ps.link, ps.name, ps.stop = strings.TrimSpace(link), name, cancel
	go func() {
		defer cancel()
		got, err := a.B.Pair(ctx, strings.TrimSpace(link), name, func(step PairStep) {
			a.pending <- func() {
				if ps.gen == gen {
					ps.step = step
				}
			}
			a.redraw()
		})
		a.pending <- func() {
			if err == nil && got.Was != "" && got.Was != got.Name {
				a.renamed(got.Was, got.Name)
			}
			if ps.gen != gen {
				if err == nil {
					a.toast, a.toastAt = got.Name+" is saved.", a.now()
				}
				return
			}
			ps.busy = false
			if errors.Is(err, ErrNameInUse) {
				if name == "" {
					name = a.B.DeviceName()
				}
				ps.named, ps.name = true, nextName(name)
				return
			}
			if err != nil {
				a.pairFault(err)
				return
			}
			ps.done, ps.typed = got.Name, ""
			a.askNotify()
		}
		a.redraw()
	}()
}

func (a *App) pairFault(err error) {
	ps := &a.pair
	f, ok := errors.AsType[*PairError](err)
	if !ok {
		f = &PairError{Text: err.Error(), Machine: ps.step.Machine}
	}
	if f.Fault == PairNotACode {
		ps.note = f.Error()
		return
	}
	if f.Fault != PairUnreachable {
		ps.dead = ps.link
	}
	ps.fail = f
}

func (a *App) renamed(was, now string) {
	move := func(k string) string {
		for _, kind := range []string{"", "thread-", "sheet-"} {
			if rest, ok := strings.CutPrefix(k, kind+was+"\x00"); ok {
				return kind + now + "\x00" + rest
			}
		}
		return k
	}
	for k, d := range a.drafts {
		if to := move(k); to != k {
			if old := a.drafts[to]; old != nil {
				*d = joinWords(*old, *d)
			}
			delete(a.drafts, k)
			a.drafts[to] = d
			a.draftsDue = true
		}
	}
	a.renameNotes(move)
	for k, m := range a.media {
		if to := move(k); to != k {
			delete(a.media, k)
			a.media[to] = m
			m.check = nil
		}
	}
	for _, u := range a.out.records() {
		if u.Machine == was {
			_ = a.out.change(u.ID, func(u *Unsent) { u.Machine = now })
		}
	}
	if a.filter == was {
		a.filter = now
	}
}
