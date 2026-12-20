package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"os"
	"os/exec"
	"strconv"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/childproc"
)

const (
	previewPlayFramesMax = 48
	previewPlayFPSMax    = 30
	previewPlayPxMax     = 1280
	previewPlayBytesMax  = 24 << 20
	previewGIFDelayMs    = 100
)

func previewPlay(ctx context.Context, f *os.File, size int64, ext string, maxPx int, want PreviewWant, out map[string]any) {
	maxPx = min(maxPx, previewPlayPxMax)
	count := min(max(want.Frames, 1), previewPlayFramesMax)
	switch {
	case ext == ".gif":
		out["kind"] = "image"
		previewGIFPlay(ctx, f, size, maxPx, max(want.FrameFrom, 0), count, out)
	case previewVideoExt[ext]:
		out["kind"] = "video"
		previewFilmPlay(ctx, f, maxPx, max(want.AtMs, 0), count, min(max(want.FPS, 1), previewPlayFPSMax), out)
	default:
		out["kind"] = "binary"
		out["note"] = "This file does not play."
	}
}

func previewGIFAll(f *os.File, size int64) (*gif.GIF, image.Config, bool) {
	if size > previewImageMax {
		return nil, image.Config{}, false
	}
	b, err := readAllOf(f, previewImageMax)
	if err != nil {
		return nil, image.Config{}, false
	}
	cfg, err := gif.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width > previewImageDimMax || cfg.Height > previewImageDimMax {
		return nil, image.Config{}, false
	}
	frames, cut := previewGIFCut(b, previewGIFFrames)
	if frames < 1 || cut == nil || int64(cfg.Width)*int64(cfg.Height)*int64(frames+previewGIFCanvases) > previewDecodeMax {
		return nil, image.Config{}, false
	}
	all, err := gif.DecodeAll(bytes.NewReader(cut))
	if err != nil || len(all.Image) == 0 {
		return nil, image.Config{}, false
	}
	return all, cfg, true
}

func previewGIFWalk(all *gif.GIF, cfg image.Config, last int, fn func(i int, canvas *image.RGBA) bool) {
	canvas := image.NewRGBA(image.Rect(0, 0, cfg.Width, cfg.Height))
	var before []uint8
	for i := 0; i <= last && i < len(all.Image); i++ {
		frame := all.Image[i]
		if all.Disposal[i] == gif.DisposalPrevious {
			before = append(before[:0], canvas.Pix...)
		}
		draw.Draw(canvas, frame.Bounds(), frame, frame.Bounds().Min, draw.Over)
		if !fn(i, canvas) {
			return
		}
		switch all.Disposal[i] {
		case gif.DisposalBackground:
			draw.Draw(canvas, frame.Bounds(), image.NewUniform(color.Transparent), image.Point{}, draw.Src)
		case gif.DisposalPrevious:
			copy(canvas.Pix, before)
		}
	}
}

func previewGIFDelay(all *gif.GIF, i int) int {
	if i < len(all.Delay) && all.Delay[i] >= 2 {
		return all.Delay[i] * 10
	}
	return previewGIFDelayMs
}

func previewGIFPlay(ctx context.Context, f *os.File, size int64, maxPx, from, count int, out map[string]any) {
	select {
	case previewDecodeSlot <- struct{}{}:
		defer func() { <-previewDecodeSlot }()
	case <-ctx.Done():
		out["note"] = string(noteTooSlow)
		return
	}
	all, cfg, ok := previewGIFAll(f, size)
	if !ok {
		out["note"] = string(noteUnreadable)
		return
	}
	out["width"], out["height"] = cfg.Width, cfg.Height
	out["pages"] = len(all.Image)
	out["frame_from"] = from
	frames, delays := []string{}, []int{}
	held := 0
	previewGIFWalk(all, cfg, from+count-1, func(i int, canvas *image.RGBA) bool {
		if i < from {
			return true
		}
		if ctx.Err() != nil || held > previewPlayBytesMax {
			return false
		}
		data, _, err := encodePreview(fit(canvas, maxPx), false)
		if err != nil {
			return false
		}
		held += len(data)
		frames = append(frames, base64.StdEncoding.EncodeToString(data))
		delays = append(delays, previewGIFDelay(all, i))
		return true
	})
	out["frames"], out["delays"] = frames, delays
}

