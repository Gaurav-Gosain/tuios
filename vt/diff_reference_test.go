package vt_test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	uv "github.com/charmbracelet/ultraviolet"
	"tuios.dev/vt"
	"tuios.dev/vt/snapshot"
)

var diffRefSeeds = []string{
	"hello world\r\n",
	"\xff\xfe\xfd\xc0\x80\xe0\x80\x80\xf0\x80\x80\x80\xed\xa0\x80\xf4\x90\x80\x80\xc2a\xe4\xb8b\xf0\x9f\x91c",
	"\x1b[0m\x1b[1;31;42mred\x1b[38;2;255;128;0mrgb\x1b[38;5;208midx\x1b[38:2::10:20:30mcolon\x1b[38;2;41mbad\x1b[10;20H\x1b[2K\x1b[J\x1b[5b",
	"\x1b[" + strings.Repeat("1;", 20) + "31mmany\x1b[0m",
	"e\u0301\u0302\u0303 \u4e16\u0301 \U0001f468\u200d\U0001f469\u200d\U0001f467\u200d\U0001f466 \U0001f1ec\U0001f1e7 \U0001f44d\U0001f3fd 1\ufe0f\u20e3 \uac00\u11a8\ub098",
	strings.Repeat("a", 79) + "\u4e16\u754c\u4e16\r\n" + strings.Repeat("b", 80) + "X\b\u4e16\x1b[1;1H\u4e16\x1b[1;2H!",
	strings.Repeat("z", 12) + "\b\x1b[1D\x1b[1C\x1b[K" + strings.Repeat("w", 12) + "\r\n" + strings.Repeat("q", 12) + "\t!",
	"a\tb\tc\t\td\r\n\x1b[3g1\t2\x1b[1;5H\x1bH\x1b[1;1H3\t4\x1b[2I5\x1b[Z6\r\n",
	"\x1b[2;6r\x1b[?6h\x1b[1;1Htop\r\n1\r\n2\r\n3\r\n4\r\n5\r\n\x1b[2S\x1b[1T\x1b[1L\x1b[1M\x1b[?6l\x1b[r",
	"\x1b[?69h\x1b[3;10s\x1b[1;3Hmargin\r\nabcdefghijkl\r\n\tX\x1b[?69l",
	"main-before\x1b7\x1b[?1049h\x1b[2;2Halt-text\x1b[31mred\x1b[?1049l\x1b8main-after\r\n",
	"\x1b]133;A\x07$ \x1b]133;B\x07echo hi\x1b]133;C\x07\r\nhi\r\n\x1b]133;D;0\x07",
	"\x1b[38;5;7;58;2;1;2;3m\U0010EEEE\u0305\u0305\U0010EEEE\u0305\u030d\x1b[0m after\r\n",
	"\x1bPq#0;2;0;0;0#1;2;100;100;100#1~~@@vv@@~~$-#1??}}GG}}??-\x1b\\\r\n",
	"\x1b[c\x1b[>c\x1b[5n\x1b[6n\x1b[?6n\x1b[18t\x1b[?u\x1bP$q m\x1b\\",
	"\x1b]8;id=1;https://example.com\x1b\\link\x1b]8;;\x1b\\\r\n",
	strings.Repeat("plain-build-line-0123456789\r\n", 40) + "\x1b[32mPASS\x1b[0m\tpkg/foo\r\n" + strings.Repeat("\r\n", 12) + "\x1b[4b",
	"\x1b]133;A\x07$ \x1b]133;B\x07build\x1b]133;C\x07\r\n" + strings.Repeat("\x1b[31m- old line\x1b[0m\r\n\x1b[32m+ new line\x1b[0m\r\n", 30) + "\x1b]133;D;0\x07",
}

func diffSeedCorpora() [][]byte {
	var out [][]byte
	for _, s := range diffRefSeeds {
		out = append(out, []byte(s))
	}
	matches, _ := filepath.Glob(filepath.Join("testdata", "corpus", "*.bin"))
	for _, m := range matches {
		if b, err := os.ReadFile(m); err == nil && len(b) > 0 { //nolint:gosec // fixed test corpus path
			out = append(out, b)
		}
	}
	if b, err := os.ReadFile(filepath.Join("testdata", "claude_title_ghost.raw")); err == nil && len(b) > 0 { //nolint:gosec // fixed test corpus path
		out = append(out, b)
	}
	return out
}

