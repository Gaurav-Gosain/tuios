package browser

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

type fakePage struct {
	mu                 sync.Mutex
	ev                 Events
	loads              []string
	back, fwd, loading bool
	url                string
	backs, reloads     int
	finds              []string
	stops, destroyed   int
	rules              [][]*mygo.ContentRules
	icons              []any
}

func (f *fakePage) View() ui.NativeWebView { return nil }

func (f *fakePage) Load(url string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.loads = append(f.loads, url)
	f.url = url
	return nil
}

func (f *fakePage) Back() { f.mu.Lock(); f.backs++; f.mu.Unlock() }

func (f *fakePage) Forward() {}

func (f *fakePage) Reload() { f.mu.Lock(); f.reloads++; f.mu.Unlock() }

func (f *fakePage) Stop() {}

func (f *fakePage) Nav() (bool, bool, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.back, f.fwd, f.loading
}

func (f *fakePage) URL() string { f.mu.Lock(); defer f.mu.Unlock(); return f.url }

func (f *fakePage) Focus() {}

func (f *fakePage) Destroy() { f.mu.Lock(); f.destroyed++; f.mu.Unlock() }

func (f *fakePage) SetRules(r []*mygo.ContentRules) {
	f.mu.Lock()
	f.rules = append(f.rules, r)
	f.mu.Unlock()
}

func (f *fakePage) Eval(context.Context, string) (any, error) { return f.icons, nil }

func (f *fakePage) Find(text string, next, backward bool) (mygo.FindResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finds = append(f.finds, text)
	return mygo.FindResult{Matches: 3, Active: 1}, nil
}

func (f *fakePage) StopFind() { f.mu.Lock(); f.stops++; f.mu.Unlock() }

func (f *fakePage) Listen(ev Events) { f.ev = ev }

func (f *fakePage) get(fn func()) { f.mu.Lock(); defer f.mu.Unlock(); fn() }

func tester(t *testing.T, o Options, dark bool) (*ui.Tester, *View) {
	t.Helper()
	v := New(o)
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		ui.Column().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(theme.PaneGap)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Width(s.Fill), s.Radius(theme.PaneRadius), s.Background(theme.Pane), s.Overflow(s.Clip)).Children(func() { v.View() })
		})
	}, 900, 560, ui.TesterOptions{Dark: dark})
	return tt, v
}

