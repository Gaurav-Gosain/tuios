package phone_test

import (
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func pngOf(t testing.TB, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 255
	}
	img.Set(3, 3, color.RGBA{200, 0, 0, 255})
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

const openPicture = "Picture. Open"

func withPictures(t *testing.T, d device, h phone.Hooks, ready ...func(*rig)) *rig {
	t.Helper()
	r := openWith(t, d, h, func(b *phonetest.Backend) {
		b.Talks["w4"] = appui.Page{Entries: phonetest.PictureTalk(), Cursor: "c1"}
		b.Picture = pngOf(t, 640, 400)
		b.On = map[string]func(string, map[string]any) (any, error){"queue-prompt": func(string, map[string]any) (any, error) { return map[string]any{"Images": true}, nil }}
	})
	for _, fn := range ready {
		fn(r)
	}
	r.a.OpenAlert(phone.BuildInbox(r.b.Machines, "").Working[0])
	r.settle()
	r.until("the conversation", func() bool { return r.a.ChatHeight() > 0 })
	r.a.OpenFolds()
	r.settle()
	for range 3 {
		r.Scroll(ui.Point{X: d.w / 2, Y: 240}, 0, -4000)
		r.settle()
	}
	r.until("the pictures", func() bool { return r.named(openPicture) && (len(r.pictures()) == 0 || r.a.PicturesHere() > 0) })
	return r
}

func (r *rig) pictures() []ui.Rect {
	var out []ui.Rect
	for _, i := range r.AccessAll() {
		if i.Name == openPicture && i.Bounds.H > 0 {
			out = append(out, i.Bounds)
		}
	}
	return out
}

func (r *rig) large() bool { _, ok := r.AccessNamed("Close"); return ok }

func (r *rig) openFirst() ui.Rect {
	r.t.Helper()
	at := r.pictures()[0]
	r.finger(at.Center())
	r.until("the picture is large", r.large)
	r.settle()
	return at
}

func (r *rig) finger(p ui.Point) {
	r.FingerDown(p)
	r.FingerUp(p)
	r.Advance(16 * time.Millisecond)
}

func (r *rig) swipes(from ui.Point, dx, dy float32) {
	r.FingerDown(from)
	for i := 1; i <= 20; i++ {
		k := float32(i) / 20
		r.FingerMove(ui.Point{X: from.X + dx*k, Y: from.Y + dy*k})
		r.Advance(16 * time.Millisecond)
	}
	r.FingerUp(ui.Point{X: from.X + dx, Y: from.Y + dy})
	r.settle()
}

func bigDevices() []device { return []device{aPhone, aTablet} }

// TestPictureFillsTheWindow: a touch on a picture shows it larger, from its
// place, and Back and Close go to the conversation, which did not move.
func TestPictureFillsTheWindow(t *testing.T) {
	for _, d := range bigDevices() {
		for _, still := range []bool{false, true} {
			r := withPictures(t, d, phone.Hooks{})
			r.SetReduceMotion(still)
			for _, shut := range []func(){func() { r.back() }, func() { r.tap("Close") }, func() { r.Key(0, ui.KeyEscape); r.settle() }} {
				small := r.openFirst()
				at, k := r.a.BigPicture()
				if at.W < small.W*1.1 || at.W*k > d.w || at.H > d.h {
					t.Fatalf("%s: the picture is %v large, and %v on the page", d.name, at, small)
				}
				shut()
				if r.large() {
					t.Fatalf("%s: the picture stays", d.name)
				}
				if got := r.pictures()[0]; got != small {
					t.Fatalf("%s: the picture is at %v after, not at %v", d.name, got, small)
				}
			}
		}
	}
}

// TestPictureGrowsOutOfItsPlace: the first frame has the picture where it stood.
func TestPictureGrowsOutOfItsPlace(t *testing.T) {
	r := withPictures(t, aPhone, phone.Hooks{})
	small := r.pictures()[0]
	r.finger(small.Center())
	for i := 0; i < 10 && !r.large(); i++ {
		r.Advance(0)
	}
	at, k := r.a.BigPicture()
	if wide := at.W * k; wide < small.W*0.8 || wide > small.W*1.6 {
		t.Fatalf("the picture starts %v wide, and is %v on the page", wide, small.W)
	}
	r.settle()
	if _, k := r.a.BigPicture(); k < 0.99 || k > 1.01 {
		t.Fatalf("the picture ends at %v of its size", k)
	}
}

// TestPictureZooms: two fingers and a double touch make the picture larger, one
// finger then moves it and does not close it, and a double touch goes back.
func TestPictureZooms(t *testing.T) {
	r := withPictures(t, aPhone, phone.Hooks{})
	r.openFirst()
	mid := ui.Point{X: aPhone.w / 2, Y: aPhone.h / 2}
	zoom := func() float32 { r.settle(); _, k := r.a.BigPicture(); return k }
	r.Pinch(mid, 3)
	if k := zoom(); k < 2.9 || k > 3.1 {
		t.Fatalf("a pinch by 3 gives %v", k)
	}
	r.swipes(mid, 0, 200)
	if !r.large() || zoom() < 2.9 {
		t.Fatal("a finger on a large picture closes it")
	}
	r.Pinch(mid, 0.01)
	if k := zoom(); k != 1 {
		t.Fatalf("the least size is %v", k)
	}
	r.Pinch(mid, 100)
	if k := zoom(); k != 8 {
		t.Fatalf("the most size is %v", k)
	}
	r.PressButton(mid, 0, 2)
	r.ReleaseButton(mid, 0)
	if k := zoom(); k != 1 {
		t.Fatalf("a double touch leaves it at %v", k)
	}
	r.finger(mid)
	r.finger(mid)
	if k := zoom(); k < 2 {
		t.Fatalf("a double touch gives %v", k)
	}
}

// TestPicturePullsShut: a short pull comes back and a long one closes.
func TestPicturePullsShut(t *testing.T) {
	r := withPictures(t, aPhone, phone.Hooks{})
	r.openFirst()
	from := ui.Point{X: aPhone.w / 2, Y: 400}
	r.swipes(from, 0, 60)
	if !r.large() {
		t.Fatal("a short pull closes the picture")
	}
	r.swipes(from, 0, 240)
	if r.large() {
		t.Fatal("a long pull does not close the picture")
	}
}

// TestPictureGoesToTheNext: a swipe goes through the pictures of the conversation
// in its order, and stops at the ends.
func TestPictureGoesToTheNext(t *testing.T) {
	r := withPictures(t, aPhone, phone.Hooks{})
	r.openFirst()
	r.sees("1 of 2")
	mid := ui.Point{X: aPhone.w / 2, Y: 400}
	for _, step := range []struct {
		dx   float32
		says string
	}{{200, "1 of 2"}, {-30, "1 of 2"}, {-240, "2 of 2"}, {-240, "2 of 2"}, {240, "1 of 2"}} {
		r.swipes(mid, step.dx, 0)
		if !r.HasText(step.says) {
			t.Fatalf("after a swipe by %v, not %q: %q", step.dx, step.says, r.Texts())
		}
	}
	r.tap("The next picture")
	r.sees("2 of 2")
	r.sees("header.png")
	r.Key(0, ui.KeyLeft)
	r.settle()
	r.sees("1 of 2")
}

// TestPictureGoesOut: Share and Save give the whole picture with a file name.
func TestPictureGoesOut(t *testing.T) {
	var mu sync.Mutex
	var got []string
	var data []byte
	var fail error
	take := func(what, name string, d []byte) error {
		mu.Lock()
		defer mu.Unlock()
		got, data = append(got, what+" "+name), d
		return fail
	}
	r := withPictures(t, aPhone, phone.Hooks{
		SharePicture: func(name string, d []byte) error { return take("share", name, d) },
		SavePicture:  func(name string, d []byte) (bool, error) { err := take("save", name, d); return err == nil, err },
	})
	r.openFirst()
	did := func(n int) func() bool {
		return func() bool { mu.Lock(); defer mu.Unlock(); return len(got) == n }
	}
	ready := func(action string) {
		r.until(action+" is ready", func() bool { button, ok := r.AccessNamed(action); return ok && !button.Disabled })
	}
	ready("Share")
	r.tap("Share")
	r.until("the share", did(1))
	r.tap("The next picture")
	r.sees("2 of 2")
	ready("Save")
	r.tap("Save")
	r.until("the save", did(2))
	r.until("the notice", func() bool { return r.HasText("The picture is saved.") })
	if want := "share Picture.png, save header.png"; strings.Join(got, ", ") != want || !bytes.Equal(data, r.b.Picture) {
		t.Fatalf("%q and %d bytes, not %q", got, len(data), want)
	}
	mu.Lock()
	fail = errors.New("full")
	mu.Unlock()
	r.tap("Save")
	r.until("why not", func() bool { return r.HasText("The app could not save the picture. Try again.") })
}

// TestPictureWithoutData: the viewer says what it waits for and what went wrong,
// and tries again.
func TestPictureWithoutData(t *testing.T) {
	for name, c := range map[string]struct {
		err    error
		data   []byte
		says   string
		repeat bool
	}{
		"lost":   {errors.New("the line fell"), nil, "The picture did not load.", true},
		"gone":   {&dc.VerbCallError{Code: session.ErrVerbInvalidParams, Message: "no image"}, nil, "This picture is gone. devbox does not have it anymore.", false},
		"no way": {nil, []byte("not a picture"), "This device cannot show this picture. You can save it or share it.", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := withPictures(t, aPhone, phone.Hooks{})
			good := r.b.Picture
			r.a.DropPictures()
			r.b.Change(func() { r.b.Fail, r.b.Picture = c.err, c.data })
			r.a.ShowPictures()
			r.until("the reason", func() bool { return r.HasText(c.says) })
			if r.named("Try again") != c.repeat {
				t.Fatalf("Try again shows: %v: %q", !c.repeat, r.Texts())
			}
			if !c.repeat {
				return
			}
			r.b.Change(func() { r.b.Fail, r.b.Picture = nil, good })
			r.tap("Try again")
			r.until("the picture", func() bool { return !r.HasText(c.says) })
			if at, _ := r.a.BigPicture(); at.W < 300 {
				t.Fatalf("the picture is %v", at)
			}
		})
	}
}

