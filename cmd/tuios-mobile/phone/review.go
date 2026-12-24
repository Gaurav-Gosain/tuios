//go:build mygo0

package phone

import (
	"crypto/rand"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	keptReviews    = "review-notes"
	reviewTextMax  = 16 << 10
	reviewRetry    = 5 * time.Second
	statusGone     = "gone"
	draftNote      = "note-"
	reviewFileLoad = 1
	reviewFileDone = 2
	reviewFileFail = 3
)

type reviewNote struct {
	review.Note
	Editing bool `json:"editing,omitempty"`
}

type reviewNotes struct {
	Base    string       `json:"base"`
	Sending string       `json:"sending,omitempty"`
	Notes   []reviewNote `json:"notes"`
}

func (n reviewNotes) ready() []review.Note {
	var out []review.Note
	for _, x := range n.Notes {
		if x.Text != "" && !x.Editing {
			out = append(out, x.Note)
		}
	}
	return out
}

func (n reviewNotes) find(id string) int {
	return slices.IndexFunc(n.Notes, func(x reviewNote) bool { return x.ID == id })
}

type reviewRowKind uint8

const (
	rowHunk reviewRowKind = iota
	rowLine
	rowNote
	rowSay
	rowNext
	rowEnd
)

type reviewRowKey struct {
	kind     reviewRowKind
	old, new int
	note     string
}

type reviewRow struct {
	reviewRowKey
	h, l int
}

type fileView struct {
	list    ui.ListState
	rows    []reviewRow
	spans   [][][]ui.Span
	digits  int
	noteRev int
	fileRev int
	dark    bool
	built   bool
	want    *reviewRowKey
	typed   typedNote
	mark    reviewRowKey
	marked  bool
}

type typedNote struct {
	id   string
	size int
	keys bool
}

type reviewGoal struct {
	path  string
	hunks []transcriptview.Hunk
}

type reviewState struct {
	r         Route
	files     []review.File
	base      string
	truncated bool

	loaded, busy bool
	retryAt      time.Time
	failed       string
	why          *whyNot
	gated        bool

	shown   []review.File
	noteRev int
	fileRev int
	seenRev [2]int
	cur     string
	views   map[string]*fileView
	asked   map[string]int
	goal    *reviewGoal
	notice  string
	arm     string
	focus   string
	list    ui.ListState
	jump    ui.ListState
}

func reviewKey(r Route) string { return r.key() + "\x00" + itoa(r.N) }

func reviewKind(k routeKind) bool { return k == routeCheckpoint || k == routeReview }

func (a *App) reviewOf(r Route) *reviewState {
	k := reviewKey(r)
	st := a.reviews[k]
	if st == nil {
		st = &reviewState{r: r, views: map[string]*fileView{}, asked: map[string]int{}, fileRev: 1}
		a.reviews[k] = st
	}
	return st
}

func (a *App) dropReviews() {
	if len(a.reviews) == 0 {
		return
	}
	open := map[string]bool{}
	for _, r := range a.stack {
		if reviewKind(r.Kind) {
			open[reviewKey(r)] = true
		}
	}
	for k, st := range a.reviews {
		if !open[k] {
			delete(a.reviews, k)
			if a.jump == st {
				a.jump = nil
			}
		}
	}
}

type reviewReply struct {
	Base      string        `json:"base"`
	Files     []review.File `json:"files"`
	Truncated bool          `json:"truncated"`
}

func (a *App) readReview(r Route, paths []string) (reviewReply, error) {
	var out reviewReply
	p, verb := ckParams(r), "review-diff"
	if r.N > 0 {
		p["n"], verb = r.N, "checkpoint-diff"
	}
	if len(paths) > 0 {
		p["paths"] = paths
	}
	err := a.B.Call(r.Machine, verb, p, &out)
	return out, err
}

