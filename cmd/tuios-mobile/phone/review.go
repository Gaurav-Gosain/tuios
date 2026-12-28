package phone

import (
	"crypto/rand"
	"encoding/json"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"
	"github.com/Gaurav-Gosain/mygo/v2/ui/syntax"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
	"github.com/Gaurav-Gosain/tuios/internal/diffview"
	"github.com/Gaurav-Gosain/tuios/internal/review"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	keptReviews    = "review-notes"
	reviewRetry    = 5 * time.Second
	statusGone     = "gone"
	draftNote      = "note-"
	reviewFileLoad = 1
	reviewFileDone = 2
	reviewFileFail = 3
)

// reviewNote is a note of the person on a line of a change. While Editing is
// set its new words are a draft, so the note does not go with the others.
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

// reviewRow is a row of a file. A row that differs from the one before under
// its key is drawn again.
type reviewRow struct {
	reviewRowKey
	h, l   int
	rev    int
	marked bool
	face   noteFace
}

type noteFace struct {
	text, quote string
	line        int
	editing     bool
	old         bool
}

type fileView struct {
	rev    int
	spans  [][][]ui.Span
	digits int
	place  *ui.ScrollState
	want   *reviewRowKey
	mark   reviewRowKey
	marked bool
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

	loaded, busy, waits bool
	failed              string
	why                 *whyNot

	shown  []review.File
	rev    int
	cur    string
	views  map[string]*fileView
	asked  map[string]int
	goal   *reviewGoal
	notice string

	// jump is the list of the files on a phone, and writes the sheet of the
	// note with the id note.
	jump, writes *ui.Signal[bool]
	note         string
}

func reviewKey(r Route) string { return r.key() + "\x00" + itoa(r.N) }

func (a *App) reviewOf(r Route) *reviewState {
	k := reviewKey(r)
	st := a.reviews[k]
	if st == nil {
		st = &reviewState{r: r, views: map[string]*fileView{}, asked: map[string]int{}, rev: 1, jump: ui.NewSignal(false), writes: ui.NewSignal(false)}
		a.reviews[k] = st
	}
	return st
}

type reviewReply struct {
	Base      string        `json:"base"`
	Files     []review.File `json:"files"`
	Truncated bool          `json:"truncated"`
}

func (a *App) readReview(r Route, paths []string) (reviewReply, error) {
	var out reviewReply
	p, verb := map[string]any{"session": r.Session, "window": r.Window}, "review-diff"
	if r.N > 0 {
		p["n"], verb = r.N, "checkpoint-diff"
	}
	if len(paths) > 0 {
		p["paths"] = paths
	}
	err := a.B.Call(r.Machine, verb, p, &out)
	return out, err
}

// reviewGate says why this device may not read the changes at r.
func (a *App) reviewGate(r Route) *whyNot {
	if g := a.grantOf(r.Machine, "write"); len(g.Missing) > 0 {
		return missingGrant(r.Machine, r.Machine+" does not let this device read changes.", g)
	}
	return nil
}

// followReview reads the changes as soon as their machine can give them, and
// again after a fault.
func (a *App) followReview(st *reviewState) {
	ui.Watch(func() bool {
		a.on()
		return !st.loaded && !st.busy && !st.waits && a.isUp(st.r.Machine) && a.reviewGate(st.r) == nil
	}, func(now, _ bool) {
		if now {
			a.loadReview(st)
		}
	})
	a.eachLink(st.r.Machine, func() {
		a.change(func() {
			st.waits = false
			for name, got := range st.asked {
				if got == reviewFileFail {
					st.asked[name] = 0
					a.loadReviewFile(st, name)
				}
			}
		})
	})
	ui.OnCleanup(func() {
		if k := reviewKey(st.r); a.reviews[k] == st {
			delete(a.reviews, k)
		}
	})
}

func (a *App) loadReview(st *reviewState) {
	r := st.r
	st.busy = true
	fetch(a, r.Machine, func() (reviewReply, error) { return a.readReview(r, nil) }, func(out reviewReply, err error) {
		st.busy = false
		if err != nil {
			st.why, st.failed = whyNoReview(r, err), err.Error()
			if st.loaded = st.why != nil; !st.loaded {
				st.waits = true
				a.after(reviewRetry, func() { a.change(func() { st.waits = false }) })
			}
			return
		}
		st.loaded, st.why, st.failed, st.notice = true, nil, "", ""
		st.files, st.base, st.truncated = out.Files, out.Base, out.Truncated
		clear(st.asked)
		st.rev++
		a.anchorNotes(st)
		a.settleReview(st)
	})
}

func (a *App) reloadReview(st *reviewState) {
	if !st.busy {
		a.change(func() { st.loaded, st.waits = false, false })
	}
}

