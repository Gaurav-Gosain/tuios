package phone

import (
	"context"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

type testSpeech struct{ voice.Stream }

func (testSpeech) Close() {}

func TestOfflineDictation(t *testing.T) {
	for _, mode := range []string{"hold", "tap", "cancel", "background", "send", "auto", "setup"} {
		t.Run(mode, func(t *testing.T) {
			h := Hooks{Dictate: func() (string, error) { t.Error("Unexpected device speech"); return "", nil }, Speech: &Speech{
				Open: func(string) (voice.Stream, error) { return testSpeech{}, nil },
				Listen: func(ctx context.Context, _ voice.Stream, update func(voiceui.Frame)) (voice.Text, error) {
					update(voiceui.Frame{Stage: voiceui.Listening, Text: voice.Text{Open: "Run"}})
					<-ctx.Done()
					return voice.Text{Settled: "Run checks"}, nil
				},
			}}
			r := newTalk(t, 1, 390, 844, h)
			r.a.setSettings(func(s *Settings) { s.VoicePack = mode != "setup"; s.SendVoice = mode == "auto" })
			r.a.start(TabHome, readerAt)
			r.until("conversation", func() bool { return r.HasText(lineOf(1)) })
			r.settle()
			box, ok := r.Find("Speak")
			if !ok {
				t.Fatal("No microphone")
			}
			at := box.Center()
			if mode == "setup" {
				r.ClickAt(at)
				r.settle()
				for _, name := range []string{"Use device speech", "Download 35.4 MB", "English", "Tilly"} {
					if _, ok := r.Find(name); !ok {
						t.Errorf("Missing %s", name)
					}
				}
				return
			}
			r.FingerDown(at)
			if mode == "tap" || mode == "send" {
				r.FingerUp(at)
			}
			r.until("listening", func() bool { v := r.a.speech.active; return v != nil && v.value.Peek().Stage == voiceui.Listening })
			r.Advance(450 * time.Millisecond)
			switch mode {
			case "tap":
				r.tap("Finish dictation")
			case "send":
				r.tap("Send message")
			case "cancel":
				at.X -= 120
				r.FingerMove(at)
				r.FingerUp(at)
			case "background":
				r.a.SetAway(true)
			default:
				r.FingerUp(at)
			}
			r.until("closed microphone", func() bool { return r.a.speech.active == nil })
			r.settle()
			text := r.a.draft(talkDraft + readerAt.key()).Peek()
			if mode == "tap" || mode == "hold" {
				if text != "Run checks" {
					t.Fatalf("Got %q", text)
				}
			} else if text != "" {
				t.Fatalf("Unexpected draft %q", text)
			}
			if mode == "send" || mode == "auto" {
				r.until("sent", func() bool { return r.b.called("queue Run checks") })
			} else if r.b.called("queue Run checks") {
				t.Fatal("Unexpected send")
			}
		})
	}
}
