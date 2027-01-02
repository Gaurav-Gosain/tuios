package look

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

const mono = "JetBrainsMono Nerd Font Mono"

func fixtures(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 640, 400))
	for y := range 400 {
		for x := range 640 {
			img.Set(x, y, color.RGBA{uint8(x * 255 / 640), uint8(y * 255 / 400), 180, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	write("photo.png", buf.Bytes())
	g := &gif.GIF{}
	for i := range 3 {
		p := image.NewPaletted(image.Rect(0, 0, 40, 40), []color.Color{color.Black, color.White})
		for x := range 40 {
			p.SetColorIndex(x, i*10, 1)
		}
		g.Image, g.Delay = append(g.Image, p), append(g.Delay, 10)
	}
	buf.Reset()
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	write("spin.gif", buf.Bytes())
	write("main.go", []byte("package main\n\nimport \"fmt\"\n\n// main says hello.\nfunc main() {\n\tfmt.Println(\"hello\")\n}\n"))
	write("notes.md", []byte("# Notes\n\nSome **bold** text and a [link](main.go).\n\n- one\n- two\n"))
	write("blob.bin", bytes.Repeat([]byte{0, 1, 2, 0xff, 'a', 'b'}, 400))
	var big strings.Builder
	for i := range 3000 {
		big.WriteString("line ")
		big.WriteString(strings.Repeat("x", i%40))
		big.WriteByte('\n')
	}
	write("big.log", []byte(big.String()))
	write("doc.pdf", makePDF(12))
	return dir
}

func makePDF(pages int) []byte {
	var b bytes.Buffer
	var offs []int
	obj := func(body string) {
		offs = append(offs, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", len(offs), body)
	}
	b.WriteString("%PDF-1.4\n")
	kids := make([]string, pages)
	for i := range pages {
		kids[i] = fmt.Sprintf("%d 0 R", 4+2*i)
	}
	obj("<< /Type /Catalog /Pages 2 0 R >>")
	obj(fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), pages))
	obj("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	for i := range pages {
		obj(fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Contents %d 0 R /Resources << /Font << /F1 3 0 R >> >> >>", 5+2*i))
		text := fmt.Sprintf("BT /F1 36 Tf 72 700 Td (Page %d) Tj ET\nBT /F1 12 Tf 72 660 Td (A test document for quick look.) Tj ET\n0.2 0.4 0.8 rg 72 400 468 200 re f\n", i+1)
		obj(fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", len(text), text))
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offs)+1)
	for _, o := range offs {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offs)+1, xref)
	return b.Bytes()
}

func needPoppler(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("pdftoppm"); err != nil {
		t.Skip("pdftoppm is not installed")
	}
}

const waitLimit = 30 * time.Second

func waitFor(t *testing.T, tt *ui.Tester, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(waitLimit)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s: %q", what, tt.Texts())
		}
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		time.Sleep(10 * time.Millisecond)
	}
}

func pagesDrawn(p *Panel) int {
	l := p.cur.Peek()
	if l == nil || l.pd == nil {
		return 0
	}
	n := 0
	for _, pic := range l.pd.pics {
		if pic.src.Peek() != nil {
			n++
		}
	}
	return n
}

func mediaFixtures(t *testing.T, dir string) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg is not installed")
	}
	run := func(args ...string) {
		cmd := exec.Command("ffmpeg", append([]string{"-v", "error", "-y"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg: %v: %s", err, out)
		}
	}
	run("-f", "lavfi", "-i", "testsrc=duration=4:size=320x240:rate=10", "-f", "lavfi", "-i", "sine=duration=4",
		"-c:v", "mpeg4", "-c:a", "aac", "-shortest", filepath.Join(dir, "clip.mp4"))
	run("-f", "lavfi", "-i", "sine=frequency=440:duration=3", "-ac", "1", "-metadata", "title=Test tone",
		"-metadata", "artist=Quick Look", filepath.Join(dir, "tone.mp3"))
}

func TestVideoShowsFramesAndSeeks(t *testing.T) {
	dir := fixtures(t)
	mediaFixtures(t, dir)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "clip.mp4"))
	fm := func() *filmView { return p.cur.Peek().fm }
	waitFor(t, tt, "the first frame", func() bool { return fm() != nil && fm().frame.Peek() != nil })
	for _, want := range []string{"320 × 240", "Sound: AAC", "0:04"} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
	first := fm().at.Peek()
	before := tt.Stats()
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)
	waitFor(t, tt, "a later frame", func() bool { return fm().at.Peek() > first })
	if made := tt.Stats().Made - before.Made; made > 0 {
		t.Errorf("a seek made %d nodes", made)
	}
	tt.Key(0, ui.KeyT)
	waitFor(t, tt, "the strip", func() bool { return fm().pics[stripFrames-1].Peek() != nil })
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestAudioShowsTags(t *testing.T) {
	dir := fixtures(t)
	mediaFixtures(t, dir)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "tone.mp3"))
	waitFor(t, tt, "the tags", func() bool { return tt.HasText("Test tone") })
	for _, want := range []string{"Quick Look", "Mono", "MP3", "0:03"} {
		if !tt.HasText(want) {
			t.Errorf("no %q: %q", want, tt.Texts())
		}
	}
}

