package phone_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
)

type pendingBackend struct {
	*phonetest.Backend
	data         []byte
	notice       string
	blocked      bool
	sends, drops int
	target       string
	sent         []byte
}
type pendingPane struct {
	phone.Pane
	b      *pendingBackend
	target string
}

func (b *pendingBackend) OpenPane(m, s, w string, changed func()) phone.Pane {
	return &pendingPane{b.Backend.OpenPane(m, s, w, changed), b, m + "/" + s + "/" + w}
}
func (p *pendingPane) Unsent() (int, int) {
	if p.target != "devbox/web/w1" {
		return 0, 0
	}
	return 0, len(p.b.data)
}
func (p *pendingPane) InputState() (bool, bool, string) { return len(p.b.data) > 0, false, p.b.notice }
func (p *pendingPane) RetryBlocked() bool               { return p.b.blocked }
func (p *pendingPane) ParkInput(bool)                   {}
func (p *pendingPane) SetInputHidden(bool)              {}
func (p *pendingPane) DismissInputLimit(bool)           {}
func (p *pendingPane) SendUnsent() {
	p.b.sends++
	p.b.sent = bytes.Clone(p.b.data)
	p.b.target = p.target
	p.b.data = nil
}
func (p *pendingPane) DropUnsent() { p.b.drops++; p.b.data = nil }

func TestPendingAboveKeyboard(t *testing.T) {
	for _, d := range []device{{"small", 320, 568, 20, 0, 336, 0}, {"side", 640, 320, 24, 0, 210, 0}, {"phone", 393, 852, 59, 0, 336, 0}, {"tablet", 1280, 800, 24, 0, 336, 0}} {
		for _, scale := range []float32{1, 1.8} {
			for _, dark := range []bool{true, false} {
				for _, notice := range []string{"The text may have arrived", "The pane refused the text"} {
					name := fmt.Sprintf("%s-%g-dark%t-refused%t", d.name, scale, dark, notice == "The pane refused the text")
					t.Run(name, func(t *testing.T) {
						payload := bytes.Repeat([]byte("abc\x00\n"), 1024)
						b := &pendingBackend{Backend: phonetest.New(), data: bytes.Clone(payload), notice: notice, blocked: notice == "The pane refused the text"}
						a := phone.New(b, phone.Hooks{Files: phonetest.NewFiles()}, phone.Settings{FitPanes: true})
						a.Now = func() time.Time { return phonetest.Now }
						a.SetTab(phone.TabTerminal)
						a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "web"}, false)
						tt := ui.NewTesterWith(a.View, d.w, d.h, ui.TesterOptions{Dark: dark})
						defer tt.Close()
						r := &rig{Tester: tt, t: t, a: a, b: b.Backend}
						r.SetSystemMenus(false)
						r.SetScale(2)
						r.SetInsets(d.top, 0, 16, 0)
						r.SetPreferences(ui.Preferences{TextScale: scale})
						r.until("terminal", func() bool { return r.named(leftPane) })
						r.settle()
						term, ok := r.AccessNamed(leftPane)
						if !ok || term.Offscreen || term.Bounds.H < 19 {
							t.Fatalf("the question and the warning leave no terminal: %v", term.Bounds)
						}
						r.ClickAt(term.Bounds.Center())
						r.settle()
						r.SetInsets(d.top, 0, d.bottom, 0)
						r.settle()
						term, _ = r.AccessNamed(leftPane)
						caret, on := r.TextCaret()
						t.Logf("terminal=%v caret=%v active=%t value=%q", term.Bounds, caret, on, term.Value)
						compact := d.w == 320 || d.w == 640
						if !on || term.Bounds.H < 19 || caret.Y < term.Bounds.Y-0.5 || caret.Y+caret.H > term.Bounds.Y+term.Bounds.H+0.5 || !strings.HasSuffix(term.Value, "$") {
							t.Error("no complete prompt")
						}
						unchanged := func() {
							t.Helper()
							if b.sends != 0 || b.drops != 0 || !bytes.Equal(payload, b.data) || len(b.Acts()) != 0 {
								t.Fatal("pending input changed")
							}
						}
						width := d.w
						control := func(label string) ui.AccessInfo {
							t.Helper()
							n, ok := r.AccessNamed(label)
							x := n.Bounds
							if !ok || x.H < 44 || x.W < 44 || x.Y < d.top-0.5 || x.Y+x.H > d.h-d.bottom+0.5 || x.X < 0 || x.X+x.W > width+0.5 {
								t.Fatalf("target %s %v", label, x)
							}
							return n
						}
						tap := func(label string) { t.Helper(); r.ClickAt(control(label).Bounds.Center()); r.settle() }
						warning := notice + " (5 KB)"
						if compact {
							for _, how := range []string{"Keep text", "Back", "Send text"} {
								n := r.starts(notice)
								if !strings.Contains(n.Name, warning) {
									t.Fatal("missing count")
								}
								tap(n.Name)
								if d.w == 640 && how == "Send text" {
									width = 639
									r.Resize(width, d.h)
									r.settle()
								}
								x, ok := r.AccessNamed(warning)
								if !ok || x.Bounds.H < 16 || x.Bounds.Y < d.top || x.Bounds.Y+x.Bounds.H > d.h-d.bottom || x.Bounds.H+0.5 < x.UnclippedBounds.H {
									t.Fatalf("warning is clipped %v %v", x.Bounds, x.UnclippedBounds)
								}
								buttons := control("Discard text").Bounds
								if buttons.Y < caret.Y+caret.H || (d.w == 640 && x.Bounds.Y < caret.Y+caret.H) || (d.w == 320 && x.Bounds.Y+x.Bounds.H > caret.Y) {
									t.Errorf("confirmation covers caret %v: warning=%v buttons=%v", caret, x.Bounds, buttons)
								}

								control("Keep text")
								if control("Send text").Disabled != b.blocked {
									t.Fatal("wrong retry state")
								}
								unchanged()
								if how == "Back" {
									if !r.back() {
										t.Fatal("Back ignored")
									}
								} else {
									tap(how)
								}
								if how != "Send text" {
									unchanged()
									if r.named("Keep text") {
										t.Fatal("confirmation stayed open")
									}
								}
							}
						} else {
							if !r.HasText(warning + ". Check the pane before you send.") {
								t.Fatal("missing warning")
							}
							if !r.named("Send now") {
								tap(r.starts(notice).Name)
							}
							unchanged()
							tap("Send now")
						}
						if b.blocked {
							unchanged()
						} else if b.sends != 1 || b.target != "devbox/web/w1" || !bytes.Equal(b.sent, payload) || b.drops != 0 || len(b.Acts()) != 0 {
							t.Fatalf("sends=%d target=%s length=%d", b.sends, b.target, len(b.sent))
						}
						t.Logf("sends=%d target=%s kept=%d sent=%d", b.sends, b.target, len(b.data), len(b.sent))
					})
				}
			}
		}
	}
}

