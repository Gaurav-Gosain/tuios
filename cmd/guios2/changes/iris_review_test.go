package changes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func sampleReviewDiff() *review.Diff {
	return &review.Diff{
		Files: []review.File{
			{
				Path:    "internal/tiles/cache.go",
				Status:  review.StatusModified,
				Added:   9,
				Removed: 2,
				Hunks: []review.Hunk{
					{
						Header:   "@@ -31,12 +31,19 @@",
						OldStart: 31, OldLines: 12, NewStart: 31, NewLines: 19,
						Lines: []review.Line{
							{Op: review.OpContext, Old: 31, New: 31, Text: "    return c.size"},
							{Op: review.OpContext, Old: 32, New: 32, Text: "}"},
							{Op: review.OpAdd, New: 34, Text: "func (item entry) expired(now time.Time) bool {"},
							{Op: review.OpAdd, New: 35, Text: "    if item.ttl == 0 {"},
							{Op: review.OpAdd, New: 36, Text: "        return false"},
							{Op: review.OpAdd, New: 37, Text: "    }"},
							{Op: review.OpAdd, New: 38, Text: "    return now.Sub(item.savedAt) > item.ttl"},
							{Op: review.OpAdd, New: 39, Text: "}"},
							{Op: review.OpDelete, Old: 34, Text: "func (c *Cache) Get(key Key) (Tile, bool) {"},
							{Op: review.OpAdd, New: 41, Text: "func (c *Cache) Get(key Key, now time.Time) (Tile, bool) {"},
						},
					},
				},
			},
			{
				Path:    "cmd/rill/serve.go",
				Status:  review.StatusModified,
				Added:   4,
				Removed: 2,
				Hunks: []review.Hunk{
					{
						Header:   "@@ -17,6 +17,8 @@",
						OldStart: 17, OldLines: 6, NewStart: 17, NewLines: 8,
						Lines: []review.Line{
							{Op: review.OpAdd, New: 19, Text: "    tile, ok := s.cache.Get(key, time.Now())"},
						},
					},
				},
			},
		},
	}
}

func TestIrisReviewMultipleNotesGoAsOneMessage(t *testing.T) {
	type sentRec struct {
		msg   string
		count int
	}
	sentCh := make(chan sentRec, 4)
	rs := NewReviewScreen(ReviewOptions{
		OnSendNotes: func(_ string, msg string, notes []review.Note) error {
			sentCh <- sentRec{msg: msg, count: len(notes)}
			return nil
		},
	})
	if rs.Branch.Peek() != "" || rs.AgentName.Peek() != "" || rs.AgentStatus.Peek() != "" {
		t.Fatalf("review screen started with fabricated defaults: branch=%q agent=%q status=%q", rs.Branch.Peek(), rs.AgentName.Peek(), rs.AgentStatus.Peek())
	}
	rs.AgentName.Set("Tile cache")
	rs.SetDiff(sampleReviewDiff())
	rs.AddNote("internal/tiles/cache.go", review.SideNew, 38, "return now.Sub(item.savedAt) > item.ttl", "Use >= here. A tile should expire at the exact limit.")
	rs.AddNote("cmd/rill/serve.go", review.SideNew, 19, "tile, ok := s.cache.Get(key, time.Now())", "Pass the clock from the server struct.")

	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		rs.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()

	if !tt.HasText("2 changed files") || !tt.HasText("2 line notes") || !tt.HasText("Send 2 notes") {
		t.Fatalf("missing expected review content: %q", tt.Texts())
	}
	if err := tt.Click("Send note"); err != nil {
		t.Fatalf("click Send note: %v", err)
	}
	var rec sentRec
	select {
	case rec = <-sentCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for combined message")
	}
	for range 20 {
		tt.Frame()
		if tt.HasText("Sent 2 notes to Tile cache.") {
			break
		}
	}
	if rec.count != 2 {
		t.Fatalf("expected 2 notes in message, got %d", rec.count)
	}
	msg := rec.msg
	if !strings.Contains(msg, "internal/tiles/cache.go") || !strings.Contains(msg, "cmd/rill/serve.go") ||
		!strings.Contains(msg, "Use >= here") || !strings.Contains(msg, "Pass the clock") {
		t.Fatalf("combined message missing note details:\n%s", msg)
	}
	if !tt.HasText("Sent 2 notes to Tile cache.") {
		t.Fatalf("missing sent confirmation: %q", tt.Texts())
	}
}