// TestPictureOfTheBoxOpens: a picture that is not sent opens the same viewer.
func TestPictureOfTheBoxOpens(t *testing.T) {
	r := withPictures(t, aPhone, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pngOf(t, 800, 300), pngOf(t, 300, 800)}, nil }})
	r.tap("Add pictures or files")
	r.tap("Photos")
	r.until("the pictures", func() bool { return r.named("Remove the picture") })
	all := r.pictures()
	r.finger(all[len(all)-1].Center())
	r.until("the picture is large", r.large)
	r.settle()
	r.sees("2 of 2")
	if at, _ := r.a.BigPicture(); at.H < 400 || at.W > at.H {
		t.Fatalf("the tall picture is %v", at)
	}
	r.back()
	if r.large() {
		t.Fatal("Back leaves the picture open")
	}
}

// TestPictureViewerFits: each part of the viewer is inside the screen.
func TestPictureViewerFits(t *testing.T) {
	eachSize(t, "large", func(t *testing.T, d device, page *phonetest.Page, size func(*rig)) {
		r := withPictures(t, d, phone.Hooks{
			SharePicture: func(string, []byte) error { return nil },
			SavePicture:  func(string, []byte) (bool, error) { return true, nil },
		}, size)
		r.a.ShowPictures()
		r.until("the picture is large", r.large)
		r.inside(page, d)
	})
}

func TestPictureArrowsClearTheActions(t *testing.T) {
	r := withPictures(t, aSmallPhone, phone.Hooks{
		SharePicture: func(string, []byte) error { return nil },
		SavePicture:  func(string, []byte) (bool, error) { return true, nil },
	})
	r.a.ShowPictures()
	r.until("the picture is large", r.large)
	r.SetPreferences(ui.Preferences{TextScale: 2})
	r.settle()
	arrow, ok := r.AccessNamed("The next picture")
	if !ok || arrow.Bounds.W < 44 || arrow.Bounds.H < 44 {
		t.Fatalf("The next arrow is at %v", arrow.Bounds)
	}
	for _, name := range []string{"Share", "Save"} {
		button, ok := r.AccessNamed(name)
		if !ok || button.Bounds.Y < arrow.Bounds.Y+arrow.Bounds.H {
			t.Errorf("%s is at %v and the arrow is at %v", name, button.Bounds, arrow.Bounds)
		}
	}
}
