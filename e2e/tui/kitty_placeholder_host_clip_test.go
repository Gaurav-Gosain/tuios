package tuie2e

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi/kitty"
)

// Issue 2616: yazi's image preview in a tuios pane in Konsole covered the
// pane's border, the sidebar and the status bar.
//
// yazi draws with kitty Unicode placeholders: it transmits the image with
// a=T,U=1 and prints cells of U+10EEEE where the image goes. tuios forwarded
// the virtual placement (a=p,U=1) to every kitty host. Konsole implements
// kitty graphics but not placeholders. It does not know the U key, so it read
// the virtual placement as a plain one and drew the whole image at its cursor,
// at the image's own size, over everything around the pane.
//
// The host here is that terminal: it answers the kitty probe and gives no
// XTVERSION, so tuios takes it for one that cannot draw placeholders. The
// guest declares a box larger than its pane and prints the placeholder cells,
// as yazi does. Every placement the host receives is then laid out the way
// Konsole lays it out, and must fall inside the pane.
//
// How this could pass wrongly, written down first:
//   - No placement at all keeps every pixel inside the pane. The image must
//     still be placed, at the cell where the guest printed its first cell.
//   - A placement without a cursor move of its own goes wherever the host's
//     cursor is. Konsole draws it there, so it counts as outside the pane.
//   - Konsole sizes a placement by its c and r only when it has both, and by
//     its pixels (the crop, or the whole image) otherwise. The check does the
//     same, so a placement that leaves out c or r is measured at its pixels.
//   - The pane could be found in the wrong place. Its top-left cell is read
//     off the screen from a mark the guest prints there, and its size from
//     stty in the pane.
//   - The daemon client feeds its own emulator, so both modes run.
//
// Negative control: the code before the fix sent a=p,U=1 with no cursor move
// and failed this with "a placement with no position of its own".

// konsolePlacement is one placement as Konsole would lay it out on the host.
type konsolePlacement struct {
	x, y, cols, rows int
	params           string
}

// konsoleCUP is a cursor move to row;col, as the bytes before a placement end.
var konsoleCUP = regexp.MustCompile(`\x1b\[(\d+);(\d+)H(?:\x1b7)?$`)

// konsolePlacements lays out every a=p in stream the way Konsole does. A
// placement not directly after a cursor move goes in loose: the host draws it
// at whatever its cursor is. imgW and imgH are the image's pixels, and cellW
// and cellH the host's cell.
func konsolePlacements(stream []byte, imgW, imgH, cellW, cellH int) (placed []konsolePlacement, loose []string) {
	for _, m := range graphicsRE.FindAllSubmatchIndex(stream, -1) {
		params := string(stream[m[2]:m[3]])
		var c wireCmd
		for kv := range strings.SplitSeq(params, ",") {
			k, v, _ := strings.Cut(kv, "=")
			n, _ := strconv.Atoi(v)
			switch k {
			case "a":
				c.action = v
			case "c":
				c.cols = n
			case "r":
				c.rows = n
			case "w":
				c.srcW = n
			case "h":
				c.srcH = n
			case "x":
				c.srcX = n
			case "y":
				c.srcY = n
			}
		}
		if c.action != "p" {
			continue
		}
		before := stream[max(0, m[0]-24):m[0]]
		cup := konsoleCUP.FindSubmatch(before)
		if cup == nil {
			loose = append(loose, params)
			continue
		}
		row, _ := strconv.Atoi(string(cup[1]))
		col, _ := strconv.Atoi(string(cup[2]))
		p := konsolePlacement{x: col - 1, y: row - 1, cols: c.cols, rows: c.rows, params: params}
		if c.cols == 0 || c.rows == 0 {
			// Konsole scales to c by r only with both, and draws the
			// pixels as they are otherwise.
			w, h := imgW-c.srcX, imgH-c.srcY
			if c.srcW > 0 {
				w = c.srcW
			}
			if c.srcH > 0 {
				h = c.srcH
			}
			p.cols, p.rows = (w+cellW-1)/cellW, (h+cellH-1)/cellH
		}
		placed = append(placed, p)
	}
	return placed, loose
}