func TestIrisReviewSendErrorKeepsNotesAndContextCycles(t *testing.T) {
	var seenContexts []int
	rs := NewReviewScreen(ReviewOptions{
		LoadDiff: func(_ context.Context, req LoadRequest) (*review.Diff, error) {
			seenContexts = append(seenContexts, req.Context)
			return sampleReviewDiff(), nil
		},
		OnSendNotes: func(_ string, _ string, _ []review.Note) error {
			return errors.New("no agent is running in this session")
		},
	})
	if rs.ContextLines.Peek() != DefaultContextLines {
		t.Fatalf("default context=%d, want %d", rs.ContextLines.Peek(), DefaultContextLines)
	}
	rs.SetDiff(sampleReviewDiff())
	rs.Dir.Set("/tmp/repo")
	rs.AddNote("internal/tiles/cache.go", review.SideNew, 38, "return now.Sub(item.savedAt) > item.ttl", "Keep this note on failure.")

	rs.SendNotes()
	if len(rs.Notes.Peek()) != 1 {
		t.Fatalf("notes cleared on send error: got %d, want 1", len(rs.Notes.Peek()))
	}
	if !rs.StatusErr.Peek() || !strings.Contains(rs.StatusText.Peek(), "no agent") {
		t.Fatalf("missing send error status: err=%v text=%q", rs.StatusErr.Peek(), rs.StatusText.Peek())
	}
	rs.CycleContext()
	if rs.ContextLines.Peek() != 10 {
		t.Fatalf("after first cycle context=%d, want 10", rs.ContextLines.Peek())
	}
}

func TestIrisReviewEmptyLoadingErrorLongDiffAndKeyboard(t *testing.T) {
	rs := NewReviewScreen(ReviewOptions{
		LoadDiff: func(_ context.Context, _ LoadRequest) (*review.Diff, error) {
			return nil, errors.New("not a git repository")
		},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base), s.TextColor(theme.Text))
		rs.View()
	}, 1180, 820, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)
	tt.Frame()
	if !tt.HasText("No changes") {
		t.Fatalf("expected empty state, got %q", tt.Texts())
	}

	rs.Loading.Set(true)
	tt.Frame()
	if !tt.HasText("Loading changes…") {
		t.Fatalf("expected loading state, got %q", tt.Texts())
	}
	rs.Loading.Set(false)
	rs.ErrText.Set("not a git repository")
	tt.Frame()
	if !tt.HasText("Could not load changes") {
		t.Fatalf("expected error state, got %q", tt.Texts())
	}
	rs.ErrText.Set("")

	bigLines := make([]review.Line, 5000)
	for i := range bigLines {
		bigLines[i] = review.Line{Op: review.OpAdd, New: i + 1, Text: fmt.Sprintf("func tile%d() int { return %d }", i+1, i+1)}
	}
	rs.SetDiff(&review.Diff{
		Files: []review.File{{
			Path: "big.go", Status: review.StatusAdded, Added: 5000,
			Hunks: []review.Hunk{{Header: "@@ -0,0 +1,5000 @@", NewStart: 1, NewLines: 5000, Lines: bigLines}},
		}},
	})
	tt.Frame()
	if !tt.HasText("func tile1() int { return 1 }") {
		t.Fatalf("long diff did not render top lines: %q", tt.Texts())
	}

	tt.Key(0, ui.KeyJ)
	tt.Key(0, ui.KeyN)
	tt.Frame()
	if !tt.HasText("Add note") {
		t.Fatalf("keyboard 'n' did not open inline note composer: %q", tt.Texts())
	}
	rs.draftText.Set("Check allocation here.")
	rs.CommitDraft()
	tt.Frame()
	if !tt.HasText("Check allocation here.") {
		t.Fatalf("saved keyboard note missing: %q", tt.Texts())
	}
}

func TestReviewHeaderKeepsFilename(t *testing.T) {
	rs := NewReviewScreen(ReviewOptions{})
	file := sampleReviewDiff().Files[0]
	tt := ui.NewTester(func() { theme.Apply(); rs.detailHeader(file) }, 1100, 720)
	defer tt.Close()
	tt.Frame()
	if !tt.HasText("cache.go") || tt.HasText(file.Path) {
		t.Fatalf("narrow header: %q", tt.Texts())
	}
	tt.Resize(1512, 982)
	tt.Frame()
	if !tt.HasText(file.Path) {
		t.Fatalf("wide header: %q", tt.Texts())
	}
}
