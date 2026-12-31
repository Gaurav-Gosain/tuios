package look

import (
	"context"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/preview"
)

const (
	filmPx      = 1600
	stripFrames = 7
	stripPx     = 320
)

type filmView struct {
	ready   *ui.Signal[bool]
	err     *ui.Signal[string]
	frame   *ui.Signal[ui.ImageSource]
	at      *ui.Signal[int64]
	want    *ui.Signal[int64]
	failed  *ui.Signal[string]
	strip   *ui.Signal[bool]
	pics    [stripFrames]*ui.Signal[ui.ImageSource]
	facts   preview.Facts
	reading bool
	stripOn bool
	c       *ui.Context
	ctx     context.Context
	path    string
}

func mediaText(err error) string {
	if nt, ok := err.(preview.ErrNoTool); ok {
		return "Install " + string(nt) + " to show this file."
	}
	return ErrText(err)
}

func (l *Look) film() *filmView {
	if l.fm != nil {
		return l.fm
	}
	fm := &filmView{ready: ui.NewSignal(false), err: ui.NewSignal(""), frame: ui.NewSignal[ui.ImageSource](nil),
		at: ui.NewSignal[int64](-1), want: ui.NewSignal[int64](0), failed: ui.NewSignal(""), strip: ui.NewSignal(false),
		c: ui.Current(), ctx: l.ctx, path: l.Path}
	for i := range fm.pics {
		fm.pics[i] = ui.NewSignal[ui.ImageSource](nil)
	}
	l.fm = fm
	audio := l.kind == preview.Audio
	go func() {
		f, err := preview.MediaFacts(fm.ctx, fm.path)
		fm.c.Post(func() {
			if fm.ctx.Err() != nil {
				return
			}
			if err != nil {
				fm.err.Set(mediaText(err))
				return
			}
			fm.facts = f
			fm.ready.Set(true)
			switch {
			case !audio:
				fm.seek(f.DurationMs / 20)
			case f.Cover:
				fm.cover()
			}
		})
	}()
	return fm
}

func (fm *filmView) cover() {
	go func() {
		ctx, cancel := context.WithTimeout(fm.ctx, 10*time.Second)
		defer cancel()
		img, err := preview.Frame(ctx, fm.path, 0, 800)
		if err != nil {
			return
		}
		bm := ui.NewBitmap(img)
		fm.c.Post(func() { fm.frame.Set(bm) })
	}()
}

func (fm *filmView) seek(ms int64) {
	if !fm.ready.Peek() {
		return
	}
	fm.want.Set(min(max(ms, 0), max(fm.facts.DurationMs-1, 0)))
	fm.read()
}

func (fm *filmView) read() {
	at := fm.want.Peek()
	if fm.reading || at == fm.at.Peek() {
		return
	}
	fm.reading = true
	go func() {
		img, err := preview.Frame(fm.ctx, fm.path, at, filmPx)
		var bm *ui.Bitmap
		if err == nil {
			bm = ui.NewBitmap(img)
		}
		fm.c.Post(func() {
			fm.reading = false
			if fm.ctx.Err() != nil {
				return
			}
			if err != nil {
				msg := "This frame could not be read."
				if _, ok := err.(preview.ErrNoTool); ok {
					msg = mediaText(err)
				}
				fm.failed.Set(msg)
			} else {
				fm.failed.Set("")
				fm.frame.Set(bm)
				fm.at.Set(at)
			}
			if fm.want.Peek() != at {
				fm.read()
			}
		})
	}()
}

func (fm *filmView) readStrip() {
	if fm.stripOn {
		return
	}
	fm.stripOn = true
	dur := fm.facts.DurationMs
	go func() {
		for i := range stripFrames {
			at := dur * int64(2*i+1) / (2 * stripFrames)
			img, err := preview.Frame(fm.ctx, fm.path, at, stripPx)
			if fm.ctx.Err() != nil {
				return
			}
			if err != nil {
				continue
			}
			bm := ui.NewBitmap(img)
			fm.c.Post(func() { fm.pics[i].Set(bm) })
		}
	}()
}

func (fm *filmView) key(k ui.KeyEvent) bool {
	if !fm.ready.Peek() || fm.facts.DurationMs <= 0 {
		return false
	}
	step := max(fm.facts.DurationMs/20, 1)
	switch {
	case k.Key == ui.KeyLeft, k.Key == ui.KeyK && k.Mods&ui.Shift != 0:
		fm.seek(fm.want.Peek() - step)
	case k.Key == ui.KeyRight, k.Key == ui.KeyJ && k.Mods&ui.Shift != 0:
		fm.seek(fm.want.Peek() + step)
	case k.Key == ui.KeyHome:
		fm.seek(0)
	case k.Key == ui.KeyEnd:
		fm.seek(fm.facts.DurationMs)
	case k.Key == ui.KeyT:
		fm.toggleStrip()
	default:
		return false
	}
	return true
}

func (fm *filmView) toggleStrip() {
	fm.strip.Set(!fm.strip.Peek())
	if fm.strip.Peek() {
		fm.readStrip()
	}
}

