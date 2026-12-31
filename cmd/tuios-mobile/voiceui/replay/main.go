//go:build tinyasr && cgo

// Command replay renders ten seconds of dictation to raw RGBA frames on stdout.
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/voiceui"
	"github.com/Gaurav-Gosain/tuios/voice"
	"image/png"
	"os"
	"strconv"
	"time"
)

func check(err error) {
	if err != nil {
		panic(err)
	}
}

func main() {
	design, err := strconv.Atoi(os.Args[1])
	check(err)
	raw, err := os.ReadFile(os.Args[2])
	check(err)
	pcm := make([]float32, 8*16000)
	check(binary.Read(bytes.NewReader(raw), binary.LittleEndian, pcm[6400:6400+len(raw)/4]))
	engine, err := voice.New(os.Args[3], os.Args[4], "en")
	check(err)
	defer engine.Close()
	f := voiceui.Frame{Stage: voiceui.Listening}
	v := voiceui.Screen{Design: design, Recipient: "Atlas", Send: func() {}, Value: ui.NewSignal(f)}
	tt := ui.NewTesterWith(v.View, 360, 780, ui.TesterOptions{Dark: design == 0, Now: time.Unix(1, 0)})
	tt.SetScale(3)
	index := 0
	for frame := range 600 {
		for index+320 <= min(len(pcm), frame*16000/60) {
			block := pcm[index : index+320]
			index += 320
			f.Meter.Feed(block)
			f.Text, err = engine.Push(block)
			check(err)
		}
		if frame == 480 {
			f.Stage = voiceui.Finishing
		}
		if frame == 481 {
			f.Text, err = engine.Finish()
			check(err)
		}
		if frame == 510 {
			f.Stage = voiceui.Sent
		}
		v.Value.Set(f)
		tt.Advance(time.Second/60 - 16*time.Millisecond)
		still := frame == 392 || frame == 335 || frame == 460 || frame == 555
		if !still && os.Getenv("STILLS") != "" {
			continue
		}
		img := tt.Image()
		if img.Bounds().Dx() != 1080 || img.Bounds().Dy() != 2340 {
			panic(img.Bounds())
		}
		if still {
			file, err := os.Create(fmt.Sprintf("%s/%s-%d.png", os.Args[5], voiceui.Names[design], frame))
			check(err)
			check(png.Encode(file, img))
			check(file.Close())
		}
		if os.Getenv("STILLS") == "" {
			_, err = os.Stdout.Write(img.Pix)
			check(err)
		}
	}
}
