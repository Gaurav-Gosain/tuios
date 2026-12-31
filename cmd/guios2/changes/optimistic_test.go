package changes

import (
	"context"
	"errors"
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