func diffEqualCell(a, b *uv.Cell) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil {
		a = &uv.EmptyCell
	}
	if b == nil {
		b = &uv.EmptyCell
	}
	return a.Content == b.Content && a.Width == b.Width && a.Style.Equal(&b.Style) && a.Link == b.Link
}

func diffAssertEqual(t *testing.T, fast, ref *vt.Emulator, stage string) {
	t.Helper()
	w, h := ref.Width(), ref.Height()
	if fast.Width() != w || fast.Height() != h {
		t.Fatalf("%s: size fast=%dx%d ref=%dx%d", stage, fast.Width(), fast.Height(), w, h)
	}
	if fp, rp := fast.CursorPosition(), ref.CursorPosition(); fp != rp {
		t.Fatalf("%s: cursor fast=%v ref=%v", stage, fp, rp)
	}
	if fh, rh := fast.IsCursorHidden(), ref.IsCursorHidden(); fh != rh {
		t.Fatalf("%s: cursor hidden fast=%v ref=%v", stage, fh, rh)
	}
	fPen, fLink := fast.CursorPen()
	rPen, rLink := ref.CursorPen()
	if !fPen.Equal(&rPen) || fLink != rLink {
		t.Fatalf("%s: cursor pen fast=(%+v,%+v) ref=(%+v,%+v)", stage, fPen, fLink, rPen, rLink)
	}
	fs, fSteady := fast.CursorStyle()
	rs, rSteady := ref.CursorStyle()
	if fs != rs || fSteady != rSteady {
		t.Fatalf("%s: cursor style fast=(%v,%v) ref=(%v,%v)", stage, fs, fSteady, rs, rSteady)
	}
	if fl, rl := fast.LastPrinted(), ref.LastPrinted(); fl != rl {
		t.Fatalf("%s: LastPrinted fast=%q ref=%q", stage, fl, rl)
	}
	if fast.IsAltScreen() != ref.IsAltScreen() {
		t.Fatalf("%s: altScreen fast=%v ref=%v", stage, fast.IsAltScreen(), ref.IsAltScreen())
	}
	if fast.ScrollRegion() != ref.ScrollRegion() {
		t.Fatalf("%s: scrollRegion fast=%v ref=%v", stage, fast.ScrollRegion(), ref.ScrollRegion())
	}
	if fast.HasMouseMode() != ref.HasMouseMode() ||
		fast.BracketedPasteEnabled() != ref.BracketedPasteEnabled() ||
		fast.ApplicationCursorKeys() != ref.ApplicationCursorKeys() ||
		fast.KittyKeyboardFlags() != ref.KittyKeyboardFlags() {
		t.Fatalf("%s: modes mismatch fast=(mouse=%v paste=%v appcur=%v kkp=%d) ref=(mouse=%v paste=%v appcur=%v kkp=%d)",
			stage,
			fast.HasMouseMode(), fast.BracketedPasteEnabled(), fast.ApplicationCursorKeys(), fast.KittyKeyboardFlags(),
			ref.HasMouseMode(), ref.BracketedPasteEnabled(), ref.ApplicationCursorKeys(), ref.KittyKeyboardFlags())
	}
	for y := range h {
		for x := range w {
			fc, rc := fast.CellAt(x, y), ref.CellAt(x, y)
			if !diffEqualCell(fc, rc) {
				t.Fatalf("%s: cell (%d,%d) fast=%+v ref=%+v", stage, x, y, fc, rc)
			}
		}
	}
	if fast.ScrollbackLen() != ref.ScrollbackLen() {
		t.Fatalf("%s: ScrollbackLen fast=%d ref=%d", stage, fast.ScrollbackLen(), ref.ScrollbackLen())
	}
	if fast.HistoryDropped() != ref.HistoryDropped() {
		t.Fatalf("%s: HistoryDropped fast=%d ref=%d", stage, fast.HistoryDropped(), ref.HistoryDropped())
	}
	fb, fok := fast.ScrollbackBase()
	rb, rok := ref.ScrollbackBase()
	if fb != rb || fok != rok {
		t.Fatalf("%s: ScrollbackBase fast=(%d,%v) ref=(%d,%v)", stage, fb, fok, rb, rok)
	}

	var fAppend, rAppend, fromLines strings.Builder
	fast.AppendScrollbackText(&fAppend)
	ref.AppendScrollbackText(&rAppend)
	if fAppend.String() != rAppend.String() {
		t.Fatalf("%s: AppendScrollbackText mismatch", stage)
	}
	for i := range ref.ScrollbackLen() {
		fl := fast.ScrollbackLine(i)
		rl := ref.ScrollbackLine(i)
		if len(fl) != len(rl) {
			t.Fatalf("%s: scrollback line %d len fast=%d ref=%d", stage, i, len(fl), len(rl))
		}
		for x := range rl {
			if !diffEqualCell(&fl[x], &rl[x]) {
				t.Fatalf("%s: scrollback (%d,%d) fast=%+v ref=%+v", stage, i, x, fl[x], rl[x])
			}
		}
		fw, _ := fast.ScrollbackSoftWrapped(i)
		rw, _ := ref.ScrollbackSoftWrapped(i)
		if fw != rw {
			t.Fatalf("%s: scrollback softwrap %d fast=%v ref=%v", stage, i, fw, rw)
		}
		fromLines.WriteString(fl.String())
		fromLines.WriteByte('\n')
	}
	if fAppend.String() != fromLines.String() {
		t.Fatalf("%s: AppendScrollbackText disagrees with ScrollbackLine.String()", stage)
	}

	var fText, rText []string
	collectText := func(dst *[]string) func(int, int, []vt.TextCell) bool {
		return func(idx, width int, cells []vt.TextCell) bool {
			var sb strings.Builder
			fmt.Fprintf(&sb, "%d:%d:", idx, width)
			for _, c := range cells {
				fmt.Fprintf(&sb, "[%d:%s]", c.Width, string(c.Content))
			}
			*dst = append(*dst, sb.String())
			return true
		}
	}
	fast.ScrollbackText(0, fast.ScrollbackLen(), collectText(&fText))
	ref.ScrollbackText(0, ref.ScrollbackLen(), collectText(&rText))
	if !slices.Equal(fText, rText) {
		t.Fatalf("%s: ScrollbackText mismatch", stage)
	}

	normMarks := func(ms []vt.SemanticMarker) []vt.SemanticMarker {
		for i := range ms {
			ms[i].At = 0
		}
		return ms
	}
	if fm, rm := normMarks(fast.SemanticMarkers().All()), normMarks(ref.SemanticMarkers().All()); !slices.Equal(fm, rm) {
		t.Fatalf("%s: SemanticMarkers fast=%+v ref=%+v", stage, fm, rm)
	}

	fSnap := snapshot.Capture(fast, w, h, -1, 0)
	rSnap := snapshot.Capture(ref, w, h, -1, 0)
	if !reflect.DeepEqual(fSnap, rSnap) {
		t.Fatalf("%s: snapshot.Capture mismatch\nfast=%+v\nref=%+v", stage, fSnap, rSnap)
	}
}