// placeholderFixture is what yazi sends: the image under id with a virtual
// placement of boxCols by boxRows cells, then rows by cols placeholder cells
// from the pane's row 4, column 6, each naming its row and column. A mark
// goes in the pane's top-left cell first, and another after the cells.
func placeholderFixture(id, boxCols, boxRows, cols, rows int, pngData []byte) []byte {
	var b bytes.Buffer
	b.WriteString("\x1b[2J\x1b[1;1HTLMARK")
	enc := base64.StdEncoding.EncodeToString(pngData)
	for i := 0; i < len(enc); i += 4096 {
		chunk := enc[i:min(i+4096, len(enc))]
		more := 0
		if i+4096 < len(enc) {
			more = 1
		}
		if i == 0 {
			fmt.Fprintf(&b, "\x1b_Gq=2,a=T,C=1,U=1,f=100,i=%d,c=%d,r=%d,m=%d;%s\x1b\\", id, boxCols, boxRows, more, chunk)
		} else {
			fmt.Fprintf(&b, "\x1b_Gm=%d;%s\x1b\\", more, chunk)
		}
	}
	fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", (id>>16)&0xff, (id>>8)&0xff, id&0xff)
	for y := range rows {
		fmt.Fprintf(&b, "\x1b[%d;6H", 4+y)
		for x := range cols {
			b.WriteRune(kitty.Placeholder)
			b.WriteRune(kitty.Diacritic(y))
			b.WriteRune(kitty.Diacritic(x))
		}
	}
	fmt.Fprintf(&b, "\x1b[39m\x1b[%d;1HFIXTURE-DONE", 4+rows)
	return b.Bytes()
}

