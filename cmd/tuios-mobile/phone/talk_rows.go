package phone

import (
	"hash/maphash"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/transcriptview"
)

const (
	liveKey    = "\x00live"
	helpersKey = "\x00helpers"
	stepsShown = 14
)

type rowKind int

const (
	rowPrompt rowKind = iota
	rowPicture
	rowProse
	rowPlan
	rowError
	rowStop
	rowCompact
	rowLimit
	rowStep
	rowWork
	rowBefore
	rowLive
	rowChanged
	rowFoot
	rowHelpers
	rowAside
)

type turn struct {
	key               string
	kind              rowKind
	sig               uint64
	runs, waits, last bool
}

func (x turn) apart() bool {
	return x.kind == rowLive || x.kind == rowHelpers || x.kind == rowFoot || x.kind == rowChanged || x.kind == rowAside
}

func (x turn) begins() bool {
	return x.kind == rowPrompt || x.kind == rowPicture || x.kind == rowAside
}

type talkRow struct {
	entry  appui.Entry
	steps  []appui.Step
	images []appui.Entry
	fixed  bool
	work   *turnWork
	hidden int
}

type turnWork struct {
	steps      []appui.Step
	start, end int64
	works      bool
	turn       transcriptview.Turn
}

type turnShape struct {
	revision, folds int
	works, asks     bool
}

type rowMaker struct {
	t           *talk
	works, asks bool
	rows        []turn
}

type piece struct {
	row turn
	at  *talkRow
}

var sigSeed = maphash.MakeSeed()

func (t *talk) turns(works, asks bool) []turn {
	shape := turnShape{t.rowRevision, t.folds, works, asks}
	if t.at != nil && t.shape == shape {
		return t.rows
	}
	blocks := t.conv.Blocks()
	if len(t.kept) > len(blocks) {
		clear(t.kept)
	}
	t.shape, t.at = shape, make(map[string]*talkRow, len(blocks))
	m := &rowMaker{t: t, works: works, asks: asks, rows: make([]turn, 0, len(blocks)+1)}
	for i := 0; i < len(blocks); {
		pictures := false
		for j := i; j < len(blocks) && startsTurn(&blocks[j]); j++ {
			pictures = pictures || blocks[j].Kind == appui.BlockImage
		}
		for ; i < len(blocks) && startsTurn(&blocks[i]); i++ {
			b := &blocks[i]
			kind, e := rowPrompt, b.Entry
			if pictures && b.Kind == appui.BlockPrompt {
				if e.Text = transcriptview.WithoutPictureNotes(e.Text); e.Text == "" {
					continue
				}
			}
			switch b.Kind {
			case appui.BlockImage:
				kind = rowPicture
			case appui.BlockNote:
				kind = rowAside
			}
			m.add(entryPiece(b.Key, kind, e))
		}
		from := i
		for i < len(blocks) && !startsTurn(&blocks[i]) {
			i++
		}
		m.keep(blocks[from:i], i == len(blocks))
	}
	if works && !slices.ContainsFunc(m.rows, func(x turn) bool { return x.runs }) {
		m.rows = append(m.rows, turn{key: liveKey, kind: rowLive, runs: true})
	}
	t.rows = m.rows
	t.indexMarks(t.rows)
	return t.rows
}

type keptTurn struct {
	sig  uint64
	fold string
	open bool
	rows []turn
	at   []*talkRow
}

func (m *rowMaker) keep(blocks []appui.Block, last bool) {
	if last || len(blocks) == 0 {
		m.turn(blocks, last)
		return
	}
	var h maphash.Hash
	h.SetSeed(sigSeed)
	for i := range blocks {
		maphash.WriteComparable(&h, blocks[i].Signature)
	}
	t, key, sig := m.t, blocks[0].Key, h.Sum64()
	if k, ok := t.kept[key]; ok && k.sig == sig && (k.fold == "" || t.open[k.fold] == k.open) {
		for i, x := range k.rows {
			t.at[x.key] = k.at[i]
		}
		m.rows = append(m.rows, k.rows...)
		return
	}
	from := len(m.rows)
	m.turn(blocks, last)
	k := keptTurn{sig: sig, rows: slices.Clone(m.rows[from:])}
	for _, x := range k.rows {
		if x.kind == rowWork {
			k.fold, k.open = x.key, t.open[x.key]
		}
		k.at = append(k.at, t.at[x.key])
	}
	if t.kept == nil {
		t.kept = map[string]keptTurn{}
	}
	t.kept[key] = k
}

func startsTurn(b *appui.Block) bool {
	return b.Kind == appui.BlockPrompt || b.Kind == appui.BlockNote || b.Kind == appui.BlockImage && b.Entry.Role == transcriptview.RoleUser
}

