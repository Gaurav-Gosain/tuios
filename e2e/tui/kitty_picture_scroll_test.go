package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuitest"
	"github.com/charmbracelet/x/ansi/kitty"
	"tuios.dev/vt"
)

const (
	scrollPicID   = 7
	scrollPicCols = 8
	scrollPicRows = 6
	scrollBy      = 4
)

func scrollPicFixture(pngData []byte, shift int, done string) []byte {
	var b bytes.Buffer
	if shift == 0 {
		b.WriteString("\x1b[2J\x1b[1;1HTLMARK\x1b[2;1HHEADER-ROW")
		enc := base64.StdEncoding.EncodeToString(pngData)
		fmt.Fprintf(&b, "\x1b_Ga=T,q=2,U=1,f=100,i=%d,c=%d,r=%d;%s\x1b\\", scrollPicID, scrollPicCols, scrollPicRows, enc)
	}
	b.WriteString("\x1b[3;1H\x1b[J")
	fmt.Fprintf(&b, "\x1b[38;5;%dm", scrollPicID)
	for r := range scrollPicRows {
		y := 4 + r - shift
		if y < 3 {
			continue
		}
		fmt.Fprintf(&b, "\x1b[%d;6H", y)
		for c := range scrollPicCols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(r))
			b.WriteRune(kitty.Diacritic(c))
		}
	}
	fmt.Fprintf(&b, "\x1b[39m\x1b[%d;1H%s", 5+scrollPicRows, done)
	return b.Bytes()
}

