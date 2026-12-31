package phone

import (
	"context"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

func voiceFrame(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	dir := os.Getenv("TUIOS_VOICE_FRAMES")
	if dir == "" {
		return
	}
	tt.Advance(time.Second)
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}

func TestDictationSetup(t *testing.T) {
	for _, device := range []struct {
		name string
		w, h float32
	}{{"phone", 360, 760}, {"tablet", 800, 1000}} {
		t.Run(device.name, func(t *testing.T) {
			var approval, attempt atomic.Int32
			var settings atomic.Bool
			h := Hooks{Dictate: func() (string, error) { t.Error("Used device speech"); return "", nil }, Speech: &Speech{
				Access: func(_ context.Context, ask bool) MicAccess {
					if settings.Load() {
						return MicGranted
					}
					if ask {
						approval.Add(1)
					}
					return MicAccess(approval.Load())
				},
				Settings: func() error { settings.Store(true); return nil },
				Install: func(ctx context.Context, progress func(int64, int64)) error {
					progress(15, 40)
					switch attempt.Add(1) {
					case 1:
						<-ctx.Done()
						return ctx.Err()
					case 2:
						return errors.New("offline")
					case 3:
						return &os.PathError{Op: "write", Err: syscall.ENOSPC}
					}
					return nil
				},
			}}
			r := newTalk(t, 1, device.w, device.h, h)
			r.SetInsets(24, 0, 16, 0)
			r.SetDark(device.name == "phone")
			r.a.start(TabHome, readerAt)
			st := &r.a.speech
			r.until("conversation", func() bool { return r.HasText(lineOf(1)) && !st.checking })
			shot := func(name string) { r.settle(); voiceFrame(t, r.Tester, device.name+"-"+name) }
			shot("composer")
			r.tap("Speak")
			shot("permission")
			r.a.change(func() { st.checking = true })
			shot("checking")
			r.a.change(func() { st.checking = false; st.access = MicError })
			shot("access-error")
			r.tap("Check again")
			r.until("retry", func() bool { return st.access == MicAsk && !st.checking })
			r.settle()
			for i, name := range []string{"denied", "blocked"} {
				r.tap("Allow microphone access")
				r.until(name, func() bool { return !st.checking && int(st.access) == i+1 })
				shot(name)
			}
			r.tap("Open Settings")
			r.until("settings", settings.Load)
			r.a.SetAway(true)
			r.settle()
			r.a.SetAway(false)
			r.until("access", func() bool { return st.access == MicGranted })
			r.a.change(func() { st.issue = "The speech files did not load. Download them again." })
			shot("repair")
			r.a.change(func() { st.issue = "" })
			shot("download")
			r.tap("Download 35.4 MB")
			r.until("progress", func() bool { return st.progress == 37 })
			shot("progress")
			r.tap("Cancel download")
			for _, issue := range []struct{ name, want string }{{"canceled", "canceled"}, {"offline", "connection"}, {"full", "41 MB"}} {
				r.until(issue.name, func() bool { return st.download == nil && strings.Contains(st.issue, issue.want) })
				shot(issue.name)
				r.tap("Download 35.4 MB")
			}
			r.until("ready", r.a.voiceReady)
			shot("ready")
			r.tap("Done")
			if st.active != nil || st.options.Peek() {
				t.Fatal("Setup started recording or stayed open")
			}
			d := r.a.draft(talkDraft + readerAt.key())
			run := &voiceRun{draft: d, done: r.a.addVoice(readerAt)}
			r.a.reviewWords(run, []voice.Part{{Heard: "Check the "}, {Heard: "go routine", Suggestion: "goroutine"}, {Heard: " in main.go."}})
			shot("review")
			r.tap("goroutine · Restore “go routine”")
			shot("restored")
			r.tap("Done")
			shot("edit")
			if d.Peek() != "Check the go routine in main.go." {
				t.Fatal(d.Peek())
			}
			r.tap("Send")
			r.until("queue", func() bool { return r.b.called("queue Check the go routine in main.go.") })
			shot("sent")
			r.a.change(func() { st.access = MicAsk })
			r.tap("Speak")
			r.SetPreferences(ui.Preferences{TextScale: 2, ReduceMotion: true})
			shot("permission-large")
		})
	}
}

func TestDictationFrames(t *testing.T) {
	if os.Getenv("TUIOS_VOICE_FRAMES") == "" {
		t.Skip("Set TUIOS_VOICE_FRAMES to render the screens.")
	}
	for _, device := range []struct {
		name string
		w, h float32
	}{{"phone", 360, 760}, {"tablet", 800, 1000}} {
		a := New(&talkBack{}, Hooks{Speech: &Speech{}}, Settings{})
		settings := ui.NewTesterWith(func() {
			ui.Current().SetThemes(themeOf(false, false), themeOf(false, true))
			column(s.Background(tone.Ground), s.Padding(20), s.Height(s.Fill)).Children(func() {
				section("Dictation", "")
				card(a.voiceChoices)
			})
		}, device.w, device.h, ui.TesterOptions{Dark: device.name == "phone"})
		voiceFrame(t, settings, device.name+"-settings")
		settings.Close()
		for i, name := range voiceui.Names {
			f := voiceui.Frame{}
			v := voiceui.Screen{Design: i, Recipient: "reader", Value: ui.NewSignal(f), Cancel: func() {}, Stop: func() {}}
			tt := ui.NewTesterWith(func() {
				ui.Current().SetThemes(themeOf(false, false), themeOf(false, true))
				ui.Overlay(v.View)
			}, device.w, device.h, ui.TesterOptions{Dark: device.name == "phone"})
			tt.SetInsets(24, 0, 16, 0)
			shot := func(stage string) { v.Value.Set(f); voiceFrame(t, tt, device.name+"-"+name+"-"+stage) }
			shot("starting")
			f.Stage = voiceui.Listening
			shot("listening")
			var pcm [320]float32
			for j := range 162 {
				for k := range pcm {
					t := float64(j)
					amp := math.Pow(math.Sin(t*.122), 4) * .11
					pcm[k] = float32(amp * math.Sin(float64(k)*(.076+.035*math.Sin(t*.08))))
				}
				f.Meter.Feed(pcm[:])
			}
			f.Text = voice.Text{Settled: "Open main.go", Open: " and check the goroutine."}
			shot("words")
			if name == "Shell" {
				tt.SetScale(3)
				shot("detail")
				tt.SetScale(1)
			}
			f.Held = true
			shot("held")
			f.Held = false
			f.Stage = voiceui.Finishing
			shot("finishing")
			f.Stage = voiceui.Listening
			tt.SetPreferences(ui.Preferences{TextScale: 2, ReduceMotion: true})
			if device.name == "phone" {
				tt.Resize(320, 568)
			}
			shot("large-static")
			if i == 0 {
				f.Text.Open = strings.Repeat(" and check the results", 5)
				shot("long")
			}
			tt.Close()
		}
	}
}

type countedStream struct {
	voice.Stream
	closed atomic.Int32
}

func (s *countedStream) Close() { s.closed.Add(1) }

func TestDictationInterruption(t *testing.T) {
	for _, mode := range []string{"missing", "headphones", "call", "discard"} {
		t.Run(mode, func(t *testing.T) {
			var opens atomic.Int32
			stream := &countedStream{}
			interrupt := make(chan struct{})
			h := Hooks{Dictate: func() (string, error) { t.Error("Used system speech"); return "", nil }, Speech: &Speech{
				Open: func(string) (voice.Stream, error) {
					opens.Add(1)
					if mode == "missing" {
						return nil, voice.ErrUnavailable
					}
					return stream, nil
				},
				Listen: func(ctx context.Context, _ voice.Stream, update func(voiceui.Frame)) (voice.Text, error) {
					update(voiceui.Frame{Stage: voiceui.Listening, Text: voice.Text{Open: "first words"}})
					select {
					case <-ctx.Done():
					case <-interrupt:
					}
					if mode == "headphones" {
						return voice.Text{}, errors.New("device removed")
					}
					return voice.Text{}, nil
				},
			}}
			r := newTalk(t, 1, 360, 760, h)
			r.a.setSettings(func(s *Settings) { s.VoicePack = true })
			r.a.start(TabHome, readerAt)
			r.until("conversation", func() bool { return r.HasText(lineOf(1)) })
			draft := r.a.draft(talkDraft + readerAt.key())
			draft.Set("Keep this")
			r.settle()
			if opens.Load() != 0 {
				t.Fatal("Loaded before the microphone tap")
			}
			r.tap("Speak")
			st := &r.a.speech
			if mode == "missing" {
				r.until("repair", func() bool { return st.options.Peek() && !r.a.Settings().VoicePack })

				if draft.Peek() != "Keep this" {
					t.Fatal("Lost the previous draft")
				}
				return
			}
			r.until("partial", func() bool { return st.active != nil && st.active.value.Peek().Text.Open != "" })
			if _, ok := r.AccessByRole(ui.RoleButton, "Send message"); ok {
				t.Fatal("Recording has a send button")
			}
			want := "Keep this first words"
			if mode == "discard" {
				r.tap("Cancel")
				want = "Keep this"
			} else {
				close(interrupt)
			}
			r.until("release", func() bool { return st.active == nil && !st.closing })
			r.settle()
			if opens.Load() != 1 || stream.closed.Load() != 1 || draft.Peek() != want || !r.a.Settings().VoicePack || len(r.a.out.all()) != 0 {
				t.Fatalf("Unexpected draft or lifetime: %q", draft.Peek())
			}
			r.b.mu.Lock()
			defer r.b.mu.Unlock()
			for _, call := range r.b.calls {
				if strings.Contains(call, "first words") || strings.Contains(call, "Keep this") {
					t.Fatalf("Draft reached the backend: %s", call)
				}
			}
		})
	}
}