func previewFilmPlay(ctx context.Context, f *os.File, maxPx int, atMs int64, count, fps int, out map[string]any) {
	out["at_ms"] = atMs
	out["frame_from"] = 0
	if !previewToolsReadFD || previewToolMissing("ffmpeg") {
		out["note"] = "This machine has no ffmpeg, so the film cannot play."
		return
	}
	frames, delays := []string{}, []int{}
	step := 1000 / fps
	ended := false
	previewFilmStreams.Lock()
	s, err := previewFilmStreamFor(f, atMs, maxPx, fps)
	if err == nil {
		stop := context.AfterFunc(ctx, s.stop)
		held := 0
		for len(frames) < count && held <= previewPlayBytesMax {
			jpg, rerr := s.frame()
			if rerr != nil {
				ended = true
				break
			}
			held += len(jpg)
			frames = append(frames, base64.StdEncoding.EncodeToString(jpg))
			delays = append(delays, step)
		}
		stop()
		s.next = atMs + int64(len(frames)*step)
		if ended || ctx.Err() != nil {
			s.stop()
			previewFilmStreams.s = nil
		} else {
			s.idleAfter(previewFilmStreamIdle)
		}
	}
	previewFilmStreams.Unlock()
	if len(frames) == 0 && !ended {
		out["note"] = "No frame could be read from the film."
		return
	}
	out["frames"], out["delays"] = frames, delays
	out["mime"] = "image/jpeg"
	if ended {
		out["ended"] = true
	}
}

const previewFilmStreamIdle = 5 * time.Second

type previewFilmStream struct {
	key  string
	next int64
	step int64
	cmd  *exec.Cmd
	out  *bufio.Reader
	idle *time.Timer
}

var previewFilmStreams struct {
	sync.Mutex
	s *previewFilmStream
}

func previewFilmStreamFor(f *os.File, atMs int64, maxPx, fps int) (*previewFilmStream, error) {
	key := f.Name() + "|" + strconv.Itoa(maxPx) + "|" + strconv.Itoa(fps)
	if fi, err := f.Stat(); err == nil {
		key += "|" + strconv.FormatInt(fi.Size(), 10) + "|" + strconv.FormatInt(fi.ModTime().UnixNano(), 10)
	}
	if s := previewFilmStreams.s; s != nil {
		if s.key == key && max(s.next-atMs, atMs-s.next) <= s.step/2 {
			if s.idle != nil {
				s.idle.Stop()
			}
			return s, nil
		}
		s.stop()
		previewFilmStreams.s = nil
	}
	bin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, err
	}
	args := []string{"-v", "error", "-nostdin", "-protocol_whitelist", previewProtocols, "-format_whitelist", previewFormats}
	if atMs > 0 {
		args = append(args, "-ss", strconv.FormatFloat(float64(atMs)/1000, 'f', 3, 64))
	}
	scale := "fps=" + strconv.Itoa(fps) + ",scale='min(" + strconv.Itoa(maxPx) + ",iw)':'min(" + strconv.Itoa(maxPx) + ",ih)':force_original_aspect_ratio=decrease"
	args = append(args, "-i", fdArg, "-an", "-sn", "-vf", scale, "-f", "image2pipe", "-vcodec", "mjpeg", "-q:v", "5", "-")
	cmd := childproc.Command(bin, args...)
	cmd.ExtraFiles = []*os.File{f}
	pipe, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	s := &previewFilmStream{key: key, next: atMs, step: int64(1000 / fps), cmd: cmd, out: bufio.NewReaderSize(pipe, 256<<10)}
	previewFilmStreams.s = s
	return s, nil
}

func (s *previewFilmStream) stop() {
	if s.idle != nil {
		s.idle.Stop()
	}
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
		go func() { _ = s.cmd.Wait() }()
	}
}

func (s *previewFilmStream) idleAfter(d time.Duration) {
	s.idle = time.AfterFunc(d, func() {
		previewFilmStreams.Lock()
		defer previewFilmStreams.Unlock()
		if previewFilmStreams.s == s {
			s.stop()
			previewFilmStreams.s = nil
		}
	})
}

func (s *previewFilmStream) frame() ([]byte, error) {
	for {
		b, err := s.out.ReadByte()
		if err != nil {
			return nil, err
		}
		if b != 0xff {
			continue
		}
		if b, err = s.out.ReadByte(); err != nil {
			return nil, err
		}
		if b == 0xd8 {
			break
		}
		_ = s.out.UnreadByte()
	}
	jpg := []byte{0xff, 0xd8}
	for {
		chunk, err := s.out.ReadBytes(0xd9)
		jpg = append(jpg, chunk...)
		if err != nil {
			return nil, err
		}
		if n := len(jpg); n >= 4 && jpg[n-2] == 0xff {
			return jpg, nil
		}
		if len(jpg) > previewPlayBytesMax {
			return nil, errors.New("a frame is too large")
		}
	}
}
