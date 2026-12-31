package phone

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

// Speech supplies the offline engine and an audio source.
type Speech struct {
	Access   func(context.Context, bool) MicAccess
	Settings func() error
	Read     func(string) error
	Install  func(context.Context, func(int64, int64)) error
	Open     func(string) (voice.Stream, error)
	Listen   func(context.Context, voice.Stream, func(voiceui.Frame)) (voice.Text, error)
}

type speechState struct {
	review     *ui.Signal[*voiceReview]
	reviewOpen *ui.Signal[bool]
	reading    *ui.Signal[bool]
	options    *ui.Signal[bool]
	access     MicAccess
	checking   bool
	progress   int
	download   context.CancelFunc
	interrupt  atomic.Pointer[context.CancelFunc]
	closing    bool
	issue      string
	active     *voiceRun
}

type voiceRun struct {
	draft           *ui.Signal[string]
	name            string
	value           *ui.Signal[voiceui.Frame]
	stop            context.CancelFunc
	done            func(string)
	held, finishing bool
}

func (a *App) voiceChoices() {
	choose("Language", "", setting(a, func(x Settings) int { return x.VoiceLanguage }, func(x *Settings, i int) { x.VoiceLanguage = i }), "English", "Русский", "Українська")
	choose("Display", "", setting(a, func(x Settings) int { return x.VoiceDesign }, func(x *Settings, i int) { x.VoiceDesign = i }), voiceui.Names[:]...)
}

func (a *App) voiceLayer() {
	if a.Hooks.Speech == nil {
		return
	}
	st := &a.speech
	st.options = ui.NewSignal(false)
	a.correctionSheet()
	a.setupSheet()
	size := ui.Current().Size()
	ui.Watch(size.Get, func(now, was ui.Size) {
		if was.Width > 0 && now != was {
			a.finishVoice(st.active)
		}
	})
	ui.Watch(a.keyboardUp, func(up, was bool) {
		if up && !was {
			a.finishVoice(st.active)
		}
	})
	ui.Watch(a.away.Get, func(away, was bool) {
		if !away && was {
			a.checkMic(false)
		}
	})
	a.checkMic(false)
	ui.DynamicOn(func() *voiceRun { a.on(); return st.active }, func(run *voiceRun) {
		if run == nil {
			return
		}
		ui.Overlay(func() {
			ui.Shortcut(0, ui.KeyBack, a.cancelVoice)
			ui.Shortcut(0, ui.KeyEscape, a.cancelVoice)
			v := voiceui.Screen{Recipient: run.name, Design: a.Settings().VoiceDesign, Value: run.value, Cancel: a.cancelVoice, Stop: func() { a.finishVoice(run) }}
			v.View()
		})
	})
	ui.OnCleanup(func() {
		if st.download != nil {
			st.download()
		}
		a.finishVoice(st.active)
	})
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

func (a *App) finishVoice(run *voiceRun) {
	if run == nil || run != a.speech.active || run.finishing {
		return
	}
	run.finishing = true

	f := run.value.Peek()
	f.Stage = voiceui.Finishing
	run.value.Set(f)
	run.stop()
}

func (a *App) startVoice(t *talk, name string, held bool, done func(string)) *voiceRun {
	if a.speech.active != nil || a.speech.closing || a.away.Peek() {
		return nil
	}
	ui.Current().Blur()
	a.stopReading()
	ctx, stop := context.WithTimeout(context.Background(), 2*time.Minute)
	run := &voiceRun{name: name, held: held, done: done, stop: stop, value: ui.NewSignal(voiceui.Frame{Held: held})}
	a.speech.interrupt.Store(&stop)
	a.change(func() { a.speech.active = run; a.speech.closing = true })
	language := [...]string{"en", "ru", "uk"}[max(0, min(2, a.Settings().VoiceLanguage))]
	service := a.Hooks.Speech
	var names []string
	punctuation := a.Settings().SpokenLines
	if language == "en" && t != nil {
		run.draft = a.draft(talkDraft + t.r.key())
		names = a.localNames(t)
	}
	go func() {
		defer stop()
		stream, err := service.Open(language)
		missing := err != nil
		var result, last voice.Text
		if err == nil {
			result, err = service.Listen(ctx, stream, func(f voiceui.Frame) {
				if f.Text.String() != "" {
					last = f.Text
				}
				a.soon(func() {
					if run != a.speech.active || run.finishing {
						return
					}
					f.Held = run.held
					run.value.Set(f)
				})
			})
			stream.Close()
		}
		if strings.TrimSpace(result.String()) == "" {
			result = last
		}
		words := strings.TrimSpace(result.String())
		var parts []voice.Part
		if names != nil && err == nil {
			parts = voice.NewVocabulary(names...).Correct(words, punctuation)
		}
		a.soon(func() {
			a.speech.interrupt.CompareAndSwap(&stop, nil)
			a.change(func() { a.speech.closing = false })
			if run != a.speech.active {
				return
			}
			if missing && !errors.Is(err, voice.ErrUnavailable) {
				a.cancelVoice()
				a.say("Dictation did not start. Close other apps and try again.", nil)
				return
			}
			if missing {
				a.cancelVoice()
				a.setSettings(func(s *Settings) { s.VoicePack = false })
				a.speech.issue = "The speech files did not load. Download them again."
				a.voiceOptions()
				return
			}
			if err != nil {
				a.checkMic(false)
				a.say("The microphone stopped. Check access and try again.", nil)
			}
			if !a.away.Peek() && a.reviewWords(run, parts) {
				a.cancelVoice()
				return
			}
			run.done(words)
			run.done = nil
			a.cancelVoice()
			if a.away.Peek() && a.draftsOff != nil {
				a.flushDrafts(draftRetry)
			}
		})
	}()
	return run
}

func (a *App) mic(t *talk, x *attached) {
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
		if x.busy != "" || a.speech.active != nil || a.speech.closing || a.away.Peek() {
			return nil
		}
		if !a.voiceReady() {
			a.voiceOptions()
			return nil
		}
		return a.startVoice(t, a.nameAt(r), held, a.addVoice(r))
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
			if e.Kind == ui.PointerCancel {
				a.finishVoice(run)
				run = nil
				return
			}
			if dx*dx+dy*dy >= 76*76 {
				a.cancelVoice()
				run = nil
				return
			}
			if e.Kind == ui.PointerRelease {
				if c.Now().Sub(start) >= 300*time.Millisecond {
					a.finishVoice(run)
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
	if a.Hooks.Speech == nil {
		a.dictate(done)
		return
	}
	if !a.voiceReady() || a.startVoice(nil, "Dictation", false, done) == nil {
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
