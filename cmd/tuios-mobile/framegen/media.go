//go:build mygo0

package main

import (
	"bytes"
	"errors"
	"image/png"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func screenshots() [][]byte {
	var pics [][]byte
	for _, dark := range []bool{false, true} {
		app := phone.New(fixtures(), phone.Hooks{}, phone.Settings{})
		app.SystemDark = dark
		app.Now = func() time.Time { return now }
		tt := ui.NewTesterWith(app.View, 390, 844, ui.TesterOptions{Dark: dark, Now: now})
		tt.Frame()
		var buf bytes.Buffer
		if err := png.Encode(&buf, tt.Image()); err != nil {
			panic(err)
		}
		pics = append(pics, buf.Bytes())
	}
	return pics
}

func mediaShots(click func(*ui.Tester, string)) []shot {
	var shots []shot
	add := func(state string, size int) {
		z := sizes[size]
		sh := shot{name: "media-" + state + "-" + z.name, w: z.w, h: z.h, zoom: z.zoom}
		if state == "pending-save" {
			sh.keep = func(string, []byte) error { return errors.New("disk full") }
		}
		sh.prep = func(a *phone.App, f *fixture) {
			a.OpenAgent("devbox", "api", "w4")
			if state == "tabs" {
				a.SetTab(phone.TabSessions)
				return
			}
			pics := screenshots()
			if state == "pending-pick" || state == "pending-speech" || state == "pending-check" {
				f.waitFor = make(chan struct{})
			}
			a.Hooks.Pick = func(int) ([][]byte, error) {
				if state == "pending-pick" {
					<-f.waitFor
				}
				if state == "failed" {
					return nil, errors.New("read failed")
				}
				return pics, nil
			}
			a.Hooks.Dictate = func() (string, error) {
				if state == "pending-speech" {
					<-f.waitFor
				}
				if state == "denied" {
					return "", errors.New("denied")
				}
				return "Run checks", nil
			}
			switch state {
			case "blocked":
				f.answer = &dc.VerbCallError{Code: "forbidden"}
			case "unsupported":
				f.answer = &dc.VerbCallError{Code: "invalid_params", Message: "cannot take images", Hint: &dc.VerbHint{Param: "parts"}}
			case "old":
				f.answer = errors.New("unknown parameter")
			case "offline":
				f.machines[0] = offline(f.machines[0])
			}
		}
		if state != "tabs" && state != "empty" {
			sh.kept = map[string]string{"drafts": `{"thread-devbox\u0000api\u0000w4":"Compare these two screens."}`}
			sh.act = func(tt *ui.Tester) {
				switch state {
				case "notice":
					click(tt, "Dictate")
				case "dictated", "denied", "pending-speech":
					click(tt, "Dictate")
					click(tt, "Speak")
				default:
					click(tt, "Add pictures")
				}
				for range 5 {
					time.Sleep(5 * time.Millisecond)
					tt.Frame()
				}
				if state == "removed" {
					click(tt, "Remove picture 1")
					time.Sleep(10 * time.Millisecond)
					tt.Frame()
				}
			}
			if state == "dictated" {
				sh.kept = nil
			}
		}
		shots = append(shots, sh)
	}
	for _, state := range []string{"empty", "pictures", "removed", "notice", "dictated", "denied", "blocked", "unsupported", "offline", "failed", "old", "pending-speech", "pending-pick", "pending-check", "pending-save"} {
		add(state, 0)
	}
	add("tabs", 1)
	add("blocked", 1)
	add("pictures", 2)
	add("pictures", 3)
	add("pictures", 4)
	return shots
}
