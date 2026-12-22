package tea

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"math/rand/v2"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	bt "charm.land/bubbletea/v2"

	"tuios.dev/cell"
	"tuios.dev/ui"
)

const (
	mediaCellW = 10
	mediaCellH = 20
	mediaTick  = 20 * time.Millisecond
)

type kittyScreen struct {
	mu      sync.Mutex
	raw     bytes.Buffer
	taken   int
	begun   time.Time
	sending string
	body    strings.Builder
	sends   map[string]int
	first   map[string]time.Duration
	shape   map[string]string
	placed  map[string]string
	shown   bool
	gaps    int
	scrolls int
}

var kittyPart = regexp.MustCompile("(?s)\x1b_G([^;\x1b]*);?([^\x1b]*)\x1b\\\\|\x1b\\[\\?2026l|\x1b\\[[0-9;]*[rSTLM]|\x1bM")

func newKittyScreen() *kittyScreen {
	return &kittyScreen{begun: time.Now(), sends: map[string]int{}, first: map[string]time.Duration{},
		shape: map[string]string{}, placed: map[string]string{}}
}

func (s *kittyScreen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.raw.Write(p)
	rest := s.raw.Bytes()[s.taken:]
	end := 0
	for _, m := range kittyPart.FindAllSubmatchIndex(rest, -1) {
		end = m[1]
		if m[2] < 0 {
			if strings.HasSuffix(string(rest[m[0]:m[1]]), "2026l") {
				if s.shown && len(s.placed) == 0 {
					s.gaps++
				}
				s.shown = len(s.placed) > 0
				continue
			}
			s.scrolls++
			continue
		}
		s.graphics(string(rest[m[2]:m[3]]), string(rest[m[4]:m[5]]))
	}
	s.taken += end
	return len(p), nil
}

func (s *kittyScreen) graphics(head, body string) {
	opts := map[string]string{}
	for o := range strings.SplitSeq(head, ",") {
		k, v, _ := strings.Cut(o, "=")
		opts[k] = v
	}
	switch a := opts["a"]; {
	case a == "t" || a == "T":
		s.sending = opts["i"]
		s.body.Reset()
		fallthrough
	case a == "" && s.sending != "":
		s.body.WriteString(body)
		if opts["m"] != "1" {
			sum := s.body.String()
			s.sends[sum]++
			if _, ok := s.first[sum]; !ok {
				s.first[sum] = time.Since(s.begun)
			}
			s.shape[s.sending] = sum
			s.sending = ""
		}
	case a == "p" && opts["U"] == "":
		s.placed[opts["i"]+"/"+opts["p"]] = opts["c"] + "x" + opts["r"]
	case a == "d" && (opts["d"] == "I" || opts["p"] == ""):
		for k := range s.placed {
			if strings.HasPrefix(k, opts["i"]+"/") {
				delete(s.placed, k)
			}
		}
	case a == "d":
		delete(s.placed, opts["i"]+"/"+opts["p"])
	}
}

func (s *kittyScreen) total() (bytes, sends, again int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, n := range s.sends {
		sends += n
		again += n - 1
	}
	return s.raw.Len(), sends, again
}

type mediaStep struct{}

type mediaPage struct {
	h     *Host
	steps int
	step  int
	draws func(f *ui.Frame, step int)
	at    map[int]func()
}

func (m *mediaPage) next() bt.Cmd {
	return bt.Tick(mediaTick, func(time.Time) bt.Msg { return mediaStep{} })
}

func (m *mediaPage) draw() bt.Cmd {
	return m.h.Draw(time.Now(), func(f *ui.Frame) { m.draws(f, m.step) })
}

func (m *mediaPage) Init() bt.Cmd { return bt.Batch(m.draw(), m.next()) }