func (a *App) loadReview(c *ui.Context, st *reviewState) {
	m := a.machineOf(st.r.Machine)
	if g := a.grantOf(st.r.Machine, "write"); len(g.Missing) > 0 {
		st.gated, st.loaded = true, true
		st.why = missingGrant(st.r.Machine, st.r.Machine+" does not let this device read changes.", g)
		return
	}
	if st.gated {
		st.gated, st.loaded, st.why = false, false, nil
	}
	if st.busy || st.loaded || m == nil || !m.Up() {
		return
	}
	if left := st.retryAt.Sub(a.now()); left > 0 {
		c.After(left)
		return
	}
	st.busy = true
	r := st.r
	go func() {
		out, err := a.readReview(r, nil)
		a.pending <- func() {
			st.busy = false
			if err != nil {
				st.retryAt = a.now().Add(reviewRetry)
				st.why = whyNoReview(r, err)
				st.failed = err.Error()
				st.loaded = st.why != nil
				return
			}
			st.loaded, st.why, st.failed, st.notice = true, nil, "", ""
			st.files, st.base, st.truncated = out.Files, out.Base, out.Truncated
			clear(st.asked)
			st.fileRev++
			a.anchorNotes(st)
		}
		a.redraw()
	}()
}

func (a *App) loadReviewFile(st *reviewState, name string) {
	if st.asked[name] != 0 {
		return
	}
	st.asked[name] = reviewFileLoad
	r := st.r
	go func() {
		out, err := a.readReview(r, []string{name})
		a.pending <- func() {
			if st.asked[name] != reviewFileLoad {
				return
			}
			if err != nil {
				st.asked[name] = reviewFileFail
				return
			}
			st.asked[name] = reviewFileDone
			i := slices.IndexFunc(out.Files, func(f review.File) bool { return f.Path == name })
			j := slices.IndexFunc(st.files, func(f review.File) bool { return f.Path == name })
			if i >= 0 && j >= 0 {
				st.files[j] = out.Files[i]
				a.anchorNotes(st)
			}
			st.fileRev++
		}
		a.redraw()
	}()
}

func whyNoReview(r Route, err error) *whyNot {
	if g := appui.MissingGrant(err); len(g.Missing) > 0 {
		w := whyNoTalk(r, err)
		w.title = r.Machine + " does not let this device read changes."
		return w
	}
	switch dc.VerbErrCode(err) {
	case "not_repo":
		return &whyNot{title: "This pane is not in a git repository.", body: "tuios shows changes only for files in a git repository."}
	case "no_checkpoint":
		return &whyNot{title: "This checkpoint is not on " + r.Machine + " now.", body: "Go back to see the checkpoints that are there."}
	case dc.ErrVerbUnknownVerb:
		return &whyNot{title: r.Machine + " runs an older tuios.", body: "Update tuios on " + r.Machine + " to see changes here."}
	case "window_not_found", "session_not_found":
		return &whyNot{title: r.Title + " is closed.", body: "Its pane is not on " + r.Machine + " now."}
	case "forbidden":
		w := whyNoTalk(r, err)
		if w != nil {
			w.title = r.Machine + " refused to show the changes."
		}
		return w
	}
	return nil
}

func (a *App) openChange(r Route, d *transcriptview.Diff, name string) {
	r.Kind, r.N, r.Label = routeReview, 0, ""
	st := a.reviewOf(r)
	st.goal = &reviewGoal{path: name, hunks: d.Hunks}
	a.Open(r, false)
}

func sameFile(name, full string) bool {
	full = strings.TrimPrefix(path.Clean(full), "./")
	return full == name || strings.HasSuffix(full, "/"+name)
}

func (st *reviewState) reachGoal() {
	g := st.goal
	if g == nil || !st.loaded || st.busy {
		return
	}
	best := -1
	for i, f := range st.files {
		if (sameFile(f.Path, g.path) || f.OldPath != "" && sameFile(f.OldPath, g.path)) && (best < 0 || len(f.Path) > len(st.files[best].Path)) {
			best = i
		}
	}
	if best < 0 {
		st.goal = nil
		st.notice = path.Base(g.path) + " has no changes now."
		return
	}
	f := &st.files[best]
	st.cur = f.Path
	if f.Truncated && len(f.Hunks) == 0 && st.asked[f.Path] < reviewFileDone {
		return
	}
	st.goal = nil
	if at, ok := goalRow(f, g.hunks); ok {
		v := st.view(f.Path)
		v.want, v.mark, v.marked = &at, at, true
		return
	}
	if len(f.Hunks) > 0 {
		st.notice = "The lines of this edit changed later. This is the file now."
	}
}

