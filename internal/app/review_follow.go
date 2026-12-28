package app

import (
	"strconv"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/review"
)

type reviewFollow struct {
	on          bool
	seen, fresh map[string]bool
	x0, x1      int
}

const reviewFollowOff = "Follow off: you moved. f follows again."

func reviewHunkKey(path string, h review.Hunk) string {
	var b strings.Builder
	b.WriteString(path)
	if h.Rows > 0 {
		b.WriteString("\x00@")
		b.WriteString(h.Header)
		return b.String()
	}
	for _, l := range h.Lines {
		if l.Op != "context" {
			b.WriteByte(0)
			b.WriteString(l.Op)
			b.WriteString(l.Text)
		}
	}
	return b.String()
}

func (m *OS) reviewFollowOpen() {
	r := &m.review
	r.follow = reviewFollow{seen: map[string]bool{}, fresh: map[string]bool{}}
	if r.diff == nil {
		return
	}
	for _, f := range r.diff.Files {
		for _, h := range f.Hunks {
			r.follow.seen[reviewHunkKey(f.Path, h)] = true
		}
	}
	for _, a := range r.diff.Authors {
		if a.Working {
			r.follow.on = true
		}
	}
}

func (m *OS) reviewFollowRead() {
	r := &m.review
	if r.diff == nil || r.follow.seen == nil {
		return
	}
	type found struct {
		file, hunk int
		working    bool
	}
	var fresh []found
	marked := r.follow.fresh
	r.follow.fresh = make(map[string]bool, len(marked))
	for fi, e := range r.files {
		if e.file == nil {
			continue
		}
		for hi, h := range e.file.Hunks {
			k := reviewHunkKey(e.path, h)
			if r.follow.seen[k] {
				if marked[k] && r.reviewHunkShown(h) {
					r.follow.fresh[k] = true
				}
				continue
			}
			r.follow.seen[k] = true
			if !r.reviewHunkShown(h) {
				continue
			}
			r.follow.fresh[k] = true
			main, _ := reviewMainOrigin(h.Lines)
			a, ok := r.reviewAuthorOf(main)
			fresh = append(fresh, found{fi, hi, ok && a.Working})
		}
	}
	if !r.follow.on || len(fresh) == 0 || r.editor != nil {
		return
	}
	to := fresh[len(fresh)-1]
	for _, f := range fresh {
		if f.working {
			to = f
		}
	}
	m.reviewGoToHunk(to.file, to.hunk)
}

func (m *OS) reviewGoToHunk(f, h int) {
	r := &m.review
	if f != r.file {
		r.file, r.cursor, r.scroll = f, 0, 0
	}
	r.listFocus = false
	for i, row := range m.reviewRows(m.reviewRowsWidth()) {
		if row.kind == reviewRowHunk && row.hunk == h {
			r.cursor = i
			return
		}
	}
}

// ReviewToggleFollow turns follow on or off.
func (m *OS) ReviewToggleFollow() {
	r := &m.review
	r.follow.on = !r.follow.on
	if r.follow.on {
		m.ReviewNextNew()
	}
}

func (m *OS) reviewPersonMoved() {
	r := &m.review
	if r.follow.on {
		r.follow.on = false
		m.reviewNotify(reviewFollowOff, "info", m.Settings.NotificationDuration)
	}
}

func (m *OS) reviewMoved() {
	m.reviewPersonMoved()
	m.reviewSeenUnderCursor()
}

func (m *OS) reviewSeenUnderCursor() {
	r := &m.review
	row, ok := m.reviewRowUnderCursor()
	e := r.currentFile()
	if !ok || e == nil || e.file == nil || row.hunk < 0 || row.hunk >= len(e.file.Hunks) || len(r.follow.fresh) == 0 {
		return
	}
	delete(r.follow.fresh, reviewHunkKey(e.path, e.file.Hunks[row.hunk]))
}

// ReviewNextNew goes to the next new hunk after the cursor, in file order,
// and reports whether there was one.
func (m *OS) ReviewNextNew() bool {
	r := &m.review
	if len(r.follow.fresh) == 0 || len(r.files) == 0 {
		return false
	}
	row, _ := m.reviewRowUnderCursor()
	start := r.file
	for step := range len(r.files) + 1 {
		fi := (start + step) % len(r.files)
		e := r.files[fi]
		if e.file == nil {
			continue
		}
		for hi, h := range e.file.Hunks {
			if step == 0 && hi <= row.hunk {
				continue
			}
			if r.follow.fresh[reviewHunkKey(e.path, h)] && r.reviewHunkShown(h) {
				m.reviewGoToHunk(fi, hi)
				m.reviewSeenUnderCursor()
				return true
			}
		}
	}
	return false
}

func (r *reviewState) reviewFreshCount() int {
	if len(r.follow.fresh) == 0 {
		return 0
	}
	live := make(map[string]bool, len(r.follow.fresh))
	for _, e := range r.files {
		if e.file == nil {
			continue
		}
		for _, h := range e.file.Hunks {
			if k := reviewHunkKey(e.path, h); r.follow.fresh[k] && r.reviewHunkShown(h) {
				live[k] = true
			}
		}
	}
	return len(live)
}

func reviewFreshWords(n int) string {
	if n == 1 {
		return "1 new hunk ]"
	}
	return strconv.Itoa(n) + " new hunks ]"
}

func (r *reviewState) reviewHunkFresh(path string, h review.Hunk) bool {
	return len(r.follow.fresh) > 0 && r.follow.fresh[reviewHunkKey(path, h)]
}

func (r *reviewState) reviewFollowing() string {
	if !r.follow.on {
		return ""
	}
	if r.diff != nil {
		for _, a := range r.diff.Authors {
			if a.Working && a.Agent != "" {
				return reviewText(a.Agent)
			}
		}
	}
	return "the agent"
}