func TestPDFDrawsPagesInView(t *testing.T) {
	needPoppler(t)
	dir := fixtures(t)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "doc.pdf"))
	waitFor(t, tt, "the first page", func() bool { return pagesDrawn(p) > 0 })
	if !tt.HasText("Page 1 of 12") {
		t.Fatalf("no page count: %q", tt.Texts())
	}
	if pd := p.cur.Peek().pd; len(pd.pics) > 4 {
		t.Errorf("%d pages drawn for one page in view", len(pd.pics))
	}
	before := tt.Stats()
	tt.Scroll(ui.Point{X: 1100, Y: 500}, 0, 2400)
	settle(tt)
	waitFor(t, tt, "a later page", func() bool { return !tt.HasText("Page 1 of 12") })
	if made := tt.Stats().Made - before.Made; made > 40 {
		t.Errorf("a scroll made %d nodes", made)
	}
	before = tt.Stats()
	for _, k := range []ui.Key{ui.KeyEqual, ui.KeyMinus, ui.Key0, ui.KeyZ} {
		tt.Key(0, k)
		tt.Frame()
	}
	if made := tt.Stats().Made - before.Made; made > 40 {
		t.Errorf("a zoom made %d nodes", made)
	}
	tt.Key(0, ui.KeyEnd)
	settle(tt)
	waitFor(t, tt, "the last page", func() bool { return tt.HasText("Page 12 of 12") })
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func panelTester(t *testing.T, dark bool, w, h float32) (*ui.Tester, *Panel) {
	t.Helper()
	p := NewPanel(Options{Mono: mono})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		p.View()
	}, w, h, ui.TesterOptions{Dark: dark})
	return tt, p
}

func settle(tt *ui.Tester) {
	for range 30 {
		tt.Advance(20 * time.Millisecond)
		tt.Frame()
		time.Sleep(5 * time.Millisecond)
	}
}

func open(tt *ui.Tester, p *Panel, path string) {
	p.Open(path)
	tt.Frame()
	for end := time.Now().Add(10 * time.Second); tt.HasText("Reading ") && time.Now().Before(end); tt.Frame() {
		tt.Advance(20 * time.Millisecond)
		time.Sleep(5 * time.Millisecond)
	}
	settle(tt)
}

func TestOpensEachKind(t *testing.T) {
	dir := fixtures(t)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	cases := []struct {
		file  string
		views []string
		shows string
	}{
		{"photo.png", []string{"Preview", "Hex", "Details"}, "640 × 400"},
		{"spin.gif", []string{"Preview", "Hex", "Details"}, "3 frames"},
		{"notes.md", []string{"Preview", "Source", "Details"}, "Notes"},
		{"main.go", []string{"Text", "Details"}, "Code editor"},
		{"blob.bin", []string{"Hex", "Details"}, "00000000"},
	}
	for _, c := range cases {
		open(tt, p, filepath.Join(dir, c.file))
		for _, v := range c.views {
			if !tt.HasExactText(v) {
				t.Errorf("%s: no %q view chip: %q", c.file, v, tt.Texts())
			}
		}
		if !tt.HasText(c.shows) {
			t.Errorf("%s: does not show %q: %q", c.file, c.shows, tt.Texts())
		}
		if l := p.cur.Peek(); c.file == "main.go" && (l.text == nil || !strings.Contains(l.text.src, "hello")) {
			t.Error("the text view does not hold the file")
		}
	}
	if u := tt.Untracked(); len(u) > 0 {
		t.Errorf("untracked reads: %v", u)
	}
}