func goalRow(f *review.File, hunks []transcriptview.Hunk) (reviewRowKey, bool) {
	want := map[string]bool{}
	for _, h := range hunks {
		for _, l := range h.Lines {
			if l.Op != " " && strings.TrimSpace(l.Text) != "" {
				want[l.Op+strings.TrimSpace(l.Text)] = true
			}
		}
	}
	var at reviewRowKey
	top := 0
	for _, h := range f.Hunks {
		n, first := 0, reviewRowKey{}
		for _, l := range h.Lines {
			if want[opSign(l.Op)+strings.TrimSpace(l.Text)] && l.Op != review.OpContext {
				if n == 0 {
					first = lineKey(l)
				}
				n++
			}
		}
		if n > top {
			top, at = n, first
		}
	}
	return at, top > 0
}

func opSign(op string) string {
	switch op {
	case review.OpAdd:
		return "+"
	case review.OpDelete:
		return "-"
	}
	return " "
}

func lineKey(l review.Line) reviewRowKey { return reviewRowKey{kind: rowLine, old: l.Old, new: l.New} }

func lineSide(l review.Line) (string, int) {
	if l.Op == review.OpDelete {
		return review.SideOld, l.Old
	}
	return review.SideNew, l.New
}

func (st *reviewState) view(name string) *fileView {
	v := st.views[name]
	if v == nil {
		v = &fileView{}
		v.list.Key = func(i int) any { return v.rows[i].reviewRowKey }
		st.views[name] = v
	}
	return v
}

func (st *reviewState) index() int {
	return slices.IndexFunc(st.shown, func(f review.File) bool { return f.Path == st.cur })
}

func (st *reviewState) show(name string) {
	st.cur, st.arm, st.notice = name, "", ""
}

func (a *App) settleReview(st *reviewState) {
	st.reachGoal()
	if rev := [2]int{st.noteRev, st.fileRev}; rev != st.seenRev {
		st.seenRev = rev
		st.shown = slices.Clone(st.files)
		if st.loaded {
			for _, n := range a.notes[reviewKey(st.r)].Notes {
				if !slices.ContainsFunc(st.shown, func(f review.File) bool { return f.Path == n.Path }) {
					st.shown = append(st.shown, review.File{Path: n.Path, Status: statusGone})
				}
			}
		}
	}
	if st.index() < 0 {
		st.cur = ""
		if len(st.shown) > 0 {
			st.cur = st.shown[0].Path
		}
	}
}

func (a *App) buildFile(st *reviewState, v *fileView, f *review.File, dark bool, ink *editor.Theme) {
	if v.built && v.noteRev == st.noteRev && v.fileRev == st.fileRev && v.dark == dark {
		return
	}
	if !v.built || v.fileRev != st.fileRev || v.dark != dark {
		v.spans, v.digits = inkFile(f, ink), 1
		for _, h := range f.Hunks {
			v.digits = max(v.digits, len(itoa(max(h.OldStart+h.OldLines, h.NewStart+h.NewLines))))
		}
	}
	v.built, v.noteRev, v.fileRev, v.dark = true, st.noteRev, st.fileRev, dark
	type place struct {
		side string
		line int
	}
	at := map[place][]string{}
	v.rows = v.rows[:0]
	var loose []string
	for _, n := range a.notes[reviewKey(st.r)].Notes {
		switch {
		case n.Path != f.Path:
		case n.Outdated || f.Status == statusGone:
			loose = append(loose, n.ID)
		default:
			p := place{n.Side, n.Line}
			at[p] = append(at[p], n.ID)
		}
	}
	note := func(id string) {
		v.rows = append(v.rows, reviewRow{reviewRowKey: reviewRowKey{kind: rowNote, note: id}})
	}
	for _, id := range loose {
		note(id)
	}
	top := len(v.rows)
	for h := range f.Hunks {
		v.rows = append(v.rows, reviewRow{reviewRowKey: reviewRowKey{kind: rowHunk, old: f.Hunks[h].OldStart, new: f.Hunks[h].NewStart}, h: h})
		for l := range f.Hunks[h].Lines {
			line := f.Hunks[h].Lines[l]
			v.rows = append(v.rows, reviewRow{reviewRowKey: lineKey(line), h: h, l: l})
			side, n := lineSide(line)
			p := place{side, n}
			for _, id := range at[p] {
				note(id)
			}
			delete(at, p)
		}
	}
	var lost []reviewRow
	for _, ids := range at {
		for _, id := range ids {
			lost = append(lost, reviewRow{reviewRowKey: reviewRowKey{kind: rowNote, note: id}})
		}
	}
	slices.SortFunc(lost, func(x, y reviewRow) int { return strings.Compare(x.note, y.note) })
	v.rows = slices.Insert(v.rows, top, lost...)
	if fileSays(f, st.asked[f.Path]) != "" {
		v.rows = append(v.rows, reviewRow{reviewRowKey: reviewRowKey{kind: rowSay}})
	}
	kind := rowEnd
	if i := st.index(); i >= 0 && i+1 < len(st.shown) {
		kind = rowNext
	}
	v.rows = append(v.rows, reviewRow{reviewRowKey: reviewRowKey{kind: kind}})
}

