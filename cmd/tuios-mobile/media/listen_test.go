package media

import (
	"context"
	"errors"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/plugins/audiocapture"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

type localTranscript struct {
	last []float32
}

func (l *localTranscript) Push(pcm []float32) (voice.Text, error) {
	l.last = pcm
	return voice.Text{Open: "private draft"}, nil
}

func (*localTranscript) Finish() (voice.Text, error) {
	return voice.Text{Settled: "private draft"}, nil
}
func (*localTranscript) Close() {}

type denyTransport struct{ t *testing.T }

func (d denyTransport) RoundTrip(*http.Request) (*http.Response, error) {
	d.t.Error("Capture attempted an HTTP request")
	return nil, errors.New("offline")
}

func TestCaptureStaysLocal(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	t.Setenv("TMPDIR", dir)
	old := http.DefaultTransport
	http.DefaultTransport = denyTransport{t}
	defer func() { http.DefaultTransport = old }()
	stream := &localTranscript{}
	ctx, stop := context.WithTimeout(context.Background(), time.Second)
	defer stop()
	backend := audiocapture.NewToneBackend(170, .12, audiocapture.PresetSpeech, 16000, true)
	got, err := capture(ctx, stream, func(f voiceui.Frame) {
		if f.Text.Open != "" {
			stop()
		}
	}, backend)
	if err != nil || got.Settled != "private draft" || len(stream.last) == 0 {
		t.Fatalf("No local result: %v %v", got, err)
	}
	for _, v := range stream.last {
		if v != 0 {
			t.Fatal("PCM remained in the read buffer")
		}
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 0 {
		t.Fatalf("Capture left files: %v %v", files, err)
	}
}