func wait(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	for range 300 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		if ok() {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s: %q", what, tt.Texts())
}

func fake(p *fakePage) func([]*mygo.ContentRules) (Page, error) {
	return func(r []*mygo.ContentRules) (Page, error) { return p, nil }
}

func TestAddressLoadsAndTellsThePage(t *testing.T) {
	p := &fakePage{}
	var told [][2]string
	tt, _ := tester(t, Options{New: fake(p), Tell: func(u, title string) { told = append(told, [2]string{u, title}) }}, true)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("Type an address or a search above") {
		t.Fatalf("no hint on a blank page: %q", tt.Texts())
	}
	if !tt.Focused("Address") {
		t.Fatal("a blank page does not focus the address")
	}
	tt.Type("example.com")
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	p.get(func() {
		if !slices.Equal(p.loads, []string{"https://example.com"}) {
			t.Fatalf("loads %q", p.loads)
		}
	})
	if tt.HasText("Type an address or a search above") {
		t.Fatal("the hint stays after a load")
	}
	p.get(func() { p.url = "https://example.com/" })
	p.ev.Navigated("https://example.com/")
	p.ev.Title("Example Domain")
	wait(t, tt, "the title", func() bool {
		return len(told) > 0 && told[len(told)-1] == [2]string{"https://example.com/", "Example Domain"}
	})
}

func TestBackFollowsTheHistory(t *testing.T) {
	p := &fakePage{}
	tt, _ := tester(t, Options{URL: "https://a.test/", New: fake(p)}, true)
	defer tt.Close()
	tt.Frame()
	if err := tt.Click("Back"); err == nil {
		tt.Frame()
	}
	p.get(func() {
		if p.backs != 0 {
			t.Fatal("Back ran with no history")
		}
		p.back = true
	})
	p.ev.Navigated("https://b.test/")
	wait(t, tt, "the history", func() bool {
		return tt.Click("Back") == nil && func() bool { n := 0; p.get(func() { n = p.backs }); return n > 0 }()
	})
}

func TestLoadErrorShowsAndRetries(t *testing.T) {
	p := &fakePage{}
	tt, _ := tester(t, Options{URL: "https://down.test/", New: fake(p)}, true)
	defer tt.Close()
	tt.Frame()
	p.ev.Failed(-999, "cancelled")
	tt.Frame()
	tt.Frame()
	if tt.HasText("cancelled") {
		t.Fatal("a cancelled load shows an error")
	}
	p.ev.Failed(-105, "The server cannot be found.")
	wait(t, tt, "the error", func() bool { return tt.HasText("The server cannot be found.") })
	if err := tt.Click("Try again"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	p.get(func() {
		if len(p.loads) != 2 || p.loads[1] != "https://down.test/" {
			t.Fatalf("loads %q", p.loads)
		}
	})
	if tt.HasText("The server cannot be found.") {
		t.Fatal("the error stays after Try again")
	}
}

func TestFindInPage(t *testing.T) {
	p := &fakePage{}
	tt, _ := tester(t, Options{URL: "https://a.test/", New: fake(p)}, true)
	defer tt.Close()
	tt.Frame()
	if err := tt.Focus("Address"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl, ui.KeyF)
	wait(t, tt, "the find bar", func() bool { return tt.Focused("Find") })
	tt.Type("go")
	wait(t, tt, "the count", func() bool { return tt.HasText("1 of 3") })
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if tt.HasText("1 of 3") {
		t.Fatal("Escape does not close the find bar")
	}
	time.Sleep(20 * time.Millisecond)
	p.get(func() {
		if len(p.finds) == 0 || p.finds[len(p.finds)-1] != "go" || p.stops == 0 {
			t.Fatalf("finds %q, stops %d", p.finds, p.stops)
		}
	})
}

func TestPageThatCannotOpen(t *testing.T) {
	tt, _ := tester(t, Options{URL: "https://a.test/", New: func([]*mygo.ContentRules) (Page, error) { return nil, errors.New("no web engine") }}, true)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("guios cannot show the page.") || !tt.HasText("no web engine") {
		t.Fatalf("no note: %q", tt.Texts())
	}
}

func TestAdsReachEveryPage(t *testing.T) {
	rules := []*mygo.ContentRules{{}}
	ads := NewAds(t.TempDir())
	var asked []string
	ads.compile = func(_ string, lists []string) ([]*mygo.ContentRules, error) {
		asked = append(asked, lists...)
		return rules, nil
	}
	p := &fakePage{}
	tt, _ := tester(t, Options{URL: "https://a.test/", New: fake(p), Ads: ads}, true)
	defer tt.Close()
	tt.Frame()
	runOnMain(tt, func() { ads.Set(true, []string{"easylist"}) })
	wait(t, tt, "the rules", func() bool {
		n := 0
		p.get(func() {
			if len(p.rules) > 0 && len(p.rules[len(p.rules)-1]) == 1 {
				n = 1
			}
		})
		return n == 1
	})
	runOnMain(tt, func() { ads.Set(false, []string{"easylist"}) })
	p.get(func() {
		if last := p.rules[len(p.rules)-1]; last != nil {
			t.Fatalf("rules stay on after ad blocking is off: %v", last)
		}
	})
	if !slices.Equal(asked, []string{"easylist"}) {
		t.Fatalf("compiled %q", asked)
	}
}

func runOnMain(tt *ui.Tester, fn func()) {
	fn()
	tt.Frame()
}

func pngBytes(t *testing.T, w, h int) []byte {
	t.Helper()
	var buf bytes.Buffer
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for i := range img.Pix {
		img.Pix[i] = 200
	}
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func ico(entries ...[]byte) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, [3]uint16{0, 1, uint16(len(entries))})
	off := 6 + 16*len(entries)
	for _, e := range entries {
		binary.Write(&b, binary.LittleEndian, struct {
			W, H, N, R byte
			P, B       uint16
			Size, Off  uint32
		}{16, 16, 0, 0, 1, 32, uint32(len(e)), uint32(off)})
		off += len(e)
	}
	for _, e := range entries {
		b.Write(e)
	}
	return b.Bytes()
}

func dib32(w, h int) []byte {
	var b bytes.Buffer
	binary.Write(&b, binary.LittleEndian, struct {
		Size         uint32
		W, H         int32
		Planes, Bits uint16
		Rest         [6]uint32
	}{40, int32(w), int32(2 * h), 1, 32, [6]uint32{}})
	for range w * h {
		b.Write([]byte{0, 0, 255, 255})
	}
	b.Write(make([]byte, (w+31)/32*4*h))
	return b.Bytes()
}

func TestDecodeFavicon(t *testing.T) {
	for name, data := range map[string][]byte{
		"png":     pngBytes(t, 16, 16),
		"ico png": ico(pngBytes(t, 16, 16)),
		"ico dib": ico(dib32(16, 16)),
		"svg":     []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><rect width="16" height="16"/></svg>`),
	} {
		if decodeFavicon(data) == nil {
			t.Errorf("%s: no image", name)
		}
	}
	if decodeFavicon([]byte("not an image")) != nil {
		t.Error("text decodes as an image")
	}
}

func TestFaviconIsFetchedAndKept(t *testing.T) {
	icon := pngBytes(t, 32, 32)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/icon.png" {
			http.NotFound(w, r)
			return
		}
		w.Write(icon)
	}))
	defer srv.Close()
	dir := t.TempDir()
	icons := NewIcons(dir)
	p := &fakePage{icons: []any{srv.URL + "/missing.png", srv.URL + "/icon.png"}}
	tt, v := tester(t, Options{URL: srv.URL + "/", New: fake(p), Icons: icons}, true)
	defer tt.Close()
	tt.Frame()
	p.ev.Loaded()
	wait(t, tt, "the icon", func() bool { return v.iconURL.Peek() == srv.URL+"/icon.png" })
	files, _ := filepath.Glob(filepath.Join(dir, "*"))
	if len(files) != 1 {
		t.Fatalf("kept %d icon files, want 1", len(files))
	}
	data, _ := os.ReadFile(files[0])
	if !bytes.HasPrefix(data, []byte(srv.URL+"/icon.png\n")) {
		t.Fatalf("the icon file starts %q", data[:min(len(data), 60)])
	}
	_, _, img, _ := readFavicon(dir, siteOrigin(srv.URL))
	if img == nil {
		t.Fatal("the kept icon does not read back")
	}
}

func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	for _, dark := range []bool{true, false} {
		mode := map[bool]string{true: "dark", false: "light"}[dark]
		shot := func(tt *ui.Tester, name string) {
			tt.SetScale(2)
			for range 10 {
				tt.Advance(20 * time.Millisecond)
				tt.Frame()
			}
			fh, err := os.Create(filepath.Join(out, name+"-"+mode+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer fh.Close()
			if err := png.Encode(fh, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
		tt, _ := tester(t, Options{New: fake(&fakePage{})}, dark)
		shot(tt, "browser-blank")
		tt.Close()

		p := &fakePage{}
		tt, _ = tester(t, Options{URL: "https://example.com/", New: fake(p)}, dark)
		tt.Frame()
		p.ev.Failed(-105, "The server cannot be found.")
		tt.Frame()
		tt.Focus("Address")
		tt.Key(ui.Ctrl, ui.KeyF)
		tt.Frame()
		tt.Type("tuios")
		wait(t, tt, "the count", func() bool { return tt.HasText("1 of 3") })
		shot(tt, "browser-bars")
		tt.Close()
	}
}