func (v *fileView) row(k reviewRowKey) int {
	return slices.IndexFunc(v.rows, func(r reviewRow) bool { return r.reviewRowKey == k })
}

func inkFile(f *review.File, ink *editor.Theme) [][][]ui.Span {
	var tok editor.Tokenizer
	if l := editor.LanguageFor(f.Path); l != nil {
		tok = l.Tokenizer
	}
	out := make([][][]ui.Span, len(f.Hunks))
	for h := range f.Hunks {
		was, is := uint64(0), uint64(0)
		out[h] = make([][]ui.Span, len(f.Hunks[h].Lines))
		for i, l := range f.Hunks[h].Lines {
			var toks []editor.Token
			if tok != nil {
				switch l.Op {
				case review.OpDelete:
					toks, was = tok.Tokenize(l.Text, was, nil)
				case review.OpAdd:
					toks, is = tok.Tokenize(l.Text, is, nil)
				default:
					toks, is = tok.Tokenize(l.Text, is, nil)
					was = is
				}
			}
			out[h][i] = inkLine(l.Text, toks, ink)
		}
	}
	return out
}

func inkLine(text string, toks []editor.Token, ink *editor.Theme) []ui.Span {
	var out []ui.Span
	put := func(s string, clr ui.Color) {
		if s = strings.ReplaceAll(s, "\t", "    "); s != "" {
			out = append(out, ui.Span{Text: s, Color: clr})
		}
	}
	start := 0
	for _, t := range toks {
		end := min(t.End, len(text))
		if end > start {
			put(text[start:end], ink.TokenColor(t.Kind))
			start = end
		}
	}
	put(text[start:], ink.Text)
	if len(out) == 0 {
		out = append(out, ui.Span{Text: " "})
	}
	return out
}

func fileSays(f *review.File, asked int) string {
	switch {
	case f.Status == statusGone:
		return "This file has no changes now."
	case f.Skipped:
		return "The app cannot show this file. It is " + f.WhySkipped() + "."
	case f.Binary:
		return "This is a binary file. The app cannot show its changes."
	case f.Truncated && asked == reviewFileFail:
		return "The changes in this file did not load."
	case f.Truncated && asked == reviewFileLoad:
		return "Loading this file."
	case f.Truncated:
		return "This file has " + count(f.Added+f.Removed, "changed line") + ". That is too many to show here. Open the terminal to see them."
	case len(f.Hunks) == 0 && f.Status == review.StatusRenamed:
		return "Only the name of this file changed."
	case len(f.Hunks) == 0:
		return "This file is empty, or only its mode changed."
	}
	return ""
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return itoa(n) + " " + word + "s"
}