func pageSwitchFixture(done string) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\\x1b[3;1H\x1b[J\x1b[%d;1H%s", scrollPicID, 5+scrollPicRows, done)
}

type hostPlaceholder struct{ x, y, row, col int }

func hostPlaceholders(stream []byte, cols, rows int) []hostPlaceholder {
	em := vt.NewEmulator(cols, rows)
	em.SetKittyPlaceholderMode(vt.KittyPlaceholdersKeep)
	_, _ = em.Write(stream)
	var out []hostPlaceholder
	for y := range rows {
		for x := range cols {
			c := em.CellAt(x, y)
			if c == nil || !vt.IsKittyPlaceholder(c.Content) {
				continue
			}
			marks := []rune(c.Content)[1:]
			p := hostPlaceholder{x: x, y: y, row: -1, col: -1}
			if len(marks) > 1 {
				p.row, p.col = diacriticRow(marks[0]), diacriticRow(marks[1])
			}
			out = append(out, p)
		}
	}
	return out
}

var wholePlacementRE = regexp.MustCompile("(?:^|,)a=p(?:,|$)")

func wholePlacements(stream []byte) []string {
	var out []string
	for _, m := range graphicsRE.FindAllSubmatch(stream, -1) {
		keys := string(m[1])
		if wholePlacementRE.MatchString(keys) && !strings.Contains(keys, "U=1") {
			out = append(out, keys)
		}
	}
	return out
}

type pictureRig struct {
	t          *testing.T
	term       *tuitest.Terminal
	host       *kittyHost
	dir        string
	cols, rows int
	report     strings.Builder
}

func waitLateAnswers(t *testing.T, hostLog string) {
	t.Helper()
	waitUntil(t, "the host to send its late answers to the startup probe", uiTimeout, func() (bool, string) {
		b, _ := os.ReadFile(hostLog)
		asked, sent, kitty := 0, 0, false
		for line := range strings.Lines(string(b)) {
			switch {
			case strings.HasPrefix(line, "answer ") && strings.Contains(line, " after "):
				asked++
			case strings.HasPrefix(line, "sent "):
				sent++
				kitty = kitty || strings.Contains(line, ";OK")
			}
		}
		return kitty && sent == asked, string(b)
	})
}

func startPictureRig(t *testing.T, daemon bool) *pictureRig {
	t.Helper()
	hostterm := buildHostTerm(t)
	host := newKittyHost()
	hostLog := filepath.Join(t.TempDir(), "host.log")
	term, base := start(t, startOpts{
		cols: 120, rows: 40,
		out:           host,
		daemonDefault: daemon,
		env:           []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_CELL_SIZE=10x20"},
		wrap: []string{hostterm, "run", "-xtversion", "ghostty 1.4.0", "-xtversion-delay", "800ms",
			"-kitty-delay", "800ms", "-da1", "?62;22c", "-da1-delay", "800ms", "-log", hostLog, "--"},
	})
	if daemon {
		t.Cleanup(func() { killDaemon(t, base) })
	}
	waitBoot(t, term)
	newWindow(t, term)
	enterTerminalMode(t, term)
	runInShell(t, term, "echo RE''ADY", "READY", shellTimeout)
	waitLateAnswers(t, hostLog)
	cols, rows := term.Screen().Size()
	return &pictureRig{t: t, term: term, host: host, dir: t.TempDir(), cols: cols, rows: rows}
}

func (r *pictureRig) show(name string, data []byte, done string) ([]hostPlaceholder, int) {
	t := r.t
	t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
	r.host.mu.Lock()
	start := r.host.buf.Len()
	r.host.mu.Unlock()
	typeLine(t, r.term, "cat "+path+"; read _")
	if err := r.term.WaitForText(done, shellTimeout); err != nil {
		t.Fatalf("%s never showed: %v\n%s", name, err, r.term.Snapshot())
	}
	var cells []hostPlaceholder
	waitUntil(t, "the host to settle after "+name, uiTimeout, func() (bool, string) {
		before := len(cells)
		cells = hostPlaceholders(r.host.after(t, r.term), r.cols, r.rows)
		return before == len(cells) && strings.Contains(r.term.Screen().Text(), done), fmt.Sprintf("%d placeholder cells", len(cells))
	})
	fmt.Fprintf(&r.report, "after %s: %d placeholder cells on the host\n%s\n", name, len(cells), graphicsReport(r.host.bytes()[start:]))
	typeLine(t, r.term, "")
	return cells, start
}

func eachMode(t *testing.T, fn func(t *testing.T, name string, daemon bool)) {
	requireReal(t, "runs a stand-in host terminal in front of tuios")
	for _, daemon := range []bool{false, true} {
		name := map[bool]string{false: "standalone", true: "daemon"}[daemon]
		t.Run(name, func(t *testing.T) { fn(t, name, daemon) })
	}
}

// TestKittyPictureCutWhenScrolledHalfOut: a program shows a picture through
// kitty Unicode placeholders, as Bubble Tea does, then scrolls it half out of
// its view. The host must get only the placeholder cells of the half still in
// the view, never a whole placement drawn over the header.
func TestKittyPictureCutWhenScrolledHalfOut(t *testing.T) {
	eachMode(t, func(t *testing.T, name string, daemon bool) {
		pic := solidPNG(t, scrollPicCols*cellW, scrollPicRows*cellH)
		r := startPictureRig(t, daemon)
		_, start := r.show("full.bin", scrollPicFixture(pic, 0, "FULL-DONE"), "FULL-DONE")
		ox, oy, ok := screenMark(r.term.Screen().Text(), "TLMARK")
		if !ok {
			t.Fatalf("the pane's top-left mark is not on the screen:\n%s", r.term.Snapshot())
		}
		half, _ := r.show("half.bin", scrollPicFixture(pic, scrollBy, "HALF-DONE"), "HALF-DONE")
		saveText(t, "picture-scroll-"+name, r.report.String())

		if whole := wholePlacements(r.host.bytes()[start:]); len(whole) > 0 {
			t.Errorf("ASSERTION: the host got %d whole placements, drawn uncut over the view's header: %q\n%s", len(whole), whole, r.report.String())
		}
		wantRows := scrollPicRows - scrollBy + 1
		if len(half) != wantRows*scrollPicCols {
			t.Errorf("ASSERTION: after the scroll the host shows %d placeholder cells, want %d (%d visible rows)\n%s", len(half), wantRows*scrollPicCols, wantRows, r.report.String())
		}
		for _, p := range half {
			if p.y < oy+2 || p.row < scrollBy-1 || p.row-(scrollBy-1) != p.y-(oy+2) || p.x-(ox+5) != p.col {
				t.Errorf("ASSERTION: host cell x=%d y=%d shows picture row %d col %d, outside the visible part (rows %d-%d at y=%d)", p.x, p.y, p.row, p.col, scrollBy-1, scrollPicRows-1, oy+2)
				break
			}
		}
	})
}

// TestKittyPictureGoneAfterPageSwitch: a program shows a picture through
// kitty Unicode placeholders, then switches page, clearing its cells and
// deleting the image. The host must delete the picture and keep no
// placeholder cells of it.
func TestKittyPictureGoneAfterPageSwitch(t *testing.T) {
	eachMode(t, func(t *testing.T, name string, daemon bool) {
		pic := solidPNG(t, scrollPicCols*cellW, scrollPicRows*cellH)
		r := startPictureRig(t, daemon)
		full, _ := r.show("full.bin", scrollPicFixture(pic, 0, "FULL-DONE"), "FULL-DONE")
		gone, start := r.show("gone.bin", pageSwitchFixture("GONE-DONE"), "GONE-DONE")
		saveText(t, "picture-page-switch-"+name, r.report.String())

		if len(full) != scrollPicRows*scrollPicCols {
			t.Fatalf("before the page switch the host shows %d placeholder cells, want %d\n%s", len(full), scrollPicRows*scrollPicCols, r.report.String())
		}
		if len(gone) > 0 {
			t.Errorf("ASSERTION: after the page switch the host still shows %d placeholder cells of the picture\n%s", len(gone), r.report.String())
		}
		if !bytes.Contains(r.host.bytes()[start:], []byte("a=d")) {
			t.Errorf("ASSERTION: the page switch did not delete the picture on the host\n%s", r.report.String())
		}
	})
}