func (m *rowMaker) add(p piece) {
	m.t.at[p.row.key] = p.at
	m.rows = append(m.rows, p.row)
}

func (m *rowMaker) turn(blocks []appui.Block, last bool) {
	fresh := last && (m.works || m.asks)
	if len(blocks) == 1 && blocks[0].Kind == appui.BlockProse {
		a := entryPiece(blocks[0].Key, rowProse, blocks[0].Entry)
		m.add(a)
		if !fresh {
			m.footer(a)
		}
		return
	}
	pieces, work := m.pieces(blocks, last)
	for i := range pieces[:max(0, len(pieces)-1)] {
		if p := &pieces[i]; p.row.kind == rowError {
			p.at.fixed = true
			p.row.sig++
		}
	}
	work.works = fresh
	work.turn.StartAt, work.turn.EndAt, work.turn.Finished = work.start, work.end, !fresh
	cut := len(pieces)
	for cut > 0 && pieces[cut-1].row.kind != rowStep && pieces[cut-1].row.kind != rowPicture {
		cut--
	}
	done, answer := pieces[:cut], pieces[cut:]
	lines := 0
	for _, p := range done {
		if p.row.kind == rowStep {
			lines++
		}
	}
	switch {
	case fresh && lines > stepsShown:
		if m.workLine(work, done, true) {
			m.long(done, lines-stepsShown)
		}
	case fresh || lines <= 1:
		m.all(done)
	case m.workLine(work, done, lastRunFailed(work.steps)):
		m.all(done)
	default:
		for _, p := range done {
			if p.row.kind == rowPlan {
				m.add(p)
			}
		}
	}
	m.all(answer)
	if fresh {
		return
	}
	if files, _, _ := changedFiles(work.steps); len(files) > 1 {
		key := "changed-" + lastID(work.steps)
		m.add(piece{turn{key: key, kind: rowChanged, sig: stepsSig(work.steps)}, &talkRow{work: work}})
	}
	for i := len(answer) - 1; i >= 0; i-- {
		if a := answer[i]; a.row.kind == rowProse {
			m.footer(a)
			break
		}
	}
}

func (m *rowMaker) footer(a piece) {
	m.add(piece{turn{key: "foot-" + a.row.key, kind: rowFoot, sig: a.row.sig}, a.at})
}

func (m *rowMaker) all(list []piece) {
	for _, p := range list {
		m.add(p)
	}
}

func lastID(steps []appui.Step) string { return steps[len(steps)-1].ID }

func (m *rowMaker) workLine(work *turnWork, done []piece, open bool) bool {
	key := "work-" + lastID(work.steps)
	if work.works {
		key = "work-now-" + done[0].row.key
	}
	m.t.opens[key] = open
	m.add(piece{turn{key: key, kind: rowWork, sig: stepsSig(work.steps)}, &talkRow{work: work}})
	return m.t.shows(key)
}

func (m *rowMaker) long(done []piece, fold int) {
	at, lines := 0, 0
	before := &talkRow{work: &turnWork{}}
	for ; lines < fold; at++ {
		if p := done[at]; p.row.kind == rowStep {
			lines++
			before.hidden += len(p.at.steps)
			for i := range p.at.steps {
				if t := p.at.steps[i].At; t > 0 {
					if before.work.start == 0 {
						before.work.start = t
					}
					before.work.end = t
				}
			}
		}
	}
	key := "before-" + done[0].row.key
	m.add(piece{turn{key: key, kind: rowBefore, sig: uint64(before.hidden)}, before})
	if m.t.shows(key) {
		m.all(done[:at])
	}
	m.all(done[at:])
}