func (m *mediaPage) Update(msg bt.Msg) (bt.Model, bt.Cmd) {
	m.h.Event(msg)
	if _, ok := msg.(mediaStep); !ok {
		return m, nil
	}
	if m.step++; m.step >= m.steps {
		return m, bt.Quit
	}
	if f := m.at[m.step]; f != nil {
		f()
	}
	return m, bt.Batch(m.draw(), m.next())
}

func (m *mediaPage) View() bt.View { return m.h.View() }

func playMedia(t *testing.T, page *mediaPage, w, h int) *kittyScreen {
	t.Helper()
	t.Setenv("TMUX", "")
	t.Setenv("TERM", "xterm-kitty")
	page.h = NewHost(w, h, theme())
	page.h.ImageSupport(bt.ImageSupportMsg{Protocol: bt.ImageProtocolKitty, CellWidth: mediaCellW, CellHeight: mediaCellH})
	out := newKittyScreen()
	p := bt.NewProgram(page, bt.WithInput(nil), bt.WithOutput(out), bt.WithWindowSize(w, h),
		bt.WithEnvironment([]string{"TERM=xterm-kitty", "COLORTERM=truecolor"}))
	if _, err := p.Run(); err != nil {
		t.Fatal(err)
	}
	return out
}

func noisyPhoto(w, h int, seed uint64) *image.RGBA {
	img, r := image.NewRGBA(image.Rect(0, 0, w, h)), rand.New(rand.NewPCG(seed, 1))
	for y := range h {
		for x := range w {
			n := r.IntN(28)
			img.SetRGBA(x, y, color.RGBA{uint8(x*180/w + n), uint8(y*160/h + n), uint8((x+y)*90/(w+h) + r.IntN(28)), 255})
		}
	}
	return img
}

func flatMark(side, n int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, side, side))
	for y := range side {
		for x := range side {
			if (x/8+y/8+n)%7 == 0 {
				img.SetRGBA(x, y, color.RGBA{200, uint8(40 + n), 60, 255})
			}
		}
	}
	return img
}

func still(key string, img image.Image, r cell.Rect) ui.Picture {
	return ui.Picture{Rect: r, Image: img, Key: key, Src: image.Rectangle{Max: img.Bounds().Size()}}
}

// TestMediaPageBudget plays a page with a photograph, two marks and a
// picture of 16 frames for three loops, with text that changes beside them.
// Each picture and each frame goes out one time.
func TestMediaPageBudget(t *testing.T) {
	photo := noisyPhoto(1600, 1000, 1)
	marks := []*image.RGBA{flatMark(128, 1), flatMark(128, 2)}
	var frames []*image.RGBA
	for i := range 16 {
		frames = append(frames, flatMark(140, 20+i))
	}
	const loops = 3
	page := &mediaPage{steps: 16*loops*2 + 30, draws: func(f *ui.Frame, step int) {
		f.Buf.SetString(0, 0, fmt.Sprintf("step %04d", step), 0)
		f.Picture(still("photo", photo, cell.Rect{Y: 2, W: 40, H: 12}))
		f.Picture(still("mark.a", marks[0], cell.Rect{X: 42, Y: 2, W: 12, H: 6}))
		f.Picture(still("mark.b", marks[1], cell.Rect{X: 56, Y: 2, W: 12, H: 6}))
		n := step / 2 % len(frames)
		f.Picture(still("loop."+strconv.Itoa(n), frames[n], cell.Rect{X: 42, Y: 9, W: 14, H: 7}))
	}}
	out := playMedia(t, page, 80, 24)
	size, sends, again := out.total()
	t.Logf("%d KB, %d sends, %d sent again", size>>10, sends, again)
	if again != 0 || sends != 19 {
		t.Errorf("ASSERTION: %d pictures were sent and %d of them again, want 19 and 0", sends, again)
	}
	if size > 400<<10 {
		t.Errorf("ASSERTION: the page wrote %d KB, want at most 400 KB", size>>10)
	}
}

type slowPhoto struct {
	*image.RGBA
	ready chan struct{}
}

func (s slowPhoto) At(x, y int) color.Color {
	<-s.ready
	return s.RGBA.At(x, y)
}

