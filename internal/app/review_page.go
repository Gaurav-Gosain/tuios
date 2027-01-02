package app

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/review"
)

const (
	reviewPageSize   = 256
	reviewPageWanted = 2
)

type reviewPageSeen struct {
	gen                         uint64
	file, cursor, rows, entries int
	diff                        *reviewDiffResult
}

type reviewPageKey struct {
	path       string
	hunk, page int
}

const (
	reviewPageAsked uint8 = iota + 1
	reviewPageLoaded
	reviewPageStale
)

// ReviewPageMsg is a page of lines of a paged file, from review-diff.
type ReviewPageMsg struct {
	diff   *reviewDiffResult
	Gen    uint64
	Path   string
	Hunk   int
	Header string
	From   int
	Lines  []review.Line
	Err    error
}

func reviewPaged(f *review.File) bool { return f != nil && f.Paged }

func (r *reviewState) reviewPagedLines(f *review.File) {
	if !reviewPaged(f) {
		return
	}
	for i := range f.Hunks {
		if h := &f.Hunks[i]; len(h.Lines) != h.Rows {
			h.Lines = make([]review.Line, h.Rows)
		}
	}
}

func (r *reviewState) reviewKeepPages(prev *reviewDiffResult) {
	old := r.pages
	r.pages = nil
	if prev == nil || r.diff == nil || len(old) == 0 {
		return
	}
	for i := range r.diff.Files {
		f := &r.diff.Files[i]
		if !reviewPaged(f) {
			continue
		}
		j := -1
		for idx, p := range prev.Files {
			if p.Path == f.Path && p.Paged {
				j = idx
				break
			}
		}
		if j < 0 {
			continue
		}
		was := prev.Files[j]
		for h := range f.Hunks {
			hk := &f.Hunks[h]
			if h >= len(was.Hunks) || was.Hunks[h].Header != hk.Header || len(was.Hunks[h].Lines) != hk.Rows {
				continue
			}
			hk.Lines = was.Hunks[h].Lines
			for k, st := range old {
				if k.path == f.Path && k.hunk == h && st != reviewPageAsked {
					if r.pages == nil {
						r.pages = map[reviewPageKey]uint8{}
					}
					r.pages[k] = reviewPageStale
				}
			}
		}
	}
}

func (m *OS) reviewPageRead() tea.Cmd {
	r := &m.review
	e := r.currentFile()
	if !r.open || e == nil || !reviewPaged(e.file) || r.query.Against != "" {
		return nil
	}
	seen := reviewPageSeen{r.gen, r.file, r.cursor, r.pageRows, len(r.pages), r.diff}
	if seen == r.pageSeen {
		return nil
	}
	r.pageSeen = seen
	rows := m.reviewRows(m.reviewRowsWidth())
	r.cursor = min(r.cursor, max(len(rows)-1, 0))
	span := max(r.pageRows, 24)
	from, to := max(r.cursor-span, 0), min(r.cursor+2*span, len(rows))
	var want []reviewPageKey
	for _, row := range rows[from:to] {
		if row.kind != reviewRowLine || row.line < 0 {
			continue
		}
		k := reviewPageKey{e.path, row.hunk, row.line / reviewPageSize}
		if st := r.pages[k]; (st == 0 || st == reviewPageStale) && !slices.Contains(want, k) {
			want = append(want, k)
		}
	}
	if len(want) == 0 {
		return nil
	}
	if len(want) > reviewPageWanted {
		want = want[:reviewPageWanted]
	}
	if r.pages == nil {
		r.pages = map[reviewPageKey]uint8{}
	}
	cmds := make([]tea.Cmd, 0, len(want))
	for _, k := range want {
		r.pages[k] = reviewPageAsked
		cmds = append(cmds, m.reviewPageCmd(e.file, k))
	}
	return batchCmds(cmds...)
}

func (m *OS) reviewPageCmd(f *review.File, k reviewPageKey) tea.Cmd {
	r := &m.review
	call := m.reviewCaller()
	gen, q, diff := r.gen, r.query, r.diff
	h := f.Hunks[k.hunk]
	from := k.page * reviewPageSize
	params := reviewQueryParams(q)
	params["paged"] = true
	params["page"] = map[string]any{"path": k.path, "hunk": k.hunk, "header": h.Header, "from": from, "count": min(reviewPageSize, h.Rows-from)}
	return func() tea.Msg {
		msg := ReviewPageMsg{diff: diff, Gen: gen, Path: k.path, Hunk: k.hunk, Header: h.Header, From: from}
		raw, err := call("review-diff", params, reviewDiffTimeout)
		if err != nil {
			msg.Err = err
			return msg
		}
		var res struct {
			Page struct {
				Lines []review.Line `json:"lines"`
			} `json:"page"`
		}
		if err := jsonx.Unmarshal(raw, &res); err != nil {
			msg.Err = err
			return msg
		}
		msg.Lines = res.Page.Lines
		return msg
	}
}

func (m *OS) applyReviewPage(msg ReviewPageMsg) {
	r := &m.review
	if msg.Gen != r.gen || r.diff == nil || msg.diff != r.diff {
		return
	}
	k := reviewPageKey{msg.Path, msg.Hunk, msg.From / reviewPageSize}
	i := -1
	for idx, f := range r.diff.Files {
		if f.Path == msg.Path {
			i = idx
			break
		}
	}
	if i < 0 {
		return
	}
	f := &r.diff.Files[i]
	if !f.Paged || msg.Hunk >= len(f.Hunks) || f.Hunks[msg.Hunk].Header != msg.Header {
		return
	}
	if msg.Err != nil {
		r.pages[k] = reviewPageStale
		m.reviewNotify("Review could not load these lines. Move the cursor to try again.", "warning", m.Settings.NotificationDuration)
		return
	}
	r.reviewPagedLines(f)
	h := &f.Hunks[msg.Hunk]
	from := min(msg.From, len(h.Lines))
	n := copy(h.Lines[from:], msg.Lines)
	r.pages[k] = reviewPageLoaded
	r.pageSeen = reviewPageSeen{}
	delete(r.origins, f)
	delete(r.hunkOrigins, hunkOriginKey{file: f, hunk: msg.Hunk})
	if looks := r.hunks[f]; msg.Hunk < len(looks) && looks[msg.Hunk] != nil {
		if hl := looks[msg.Hunk]; len(hl.text) == len(h.Lines) {
			hl.pairs = nil
			hl.fill(h.Lines, from, from+n)
		} else {
			looks[msg.Hunk] = nil
		}
	}
}
