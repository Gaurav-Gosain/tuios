package app

import (
	"fmt"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/charmbracelet/colorprofile"
)

func bigReview(b *testing.B) *OS {
	b.Helper()
	m := shotOS(b)
	m.Width, m.Height = 120, 40
	m.IsDaemonSession = true
	var files []review.File
	for i := range 400 {
		n := 12
		if i == 0 {
			n = 5000
		}
		lines := make([]review.Line, n)
		for j := range n {
			text := fmt.Sprintf("\tif err := step%d(ctx, \"value %d\", %d); err != nil { // check %d", j, j, j, j)
			switch j % 3 {
			case 0:
				lines[j] = review.Line{Op: "add", New: j + 1, Text: text}
			case 1:
				lines[j] = review.Line{Op: "delete", Old: j + 1, Text: text + " old"}
			default:
				lines[j] = review.Line{Op: "context", Old: j + 1, New: j + 1, Text: text}
			}
		}
		files = append(files, review.File{Path: fmt.Sprintf("pkg/f%03d.go", i), Status: "M", Added: n / 3, Removed: n / 3, Hunks: []review.Hunk{{
			Header: fmt.Sprintf("@@ -1,%d +1,%d @@", n, n), OldStart: 1, OldLines: n, NewStart: 1, NewLines: n, Lines: lines,
		}}})
	}
	m.review = reviewState{open: true, diff: &reviewDiffResult{Session: "s", Files: files, Totals: review.Totals{Files: 400}}}
	m.review.rebuildFiles()
	return m
}

// BenchmarkReviewFrame measures one frame of the review on the largest diff
// it is handed: the first frame, which tokenises what shows, a frame with
// everything on screen already tokenised, a page down, and the jump to the
// end of the 5000 line file, in one column and side by side.
func BenchmarkReviewFrame(b *testing.B) {
	for _, split := range []bool{false, true} {
		layout := "unified"
		if split {
			layout = "split"
		}
		b.Run(layout+"/first", func(b *testing.B) {
			m := bigReview(b)
			m.review.split = split
			b.ResetTimer()
			for range b.N {
				m.review.hunks, m.review.look = nil, nil
				m.renderReview()
			}
		})
		b.Run(layout+"/cached", func(b *testing.B) {
			m := bigReview(b)
			m.review.split = split
			m.renderReview()
			b.ResetTimer()
			for range b.N {
				m.renderReview()
			}
		})
		b.Run(layout+"/page", func(b *testing.B) {
			m := bigReview(b)
			m.review.split = split
			m.renderReview()
			b.ResetTimer()
			for range b.N {
				m.ReviewPage(1)
				m.renderReview()
			}
		})
		b.Run(layout+"/end", func(b *testing.B) {
			m := bigReview(b)
			m.review.split = split
			m.renderReview()
			b.ResetTimer()
			for range b.N {
				m.review.hunks = nil
				m.ReviewEdge(true)
				m.renderReview()
				m.ReviewEdge(false)
			}
		})
	}
}

// BenchmarkReviewFramePaged measures a frame of a paged file of 40000 lines,
// with the first page loaded: the frame at the top, and the jump to the end,
// where no page is loaded yet.
func BenchmarkReviewFramePaged(b *testing.B) {
	paged := func(b *testing.B) *OS {
		m := shotOS(b)
		m.Width, m.Height = 120, 40
		m.IsDaemonSession = true
		const n = 40000
		f := review.File{Path: "big.txt", Status: "M", Added: n / 2, Removed: n / 2, Paged: true, Hunks: []review.Hunk{{
			Header: "@@ -1,20000 +1,20000 @@", OldStart: 1, OldLines: n / 2, NewStart: 1, NewLines: n / 2, Rows: n,
		}}}
		m.review = reviewState{open: true, diff: &reviewDiffResult{Session: "s", Files: []review.File{f}, Totals: review.Totals{Files: 1}}}
		m.review.rebuildFiles()
		m.review.reviewPagedLines(&m.review.diff.Files[0])
		lines := m.review.diff.Files[0].Hunks[0].Lines
		for j := range reviewPageSize {
			lines[j] = review.Line{Op: "delete", Old: j + 1, Text: fmt.Sprintf("row %05d", j+1)}
		}
		return m
	}
	b.Run("top", func(b *testing.B) {
		m := paged(b)
		m.renderReview()
		b.ResetTimer()
		for range b.N {
			m.renderReview()
		}
	})
	b.Run("end", func(b *testing.B) {
		m := paged(b)
		m.renderReview()
		b.ResetTimer()
		for range b.N {
			m.ReviewEdge(true)
			m.renderReview()
			m.ReviewEdge(false)
		}
	})
}

// BenchmarkReviewFrameDepth is BenchmarkReviewFrame's first and cached frames
// at each colour depth: the diff theme is built per depth, and a frame at 256
// and 16 colours has to cost what a truecolor one does.
func BenchmarkReviewFrameDepth(b *testing.B) {
	prev := theme.ColorProfile()
	defer theme.SetColorProfile(prev)
	for _, depth := range []struct {
		name    string
		profile colorprofile.Profile
	}{{"truecolor", colorprofile.TrueColor}, {"256", colorprofile.ANSI256}, {"16", colorprofile.ANSI}} {
		theme.SetColorProfile(depth.profile)
		for _, split := range []bool{false, true} {
			layout := "unified"
			if split {
				layout = "split"
			}
			b.Run(depth.name+"/"+layout+"/first", func(b *testing.B) {
				m := bigReview(b)
				m.review.split = split
				b.ResetTimer()
				for range b.N {
					m.review.hunks, m.review.look = nil, nil
					m.renderReview()
				}
			})
			b.Run(depth.name+"/"+layout+"/cached", func(b *testing.B) {
				m := bigReview(b)
				m.review.split = split
				m.renderReview()
				b.ResetTimer()
				for range b.N {
					m.renderReview()
				}
			})
		}
	}
}