func TestViewsAndClose(t *testing.T) {
	dir := fixtures(t)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "photo.png"))
	if err := tt.Click("Details"); err != nil {
		t.Fatal(err)
	}
	settle(tt)
	if !tt.HasText("Permissions") {
		t.Fatalf("Details does not show: %q", tt.Texts())
	}
	if !tt.Focused("Quick look") {
		t.Fatal("the panel does not keep the focus after a click on a view")
	}
	tt.Key(ui.Shift, ui.KeyV)
	settle(tt)
	if !tt.HasText("00000000") {
		t.Fatalf("Shift+V does not move back to Hex: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyV)
	settle(tt)
	if !tt.HasText("Permissions") {
		t.Fatalf("v does not move on to Details: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	settle(tt)
	if p.cur.Peek() != nil || tt.HasText("photo.png") {
		t.Fatal("Esc does not close the panel")
	}
}

func TestZoomBuildsNothing(t *testing.T) {
	dir := fixtures(t)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "photo.png"))
	before := tt.Stats()
	for _, k := range []ui.Key{ui.KeyEqual, ui.KeyEqual, ui.KeyMinus, ui.Key0} {
		tt.Key(0, k)
		tt.Frame()
	}
	if made := tt.Stats().Made - before.Made; made > 0 {
		t.Errorf("zoom made %d nodes", made)
	}
}

func TestBigTextShowsOnlyRowsInView(t *testing.T) {
	old := editMax
	editMax = 1 << 10
	defer func() { editMax = old }()
	dir := fixtures(t)
	tt, p := panelTester(t, true, 1440, 900)
	defer tt.Close()
	open(tt, p, filepath.Join(dir, "big.log"))
	if !tt.HasText("3,000 lines") {
		t.Fatalf("no line count: %q", tt.Texts())
	}
	shown := 0
	for _, x := range tt.Texts() {
		if strings.HasPrefix(x, "line ") {
			shown++
		}
	}
	if shown == 0 || shown > 80 {
		t.Fatalf("%d rows made for 3,000 lines", shown)
	}
	before := tt.Stats()
	tt.Scroll(ui.Point{X: 1100, Y: 500}, 0, 4000)
	settle(tt)
	if !tt.HasText("line xxxxxxxxxx") {
		t.Fatalf("scrolled rows do not show: %q", tt.Texts())
	}
	if made := tt.Stats().Made - before.Made; made > 400 {
		t.Errorf("a scroll made %d nodes", made)
	}
}

// TestFrames writes the panel at 2x, dark and light, for each kind, to the
// folder GUIOS2_FRAMES names.
func TestFrames(t *testing.T) {
	out := os.Getenv("GUIOS2_FRAMES")
	if out == "" {
		t.Skip("GUIOS2_FRAMES is not set")
	}
	dir := fixtures(t)
	readme, _ := filepath.Abs("../../../README.md")
	files := map[string]string{"image": filepath.Join(dir, "photo.png"), "markdown": readme, "code": filepath.Join(dir, "main.go"), "hex": filepath.Join(dir, "blob.bin")}
	if _, err := exec.LookPath("pdftoppm"); err == nil {
		files["pdf"] = filepath.Join(dir, "doc.pdf")
	}
	if _, err := exec.LookPath("ffmpeg"); err == nil {
		mediaFixtures(t, dir)
		files["video"] = filepath.Join(dir, "clip.mp4")
		files["audio"] = filepath.Join(dir, "tone.mp3")
	}
	for name, path := range files {
		for _, dark := range []bool{true, false} {
			tt, p := panelTester(t, dark, 1440, 900)
			tt.SetScale(2)
			open(tt, p, path)
			settle(tt)
			if name == "pdf" {
				waitFor(t, tt, "the first page", func() bool { return pagesDrawn(p) > 1 })
			}
			if name == "video" {
				waitFor(t, tt, "the first frame", func() bool { return p.cur.Peek().fm != nil && p.cur.Peek().fm.ready.Peek() })
				tt.Key(0, ui.KeyT)
				waitFor(t, tt, "the strip", func() bool { return p.cur.Peek().fm.pics[stripFrames-1].Peek() != nil })
				settle(tt)
			}
			suffix := "-light.png"
			if dark {
				suffix = "-dark.png"
			}
			shot := func(name string) {
				f, err := os.Create(filepath.Join(out, "look-"+name+suffix))
				if err != nil {
					t.Fatal(err)
				}
				if err := png.Encode(f, tt.Image()); err != nil {
					t.Fatal(err)
				}
				f.Close()
			}
			shot(name)
			if name == "image" {
				for range 4 {
					tt.Key(0, ui.KeyEqual)
				}
				settle(tt)
				shot("image-zoom")
			}
			tt.Close()
		}
	}
}