func (a *App) loadReviewFile(st *reviewState, name string) {
	if st.asked[name] != 0 {
		return
	}
	st.asked[name] = reviewFileLoad
	r := st.r
	fetch(a, r.Machine, func() (reviewReply, error) { return a.readReview(r, []string{name}) }, func(out reviewReply, err error) {
		if st.asked[name] != reviewFileLoad {
			return
		}
		st.asked[name] = reviewFileDone
		i := slices.IndexFunc(out.Files, func(f review.File) bool { return f.Path == name })
		j := slices.IndexFunc(st.files, func(f review.File) bool { return f.Path == name })
		switch {
		case err != nil:
			st.asked[name] = reviewFileFail
		case i >= 0 && j >= 0:
			st.files[j] = out.Files[i]
			a.anchorNotes(st)
		}
		st.rev++
		a.settleReview(st)
	})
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

// openChange opens the changes of the agent at r at one file, and at the lines
// of d in it.
func (a *App) openChange(r Route, d *transcriptview.Diff, name string) {
	r.Kind, r.N, r.Label = routeReview, 0, ""
	st := a.reviewOf(r)
	st.goal, st.loaded = &reviewGoal{path: name, hunks: d.Hunks}, false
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
		v = &fileView{place: ui.NewScrollState()}
		st.views[name] = v
	}
	return v
}

func (st *reviewState) index() int {
	return slices.IndexFunc(st.shown, func(f review.File) bool { return f.Path == st.cur })
}

func (st *reviewState) file(name string) *review.File {
	for i := range st.shown {
		if st.shown[i].Path == name {
			return &st.shown[i]
		}
	}
	return nil
}

func (st *reviewState) gone(name string) bool {
	f := st.file(name)
	return f == nil || f.Status == statusGone
}

func (a *App) showFile(st *reviewState, name string) {
	a.change(func() {
		st.cur, st.notice = name, ""
		a.settleReview(st)
	})
}

func (a *App) stepFile(st *reviewState, by int) {
	if i := st.index() + by; i >= 0 && i < len(st.shown) {
		a.showFile(st, st.shown[i].Path)
	}
}

// settleReview makes the list of files and the file in it right after a change
// of either, or of the notes. A file that has notes stays in the list.
func (a *App) settleReview(st *reviewState) {
	st.reachGoal()
	st.shown = slices.Clone(st.files)
	if st.loaded {
		for _, n := range a.notes[reviewKey(st.r)].Notes {
			if !slices.ContainsFunc(st.shown, func(f review.File) bool { return f.Path == n.Path }) {
				st.shown = append(st.shown, review.File{Path: n.Path, Status: statusGone})
			}
		}
	}
	if st.index() < 0 {
		st.cur = ""
		if len(st.shown) > 0 {
			st.cur = st.shown[0].Path
		}
	}
	if f := st.file(st.cur); f != nil && f.Truncated && len(f.Hunks) == 0 {
		a.loadReviewFile(st, f.Path)
	}
}

// fileRows are the rows of the file name: its lines, and each note under its
// line. A note whose line is gone is at the top.
func (a *App) fileRows(st *reviewState, name string) []reviewRow {
	f := st.file(name)
	if f == nil {
		return nil
	}
	v := st.view(name)
	if v.rev != st.rev {
		v.rev, v.spans, v.digits = st.rev, inkFile(f), hunkDigits(f.Hunks)
	}
	type place struct {
		side string
		line int
	}
	at := map[place][]reviewRow{}
	var rows, lost []reviewRow
	for _, n := range a.notes[reviewKey(st.r)].Notes {
		if n.Path != name {
			continue
		}
		gone := n.Outdated || f.Status == statusGone
		row := reviewRow{reviewRowKey: reviewRowKey{kind: rowNote, note: n.ID}, face: noteFace{n.Text, n.Quote, n.Line, n.Editing, gone}}
		if gone {
			rows = append(rows, row)
			continue
		}
		p := place{n.Side, n.Line}
		at[p] = append(at[p], row)
	}
	top := len(rows)
	for h := range f.Hunks {
		rows = append(rows, reviewRow{reviewRowKey: reviewRowKey{kind: rowHunk, old: f.Hunks[h].OldStart, new: f.Hunks[h].NewStart}, h: h, rev: st.rev})
		for l, line := range f.Hunks[h].Lines {
			k := lineKey(line)
			rows = append(rows, reviewRow{reviewRowKey: k, h: h, l: l, rev: st.rev, marked: v.marked && v.mark == k})
			side, n := lineSide(line)
			rows = append(rows, at[place{side, n}]...)
			delete(at, place{side, n})
		}
	}
	for _, x := range at {
		lost = append(lost, x...)
	}
	slices.SortFunc(lost, func(x, y reviewRow) int { return strings.Compare(x.note, y.note) })
	rows = slices.Insert(rows, top, lost...)
	if fileSays(f, st.asked[name]) != "" {
		rows = append(rows, reviewRow{reviewRowKey: reviewRowKey{kind: rowSay}, rev: st.rev})
	}
	last := reviewRow{reviewRowKey: reviewRowKey{kind: rowEnd}}
	if i := st.index(); i >= 0 && i+1 < len(st.shown) {
		last = reviewRow{reviewRowKey: reviewRowKey{kind: rowNext, note: st.shown[i+1].Path}}
	}
	return append(rows, last)
}

