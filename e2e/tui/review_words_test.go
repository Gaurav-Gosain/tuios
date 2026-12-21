package tuie2e

import (
	"image/color"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/testutil"
	"github.com/Gaurav-Gosain/tuitest"
	"tuios.dev/shot"
)

// TestReviewMarksChangedWordsAndMovedBlocks opens the review on a worktree
// where one line had two words changed apart, and a function moved from the
// top of the file to the bottom. Only the changed words are lit, the word
// between them is not, and the moved function is drawn as moved on both
// ends, with where it went and where it came from.
//
// How it could pass wrongly, written down first:
//   - The whole span from the first changed word to the last could be lit,
//     which also lights the word between them. The word between is checked
//     against the unchanged start of the same line, and the changed words
//     against it.
//   - A moved block could show as a plain removal and addition with a note
//     beside it. The signs must be the move signs, and the move notes must
//     name the other end's line.
//
// Artifact: a frame of the review under artifactDir, as text, styled text
// and PNG.
func TestReviewMarksChangedWordsAndMovedBlocks(t *testing.T) {
	for _, run := range []struct {
		name, theme string
		depth       chromeDepth
	}{
		{"default-256", "", chromeDepths[1]},
		{"tokyonight", "tokyonight", chromeDepths[2]},
		{"latte", "catppuccin_latte", chromeDepths[2]},
	} {
		t.Run(run.name, func(t *testing.T) {
			reviewWordsAndMoves(t, run.name, run.theme, run.depth)
		})
	}
}

func reviewWordsAndMoves(t *testing.T, name, themeName string, depth chromeDepth) {
	base, repo := fanFixture(t)
	if themeName != "" {
		useShippedLooks(base)
		writeConfig(t, base, "[appearance]\ntheme = \""+themeName+"\"\n")
	}
	helper := "func helper(a, b int) int {\n\tsum := a + b\n\treturn sum * 2\n}\n"
	main := func(call string) string {
		return "func main() {\n\ttotal := " + call + "\n\tprintln(total)\n\tfor i := 0; i < 3; i++ {\n\t\tprintln(i)\n\t}\n\tprintln(\"done\")\n}\n"
	}
	write := func(dir, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(repo, "package main\n\n"+helper+"\n"+main("compute(alpha, beta, gamma)"))
	testutil.Git(t, repo, "add", ".")
	testutil.Git(t, repo, "commit", "-q", "-m", "main")
	session, path := reviewFanAt(t, base, repo, "words")
	write(path, "package main\n\n"+main("compute(ALPHA, beta, GAMMA)")+"\n"+helper)

	term := attachIn(t, base, session, startOpts{cols: 110, rows: 28, shippedLooks: themeName != "", env: depth.env})
	sendKeys(t, term, tuitest.Ctrl('b'), "v")
	waitScreen(t, term, "the review never showed the edit and the move", "ALPHA, beta, GAMMA", "moved to", "moved from")
	if err := term.WaitStable(uiTimeout); err != nil {
		t.Fatalf("the review never settled: %v", err)
	}
	saveCockpitFrames(t, term, "words-and-moves")
	s := term.Screen()
	host := hostPalette(t, themeName)
	saveReviewFrame(t, s, host, "words-and-moves-"+name+"-2x")

	text := "total := compute(ALPHA, beta, GAMMA)"
	row, col := findText(t, term, text)
	at := func(word string) tuitest.Cell {
		return s.Cell(col+len([]rune(text[:strings.Index(text, word)])), row)
	}
	plain, alpha, beta, gamma := at("total"), at("ALPHA"), at("beta"), at("GAMMA")
	if alpha.Bg == plain.Bg || gamma.Bg == plain.Bg {
		t.Errorf("ASSERTION: a changed word is not lit: ALPHA %+v, GAMMA %+v, the line %+v\n%s", alpha.Bg, gamma.Bg, plain.Bg, term.Snapshot())
	}
	if !alpha.Bold || !gamma.Bold || beta.Bold {
		t.Errorf("ASSERTION: only the changed words are bold: ALPHA %v, beta %v, GAMMA %v\n%s", alpha.Bold, beta.Bold, gamma.Bold, term.Snapshot())
	}
	if beta.Bg != plain.Bg {
		t.Errorf("ASSERTION: the unchanged word between two changed ones is lit: beta %+v, the line %+v\n%s", beta.Bg, plain.Bg, term.Snapshot())
	}

	for _, want := range []struct{ text, sign, note string }{
		{"func helper(a, b int) int {", "<", "(moved to 12)"},
		{"func helper(a, b int) int {", ">", "(moved from 3)"},
	} {
		found := false
		_, rows := s.Size()
		for y := range rows {
			line := s.Line(y)
			if i := strings.Index(line, want.text); i >= 0 && strings.Contains(line, want.note) && strings.Contains(line[:i], want.sign+" ") {
				found = true
			}
		}
		if !found {
			t.Errorf("ASSERTION: no row shows %q with the sign %q and %q\n%s", want.text, want.sign, want.note, term.Snapshot())
		}
	}

	crow, ccol := findText(t, term, "println(total)")
	ground := cellColour(s.Cell(ccol, crow).Bg, host, host.BG)
	mrow, mcol := findText(t, term, "sum := a + b")
	moved := cellColour(s.Cell(mcol, mrow).Bg, host, host.BG)
	added := cellColour(plain.Bg, host, host.BG)
	if colourGap(moved, ground) >= colourGap(added, ground) {
		t.Errorf("ASSERTION: a moved line is filled louder than an added one: moved %v, added %v, ground %v\n%s", moved, added, ground, term.SnapshotStyled())
	}
}

func colourGap(a, b color.Color) float64 {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	d := func(x, y uint32) float64 { v := float64(x>>8) - float64(y>>8); return v * v }
	return math.Sqrt(d(ar, br) + d(ag, bg) + d(ab, bb))
}

func saveReviewFrame(t *testing.T, s tuitest.Screen, p *shot.Palette, name string) {
	t.Helper()
	regular, bold := frameFontPaths()
	if regular == "" {
		return
	}
	rd, err1 := os.ReadFile(regular)
	bd, err2 := os.ReadFile(bold)
	if err1 != nil || err2 != nil {
		return
	}
	f := shot.BuildFrame(shot.FrameSpec{Frame: "window", Title: "tuios", Padding: 28, Radius: 10, Shadow: true, Controls: "macos", Scale: 2,
		Font: shot.Font{Data: rd}, BoldFont: shot.Font{Data: bd}}, shot.FrameInputs{Palette: p})
	inner := screenGrid(s, p)
	const padX, padY = 4, 2
	cols, rows := s.Size()
	ground := inner.Cells[0][0].BG
	g := shot.NewGrid(cols+2*padX, rows+2*padY, p.FG, ground)
	for y := range g.Cells {
		for x := range g.Cells[y] {
			g.Cells[y][x].BG = ground
		}
	}
	for y := range rows {
		copy(g.Cells[y+padY][padX:], inner.Cells[y])
	}
	data, err := shot.Render(shot.FormatPNG, g, f)
	if err != nil {
		t.Fatalf("render %s: %v", name, err)
	}
	if err := os.WriteFile(filepath.Join(artifactDir(t), name+".png"), data, 0o644); err != nil {
		t.Fatalf("save %s: %v", name, err)
	}
}