func (m *rowMaker) pieces(blocks []appui.Block, last bool) ([]piece, *turnWork) {
	work := &turnWork{}
	seen := func(at int64) {
		if at > 0 {
			if work.start == 0 {
				work.start = at
			}
			work.end = max(work.end, at)
		}
	}
	for i := range blocks {
		seen(blocks[i].Entry.At)
		for j := range blocks[i].Steps {
			st := &blocks[i].Steps[j]
			seen(st.At)
			if st.Result != nil {
				seen(st.Result.At)
			}
			work.steps = append(work.steps, *st)
		}
	}
	work.turn = (&appui.Block{Steps: work.steps}).Turn()
	fixed := work.turn.FixedBy
	var out []piece
	n := 0
	for i := range blocks {
		b := &blocks[i]
		switch b.Kind {
		case appui.BlockTodos:
		case appui.BlockWork, appui.BlockEdit:
			from := len(out)
			for j := range b.Steps {
				st := b.Steps[j]
				n++
				end := last && n == len(work.steps) && i == len(blocks)-1
				running := st.Status == transcriptview.StatusRunning
				if k := len(out); k > from && !(end && running) && joins(out[k-1].at.steps, &st) {
					out[k-1].at.steps = append(out[k-1].at.steps, st)
					out[k-1].at.images = append(slices.Clip(out[k-1].at.images), st.Images...)
					continue
				}
				out = append(out, piece{
					turn{key: "step-" + st.ID, kind: rowStep, last: end, runs: end && running && m.works, waits: end && running && m.asks && !m.works},
					&talkRow{steps: []appui.Step{st}, images: st.Images, fixed: fixed[n-1] > 0},
				})
			}
			for k := from; k < len(out); k++ {
				p := &out[k]
				p.row.sig = stepsSig(p.at.steps) + uint64(len(p.at.images))
				if p.at.fixed {
					p.row.sig++
				}
			}
		default:
			kind := map[appui.BlockKind]rowKind{appui.BlockProse: rowProse, appui.BlockPlan: rowPlan, appui.BlockError: rowError, appui.BlockStop: rowStop, appui.BlockImage: rowPicture, appui.BlockCompact: rowCompact, appui.BlockLimit: rowLimit}[b.Kind]
			out = append(out, entryPiece(b.Key, kind, b.Entry))
		}
	}
	return out, work
}

func entryPiece(key string, kind rowKind, e appui.Entry) piece {
	var h maphash.Hash
	h.SetSeed(sigSeed)
	sigEntry(&h, &e)
	return piece{turn{key: key, kind: kind, sig: h.Sum64()}, &talkRow{entry: e}}
}

func joins(steps []appui.Step, st *appui.Step) bool {
	was := &steps[len(steps)-1]
	if st.Kind == transcriptview.KindThinking {
		return was.Kind == st.Kind
	}
	switch act := stepAction(st); act {
	case transcriptview.ActionRead:
	case transcriptview.ActionEdit, transcriptview.ActionSearch, transcriptview.ActionCommand:
		if st.Created || stepFile(st) != stepFile(was) {
			return false
		}
	default:
		return false
	}
	verb, _, _ := transcriptview.GroupParts([]appui.Step{*was, *st})
	return verb != ""
}

func stepAction(st *appui.Step) transcriptview.Action {
	return transcriptview.ToolAction(st.Tool, st.Diff != nil)
}

func stepFile(st *appui.Step) string {
	if st.Diff != nil && st.Diff.File != "" {
		return st.Diff.File
	}
	return st.Target
}

func lastRunFailed(steps []appui.Step) bool {
	for i := len(steps) - 1; i >= 0; i-- {
		if st := &steps[i]; st.Kind == transcriptview.KindToolCall && stepAction(st) == transcriptview.ActionCommand {
			return st.Status == transcriptview.StatusError
		}
	}
	return false
}

func changedFiles(steps []appui.Step) (files []string, added, removed int) {
	for i := range steps {
		st := &steps[i]
		if st.Diff == nil || st.Status != transcriptview.StatusOK {
			continue
		}
		if f := stepFile(st); !slices.Contains(files, f) {
			files = append(files, f)
		}
		added += st.Diff.Added
		removed += st.Diff.Removed
	}
	return files, added, removed
}

func stepsSig(steps []appui.Step) uint64 {
	var h maphash.Hash
	h.SetSeed(sigSeed)
	for i := range steps {
		sigEntry(&h, &steps[i].Entry)
		if r := steps[i].Result; r != nil {
			sigEntry(&h, r)
		}
	}
	return h.Sum64()
}

func sigEntry(h *maphash.Hash, e *appui.Entry) {
	for _, v := range [...]string{e.ID, e.Status, e.Text, e.Plan, e.Target, e.Command, e.Description, e.Tool, e.By} {
		maphash.WriteComparable(h, v)
	}
	maphash.WriteComparable(h, e.At)
	maphash.WriteComparable(h, e.Truncated)
	if d := e.Diff; d != nil {
		maphash.WriteComparable(h, d.File)
		maphash.WriteComparable(h, d.Added)
		maphash.WriteComparable(h, d.Removed)
	}
}

func (t *talk) shows(key string) bool { return t.opens[key] != t.open[key] }

func (a *App) folded(t *talk, key string) {
	if t.list != nil {
		t.list.HoldPlace()
	}
	a.change(func() {
		t.open[key] = !t.open[key]
		t.folds++
	})
}

func (t *talk) stepRowOf(key string) *talkRow {
	if x := t.at[key]; x != nil {
		return x
	}
	id := strings.TrimPrefix(key, "step-")
	blocks := t.conv.Blocks()
	for i := range blocks {
		for j := range blocks[i].Steps {
			if st := blocks[i].Steps[j]; st.ID == id {
				return &talkRow{steps: []appui.Step{st}}
			}
		}
	}
	return nil
}
