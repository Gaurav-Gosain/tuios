package phone

import (
	"context"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

// Speech supplies the offline engine and an audio source.
type Speech struct {
	ProjectNames func(machine, dir string) []string
	Read         func(string) error
	Install      func(context.Context) error
	Open         func(string) (voice.Stream, error)
	Listen       func(context.Context, voice.Stream, func(voiceui.Frame)) (voice.Text, error)
}

type speechState struct {
	review      *ui.Signal[*voiceReview]
	reviewOpen  *ui.Signal[bool]
	reading     *ui.Signal[bool]
	options     *ui.Signal[bool]
	fallback    func()
	downloading bool
	issue       string
	active      *voiceRun
}

type voiceRun struct {
	draft                    *ui.Signal[string]
	name                     string
	value                    *ui.Signal[voiceui.Frame]
	stop                     context.CancelFunc
	done                     func(string)
	send                     func() bool
	held, finishing, publish bool
}

func (a *App) voiceChoices() {
	choose("Language", "", setting(a, func(x Settings) int { return x.VoiceLanguage }, func(x *Settings, i int) { x.VoiceLanguage = i }), "English", "Русский", "Українська")
	choose("Display", "", setting(a, func(x Settings) int { return x.VoiceDesign }, func(x *Settings, i int) { x.VoiceDesign = i }), voiceui.Names[:]...)
}

func (a *App) voiceOptions(fallback func()) {
	a.speech.fallback = fallback
	a.speech.options.Set(true)
}

func (a *App) voiceLayer() {
	if a.Hooks.Speech == nil {
		return
	}
	st := &a.speech
	st.options = ui.NewSignal(false)
	a.correctionSheet()
	a.sheet(st.options, "Dictation", .94, func() {
		txt("Offline dictation never saves audio or sends it off this device.", font.Line, tone.Text)
		a.voiceChoices()
		txt(func() string {
			a.on()
			if st.downloading {
				return "Downloading speech files…"
			}
			if st.issue != "" {
				return st.issue
			}
			if a.Settings().VoicePack {
				return "Offline dictation is ready."
			}
			return "All three languages use one download (35.4 MB)."
		}, font.Line, tone.Text2)
		ui.Show(func() bool { a.on(); return !st.downloading && !a.Settings().VoicePack }, func() {
			button("Download 35.4 MB", lookPlain, a.downloadVoice)
		})
		ui.Show(func() bool { a.on(); return st.fallback != nil }, func() {
			txt("The device speech service can send audio to its servers.", font.Small, tone.Text2)
			button("Use device speech", lookPlain, func() {
				fallback := st.fallback
				st.options.Set(false)
				if fallback != nil {
					fallback()
				}
			})
		})
		show := ui.NewSignal(false)
		button("Speech licenses", lookPlain, func() { show.Set(!show.Peek()) })
		ui.Show(show.Get, func() { txt(voice.Licenses(), font.Small, tone.Text2) })
	})
	ui.DynamicOn(func() *voiceRun { a.on(); return st.active }, func(run *voiceRun) {
		if run == nil {
			return
		}
		ui.Overlay(func() {
			ui.Shortcut(0, ui.KeyBack, a.cancelVoice)
			ui.Shortcut(0, ui.KeyEscape, a.cancelVoice)
			v := voiceui.Screen{Recipient: run.name, Design: a.Settings().VoiceDesign, Value: run.value, Cancel: a.cancelVoice, Stop: func() { a.finishVoice(run, false) }}
			if run.send != nil {
				v.Send = func() { a.finishVoice(run, true) }
			}
			v.View()
		})
	})
	ui.OnCleanup(a.cancelVoice)
}

func (a *App) downloadVoice() {
	st := &a.speech
	if st.downloading {
		return
	}
	a.change(func() { st.downloading = true; st.issue = "" })
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		err := a.Hooks.Speech.Install(ctx)
		a.later(func() {
			a.change(func() { st.downloading = false })
			if err != nil {
				a.change(func() { st.issue = "The download failed. Check the connection and try again." })
				return
			}
			a.setSettings(func(s *Settings) { s.VoicePack = true })
			st.options.Set(false)
			a.say("Offline dictation is ready. Tap the microphone to start.", nil)
		})
	}()
}

func (a *App) cancelVoice() {
	run := a.speech.active
	if run == nil {
		return
	}
	a.change(func() { a.speech.active = nil })
	run.stop()
	if run.done != nil {
		run.done("")
	}
}

func (a *App) finishVoice(run *voiceRun, publish bool) {
	if run == nil || run != a.speech.active || run.finishing {
		return
	}
	run.finishing = true
	run.publish = publish && run.send != nil
	f := run.value.Peek()
	f.Stage = voiceui.Finishing
	run.value.Set(f)
	run.stop()
}