func (l *Look) filmBody() {
	fm := l.film()
	audio := l.kind == preview.Audio
	ui.DynamicOn(func() [2]any { return [2]any{fm.ready.Get(), fm.err.Get()} }, func(k [2]any) {
		switch {
		case k[1].(string) != "":
			Failed(k[1].(string))
		case !k[0].(bool):
			waiting(l.Name)
		case audio:
			fm.audio(l.Name)
		default:
			fm.view()
		}
	})
}

func fill() s.Attr {
	return s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Width(s.Fill), s.Height(s.Fill))
}

func (fm *filmView) view() {
	f := fm.facts
	stage := ui.Box().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0), s.Overflow(s.Clip), s.Background(s.RGBA(0, 0, 0, 0.92)))
	stage.Label("Frame").OnScroll(func(e ui.ScrollEvent) bool {
		fm.seek(fm.want.Peek() + int64(e.DY/10*float32(f.DurationMs)/100))
		return true
	}).Children(func() {
		ui.Image(func() ui.ImageSource { return fm.frame.Get() }).Fit(ui.Contain).Style(fill())
		ui.Show(func() bool { return fm.frame.Get() == nil && fm.failed.Get() == "" }, func() {
			ui.Column().Style(fill(), s.Align(s.Center), s.Justify(s.Center)).Children(func() { ui.Spinner() })
		})
		ui.Show(func() bool { return fm.frame.Get() == nil && fm.failed.Get() != "" }, func() {
			ui.Text(fm.failed.Get).Style(fill(), s.TextAlign(s.Center), s.Align(s.Center), s.Justify(s.Center),
				s.FontSize(13), s.TextColor(s.RGBA(255, 255, 255, 0.7)))
		})
	})
	ui.Show(fm.strip.Get, fm.stripRow)
	fm.bar()
	var facts []string
	if f.W > 0 {
		facts = append(facts, strconv.Itoa(f.W)+" × "+strconv.Itoa(f.H))
	}
	if f.VideoCodec != "" {
		facts = append(facts, codecName(f.VideoCodec))
	}
	if f.FPS > 0 {
		facts = append(facts, trimFloat(f.FPS)+" fps")
	}
	if f.AudioCodec != "" {
		facts = append(facts, "Sound: "+codecName(f.AudioCodec))
	} else {
		facts = append(facts, "No sound")
	}
	ui.Row().Style(s.Height(28), s.NoShrink(true), s.Padding(0, 14), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		ui.Text(strings.Join(facts, " · ")).Style(s.FontSize(12), s.TextColor(theme.Text4), s.SingleLine(true), s.MinWidth(0))
	})
}

func (fm *filmView) bar() {
	dur := max(fm.facts.DurationMs, 1)
	step := max(dur/20, 1)
	ui.Row().Style(s.Height(40), s.NoShrink(true), s.Padding(0, 10), s.Gap(10), s.Align(s.Center), s.Width(s.Fill)).Children(func() {
		glyph("←", func() string { return "Go back 5% (Left)" }, func() { fm.seek(fm.want.Peek() - step) })
		glyph("→", func() string { return "Go on 5% (Right)" }, func() { fm.seek(fm.want.Peek() + step) })
		ui.Text(func() string { return clock(fm.want.Get()) }).Style(s.FontSize(12), s.TextColor(theme.Text), s.SingleLine(true), s.NoShrink(true))
		track := ui.Box().Style(s.Grow(1), s.Height(24), s.Cursor(s.CursorPointer))
		held := false
		to := func(x float32) {
			if w := track.Bounds().W; w > 0 {
				fm.seek(int64(min(max(x/w, 0), 1) * float32(dur)))
			}
		}
		track.Label("Position").Role(ui.RoleSlider).OnPointer(func(e ui.PointerEvent) {
			switch e.Kind {
			case ui.PointerPress:
				held = e.Button == 0
				if held {
					to(e.X)
				}
			case ui.PointerMove:
				if held {
					to(e.X)
				}
			case ui.PointerRelease, ui.PointerCancel:
				held = false
			}
		}).Children(func() {
			line := s.Of(s.Position(s.Absolute), s.Left(0), s.Top(10), s.Height(4), s.Radius(2))
			ui.Box().Style(line, s.Right(0), s.Background(theme.Fill))
			ui.Box().Style(line, s.Background(theme.Text3), s.Width(func() s.Length {
				return s.Percent(100 * float32(max(fm.at.Get(), 0)) / float32(dur))
			}))
			ui.Box().Style(s.Position(s.Absolute), s.Top(6), s.Width(12), s.Height(12), s.Radius(6), s.Background(theme.Text),
				s.MarginLeft(-6), s.Left(func() s.Length { return s.Percent(100 * float32(fm.want.Get()) / float32(dur)) }))
		})
		ui.Text(clock(dur)).Style(s.FontSize(12), s.TextColor(theme.Text3), s.SingleLine(true), s.NoShrink(true))
		glyph(func() string {
			if fm.strip.Get() {
				return "Hide frames"
			}
			return "Frames"
		}, func() string { return "Show a strip of frames (t)" }, fm.toggleStrip)
	})
}