func inkFile(f *review.File) [][][]ui.Span {
	var tok syntax.Tokenizer
	if l := syntax.LanguageFor(f.Path); l != nil {
		tok = l.Tokenizer
	}
	out := make([][][]ui.Span, len(f.Hunks))
	for h := range f.Hunks {
		was, is := uint64(0), uint64(0)
		words := changedWords(f.Hunks[h].Lines)
		out[h] = make([][]ui.Span, len(f.Hunks[h].Lines))
		for i, l := range f.Hunks[h].Lines {
			var toks []syntax.Token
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
			_, mark, _, _ := diffTone(l.Op)
			out[h][i] = inkLine(l.Text, toks, words[i], mark)
		}
	}
	return out
}

// inkLine is the code of a line in colors. The words in marks stand on mark.
func inkLine(text string, toks []syntax.Token, marks []diffview.Range, mark s.Color) []ui.Span {
	var out []ui.Span
	put := func(from, to int, clr s.Color) {
		for from < to {
			in, end := wordAt(marks, from)
			look := s.TextColor(clr)
			if in {
				look = s.Of(look, s.Background(mark))
			}
			end = min(end, to)
			out = append(out, ui.Span{Text: strings.ReplaceAll(text[from:end], "\t", "    "), Style: look})
			from = end
		}
	}
	start := 0
	for _, t := range toks {
		end := min(t.End, len(text))
		if end > start {
			clr := tone.Text
			if t.Kind != syntax.TokenText {
				clr = codeColors.Tokens[t.Kind].Color
			}
			put(start, end, clr)
			start = end
		}
	}
	put(start, len(text), tone.Text)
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

func count(n int, word string) string { return plural(n, word, word+"s") }

func (a *App) loadNotes() {
	a.notes, a.reviews = map[string]reviewNotes{}, map[string]*reviewState{}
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

// changeNotes changes the notes, and first on the device. It reports whether
// the device keeps them.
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
			a.say("The device cannot save this change to your notes. Nothing is lost.", nil)
			a.feel(FeelWrong)
			return false
		}
	}
	a.change(func() {
		a.notes = next
		a.settleReview(st)
	})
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

// anchorNotes moves each note to where its line is now.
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

func (a *App) reviewNoteAt(st *reviewState, id string) (reviewNote, bool) {
	have := a.notes[reviewKey(st.r)]
	if i := have.find(id); i >= 0 {
		return have.Notes[i], true
	}
	return reviewNote{}, false
}

func (a *App) writeNote(st *reviewState, id string) {
	st.note = id
	st.writes.Set(true)
}

// startNote writes a note on the line l of f, or goes on with the one there.
func (a *App) startNote(st *reviewState, f *review.File, l review.Line) {
	side, num := lineSide(l)
	for _, n := range a.notes[reviewKey(st.r)].Notes {
		if n.Path == f.Path && n.Side == side && n.Line == num && !n.Outdated {
			a.editNote(st, n)
			return
		}
	}
	id := rand.Text()
	if a.changeNotes(st, func(n *reviewNotes) {
		n.Base = st.base
		n.Notes = append(n.Notes, reviewNote{Editing: true, Note: review.Note{ID: id, Path: f.Path, Side: side, Line: num,
			Quote: review.CleanQuote(l.Text), By: review.ByHuman, At: a.now().UnixNano()}})
	}) {
		a.writeNote(st, id)
	}
}

func (a *App) editNote(st *reviewState, n reviewNote) {
	if !n.Editing {
		if !a.changeNotes(st, func(x *reviewNotes) { x.Notes[x.find(n.ID)].Editing = true }) {
			return
		}
		a.draft(draftNote + n.ID).Set(n.Text)
		a.keepDrafts()
	}
	a.writeNote(st, n.ID)
}

func (a *App) saveNote(st *reviewState, id string) {
	d := a.draft(draftNote + id)
	text := review.CleanText(d.Peek())
	if text == "" || len(text) > review.TextMax {
		return
	}
	if a.changeNotes(st, func(n *reviewNotes) {
		if i := n.find(id); i >= 0 {
			n.Notes[i].Text, n.Notes[i].Editing = text, false
		}
	}) {
		a.dropDraft(id)
		if n, ok := a.reviewNoteAt(st, id); ok {
			a.change(func() { st.view(n.Path).want = &reviewRowKey{kind: rowNote, note: id} })
		}
		st.writes.Set(false)
		a.feel(FeelDone)
	}
}