func (a *App) loadNotes() {
	a.notes = map[string]reviewNotes{}
	if a.Hooks.Kept == nil {
		return
	}
	var kept map[string]reviewNotes
	if json.Unmarshal(a.Hooks.Kept(keptReviews), &kept) != nil {
		return
	}
	for k, n := range kept {
		if n.Sending != "" {
			if a.out.has(n.Sending) {
				n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool { return x.Text != "" && !x.Editing })
			}
			n.Sending = ""
		}
		if len(n.Notes) > 0 {
			a.notes[k] = n
		}
	}
}

func (a *App) changeNotes(st *reviewState, fn func(n *reviewNotes)) bool {
	k := reviewKey(st.r)
	n := a.notes[k]
	n.Notes = slices.Clone(n.Notes)
	fn(&n)
	next := maps.Clone(a.notes)
	next[k] = n
	if len(n.Notes) == 0 {
		delete(next, k)
	}
	if a.Hooks.Keep != nil {
		data, err := json.Marshal(next)
		if err == nil {
			err = a.Hooks.Keep(keptReviews, data)
		}
		if err != nil {
			a.toast, a.toastAt = "The device cannot save this change to your notes. Nothing is lost.", a.now()
			return false
		}
	}
	a.notes = next
	st.noteRev++
	return true
}

func (a *App) renameNotes(move func(string) string) {
	next := map[string]reviewNotes{}
	moved := false
	for k, n := range a.notes {
		to := move(k)
		moved = moved || to != k
		if old, ok := next[to]; ok {
			n.Notes = append(slices.Clone(old.Notes), n.Notes...)
		}
		next[to] = n
	}
	if !moved {
		return
	}
	a.notes = next
	if a.Hooks.Keep == nil {
		return
	}
	if data, err := json.Marshal(next); err == nil {
		_ = a.Hooks.Keep(keptReviews, data)
	}
}

func (a *App) anchorNotes(st *reviewState) {
	type fix struct {
		line int
		old  bool
	}
	fixes := map[string]fix{}
	for _, n := range a.notes[reviewKey(st.r)].Notes {
		i := slices.IndexFunc(st.files, func(f review.File) bool { return f.Path == n.Path })
		if i < 0 || len(st.files[i].Hunks) == 0 {
			continue
		}
		line, ok := noteLine(&st.files[i], n.Note)
		if !ok {
			line = n.Line
		}
		if line != n.Line || ok == n.Outdated {
			fixes[n.ID] = fix{line, !ok}
		}
	}
	if len(fixes) == 0 {
		return
	}
	a.changeNotes(st, func(n *reviewNotes) {
		for i := range n.Notes {
			if x, ok := fixes[n.Notes[i].ID]; ok {
				n.Notes[i].Line, n.Notes[i].Outdated = x.line, x.old
			}
		}
	})
}

func noteLine(f *review.File, n review.Note) (int, bool) {
	best, dist := 0, -1
	for _, h := range f.Hunks {
		for _, l := range h.Lines {
			num := l.New
			if n.Side == review.SideOld {
				num = l.Old
			}
			if num == 0 || review.CleanQuote(l.Text) != n.Quote {
				continue
			}
			if d := max(num-n.Line, n.Line-num); dist < 0 || d < dist {
				best, dist = num, d
			}
		}
	}
	return best, dist >= 0
}

func (a *App) startNote(st *reviewState, f *review.File, l review.Line) {
	side, num := lineSide(l)
	have := a.notes[reviewKey(st.r)]
	for _, n := range have.Notes {
		if n.Path == f.Path && n.Side == side && n.Line == num && !n.Outdated {
			a.editNote(st, n)
			return
		}
	}
	id := rand.Text()
	ok := a.changeNotes(st, func(n *reviewNotes) {
		n.Base = st.base
		n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool {
			return x.Editing && x.Text == "" && strings.TrimSpace(*a.draft(draftNote + x.ID)) == ""
		})
		n.Notes = append(n.Notes, reviewNote{Editing: true, Note: review.Note{ID: id, Path: f.Path, Side: side, Line: num,
			Quote: review.CleanQuote(l.Text), By: review.ByHuman, At: a.now().UnixNano()}})
	})
	if ok {
		st.focus, st.arm = id, ""
	}
}

