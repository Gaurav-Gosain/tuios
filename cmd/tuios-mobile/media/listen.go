package media

import (
	"context"
	"errors"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/audiocapture"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
)

// Listen consumes microphone samples until the caller requests the final pass.
func Listen(ctx context.Context, stream voice.Stream, update func(voiceui.Frame)) (voice.Text, error) {
	if ctx.Err() != nil {
		return voice.Text{}, nil
	}
	plugin := mygo.Native("tuiosmedia")
	ctx, stop := context.WithCancel(ctx)
	defer stop()
	off := plugin.On("interrupted", func([]byte) { stop() })
	defer off()
	var ready bool
	defer func() {
		cleanup, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_ = plugin.Call(cleanup, "unwatchMic", nil, nil)
	}()
	if err := plugin.Call(ctx, "watchMic", nil, &ready); err != nil || !ready {
		return voice.Text{}, errors.New("The microphone is busy. Try again.")
	}
	return capture(ctx, stream, update, nil)
}

func capture(ctx context.Context, stream voice.Stream, update func(voiceui.Frame), backend audiocapture.Backend) (voice.Text, error) {
	var f voiceui.Frame
	ctx, stop := context.WithCancelCause(ctx)
	defer stop(nil)
	if ctx.Err() != nil {
		return f.Text, nil
	}
	rec, err := audiocapture.Open(audiocapture.Options{Format: audiocapture.PresetSpeech, HighPass: true, Backend: backend, OnError: stop})
	if err != nil {
		return f.Text, err
	}
	defer rec.Close()
	if err = rec.Start(); err != nil {
		return f.Text, err
	}
	f.Stage = voiceui.Listening
	update(f)
	var pcm [320]float32
	defer clear(pcm[:])
	start := time.Now()
	for ctx.Err() == nil {
		n := 0
		for n < len(pcm) && ctx.Err() == nil {
			read, e := rec.ReadFloat32(ctx, pcm[n:])
			if e != nil && ctx.Err() == nil {
				return f.Text, e
			}
			n += read
		}
		if n != 0 {
			f.Meter.Feed(pcm[:n])
			f.Text, err = stream.Push(pcm[:n])
			if err != nil {
				return f.Text, err
			}
			update(f)
		}
		if rec.DroppedFrames() > 0 || time.Since(start).Seconds() > float64(f.Meter.Seconds)+1.5 {
			return f.Text, errors.New("Speech recognition fell behind. Try again.")
		}
	}
	if err := rec.Stop(); err != nil {
		return f.Text, err
	}
	if err := context.Cause(ctx); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return f.Text, err
	}
	f.Stage = voiceui.Finishing
	update(f)
	return stream.Finish()
}