func runDifferentialStream(t *testing.T, data, plan []byte) {
	t.Helper()
	if len(data) > 1<<15 {
		data = data[:1<<15]
	}
	pByte := func(idx int, def byte) byte {
		if len(plan) == 0 {
			return def
		}
		return plan[idx%len(plan)]
	}
	initW := int(pByte(0, 39))%96 + 1
	initH := int(pByte(1, 11))%30 + 1
	caps := []int{5, 25, 100, 1000}
	maxSB := caps[int(pByte(2, 2))%len(caps)]

	fast := vt.NewEmulator(initW, initH)
	defer func() { _ = fast.Close() }()
	fast.SetScrollbackMaxLines(maxSB)

	ref := vt.NewReferenceEmulatorForTest(initW, initH)
	defer func() { _ = ref.Close() }()
	ref.SetScrollbackMaxLines(maxSB)

	var fastReplies, refReplies []byte
	drainReplies := func(stage string) {
		fastReplies = append(fastReplies, vt.TakeRepliesForTest(fast)...)
		refReplies = append(refReplies, vt.TakeRepliesForTest(ref)...)
		if !bytes.Equal(fastReplies, refReplies) {
			t.Fatalf("%s: replies fast=%q ref=%q", stage, fastReplies, refReplies)
		}
	}

	off := 0
	step := 0
	for off < len(data) {
		op := pByte(3+step, 7)
		step++
		if op&0xe0 == 0xe0 && step <= 16 {
			nw := int(pByte(3+step, 19))%96 + 1
			nh := int(pByte(4+step, 7))%30 + 1
			step += 2
			fast.Resize(nw, nh)
			ref.Resize(nw, nh)
			drainReplies(fmt.Sprintf("resize-%d(%dx%d)", step, nw, nh))
			continue
		}
		var sz int
		switch op & 0x07 {
		case 0:
			sz = 1
		case 1:
			sz = 2
		case 2:
			sz = 3
		case 3:
			sz = 7
		case 4:
			sz = 19
		case 5:
			sz = 128
		case 6:
			sz = 1024
		default:
			sz = len(data) - off
		}
		end := min(off+sz, len(data))
		chunk := data[off:end]
		if _, err := fast.Write(chunk); err != nil {
			t.Fatalf("fast.Write step %d: %v", step, err)
		}
		if _, err := ref.Write(chunk); err != nil {
			t.Fatalf("ref.Write step %d: %v", step, err)
		}
		drainReplies(fmt.Sprintf("chunk-%d[%d:%d]", step, off, end))
		off = end
	}

	if len(plan) > 0 && plan[len(plan)-1]&1 == 1 {
		nw := int(pByte(len(plan)-1, 13))%96 + 1
		nh := int(pByte(len(plan)/2, 9))%30 + 1
		fast.Resize(nw, nh)
		ref.Resize(nw, nh)
		drainReplies("final-resize")
	}

	diffAssertEqual(t, fast, ref, fmt.Sprintf("end(init=%dx%d,maxSB=%d,len=%d)", initW, initH, maxSB, len(data)))
}

