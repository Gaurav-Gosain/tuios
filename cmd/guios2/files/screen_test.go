package files

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

type memFS struct {
	entries map[string][]proto.FSEntry
	files   map[string][]byte
	listErr error
	readErr error
}

func (m *memFS) Call(method string, params, out any) error {
	switch method {
	case "fs.list":
		if m.listErr != nil {
			return m.listErr
		}
		p := params.(proto.FSListParams)
		*out.(*proto.FSList) = proto.FSList{Dir: p.Dir, Entries: m.entries[p.Dir]}
		return nil
	case "fs.read":
		if m.readErr != nil {
			return m.readErr
		}
		p := params.(proto.FSReadParams)
		b, ok := m.files[p.Path]
		if !ok {
			return errors.New("file not found")
		}
		*out.(*proto.FSRead) = proto.FSRead{Data: b}
		return nil
	}
	return errors.New("unsupported method")
}

func makeSamplePNG() []byte {
	img := image.NewRGBA(image.Rect(0, 0, 120, 80))
	for y := range 80 {
		for x := range 120 {
			img.SetRGBA(x, y, color.RGBA{uint8(60 + x), uint8(50 + y*2), 180, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}

func waitScreen(t *testing.T, tt *ui.Tester, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !ok() && time.Now().Before(deadline) {
		tt.Frame()
	}
	tt.Frame()
	if !ok() {
		t.Fatalf("condition not met, texts: %q", tt.Texts())
	}
}

func TestFilesScreenMultiMachinePreviewOpenAndDragCopy(t *testing.T) {
	var longBuf strings.Builder
	for i := 1; i <= 5000; i++ {
		fmt.Fprintf(&longBuf, "line %d: tile cache entry\n", i)
	}
	localFS := &memFS{
		entries: map[string][]proto.FSEntry{
			"/rillmap": {
				{Name: "README.md"},
				{Name: "cache.go"},
				{Name: "lake.png"},
				{Name: "large.log"},
			},
		},
		files: map[string][]byte{
			"/rillmap/README.md": []byte("# Rillmap\n\nFast tile server with `cache.go`.\n"),
			"/rillmap/cache.go":  []byte("package tiles\n\nfunc Expire() bool { return true }\n"),
			"/rillmap/lake.png":  makeSamplePNG(),
			"/rillmap/large.log": []byte(longBuf.String()),
		},
	}
	remoteFS := &memFS{
		entries: map[string][]proto.FSEntry{
			"/juniper": {
				{Name: "index.meta"},
			},
		},
		files: map[string][]byte{
			"/juniper/index.meta": []byte("revision=4\n"),
		},
	}

	var opened [][2]string
	var copied [][3]string
	sc := NewScreen(ScreenOptions{
		LocalName: "This Mac",
		OnOpenInPane: func(host, p string) error {
			opened = append(opened, [2]string{host, p})
			return nil
		},
		OnCopy: func(from, src, to string) { copied = append(copied, [3]string{from, src, to}) },
	})
	sc.Machines.Set([]MachineSource{
		{Host: "", Label: "This Mac", Root: "/rillmap", FS: localFS},
		{Host: "juniper-lab", Label: "juniper-lab", Root: "/juniper", FS: remoteFS},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	waitScreen(t, tt, func() bool { return tt.HasText("README.md") && tt.HasText("cache.go") && tt.HasText("lake.png") })

	sc.OpenFile("/rillmap/README.md")
	waitScreen(t, tt, func() bool { return tt.HasText("Fast tile server") })

	sc.OpenFile("/rillmap/lake.png")
	waitScreen(t, tt, func() bool { return tt.HasText("120 × 80 px") })

	sc.OpenFile("/rillmap/large.log")
	waitScreen(t, tt, func() bool { return tt.HasText("line 1: tile cache entry") })

	sc.OpenFile("/rillmap/cache.go")
	waitScreen(t, tt, func() bool { return tt.HasText("func Expire() bool { return true }") })

	if err := tt.Click("Open in pane"); err != nil {
		t.Fatalf("click Open in pane: %v", err)
	}
	waitScreen(t, tt, func() bool { return len(opened) == 1 && tt.HasText("Opened cache.go in a pane.") })
	if opened[0] != [2]string{"", "/rillmap/cache.go"} {
		t.Fatalf("opened = %v, want local cache.go", opened)
	}

	fromRect, ok1 := tt.Find("cache.go")
	toRect, ok2 := tt.Find("juniper-lab")
	if !ok1 || !ok2 {
		t.Fatalf("missing drag endpoints: cache=%v juniper=%v", ok1, ok2)
	}
	tt.Drag(fromRect.Center(), toRect.Center())
	tt.Frame()
	if len(copied) != 1 || copied[0] != [3]string{"", "/rillmap/cache.go", "juniper-lab"} {
		t.Fatalf("drag copy = %v, want local cache.go -> juniper-lab", copied)
	}

	if err := tt.Click("juniper-lab"); err != nil {
		t.Fatalf("switch machine: %v", err)
	}
	waitScreen(t, tt, func() bool { return tt.HasText("index.meta") })
	sc.OpenFile("/juniper/index.meta")
	waitScreen(t, tt, func() bool { return tt.HasText("revision=4") })
	machines := sc.Machines.Peek()
	sc.Machines.Set(machines[:1])
	tt.Frame()
	if tt.HasText("README.md") || !tt.HasText("Machine disconnected") {
		t.Fatal("Files silently switched to the local machine")
	}
	if _, ok := sc.activeMachine(); ok {
		t.Fatal("the disconnected machine still accepts file requests")
	}
	sc.Machines.Set(machines)
	waitScreen(t, tt, func() bool { return tt.HasText("index.meta") && tt.HasText("revision=4") })
}

func TestFilesScreenEmptyLoadingErrorAndKeyboard(t *testing.T) {
	emptyFS := &memFS{entries: map[string][]proto.FSEntry{"/empty": {}}}
	errFS := &memFS{listErr: errors.New("permission denied"), readErr: errors.New("permission denied")}
	sc := NewScreen(ScreenOptions{LocalName: "This Mac"})
	sc.Machines.Set([]MachineSource{
		{Host: "", Label: "This Mac", Root: "/empty", FS: emptyFS},
		{Host: "broken", Label: "broken", Root: "/err", FS: errFS},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	waitScreen(t, tt, func() bool { return tt.HasText("No file selected") })

	sc.SetLoading("/empty/slow.txt")
	tt.Frame()
	if !tt.HasText("Loading slow.txt…") {
		t.Fatalf("missing loading state: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyM)
	waitScreen(t, tt, func() bool { return tt.HasText("permission denied") })
}

func TestFilesScreenOpenInPaneErrorDoesNotClaimSuccess(t *testing.T) {
	localFS := &memFS{
		entries: map[string][]proto.FSEntry{"/rillmap": {{Name: "cache.go"}}},
		files:   map[string][]byte{"/rillmap/cache.go": []byte("\tfunc main() {}\n")},
	}
	sc := NewScreen(ScreenOptions{
		LocalName: "This Mac",
		OnOpenInPane: func(_, _ string) error {
			return errors.New("daemon unavailable")
		},
	})
	sc.Machines.Set([]MachineSource{{Host: "", Label: "This Mac", Root: "/rillmap", FS: localFS}})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	sc.OpenFile("/rillmap/cache.go")
	waitScreen(t, tt, func() bool { return tt.HasText("    func main() {}") })
	if err := tt.Click("Open in pane"); err != nil {
		t.Fatalf("click Open in pane: %v", err)
	}
	waitScreen(t, tt, func() bool { return tt.HasText("daemon unavailable") })
	if tt.HasText("Opened cache.go in a pane.") {
		t.Fatal("reported success despite daemon error")
	}
}

func TestPreviewHeaderFrame(t *testing.T) {
	sc := NewScreen(ScreenOptions{OnOpenInPane: func(string, string) error { return nil }})
	name := "Quarterly forecasts and reconciliation for all regions, December 2026.txt"
	pd := previewData{host: "design-studio-northwest-02", path: "/reports/" + name, name: name, size: 2048}
	sc.Machines.Set([]MachineSource{{Label: "This Mac"}, {Host: pd.host}})
	tt := ui.NewTester(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		sc.previewHeader(pd)
	}, 416, 108)
	t.Cleanup(tt.Close)
	tt.SetScale(2)
	for _, look := range []string{"light", "dark"} {
		tt.SetDark(look == "dark")
		tt.Frame()
		title, found := tt.Find(name)
		open, ok := tt.Find("Open in pane")
		if !found || !ok || title.W < 100 || title.Y+title.H > open.Y || open.X+open.W > 416 {
			t.Fatalf("File name %v and action %v do not fit.", title, open)
		}
		if dir := os.Getenv("GUIOS2_FRAMES"); dir != "" {
			f, err := os.Create(filepath.Join(dir, "preview-header-"+look+".png"))
			if err != nil {
				t.Fatal(err)
			}
			defer f.Close()
			if err := png.Encode(f, tt.Image()); err != nil {
				t.Fatal(err)
			}
		}
	}
	sc.Machines.Set([]MachineSource{{Label: "This Mac"}})
	tt.Frame()
	if !tt.HasText("Offline · " + pd.host) {
		t.Fatal("The preview does not show that the machine is offline.")
	}
}

func TestKeyboardCopyPreview(t *testing.T) {
	fs := &memFS{entries: map[string][]proto.FSEntry{"/project": {{Name: "a.go"}, {Name: "b.go"}}}, files: map[string][]byte{"/project/b.go": []byte("package b")}}
	var copies [][3]string
	sc := NewScreen(ScreenOptions{OnCopy: func(src, file, dst string) { copies = append(copies, [3]string{src, file, dst}) }})
	other := &memFS{entries: map[string][]proto.FSEntry{"/project": {{Name: "result.go"}}}, files: map[string][]byte{"/project/result.go": []byte("package result")}}
	sc.Machines.Set([]MachineSource{{Label: "Local", Root: "/project", FS: fs}, {Host: "lab", Label: "lab", Root: "/project", FS: other}})
	tt := ui.NewTester(func() { theme.Apply(); sc.View() }, 1000, 720)
	defer tt.Close()
	waitScreen(t, tt, func() bool { return tt.HasText("b.go") })
	if !tt.Focused("Files and folders") {
		t.Fatal("the list did not take focus")
	}
	tt.Key(0, ui.KeyEnd)
	tt.Key(0, ui.KeySpace)
	waitScreen(t, tt, func() bool { return tt.HasText("Copy to lab") })
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	tt.Key(0, ui.KeyHome)
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if len(copies) != 1 || copies[0] != [3]string{"", "/project/b.go", "lab"} {
		t.Fatal(copies)
	}
	tt.Key(0, ui.KeyM)
	waitScreen(t, tt, func() bool { return tt.HasText("result.go") && !tt.HasText("b.go") })
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeySpace)
	waitScreen(t, tt, func() bool { return tt.HasText("Copy to Local") })
	tt.Key(ui.Cmd|ui.Shift, ui.KeyEnter)
	if len(copies) != 2 || copies[1] != [3]string{"lab", "/project/result.go", ""} {
		t.Fatal(copies)
	}
}

func TestRestorePreviewAfterRefusal(t *testing.T) {
	post := make(chan func(), 2)
	sc := NewScreen(ScreenOptions{Post: func(f func()) { post <- f }})
	fs := &memFS{files: map[string][]byte{"/ok": []byte("saved")}}
	sc.Machines.Set([]MachineSource{{FS: fs}})
	sc.OpenFile("/ok")
	(<-post)()
	sc.OpenFile("/slow")
	sc.OpenFile("/missing")
	(<-post)()
	(<-post)()
	if sc.Selected.Peek() != "/ok" || sc.preview.Peek().text != "saved" || !sc.StatusErr.Peek() || sc.previous.path != "" {
		t.Fatal("lost last preview")
	}
}