func (a *App) dropDraft(id string) {
	a.draft(draftNote + id).Set("")
	a.keepDrafts()
}

func (a *App) removeNote(st *reviewState, id string) {
	if a.changeNotes(st, func(n *reviewNotes) {
		n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool { return x.ID == id })
	}) {
		a.dropDraft(id)
	}
}

// closeNote is for a sheet that closed without Save. Words that the person
// wrote stay with the note, which says that they are not saved.
func (a *App) closeNote(st *reviewState, id string) {
	n, ok := a.reviewNoteAt(st, id)
	if !ok || !n.Editing {
		return
	}
	words := strings.TrimSpace(a.draft(draftNote + id).Peek())
	switch {
	case words != "" && words != n.Text:
	case n.Text == "":
		a.removeNote(st, id)
	default:
		a.keepOldNote(st, id)
	}
}

func (a *App) keepOldNote(st *reviewState, id string) {
	if a.changeNotes(st, func(x *reviewNotes) {
		if i := x.find(id); i >= 0 {
			x.Notes[i].Editing = false
		}
	}) {
		a.dropDraft(id)
	}
}

func (a *App) askDeleteNote(st *reviewState, id string) {
	a.askSure("Delete this note?", "The agent does not get it.", "Delete", func() {
		a.soon(func() { a.removeNote(st, id) })
	})
}

// askDiscard is for words that are not saved. The note keeps the words that it
// had before, if it had any.
func (a *App) askDiscard(st *reviewState, n reviewNote) {
	title, note := "Discard this note?", "Your words are not saved."
	if n.Text != "" {
		title, note = "Discard your changes?", "The note keeps the words that it had."
	}
	a.askSure(title, note, "Discard", func() {
		a.soon(func() {
			if n.Text == "" {
				a.removeNote(st, n.ID)
			} else {
				a.keepOldNote(st, n.ID)
			}
			st.writes.Set(false)
		})
	})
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

func (a *App) moveNote(st *reviewState, id string, l review.Line) {
	n, ok := a.reviewNoteAt(st, id)
	if ok && a.changeNotes(st, func(x *reviewNotes) {
		j := x.find(id)
		x.Notes[j].Side, x.Notes[j].Line = lineSide(l)
		x.Notes[j].Quote = review.CleanQuote(l.Text)
	}) {
		a.change(func() { st.view(n.Path).want = &reviewRowKey{kind: rowNote, note: id} })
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

// sendNotes sends the saved notes to the agent as one message, once.
func (a *App) sendNotes(st *reviewState) {
	r := st.r
	r.Kind, r.N, r.Label, r.Title = routeTalk, 0, "", a.nameAt(r)
	if ag := a.rowAt(r).Agent; ag != nil {
		r.Harness = ag.Harness
	}
	have := a.notes[reviewKey(st.r)]
	ready := have.ready()
	if len(ready) == 0 || !a.may(r.Machine, messageRight(r.Harness)) {
		return
	}
	if a.closed(r) {
		a.say(r.Title+" is closed. Your notes stay here.", nil)
		return
	}
	id := "phone-" + rand.Text()
	if !a.changeNotes(st, func(n *reviewNotes) { n.Sending = id }) {
		return
	}
	text := review.Compose(review.Message{From: "the person", Base: revisionWords(st.r, have.Base), Notes: ready, SenderBy: review.ByHuman})
	if _, err := a.send(r, message{ID: id, Text: text}); err != nil {
		a.changeNotes(st, func(n *reviewNotes) { n.Sending = "" })
		words := err.Error()
		if err == errTooLong {
			words = "Not sent: the notes are too long for one message. Delete some notes or make them shorter."
		}
		a.say(words, nil)
		a.feel(FeelWrong)
		return
	}
	sent := func(n *reviewNotes) {
		n.Sending = ""
		n.Notes = slices.DeleteFunc(n.Notes, func(x reviewNote) bool { return x.Text != "" && !x.Editing })
	}
	if !a.changeNotes(st, sent) {
		have.Notes = slices.Clone(have.Notes)
		sent(&have)
		a.change(func() {
			a.notes = maps.Clone(a.notes)
			a.notes[reviewKey(st.r)] = have
			a.settleReview(st)
		})
	}
	words := count(len(ready), "note")
	if !a.isUp(r.Machine) {
		a.say("Saved "+words+" to send when "+r.Machine+" connects.", nil)
		return
	}
	a.feel(FeelDone)
	a.say("Sending "+words+" to "+r.Title, nil)
}