// TestFastPathDifferentialSeeds replays every recorded vt corpus and
// adversarial seed through both the fast path and the slow reference path
// across random-cut chunkings, sizes, and resizes.
func TestFastPathDifferentialSeeds(t *testing.T) {
	plans := [][]byte{
		{79, 23, 3, 7},
		{11, 5, 0, 0, 1, 2, 0xe0, 4, 3, 3, 0xe0, 29, 9, 6, 1},
		{4, 3, 1, 2, 0, 0xe0, 1, 1, 1, 0xe0, 17, 6, 4, 1},
		{39, 9, 2, 6, 7, 0xe0, 19, 15, 7, 1},
		{1, 1, 0, 0, 0, 1, 0xe0, 80, 24, 5, 1},
	}
	for i, data := range diffSeedCorpora() {
		for j, plan := range plans {
			t.Run(fmt.Sprintf("seed-%d-plan-%d", i, j), func(t *testing.T) {
				runDifferentialStream(t, data, plan)
			})
		}
	}
}

// FuzzFastPathDifferential feeds fuzzed byte streams with fuzzed cut points,
// initial sizes, scrollback limits, and interleaved resizes to both the fast
// emulator and the slow reference path, asserting equality of cells, cursor,
// modes, scrollback text, snapshots, and replies.
func FuzzFastPathDifferential(f *testing.F) {
	plans := [][]byte{
		{79, 23, 3, 7},
		{11, 5, 0, 0, 1, 2, 0xe0, 4, 3, 3, 0xe0, 29, 9, 6, 1},
		{4, 3, 1, 2, 0, 0xe0, 1, 1, 1, 0xe0, 17, 6, 4, 1},
		{39, 9, 2, 6, 7, 0xe0, 19, 15, 7, 1},
	}
	for i, data := range diffSeedCorpora() {
		f.Add(data, plans[i%len(plans)])
	}
	f.Fuzz(func(t *testing.T, data, plan []byte) {
		runDifferentialStream(t, data, plan)
	})
}

func TestASCIIWrapAtMargins(t *testing.T) {
	fast, ref := vt.NewEmulator(12, 4), vt.NewReferenceEmulatorForTest(12, 4)
	defer func() { _ = fast.Close() }()
	defer func() { _ = ref.Close() }()
	for _, data := range []string{"\x1b[?69h\x1b[3;10s\x1b[4;3H12345678", "abc", "\u0301\x1b[3b", "defghijklmnopqrst", "\x1b[?69l"} {
		_, _ = fast.WriteString(data)
		_, _ = ref.WriteString(data)
		diffAssertEqual(t, fast, ref, data)
	}
}