func (a *App) editNote(st *reviewState, n reviewNote) {
	st.focus, st.arm = n.ID, ""
	if n.Editing {
		return
	}
	if a.changeNotes(st, func(x *reviewNotes) { x.Notes[x.find(n.ID)].Editing = true }) {
		*a.draft(draftNote + n.ID) = n.Text
	}
}

func (a *App) saveNote(st *reviewState, id string) {
	d := a.draft(draftNote + id)
	text := review.CleanText(*d)
	if text == "" || len(text) > review.TextMax {
		return
	}
	if a.changeNotes(st, func(n *reviewNotes) {
		i := n.find(id)
		n.Notes[i].Text, n.Notes[i].Editing = text, false
	}) {
		*d = ""
		st.arm = ""
		return
	}
	st.focus = id
}

func (a *App) removeNote(st *reviewState, id string) {
	if a.changeNotes(st, func(n *reviewNotes) {
		n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool { return x.ID == id })
	}) {
		*a.draft(draftNote + id) = ""
		st.arm = ""
	}
}

func (a *App) leaveNote(st *reviewState, n reviewNote) {
	words := strings.TrimSpace(*a.draft(draftNote + n.ID))
	if words != "" && words != n.Text && st.arm != "drop-"+n.ID {
		st.arm = "drop-" + n.ID
		return
	}
	if n.Text == "" {
		a.removeNote(st, n.ID)
		return
	}
	if a.changeNotes(st, func(x *reviewNotes) { x.Notes[x.find(n.ID)].Editing = false }) {
		*a.draft(draftNote + n.ID) = ""
		st.arm = ""
	}
}

func noteContext(f *review.File, n review.Note) ([]review.Line, int) {
	for _, h := range f.Hunks {
		for i, l := range h.Lines {
			if side, num := lineSide(l); side == n.Side && num == n.Line {
				return h.Lines, i
			}
		}
	}
	return nil, -1
}

func (a *App) moveNote(st *reviewState, n reviewNote, l review.Line) {
	if a.changeNotes(st, func(x *reviewNotes) {
		j := x.find(n.ID)
		x.Notes[j].Side, x.Notes[j].Line = lineSide(l)
		x.Notes[j].Quote = review.CleanQuote(l.Text)
	}) {
		st.focus = n.ID
		st.view(n.Path).want = &reviewRowKey{kind: rowNote, note: n.ID}
	}
}

func revisionWords(r Route, base string) string {
	switch {
	case r.N == 0:
		return base
	case base == "":
		return "checkpoint " + itoa(r.N)
	}
	return base + ", lines as in checkpoint " + itoa(r.N)
}

func (a *App) sendNotes(st *reviewState, ag *dc.Agent) {
	have := a.notes[reviewKey(st.r)]
	ready := have.ready()
	if len(ready) == 0 {
		return
	}
	text := review.Compose(review.Message{From: "the person", Base: revisionWords(st.r, have.Base), Notes: ready, SenderBy: review.ByHuman})
	if len(text) > reviewTextMax {
		a.toast, a.toastAt = "Not sent: the notes are too long for one message. Delete some notes or make them shorter.", a.now()
		return
	}
	id := "phone-" + rand.Text()
	if !a.changeNotes(st, func(n *reviewNotes) { n.Sending = id }) {
		return
	}
	if !a.sendTextAs(id, st.r, ag, text) {
		a.changeNotes(st, func(n *reviewNotes) { n.Sending = "" })
		return
	}
	sent := func(n *reviewNotes) {
		n.Sending = ""
		n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool { return x.Text != "" && !x.Editing })
	}
	if !a.changeNotes(st, sent) {
		have.Notes = slices.Clone(have.Notes)
		sent(&have)
		a.notes = maps.Clone(a.notes)
		a.notes[reviewKey(st.r)] = have
		st.noteRev++
	}
	words := count(len(ready), "note")
	if m := a.machineOf(st.r.Machine); m == nil || !m.Up() {
		a.toast, a.toastAt = "Saved "+words+" to send when "+st.r.Machine+" connects.", a.now()
		return
	}
	a.toast, a.toastAt = "Sending "+words+" to "+st.r.Title, a.now()
}