func (a *App) startVoice(t *talk, name string, held bool, done func(string), send func() bool) *voiceRun {
	if a.speech.active != nil {
		return nil
	}
	a.stopReading()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	run := &voiceRun{name: name, held: held, done: done, send: send, stop: stop, value: ui.NewSignal(voiceui.Frame{Held: held})}
	a.change(func() { a.speech.active = run })
	language := [...]string{"en", "ru", "uk"}[max(0, min(2, a.Settings().VoiceLanguage))]
	service := a.Hooks.Speech
	var names func() voice.Vocabulary
	punctuation := a.Settings().SpokenLines
	if language == "en" && t != nil {
		run.draft = a.draft(talkDraft + t.r.key())
		names = a.recordingNames(t)
	}
	go func() {
		defer stop()
		stream, err := service.Open(language)
		var result voice.Text
		if err == nil {
			defer stream.Close()
			result, err = service.Listen(ctx, stream, func(f voiceui.Frame) {
				a.soon(func() {
					if run != a.speech.active || run.finishing {
						return
					}
					f.Held = run.held
					run.value.Set(f)
				})
			})
		}
		words := strings.TrimSpace(result.String())
		var parts []voice.Part
		if names != nil && err == nil {
			parts = names().Correct(words, punctuation)
		}
		a.soon(func() {
			if run != a.speech.active {
				return
			}
			if err != nil {
				a.cancelVoice()
				a.setSettings(func(s *Settings) { s.VoicePack = false })
				a.change(func() { a.speech.issue = "Offline dictation stopped. Check microphone access or use device speech." })
				a.say("Offline dictation stopped. Tap the microphone for options.", nil)
				return
			}
			f := run.value.Peek()
			f.Text = result
			f.Stage = voiceui.Finishing
			run.value.Set(f)
			if a.reviewWords(run, parts) {
				a.cancelVoice()
				return
			}
			run.done(words)
			run.done = nil
			if words != "" && run.publish && run.send() {
				f.Stage = voiceui.Sent
				run.value.Set(f)
				a.after(950*time.Millisecond, func() {
					if run == a.speech.active {
						a.cancelVoice()
					}
				})
			} else {
				a.cancelVoice()
			}
		})
	}()
	return run
}

func (a *App) mic(t *talk, x *attached, send func()) {
	r := t.r
	if a.Hooks.Speech == nil {
		roundIcon("mic", "Speak", func() { a.speakTo(r) }).Disabled(func() bool { a.on(); return x.busy != "" })
		return
	}
	var run *voiceRun
	var start time.Time
	var origin ui.Point
	var pressed bool
	begin := func(held bool) *voiceRun {
		if x.busy != "" || a.speech.active != nil {
			return nil
		}
		if !a.Settings().VoicePack {
			a.voiceOptions(func() { a.deviceTo(r) })
			return nil
		}
		draft := a.draft(talkDraft + r.key())
		seq := a.navSeq.Load()
		submit := func() bool {
			if seq != a.navSeq.Load() || a.away.Peek() {
				return false
			}
			send()
			return draft.Peek() == ""
		}
		return a.startVoice(t, a.nameAt(r), held, a.addVoice(r), submit)
	}
	c := ui.Current()
	roundIcon("mic", "Speak", func() {
		if !pressed {
			begin(false)
		}
	}).Description("Tap to speak. Hold and release to finish. Slide away to cancel.").OnPointer(func(e ui.PointerEvent) {
		switch e.Kind {
		case ui.PointerPress:
			if e.Button != 0 {
				return
			}
			pressed = true
			origin = e.Window
			start = c.Now()
			run = begin(true)
		case ui.PointerMove, ui.PointerRelease, ui.PointerCancel:
			if !pressed {
				return
			}
			if e.Kind != ui.PointerMove {
				c.Post(func() { pressed = false })
			}
			if run == nil || run != a.speech.active {
				return
			}
			dx, dy := origin.X-e.Window.X, origin.Y-e.Window.Y
			if e.Kind == ui.PointerCancel || dx*dx+dy*dy >= 76*76 {
				a.cancelVoice()
				run = nil
				return
			}
			if e.Kind == ui.PointerRelease {
				if c.Now().Sub(start) >= 300*time.Millisecond {
					a.finishVoice(run, a.Settings().SendVoice)
				} else {
					run.held = false
					f := run.value.Peek()
					f.Held = false
					run.value.Set(f)
				}
				run = nil
			}
		}
	})
}

func (a *App) dictateField(done func(string)) {
	if a.Hooks.Speech == nil || !a.Settings().VoicePack {
		a.dictate(done)
		return
	}
	if a.startVoice(nil, "Dictation", false, done, nil) == nil {
		done("")
	}
}

func (a *App) stopReading() {
	if p := a.speech.reading; p != nil {
		p.Set(false)
		a.speech.reading = nil
		go a.Hooks.Speech.Read("")
	}
}

func (a *App) readAnswer(playing *ui.Signal[bool], text string) {
	if p := a.speech.reading; p != nil {
		p.Set(false)
	}
	a.speech.reading = playing
	playing.Set(true)
	go func() {
		err := a.Hooks.Speech.Read(text)
		a.soon(func() {
			if a.speech.reading == playing {
				playing.Set(false)
				a.speech.reading = nil
				if err != nil {
					a.say("The device could not read this answer. Check the voice settings.", nil)
				}
			}
		})
	}()
}