func (fm *filmView) stripRow() {
	dur := fm.facts.DurationMs
	ui.Row().Style(s.Height(72), s.NoShrink(true), s.Padding(8, 10, 0, 10), s.Gap(6), s.Width(s.Fill)).Children(func() {
		for i := range stripFrames {
			at := dur * int64(2*i+1) / (2 * stripFrames)
			half := dur / (2 * stripFrames)
			cell := ui.Box().Style(s.Grow(1), s.Basis(0), s.MinWidth(0), s.Height(s.Fill), s.Radius(6), s.Overflow(s.Clip), s.Cursor(s.CursorPointer),
				s.Background(s.RGBA(0, 0, 0, 0.85)), s.BorderWidth(2), s.BorderColor(func() s.Color {
					if a := fm.at.Get(); a >= at-half && a < at+half {
						return s.Palette.Accent
					}
					return s.Transparent
				}))
			cell.Label("Go to " + clock(at)).Tooltip(clock(at)).Focusable().Role(ui.RoleButton).OnClick(func() { fm.seek(at) }).Children(func() {
				ui.Image(func() ui.ImageSource { return fm.pics[i].Get() }).Fit(ui.Cover).Style(fill())
			})
		}
	})
}

func (fm *filmView) audio(name string) {
	f := fm.facts
	tag := func(k string) string { return strings.TrimSpace(f.Tags[k]) }
	title := tag("title")
	if title == "" {
		title = name
	}
	var by []string
	for _, k := range []string{"artist", "album"} {
		if v := tag(k); v != "" {
			by = append(by, v)
		}
	}
	var rows [][2]string
	add := func(k, v string) {
		if v != "" {
			rows = append(rows, [2]string{k, v})
		}
	}
	if f.DurationMs > 0 {
		add("Length", clock(f.DurationMs))
	}
	add("Codec", codecName(f.AudioCodec))
	if f.SampleRate > 0 {
		add("Sample rate", trimFloat(float64(f.SampleRate)/1000)+" kHz")
	}
	switch f.Channels {
	case 0:
	case 1:
		add("Channels", "Mono")
	case 2:
		add("Channels", "Stereo")
	default:
		add("Channels", strconv.Itoa(f.Channels))
	}
	if f.BitRate > 0 {
		add("Bit rate", strconv.FormatInt(f.BitRate/1000, 10)+" kb/s")
	}
	add("Date", tag("date"))
	add("Track", tag("track"))
	add("Genre", tag("genre"))
	add("Album artist", tag("album_artist"))
	ui.ScrollView().Style(s.Grow(1), s.Width(s.Fill), s.MinHeight(0)).Children(func() {
		ui.Column().Style(s.Width(s.Fill), s.Padding(28, 24), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(220), s.Height(220), s.Radius(12), s.Overflow(s.Clip), s.Background(theme.Fill),
				s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return fm.frame.Get() == nil }, func() {
					ui.Text("♪").Style(s.FontSize(64), s.TextColor(theme.Text4))
				})
				ui.Image(func() ui.ImageSource { return fm.frame.Get() }).Fit(ui.Cover).Style(fill())
			})
			ui.Column().Style(s.Gap(4), s.Align(s.Center), s.MaxWidth(420)).Children(func() {
				ui.Text(title).Style(s.FontSize(15), s.FontWeight(s.Semibold), s.TextColor(theme.Text), s.TextAlign(s.Center), s.MaxLines(2))
				if len(by) > 0 {
					ui.Text(strings.Join(by, " · ")).Style(s.FontSize(13), s.TextColor(theme.Text3), s.TextAlign(s.Center), s.MaxLines(2))
				}
			})
			Facts(rows, 420)
		})
	})
}

func clock(ms int64) string {
	sec := max(ms, 0) / 1000
	h, m := sec/3600, sec/60%60
	sec %= 60
	two := func(n int64) string {
		if n < 10 {
			return "0" + strconv.FormatInt(n, 10)
		}
		return strconv.FormatInt(n, 10)
	}
	if h > 0 {
		return strconv.FormatInt(h, 10) + ":" + two(m) + ":" + two(sec)
	}
	return strconv.FormatInt(m, 10) + ":" + two(sec)
}

func codecName(c string) string {
	switch strings.ToLower(c) {
	case "h264", "avc1":
		return "H.264"
	case "hevc", "h265", "hvc1":
		return "HEVC"
	case "av1", "av01":
		return "AV1"
	case "vp9", "vp09":
		return "VP9"
	case "vp8":
		return "VP8"
	case "aac", "mp4a":
		return "AAC"
	case "mp3", ".mp3":
		return "MP3"
	case "opus":
		return "Opus"
	case "flac":
		return "FLAC"
	case "vorbis":
		return "Vorbis"
	case "pcm", "lpcm":
		return "PCM"
	}
	if strings.HasPrefix(c, "pcm_") {
		return "PCM"
	}
	return c
}

func trimFloat(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(strconv.FormatFloat(f, 'f', 2, 64), "0"), ".")
}