// solidPNG is a w by h picture in one colour.
func solidPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.Set(x, y, color.RGBA{200, 40, 120, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// screenMark finds text on the screen and returns its cell.
func screenMark(text, mark string) (x, y int, ok bool) {
	for row, line := range strings.Split(text, "\n") {
		if before, _, found := strings.Cut(line, mark); found {
			return utf8.RuneCountInString(before), row, true
		}
	}
	return 0, 0, false
}

// fixtureStream is what the host was sent from the fixture's mark on.
func fixtureStream(host *kittyHost) []byte {
	stream := host.bytes()
	if i := bytes.Index(stream, []byte(phaseMark+"fixture")); i >= 0 {
		stream = stream[i:]
	}
	return stream
}

var paneSizeRE = regexp.MustCompile(`PANESIZE (\d+) (\d+)`)

func TestKittyPlaceholdersStayInsideThePaneOnAHostWithoutThem(t *testing.T) {
	const (
		cellW, cellH = 10, 20
		guestID      = 7
		// The box and the picture are larger than the whole host screen.
		boxCols, boxRows = 200, 60
		imgW, imgH       = boxCols * cellW, boxRows * cellH
	)
	pic := solidPNG(t, imgW, imgH)
	for _, daemon := range []bool{false, true} {
		name := map[bool]string{false: "standalone", true: "daemon"}[daemon]
		t.Run(name, func(t *testing.T) {
			host := newKittyHost()
			term, base := start(t, startOpts{
				cols: 120, rows: 40,
				env:           []string{"TUIOS_SIXEL_GRAPHICS=0", "TUIOS_CELL_SIZE=10x20"},
				out:           host,
				daemonDefault: daemon,
			})
			if daemon {
				killDaemon(t, base)
			}
			host.answerProbe(t, term)
			waitBoot(t, term)
			newWindow(t, term)
			enableTiling(t, term)
			waitWindowCount(t, term, 1, "one pane")
			enterTerminalMode(t, term)
			runInShell(t, term, "echo PANE\"\"SIZE $(stty size)", "PANESIZE ", shellTimeout)
			sm := paneSizeRE.FindStringSubmatch(term.Screen().Text())
			if sm == nil {
				t.Fatalf("no pane size on the screen:\n%s", term.Snapshot())
			}
			paneRows, _ := strconv.Atoi(sm[1])
			paneCols, _ := strconv.Atoi(sm[2])

			fixture := filepath.Join(t.TempDir(), "placeholders.bin")
			if err := os.WriteFile(fixture, placeholderFixture(guestID, boxCols, boxRows, paneCols-6, paneRows-5, pic), 0o644); err != nil {
				t.Fatal(err)
			}
			host.mark("fixture")
			typeLine(t, term, "cat "+fixture+"; read _")
			if err := term.WaitForText("FIXTURE-DONE", shellTimeout); err != nil {
				t.Fatalf("the fixture never finished: %v\n%s", err, term.Snapshot())
			}
			screen := term.Screen().Text()
			ox, oy, ok := screenMark(screen, "TLMARK")
			if !ok {
				t.Fatalf("the pane's top-left mark is not on the screen:\n%s", screen)
			}

			// Wait for the first placement, then for the frames after it.
			waitUntil(t, "the host gets a placement of the image", uiTimeout, func() (bool, string) {
				placed, loose := konsolePlacements(fixtureStream(host), imgW, imgH, cellW, cellH)
				return len(placed)+len(loose) > 0, fmt.Sprintf("%d bytes written to the host since the fixture started", len(fixtureStream(host)))
			})
			pause(t, "the refresh passes after the first placement can place the image again, and the last one is what the host shows", time.Second)
			placed, loose := konsolePlacements(fixtureStream(host), imgW, imgH, cellW, cellH)

			var report strings.Builder
			fmt.Fprintf(&report, "pane cells: x=%d..%d y=%d..%d\n", ox, ox+paneCols-1, oy, oy+paneRows-1)
			report.WriteString("graphics commands after the fixture started, payloads left out:\n")
			stream := fixtureStream(host)
			for _, m := range graphicsRE.FindAllSubmatchIndex(stream, -1) {
				params := string(stream[m[2]:m[3]])
				if strings.Contains(params, "m=1") || strings.HasPrefix(params, "m=0") {
					continue
				}
				cup := konsoleCUP.FindSubmatch(stream[max(0, m[0]-24):m[0]])
				at := "-"
				if cup != nil {
					at = string(cup[1]) + ";" + string(cup[2])
				}
				fmt.Fprintf(&report, "  at %s: %s\n", at, params)
			}
			for _, p := range placed {
				fmt.Fprintf(&report, "placement at x=%d y=%d, %dx%d cells: %s\n", p.x, p.y, p.cols, p.rows, p.params)
			}
			for _, l := range loose {
				fmt.Fprintf(&report, "placement with no position of its own: %s\n", l)
			}
			saveText(t, "konsole-placements-"+name, report.String())

			for _, l := range loose {
				t.Errorf("ASSERTION: a placement with no position of its own reached the host, which draws it at its cursor: %s", l)
			}
			if len(placed) == 0 {
				t.Fatalf("ASSERTION: the image was never placed, so the preview is blank:\n%s", report.String())
			}
			for _, p := range placed {
				if p.x < ox || p.y < oy || p.x+p.cols > ox+paneCols || p.y+p.rows > oy+paneRows {
					t.Errorf("ASSERTION: a placement covers x=%d..%d y=%d..%d, outside the pane x=%d..%d y=%d..%d: %s",
						p.x, p.x+p.cols-1, p.y, p.y+p.rows-1, ox, ox+paneCols-1, oy, oy+paneRows-1, p.params)
				}
			}
			last := placed[len(placed)-1]
			if last.x != ox+5 || last.y != oy+3 {
				t.Errorf("ASSERTION: the image is placed at x=%d y=%d, want the cell of its first placeholder, x=%d y=%d", last.x, last.y, ox+5, oy+3)
			}
		})
	}
}
