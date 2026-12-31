package scrollback

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
)

func TestParseAndFilterLines(t *testing.T) {
	raw := json.RawMessage(`{"type":"pane_content","content":"alpha line\nBeta error here\ngamma ok\n"}`)
	lines := ParseLines(raw)
	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d", len(lines))
	}
	if lines[0].Num != 1 || lines[0].Text != "alpha line" {
		t.Fatalf("unexpected line 1: %+v", lines[0])
	}
	b := New(Options{
		Capture: func(session, pane string, commands, lines int, done func(json.RawMessage, error)) {
			done(raw, nil)
		},
	})
	b.Show("sess-1", "pane-1", "shell")
	if !b.Open.Peek() {
		t.Fatalf("expected browser to be open")
	}
	if len(b.Filtered()) != 3 {
		t.Fatalf("expected 3 unfiltered lines, got %d", len(b.Filtered()))
	}
	b.Query.Set("ERROR")
	vis := b.Filtered()
	if len(vis) != 1 || vis[0].Num != 2 {
		t.Fatalf("expected line 2 to match case-insensitive search, got %+v", vis)
	}
	if !strings.Contains(b.FilteredText(), "Beta error here") {
		t.Fatalf("unexpected filtered text: %q", b.FilteredText())
	}
	b.Close()
	if b.Open.Peek() {
		t.Fatalf("expected browser to close")
	}
}

func TestScrollback5000Rows40HitsInPlace(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 5000; i++ {
		if i%125 == 0 {
			fmt.Fprintf(&sb, "14:%02d:%02d WARN tile-worker ERR_TIMEOUT upstream=juniper-lab tile=12/%d/8\n", (i/60)%60, i%60, i)
		} else {
			fmt.Fprintf(&sb, "14:%02d:%02d INFO tile-worker GET /tiles/12/%d/8.png 200 4ms cache=hit\n", (i/60)%60, i%60, i)
		}
	}
	payload, err := json.Marshal(map[string]any{
		"type":    "pane_content",
		"content": sb.String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	b := New(Options{
		Capture: func(session, pane string, commands, lines int, done func(json.RawMessage, error)) {
			done(payload, nil)
		},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		b.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	b.Show("rillmap", "tile-worker", "tile-worker")
	b.Query.Set("ERR_TIMEOUT")
	tt.Frame()

	if len(b.Lines.Peek()) != 5000 {
		t.Fatalf("expected 5000 lines, got %d", len(b.Lines.Peek()))
	}
	if hits := b.HitCount(); hits != 40 {
		t.Fatalf("expected 40 hits across 5000 lines, got %d", hits)
	}
	if b.MatchesOnly.Peek() {
		t.Fatal("expected MatchesOnly false by default so all 5000 rows remain visible")
	}
	if b.ActiveHit.Peek() != 39 {
		t.Fatalf("expected search to start at newest hit (index 39), got %d", b.ActiveHit.Peek())
	}
	if !tt.HasText("40 / 40 hits · 5000 lines") {
		t.Fatalf("expected newest hit counter in header, texts: %q", tt.Texts())
	}
	spans := HighlightSpans("14:02:05 WARN tile-worker ERR_TIMEOUT upstream=juniper-lab", "ERR_TIMEOUT", true)
	if len(spans) != 3 || spans[1].Text != "ERR_TIMEOUT" {
		t.Fatalf("expected 3 spans with in-place hit span, got %+v", spans)
	}
	b.StepHit(-1)
	tt.Frame()
	if b.ActiveHit.Peek() != 38 || !tt.HasText("39 / 40 hits · 5000 lines") {
		t.Fatalf("expected ActiveHit 38 after StepHit(-1), got %d", b.ActiveHit.Peek())
	}
}
