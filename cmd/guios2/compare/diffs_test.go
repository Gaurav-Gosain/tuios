package compare

import (
	"encoding/json"
	"testing"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/theme"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/worktree"
)

type diffFakeVerbs struct {
	res   result
	diffs map[string]*review.Diff
}

func (f *diffFakeVerbs) LongVerb(name string, params map[string]any, _ time.Duration) (json.RawMessage, error) {
	switch name {
	case "compare-fan":
		return json.Marshal(f.res)
	case "review-diff":
		sess, _ := params["session"].(string)
		if d := f.diffs[sess]; d != nil {
			return json.Marshal(d)
		}
	}
	return nil, nil
}

func TestCompareShowsSyncedDiffsTestStateLastWordsAndOneKeyPick(t *testing.T) {
	fv := &diffFakeVerbs{
		res: result{
			Group: "cache-ttl", FanID: "f1", RepoRoot: "/repo", Base: "main",
			Prompt: "Expire tiles at the exact TTL boundary.",
			Rows: []attempt{
				{
					Session: "cache-a", Branch: "cache-ttl", Agent: "Claude", State: "done",
					Files: new(1), Added: new(1), Removed: new(1),
					Verify:   &verifyState{Command: "go test ./...", State: "passed"},
					FileList: []worktree.FileStat{{Path: "internal/tiles/cache.go", Added: 1, Removed: 1}},
				},
				{
					Session: "cache-b", Branch: "cache-ttl-2", Agent: "Codex", State: "done",
					Files: new(1), Added: new(2), Removed: new(1),
					Verify:   &verifyState{Command: "go test ./...", State: "failed"},
					FileList: []worktree.FileStat{{Path: "internal/tiles/cache.go", Added: 2, Removed: 1}},
				},
			},
		},
		diffs: map[string]*review.Diff{
			"cache-a": {Files: []review.File{{
				Path: "internal/tiles/cache.go", Added: 1, Removed: 1,
				Hunks: []review.Hunk{{
					Header: "@@ -10,3 +10,3 @@",
					Lines: []review.Line{
						{Op: review.OpDelete, Old: 11, Text: "return now.Sub(at) > ttl"},
						{Op: review.OpAdd, New: 11, Text: "return now.Sub(at) >= ttl"},
					},
				}},
			}}},
			"cache-b": {Files: []review.File{{
				Path: "internal/tiles/cache.go", Added: 2, Removed: 1,
				Hunks: []review.Hunk{{
					Header: "@@ -10,3 +10,4 @@",
					Lines: []review.Line{
						{Op: review.OpDelete, Old: 11, Text: "return now.Sub(at) > ttl"},
						{Op: review.OpAdd, New: 11, Text: "return now.Sub(at) >= ttl - grace"},
					},
				}},
			}}},
		},
	}

	v := New(Options{
		Verbs:   fv,
		Session: "cache-a",
		LastWords: func(sess string) string {
			if sess == "cache-a" {
				return "Switched > to >= and added boundary test."
			}
			return "Added a 5s grace window before expiry."
		},
	})
	tt := ui.NewTesterWith(func() {
		theme.Apply()
		ui.Current().Root().Style(s.Background(theme.Base))
		v.View()
	}, 1280, 800, ui.TesterOptions{Dark: true})
	t.Cleanup(tt.Close)

	tk := time.NewTicker(10 * time.Millisecond)
	defer tk.Stop()
	dl := time.NewTimer(3 * time.Second)
	defer dl.Stop()
	for {
		tt.Frame()
		if tt.HasText("return now.Sub(at) >= ttl") && tt.HasText("return now.Sub(at) >= ttl - grace") {
			break
		}
		select {
		case <-dl.C:
			t.Fatalf("timed out waiting for synced side-by-side diffs: %q", tt.Texts())
		case <-tk.C:
		}
	}

	for _, want := range []string{
		"Tests passed",
		"Tests failed",
		"Switched > to >= and added boundary test.",
		"Added a 5s grace window before expiry.",
		"Keep A",
	} {
		if !tt.HasText(want) {
			t.Fatalf("missing %q in compare view: %q", want, tt.Texts())
		}
	}

	tt.Key(0, ui.KeyB)
	tt.Frame()
	if !tt.HasText("Keep B") {
		t.Fatalf("pressing B did not pick Attempt B: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyA)
	tt.Frame()
	if !tt.HasText("Keep A") {
		t.Fatalf("pressing A did not pick Attempt A: %q", tt.Texts())
	}
}