func (s slowPhoto) RGBA64At(x, y int) color.RGBA64 {
	<-s.ready
	return s.RGBA.RGBA64At(x, y)
}

// TestSlowPictureHoldsNothingBack shows a picture that takes 600 ms to read
// between two that are ready. The two show at once, the text beside them
// keeps changing, and the slow one shows when it is read.
func TestSlowPictureHoldsNothingBack(t *testing.T) {
	slow := slowPhoto{noisyPhoto(300, 200, 2), make(chan struct{})}
	a, b := flatMark(100, 1), flatMark(100, 2)
	timer := time.AfterFunc(600*time.Millisecond, func() { close(slow.ready) })
	defer timer.Stop()
	var drawn []time.Time
	page := &mediaPage{steps: 70, draws: func(f *ui.Frame, step int) {
		drawn = append(drawn, time.Now())
		f.Buf.SetString(0, 0, fmt.Sprintf("step %04d", step), 0)
		f.Picture(still("a", a, cell.Rect{Y: 2, W: 10, H: 5}))
		f.Picture(still("slow", slow, cell.Rect{X: 12, Y: 2, W: 30, H: 10}))
		f.Picture(still("b", b, cell.Rect{X: 44, Y: 2, W: 10, H: 5}))
	}}
	out := playMedia(t, page, 80, 24)
	early := 0
	for _, at := range out.first {
		if at < 500*time.Millisecond {
			early++
		}
	}
	if early != 2 || len(out.first) != 3 {
		t.Errorf("ASSERTION: %d of %d pictures were sent before the slow one was ready, want 2 of 3: %v", early, len(out.first), firstTimes(out))
	}
	if n := strings.Count(out.raw.String()[:max(strings.LastIndex(out.raw.String(), "a=t"), 0)], "\x1b["); n < 10 {
		t.Errorf("ASSERTION: the text did not change while the slow picture was read")
	}
	for i := 1; i < len(drawn); i++ {
		if d := drawn[i].Sub(drawn[i-1]); d > 400*time.Millisecond {
			t.Errorf("ASSERTION: a frame waited %v for the slow picture", d)
		}
	}
}

func firstTimes(s *kittyScreen) (out []time.Duration) {
	for _, at := range s.first {
		out = append(out, at.Round(time.Millisecond))
	}
	return out
}

// TestScrollSendsNoPictureAgain scrolls a page of pictures and text, out of
// view and back. No picture goes out twice, the terminal is never without a
// picture in view, and the terminal does not scroll the rows under them.
func TestScrollSendsNoPictureAgain(t *testing.T) {
	var pics []*image.RGBA
	for i := range 6 {
		pics = append(pics, noisyPhoto(200, 160, uint64(10+i)))
	}
	const warm, down = 25, 50
	page := &mediaPage{steps: warm + 2*down + 20, draws: func(f *ui.Frame, step int) {
		at := min(max(step-warm, 0), down)
		if step > warm+down {
			at = max(warm+2*down-step, 0)
		}
		for y := range 24 {
			f.Buf.SetString(24, y, fmt.Sprintf("%016x", uint64(at+y+1)*0x9e3779b97f4a7c15), 0)
		}
		for i, img := range pics {
			f.Picture(still(fmt.Sprint("pic", i), img, cell.Rect{Y: 1 + i*10 - at, W: 20, H: 8}))
		}
	}}
	out := playMedia(t, page, 48, 24)
	_, sends, again := out.total()
	if again != 0 || sends != len(pics) {
		t.Errorf("ASSERTION: a scroll sent %d pictures and %d of them again, want %d and 0", sends, again, len(pics))
	}
	if out.gaps != 0 {
		t.Errorf("ASSERTION: the screen had no picture after %d updates", out.gaps)
	}
	if out.scrolls != 0 {
		t.Errorf("ASSERTION: the terminal scrolled %d times beside a picture", out.scrolls)
	}
}
