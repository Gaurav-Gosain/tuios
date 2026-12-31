package cli

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"tuios.dev/cell"
	"tuios.dev/tml/edit"
	"tuios.dev/ui"
	"tuios.dev/ui/cli/editor"
	"tuios.dev/ui/cli/term"
)

type paper struct {
	text  string
	ended bool
}

func (p *paper) Draw(b *cell.Buffer, at cell.Rect) { b.SetString(at.X, at.Y, p.text, 0) }
func (p *paper) Resize(int, int)                   {}
func (p *paper) Mouse(ui.Mouse)                    {}
func (p *paper) Ended() bool                       { return p.ended }
func (p *paper) Close()                            {}

type press struct{ app *paper }

func (p *press) Build(src []byte, system string) ([]byte, error) {
	return append([]byte("made "+system+" "), src...), nil
}

func (p *press) Ours(path string) bool {
	b, _ := os.ReadFile(path)
	return bytes.HasPrefix(b, []byte("made "))
}

func (p *press) Start(string, editor.Order, func()) (editor.Running, error) { return p.app, nil }

func TestMakeChecksTheFinishedApp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	mine := filepath.Join(dir, "shop")
	if err := os.WriteFile(mine, []byte("not an app"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := &press{app: &paper{text: "Good morning Mia"}}
	m := &maker{b: b, app: &appFile{path: filepath.Join(dir, "shop.tml")}, host: &atomic.Pointer[term.Host]{}}
	o := editor.Order{Cols: 80, Rows: 24, Source: []byte(`<tml version="1"><text>Good morning, Mia</text></tml>`)}
	for range 2 {
		if _, err := m.Make(o); err != nil {
			t.Fatal(err)
		}
		if name := strings.TrimSuffix(filepath.Base(m.path), ".exe"); name != "shop-2" && name != "shop" || m.path == mine {
			t.Fatalf("the app is %s", m.path)
		}
	}
	if got, _ := os.ReadFile(mine); string(got) != "not an app" {
		t.Fatal("the app replaced a file of the person")
	}
	b.app = &paper{ended: true}
	if _, err := m.Make(o); err == nil || !strings.Contains(err.Error(), "closed right after") {
		t.Fatalf("an app that closes: %v", err)
	}
}

func TestCopyForAFriend(t *testing.T) {
	dir := t.TempDir()
	m := &maker{b: &press{app: &paper{text: "Hello friend"}}, app: &appFile{path: filepath.Join(dir, "shop.tml")}, host: &atomic.Pointer[term.Host]{}}
	o := editor.Order{Cols: 80, Rows: 24, Source: []byte(`<tml version="1"><text>Hello friend</text></tml>`)}
	for _, system := range []string{"windows", "mac", "linux", "linux"} {
		o.System = system
		c, err := m.Copy(o)
		if err != nil || c.Name != "shop-"+system+".zip" || c.Opened != (system == systemHere()) {
			t.Fatalf("%s: %+v, %v", system, c, err)
		}
		z, err := zip.OpenReader(filepath.Join(dir, c.Name))
		if err != nil {
			t.Fatal(err)
		}
		if f := z.File[0]; !strings.HasPrefix(f.Name, "shop") || f.Mode().Perm() != 0o755 || len(z.File) != 2 {
			t.Fatalf("%s: %s %v", system, f.Name, f.Mode())
		}
		r, err := z.File[0].Open()
		if err != nil {
			t.Fatal(err)
		}
		if b, _ := io.ReadAll(r); !strings.HasPrefix(string(b), "made "+system) {
			t.Fatalf("%s: %s", system, b)
		}
		_ = z.Close()
	}
	left, _ := filepath.Glob(filepath.Join(dir, ".tml-*"))
	if all, _ := os.ReadDir(dir); len(left) > 0 || len(all) != 3 {
		t.Fatalf("files left: %v %v", left, all)
	}
}

func TestMadeAppRemembersItsFile(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	src := []byte(`<tml version="1" state='{"a":[]}'><data bind="state.a" format="csv" file="/old/a.csv"/></tml>`)
	for _, to := range []string{"/new/a.csv", "/newer/it's.csv"} {
		from := "/old/a.csv"
		if to != "/new/a.csv" {
			from = "/new/a.csv"
		}
		if err := rememberMove("/apps/shop", from, to); err != nil {
			t.Fatal(err)
		}
		if got := string(movedFiles("/apps/shop", src)); !strings.Contains(got, edit.Attr("file", to)) {
			t.Fatalf("no %s in %s", to, got)
		}
	}
	if got := movedFiles("/apps/other", src); !bytes.Equal(got, src) {
		t.Fatalf("another app changed: %s", got)
	}
}

func TestMakeLeavesAnotherAppAlone(t *testing.T) {
	dir := t.TempDir()
	m := &maker{b: &press{}, app: &appFile{path: filepath.Join(dir, "shop.tml")}}
	old := []byte("made another design")
	first, err := m.place(old)
	if err != nil {
		t.Fatal(err)
	}
	next, err := m.place([]byte("made my design"))
	if err != nil || first == next {
		t.Fatalf("paths %s and %s: %v", first, next, err)
	}
	if got, err := os.ReadFile(first); err != nil || !bytes.Equal(got, old) {
		t.Fatalf("first app: %q %v", got, err)
	}
	m.path, m.lastProgram = next, sum([]byte("made my design"))
	if got, err := m.place([]byte("made new version")); err != nil || got != next {
		t.Fatalf("rebuilt at %s: %v", got, err)
	}
}
