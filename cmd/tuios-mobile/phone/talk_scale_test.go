package phone

import (
	"bytes"
	"fmt"
	"image"
	"image/jpeg"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

func TestConversationScalesJPEG(t *testing.T) {
	var data bytes.Buffer
	if err := jpeg.Encode(&data, image.NewGray(image.Rect(0, 0, 800, 500)), nil); err != nil {
		t.Fatal(err)
	}
	pic, err := pictureBitmap(data.Bytes(), 160)
	if err != nil {
		t.Fatal(err)
	}
	if w, h := pic.Size(); w != 160 || h != 100 {
		t.Fatalf("got %d by %d", w, h)
	}
}

func TestConversationWideTable(t *testing.T) {
	var text strings.Builder
	text.WriteString("|" + strings.Repeat(" Column |", 40) + "\n|" + strings.Repeat("---|", 40) + "\n")
	for i := 1; i <= 10; i++ {
		text.WriteString("|")
		for j := 1; j <= 40; j++ {
			fmt.Fprintf(&text, " %d,%d |", i, j)
		}
		text.WriteString("\n")
	}
	r := openTalk(t, 2, 393, 852, func(b *talkBack) { b.entries[0].Text = text.String() })
	if !r.HasText("4,1") || r.HasText("4,40") {
		t.Fatal("expected only the first columns")
	}
	r.Scroll(ui.Point{X: 210, Y: 360}, 8000, 0)
	r.settle()
	if !r.HasText("4,40") {
		t.Error("the last column is missing")
	}
}

func TestConversationLargeDiff(t *testing.T) {
	h := transcriptview.Hunk{OldStart: 1, NewStart: 1}
	for i := range 5000 {
		h.Lines = append(h.Lines, transcriptview.DiffLine{Op: "+", Text: fmt.Sprintf("const Column%d = %d", i, i)})
	}
	r := openTalk(t, 2, 393, 852, func(b *talkBack) {
		b.entries[0] = appui.Entry{ID: "edit", ToolID: "call", Role: "assistant", Kind: "tool_call", Tool: "Edit", Target: "columns.go", Status: "ok", Diff: &transcriptview.Diff{File: "columns.go", Added: len(h.Lines), Hunks: []transcriptview.Hunk{h}}}
	})
	talk := r.a.talkOf(readerAt)
	r.a.openStep(talk, "step-edit")
	r.settle()
	if !r.HasText("const Column0 = 0") || r.HasText("const Column4999 = 4999") {
		t.Fatal("expected only the first lines")
	}
	r.Scroll(ui.Point{X: 210, Y: 360}, 0, 200000)
	r.settle()
	if !r.HasText("const Column4999 = 4999") {
		t.Error("cannot reach the last line")
	}
}
