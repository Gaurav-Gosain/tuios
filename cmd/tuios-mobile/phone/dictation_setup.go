package phone

import (
	"context"
	"errors"
	"fmt"
	"syscall"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

type MicAccess int

const (
	MicAsk MicAccess = iota
	MicDenied
	MicBlocked
	MicGranted
	MicError
)

func (a *App) voiceReady() bool {
	st := &a.speech
	return !st.checking && st.access == MicGranted && a.Settings().VoicePack
}

func (a *App) checkMic(request bool) {
	st := &a.speech
	if st.checking {
		return
	}
	access := a.Hooks.Speech.Access
	if access == nil {
		st.access = MicGranted
		return
	}
	a.change(func() { st.checking = true })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		got := access(ctx, request)
		a.soon(func() { a.change(func() { st.access = got; st.checking = false }) })
	}()
}

func (a *App) voiceOptions() {
	ui.Current().Blur()
	a.speech.options.Set(true)
}

func (a *App) setupSheet() {
	st := &a.speech
	ui.Watch(st.options.Get, func(on, was bool) {
		if !on && was && st.download != nil {
			st.download()
		}
	})
	a.sheet(st.options, "Dictation", .94, func() {
		txt("Your speech stays on this device. TUIOS saves the draft without the audio.", font.Line, tone.Text)
		ui.DynamicOn(func() MicAccess {
			a.on()
			if st.checking {
				return -1
			}
			return st.access
		}, func(access MicAccess) {
			switch access {
			case -1:
				txt("Checking microphone access…", font.Line, tone.Text2)
			case MicGranted:
				a.packControls()
			case MicBlocked:
				txt("Android blocked the microphone. Open Permissions in Settings and allow microphone access.", font.Line, tone.Text2)
				button("Open Settings", lookMain, func() {
					go func() {
						if a.Hooks.Speech.Settings() != nil {
							a.soon(func() { a.say("Settings did not open. Open the app permissions in Android settings.", nil) })
						}
					}()
				})
			case MicError:
				txt("The app could not check microphone access. Try again.", font.Line, tone.Text2)
				button("Check again", lookMain, func() { a.checkMic(false) })
			default:
				if access == MicDenied {
					txt("Microphone access is off. Allow access to dictate or type your reply.", font.Line, tone.Text2)
				} else {
					txt("Allow TUIOS to use the microphone while you dictate?", font.Name, tone.Text)
				}
				button("Allow microphone access", lookMain, func() { a.checkMic(true) })
			}
		})
		ui.Show(func() bool { a.on(); return st.download == nil }, func() {
			button(func() string {
				a.on()
				if a.voiceReady() {
					return "Done"
				}
				return "Not now"
			}, lookPlain, func() { st.options.Set(false) })
		})
	})
}

func (a *App) packControls() {
	st := &a.speech
	ui.Show(func() bool { a.on(); return st.download != nil }, func() {
		txt(func() string { a.on(); return fmt.Sprintf("Downloading speech files · %d%%", st.progress) }, font.Name, tone.Text).Role(ui.RoleStatus)
		ui.Box().Style(s.Height(6), s.Background(tone.Fill), s.Radius(3)).Children(func() {
			ui.Box().Style(s.Height(6), s.Width(func() s.Length { a.on(); return s.Percent(float32(st.progress)) }), s.Background(tone.Accent), s.Radius(3))
		})
		button("Cancel download", lookPlain, func() {
			if st.download != nil {
				st.download()
			}
		})
	}, func() {
		ui.Show(func() bool { a.on(); return a.Settings().VoicePack }, func() {
			txt("Dictation is ready. Tap Done. Tap the microphone to start.", font.Line, tone.Text2)
		}, func() {
			txt(func() string {
				a.on()
				if st.issue != "" {
					return st.issue
				}
				return "Download speech files for English, Russian and Ukrainian. Allow 41 MB of space."
			}, font.Line, tone.Text2).Role(ui.RoleStatus)
			button("Download 35.4 MB", lookMain, a.downloadVoice)
		})
	})
}

func (a *App) speechLicenses() {
	show := ui.NewSignal(false)
	button("Speech licenses", lookPlain, func() { show.Set(!show.Peek()) })
	ui.Show(show.Get, func() { txt(voice.Licenses(), font.Small, tone.Text2) })
}

func (a *App) downloadVoice() {
	st := &a.speech
	if st.download != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	a.change(func() { st.download = cancel; st.issue = ""; st.progress = 0 })
	go func() {
		defer cancel()
		prev := 0
		err := a.Hooks.Speech.Install(ctx, func(n, total int64) {
			percent := int(min(99, n*100/total))
			if percent <= prev {
				return
			}
			prev = percent
			a.soon(func() { a.change(func() { st.progress = percent }) })
		})
		a.soon(func() {
			a.change(func() {
				st.download = nil
				switch {
				case err == nil:
				case errors.Is(err, context.Canceled):
					st.issue = "Download canceled. Try again when you are ready."
				case errors.Is(err, syscall.ENOSPC):
					st.issue = "Storage is full. Free 41 MB and try again."
				default:
					st.issue = "The download failed. Check your connection and try again."
				}
			})
			if err == nil {
				a.setSettings(func(s *Settings) { s.VoicePack = true })
			}
		})
	}()
}