// TestPendingWords checks the same warning before and after opening the keyboard.
func TestPendingWords(t *testing.T) {
	const notice = "The text may have arrived"
	const word = notice + " (5 KB)"
	for _, action := range []string{"Keep text", "Discard text", "Send text"} {
		b := &pendingBackend{Backend: phonetest.New(), data: bytes.Repeat([]byte("a"), 5120), notice: notice}
		a := phone.New(b, phone.Hooks{}, onlyTerminals())
		a.Now = func() time.Time { return phonetest.Now }
		a.SetTab(phone.TabTerminal)
		a.Open(phone.Route{Machine: "devbox", Session: "web", Window: "w1", Title: "web"}, false)
		tt := ui.NewTesterWith(a.View, 320, 568, ui.TesterOptions{Dark: true})
		defer tt.Close()
		r := &rig{Tester: tt, t: t, a: a, b: b.Backend}
		r.SetPreferences(ui.Preferences{TextScale: 1.8})
		r.SetInsets(20, 0, 16, 0)
		r.until("the warning", func() bool { return r.HasText(notice) })
		check := func() {
			t.Helper()
			r.settle()
			if !r.HasExactText(word) || r.HasExactText(word+".") {
				t.Errorf("warning: %q", r.Texts())
			}
		}
		check()
		r.SetInsets(20, 0, 336, 0)
		check()
		r.tap(r.starts(notice).Name)
		check()
		for _, name := range []string{"Keep text", "Discard text", "Send text"} {
			button, ok := r.AccessByRole(ui.RoleButton, name)
			if !ok || min(button.Bounds.W, button.Bounds.H) < 44 || button.Bounds.Y+button.Bounds.H > 232 || !r.HasExactText(name) {
				t.Fatalf("missing visible action %q in %q", name, r.Texts())
			}
		}
		r.tap(action)
		switch action {
		case "Keep text":
			if len(b.data) != 5120 || b.drops+b.sends != 0 {
				t.Fatal("Keep changed the text")
			}
		case "Discard text":
			if len(b.data) != 0 || b.drops != 1 || b.sends != 0 {
				t.Fatal("Discard did not clear the text locally")
			}
		case "Send text":
			if len(b.data) != 0 || b.drops != 0 || b.sends != 1 || len(b.sent) != 5120 {
				t.Fatal("Send did not send the text once")
			}
		}
	}
}
