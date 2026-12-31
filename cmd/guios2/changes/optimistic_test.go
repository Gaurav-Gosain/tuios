package changes

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

func TestStageBeforeIndex(t *testing.T) {
	post := make(chan func(), 2)
	calls := make(chan bool, 2)
	rs := NewReviewScreen(ReviewOptions{
		Post: func(fn func()) { post <- fn },
		OnStageFile: func(_, _, _, _ string, undo bool) error {
			calls <- undo
			if undo {
				return errors.New("locked")
			}
			return nil
		},
		OnStageHunk: func(_, _, _, _, _ string, _ int, _ bool) error { return errors.New("changed") },
	})
	rs.SetDiff(sampleReviewDiff())
	file := rs.Diff.Peek().Files[0].Path
	rs.toggleStageFile(file)
	if rs.fileMark(file) != review.InIndex || rs.hunkMark(file, "h") != review.InIndex {
		t.Fatal("late file mark")
	}
	rs.toggleStageFile(file)
	if rs.fileMark(file) != review.InWork {
		t.Fatal("second click")
	}
	(<-post)()
	if <-calls || rs.fileMark(file) != review.InWork {
		t.Fatal("stale mark")
	}
	(<-post)()
	if !<-calls || rs.fileMark(file) != review.InIndex || rs.StatusText.Peek() != "locked" {
		t.Fatal("failed undo")
	}
	rs.toggleStageHunk(file, "h", false)
	if rs.hunkMark(file, "h") != review.InIndex {
		t.Fatal("late hunk mark")
	}
	(<-post)()
	if rs.hunkMark(file, "h") != review.InWork {
		t.Fatal("failed hunk")
	}
	rs.toggleStageFile(file)
	rs.LoadTarget(LoadRequest{})
	rs.StatusText.Set("")
	(<-post)()
	if rs.StatusText.Peek() != "" {
		t.Fatal("old target")
	}
}

func TestIndexArrivesOutOfOrder(t *testing.T) {
	post := make(chan func(), 4)
	reply := make(chan *review.Index)
	rs := NewReviewScreen(ReviewOptions{
		Post:        func(f func()) { post <- f },
		OnStageFile: func(_, _, _, _ string, _ bool) error { return nil },
		OnReadIndex: func(context.Context, string, string, string) (*review.Index, error) { return <-reply, nil },
	})
	rs.Session.Set("one")
	rs.Index.Set(&review.Index{})
	rs.toggleStageFile("f")
	(<-post)()
	if rs.fileMark("f") != review.InIndex {
		t.Fatal("lost preview while reading the index")
	}
	reply <- &review.Index{}
	stale := <-post
	rs.toggleStageFile("f")
	(<-post)()
	fresh := &review.Index{}
	reply <- fresh
	(<-post)()
	stale()
	if rs.Index.Peek() != fresh {
		t.Fatal("old index overwrote the new one")
	}
}

// TestCommitWaitsForTheStageQueue presses Commit while a file is on its way to
// the index. The commit runs after it, and not at all when the file failed.
func TestCommitWaitsForTheStageQueue(t *testing.T) {
	for _, fail := range []error{nil, errors.New("locked")} {
		post := make(chan func(), 2)
		var order []string
		rs := NewReviewScreen(ReviewOptions{
			Post:        func(fn func()) { post <- fn },
			OnStageFile: func(_, _, _, file string, _ bool) error { return fail },
			OnShipCommit: func(_, _, _, _ string) (ShipResult, error) {
				order = append(order, "commit")
				return ShipResult{Text: "Committed."}, nil
			},
		})
		rs.SetDiff(sampleReviewDiff())
		rs.ShipCommitMsg.Set("message")
		rs.toggleStageFile(rs.Diff.Peek().Files[0].Path)
		rs.runCommit()
		if len(order) != 0 || !rs.ShipBusy.Peek() {
			t.Fatalf("the commit did not wait: %v", order)
		}
		(<-post)()
		if fail == nil && (len(order) != 1 || rs.ShipErr.Peek() != "") {
			t.Fatalf("after the stage: calls %v, error %q", order, rs.ShipErr.Peek())
		}
		if fail != nil && (len(order) != 0 || !strings.Contains(rs.ShipErr.Peek(), "locked") || rs.ShipBusy.Peek()) {
			t.Fatalf("after the failed stage: calls %v, error %q", order, rs.ShipErr.Peek())
		}
	}
}
