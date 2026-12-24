package main

import (
	"archive/zip"
	"bytes"
	"image"
	"image/color"
	"image/gif"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
)

// TestLiveFileKinds: a person opens each kind of file of a real daemon from
// its folder and sees what it is.
//
// The ways this can fail, written down first:
//   - a kind has no face and shows as bytes or as nothing;
//   - the machine sends a kind in another form than the app reads;
//   - a relative picture of a document does not come;
//   - a page of the app shows a file of the page before.
func TestLiveFileKinds(t *testing.T) {
	r, home := newFilesRig(t)
	dir := filepath.Join(home, "dev", "kinds")
	m := image.NewPaletted(image.Rect(0, 0, 40, 30), color.Palette{image.Black, image.White})
	var still, film, packed bytes.Buffer
	if err := png.Encode(&still, m); err != nil {
		t.Fatal(err)
	}
	if err := gif.EncodeAll(&film, &gif.GIF{Image: []*image.Paletted{m, m}, Delay: []int{10, 10}}); err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(&packed)
	if _, err := z.Create("inside/one.txt"); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	font, err := os.ReadFile(filepath.Join("phone", "assets", "fonts", "Inter-400.ttf"))
	if err != nil {
		t.Fatal(err)
	}
	var log strings.Builder
	for range 40000 {
		log.WriteString("12:00:00 a line of a long log\n")
	}
	list := []struct {
		name, data string
		sees       []string
		picture    bool
	}{
		{"a.md", "# Words\n\n<p align=\"center\"><b>In HTML</b></p>\n\n![Shot](pics/shot.png)\n", []string{"Words", "In HTML"}, true},
		{"b.html", "<h1>A page</h1><script>no()</script>", []string{"A page", "Code"}, false},
		{"c.csv", "name,units\ntea,41\ncoffee,7\n", []string{"2 rows, 2 columns", "coffee"}, false},
		{"d.json", "{\"name\":\"tuios\",\"list\":[1,2]}", []string{"{ 2 names }", "[ 2 items ]"}, false},
		{"e.ipynb", "{\"cells\":[{\"cell_type\":\"markdown\",\"source\":[\"# Notes\"]}],\"metadata\":{}}", []string{"Notes", "Notebook"}, false},
		{"f.log", log.String(), []string{"Read more"}, false},
		{"g.gif", film.String(), nil, true},
		{"h.svg", "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"10\" height=\"10\"><rect width=\"9\" height=\"9\"/></svg>", nil, true},
		{"i.jar", packed.String(), []string{"1 name inside", "one.txt"}, false},
		{"j.zip", packed.String(), []string{"1 name inside", "one.txt"}, false},
		{"k.ttf", string(font), []string{"Aa Bb Cc"}, false},
		{"l.bin", "\x00\x01\x02tuios\xff\xfe\x00\x00", []string{"BIN file, 12 bytes", "The first bytes", "Open with another app"}, false},
		{"m.mp3", "ID3\x03\x00\x00\x00\x00\x00\x00\xff\xfb\x00\x00", []string{"Sound, 14 bytes", "Play"}, false},
		{"Makefile", "all:\n\tgo build\n", nil, false},
	}
	write := func(name, data string) {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("pics/shot.png", still.String())
	for _, k := range list {
		write(k.name, k.data)
	}
	r.run("new", "-d", "kinds", "--cwd", dir)
	r.allowFiles(home)
	b := r.app()
	defer stopAll(b)
	r.up(b, "SSH", 20*time.Second)
	s, err := b.openFiles(func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	app := phone.New(b, phone.Hooks{Files: fileDevice{Store: s}, CanOpen: true}, phone.Settings{})
	tt := ui.NewTester(app.View, 402, 1500)
	see := func(what string, fn func() bool) {
		t.Helper()
		if !waitFor(20*time.Second, func() bool { tt.Advance(20 * time.Millisecond); tt.Frame(); return fn() }) {
			t.Fatalf("no %s on the screen", what)
		}
	}
	press := func(name string) {
		t.Helper()
		see(name, func() bool { return tt.HasText(name) })
		if err := tt.Click(name); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	press("More")
	press("Files")
	press("kinds")
	for _, k := range list {
		press(k.name)
		for _, w := range k.sees {
			see(k.name+": "+w, func() bool { return tt.HasText(w) })
		}
		if k.picture {
			see(k.name+": a picture", func() bool { return hasPicture(tt) })
		}
		if len(k.sees) == 0 && !k.picture {
			see(k.name+": its text", func() bool {
				_, ok := tt.AccessNamed(k.name)
				return ok && !tt.HasText("Reading "+k.name)
			})
		}
		if tt.HasText("Not in this") {
			t.Errorf("%s: the page says that it does not work", k.name)
		}
		if err := tt.Click("Back"); err != nil {
			t.Fatal(err)
		}
	}
}

func hasPicture(tt *ui.Tester) bool {
	for _, a := range tt.AccessAll() {
		if a.Role == ui.RoleImage && a.Bounds.W > 5 && a.Bounds.H > 5 {
			return true
		}
	}
	return false
}
