package app

import (
	"image/color"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"github.com/charmbracelet/x/ansi"
)

type filesJob struct {
	id              int
	srcHost, srcDir string
	dstHost, dstDir string
	move            bool
	names           []string
	ids             map[string]string
	failed          map[string]string
	noticed         bool
	earlyNotices    []string
	startsAt        time.Time
}

type filesJobCallMsg struct {
	job  int
	call transferCallMsg
}

func (m *OS) filesNewJob(srcHost, srcDir string, names []string, dstHost, dstDir string, move bool) *filesJob {
	e := &m.explorer
	e.jobSeq++
	j := &filesJob{id: e.jobSeq, srcHost: srcHost, srcDir: srcDir, dstHost: dstHost, dstDir: dstDir, move: move,
		names: names, ids: map[string]string{}, failed: map[string]string{}, startsAt: time.Now()}
	e.jobs = append(e.jobs, j)
	if e.jobOpen == nil {
		e.jobOpen = map[int]bool{}
	}
	e.jobOpen[j.id] = true
	return j
}

func (m *OS) filesJobByID(id int) *filesJob {
	for _, j := range m.explorer.jobs {
		if j.id == id {
			return j
		}
	}
	return nil
}

func (m *OS) filesJobOfCopy(transferID string) *filesJob {
	for _, j := range m.explorer.jobs {
		for _, id := range j.ids {
			if id == transferID {
				return j
			}
		}
	}
	return nil
}

// HandleFilesJobCall keeps the copy's id in its job and folds the copy in,
// with no notice of its own: the job tells its end once.
func (m *OS) HandleFilesJobCall(msg filesJobCallMsg) tea.Cmd {
	j := m.filesJobByID(msg.job)
	if j != nil {
		early := j.earlyNotices
		j.earlyNotices = nil
		switch {
		case msg.call.Err != nil:
			j.failed[msg.call.Name] = transferCallFailed(msg.call)
		case msg.call.Row != nil:
			id := msg.call.Row.ID
			j.ids[msg.call.Name] = id
			if i := m.transferRowIndex(id); i >= 0 && transferEnded(m.transfers.rows[i].State) {
				if len(j.names) == 1 && (j.move || m.transfers.rows[i].Kind != "dir" || slices.Contains(early, id)) {
					j.noticed = true
				}
				m.transfersChanged()
				return m.filesJobMaybeEnded(j)
			}
		}
	}
	msg.call.Quiet = true
	cmd := m.applyTransferCall(msg.call)
	return batchCmds(cmd, m.filesJobMaybeEnded(j))
}

func (m *OS) filesJobRows(j *filesJob) (rows []session.TransferRow, ok bool) {
	ok = true
	for _, name := range j.names {
		id, started := j.ids[name]
		if !started {
			if _, failed := j.failed[name]; !failed {
				ok = false
			}
			continue
		}
		if i := m.transferRowIndex(id); i >= 0 {
			rows = append(rows, m.transfers.rows[i])
		} else {
			ok = false
		}
	}
	return rows, ok
}

func (m *OS) filesJobMaybeEnded(j *filesJob) tea.Cmd {
	if j == nil || j.noticed {
		return nil
	}
	rows, all := m.filesJobRows(j)
	if !all {
		return nil
	}
	for _, r := range rows {
		if !transferEnded(r.State) {
			return nil
		}
	}
	j.noticed = true
	if len(j.names) == 1 && len(rows) == 1 && rows[0].Kind == "dir" && !j.move {
		m.transferEndNotice(rows[0])
		return nil
	}
	done, whole, skipped, checked := 0, 0, 0, true
	partial := false
	noun := "file"
	folderConflict, folderFailed := false, false
	var why string
	for _, r := range rows {
		if r.Kind == "dir" && !j.move {
			noun = "item"
			folderConflict = folderConflict || r.ConflictsSkipped > 0 || r.ConflictsLeft > 0
			folderFailed = folderFailed || r.State == "failed"
		}
		switch r.State {
		case "done":
			whole++
			partial = partial || filesCopyResult(r) == "partial"
			copied, left := transferCounts(r)
			skipped += left
			if copied > 0 || left == 0 {
				done++
				checked = checked && r.Verified
			}
		case "failed":
			if why == "" {
				why = transferFailedText(r)
			}
		}
	}
	for _, text := range j.failed {
		if why == "" {
			why = text
		}
	}
	if !partial && (folderFailed || folderConflict && why != "") {
		why += " Check the destination."
	}
	verb := "Copied"
	if j.move {
		verb = "Moved"
	}
	place := transferPlace(j.dstHost)
	d := m.Settings.NotificationDuration
	some := ""
	if skipped > 0 {
		some = skippedSomeText(skipped)
	}
	switch {
	case partial:
		text := "TUIOS did not copy all items. Check the destination."
		m.ShowNotification(strings.TrimSpace(text+" "+why), "warning", d*2)
	case whole == len(j.names) && done == 0:
		what := countOf(skipped, "file")
		if len(j.names) == 1 && skipped == 1 {
			what = printableTitle(j.names[0])
		}
		m.ShowNotification(skippedAllText(what, skipped, place), "info", d)
	case whole == len(j.names):
		text := verb + " " + countOf(done, noun) + " to " + place + "."
		if folderConflict {
			m.ShowNotification(text+some+" Check the destination.", "warning", d*2)
			break
		}
		if checked {
			text += " Checked."
		}
		m.ShowNotification(text+some, "success", d)
	case done > 0:
		m.ShowNotification(verb+" "+strconv.Itoa(done)+" of "+countOf(len(j.names), noun)+" to "+place+"."+some+" "+why, "warning", d*2)
	case some != "":
		m.ShowNotification(strings.TrimSpace(some+" "+why), "warning", d*2)
	case why != "":
		m.ShowNotification(why, "error", d*2)
	}
	return nil
}

type filesCopyJob struct {
	job  *filesJob
	rows []session.TransferRow
}

func (m *OS) filesCopyJobs() []filesCopyJob {
	var out []filesCopyJob
	taken := map[string]bool{}
	for _i := len(m.explorer.jobs) - 1; _i >= 0; _i-- {
		job := m.explorer.jobs[_i]
		rows, _ := m.filesJobRows(job)
		if len(rows) == 0 {
			continue
		}
		for _, r := range rows {
			taken[r.ID] = true
		}
		out = append(out, filesCopyJob{job: job, rows: rows})
	}
	for _, r := range m.transfers.rows {
		if !taken[r.ID] {
			out = append(out, filesCopyJob{rows: []session.TransferRow{r}})
		}
	}
	return out
}

func filesCopyResult(r session.TransferRow) string {
	if r.State != "done" {
		return r.State
	}
	if r.Denied > 0 || r.Skipped > 0 || r.FailedFiles > 0 {
		return "partial"
	}
	copied, skipped := transferCounts(r)
	if copied == 0 && skipped > 0 {
		return "skipped"
	}
	if r.ConflictsSkipped > 0 || r.ConflictsLeft > 0 {
		return "partial"
	}
	return "done"
}

func (g filesCopyJob) state() string {
	has := map[string]bool{}
	if g.job != nil && len(g.job.failed) > 0 {
		has["failed"] = true
	}
	pending := len(g.rows) == 0 || g.job != nil && len(g.rows) < len(g.job.names)
	different := false
	for _, r := range g.rows {
		pending = pending || !transferEnded(r.State)
		different = different || r.ConflictsSkipped > 0 || r.ConflictsLeft > 0
		has[filesCopyResult(r)] = true
	}
	for _, s := range []string{"conflict", "running", "verifying", "paused", "waiting", "queued", "failed", "cancelled"} {
		if has[s] {
			switch s {
			case "conflict":
				return "asks"
			case "verifying":
				return "running"
			}
			return s
		}
	}
	if pending {
		return "pending"
	}
	if has["partial"] || different && has["done"] {
		return "partial"
	}
	if has["skipped"] && !has["done"] {
		return "skipped"
	}
	return "done"
}

func (g filesCopyJob) doneText() string {
	copied, skipped := 0, 0
	checked := true
	for _, r := range g.rows {
		c, s := transferCounts(r)
		skipped += s
		if c > 0 || s == 0 {
			copied++
			checked = checked && r.Verified
		}
	}
	text := "done"
	if checked {
		text += ", checked"
	}
	if g.job != nil && len(g.rows) > 1 {
		text = countOf(copied, "file") + " " + text
	}
	switch {
	case skipped == 0:
		return text
	case copied > 0:
		return text + ", " + strconv.Itoa(skipped) + " skipped"
	case skipped == 1:
		return "skipped"
	}
	return strconv.Itoa(skipped) + " skipped"
}

func (g filesCopyJob) relay() *session.TransferRelay {
	for _, r := range g.rows {
		if r.Relay != nil && (r.State == "running" || r.State == "verifying") {
			return r.Relay
		}
	}
	return nil
}

func (g filesCopyJob) totals() (done, size int64, rate float64, left time.Duration) {
	for _, r := range g.rows {
		done += r.Done
		size += r.Size
		if !transferEnded(r.State) {
			rate += r.Rate
		}
	}
	if rate > 0 && size > done {
		left = time.Duration(float64(size-done) / rate * float64(time.Second))
	}
	return done, size, rate, left
}

func (m *OS) filesCopiesSummary() string {
	n, rate := 0, 0.0
	for _, r := range m.transfers.rows {
		if !transferEnded(r.State) {
			n++
			rate += r.Rate
		}
	}
	if n == 0 {
		return ""
	}
	text := "1 copy"
	if n != 1 {
		text = strconv.Itoa(n) + " copies"
	}
	if rate > 0 {
		text += " · " + units.Bytes(int64(rate)) + "/s"
	}
	return text
}

func filesBar(c *ckCanvas, pal *chromekit.Palette, x, y, cells int, pct float64, ink color.Color) int {
	full, half, dot := "━", "╸", "·"
	if chromekit.UseASCII() {
		full, half, dot = "=", "-", "."
	}
	pct = max(min(pct, 100), 0)
	n := int(pct * float64(cells) / 100)
	part := pct*float64(cells)/100 - float64(n)
	fill := strings.Repeat(full, n)
	left := cells - n
	if part >= 0.5 && left > 0 {
		fill += half
		left--
	} else if n == 0 && pct > 0 && left > 0 {
		fill += half
		left--
	}
	rests := strings.Repeat(dot, left)
	return c.text(x, y, x+cells, ckSeg{t: fill, fg: ink}, ckSeg{t: rests, fg: pal.FgMute})
}

type filesCopyHit struct {
	y, x0, x1 int
	what      string
	group     int
}

func (m *OS) filesCopiesRows(h int) int {
	if !m.transfersShown() || len(m.transfers.rows) == 0 {
		return 0
	}
	n := 1
	for _, g := range m.filesCopyJobs() {
		n++
		if g.job != nil && m.explorer.jobOpen[g.job.id] && len(g.rows) > 1 {
			n += len(g.rows)
		}
		if g.relay() != nil {
			n++
		}
	}
	return min(n, max(h/3, 3))
}

func (m *OS) drawFilesCopies(c *ckCanvas, pal *chromekit.Palette, y, w, rows, top int) {
	e := &m.explorer
	e.copyHits = e.copyHits[:0]
	c.fill(0, y, w, rows, ckColor(pal.Panel))
	groups := m.filesCopyJobs()
	counts := map[string]int{}
	for _, g := range groups {
		counts[g.state()]++
	}
	x := c.text(1, y, w-1, ckSeg{t: "Copies", fg: pal.Fg, attrs: ckBold})
	first := true
	for _, s := range []string{"running", "paused", "asks", "waiting", "queued", "pending", "failed", "cancelled", "partial", "skipped", "done"} {
		if counts[s] == 0 {
			continue
		}
		sep := "   "
		if !first {
			sep = "  ·  "
		}
		first = false
		ink := pal.FgDim
		if s == "running" {
			ink = pal.AccentBright
		}
		x = c.text(x, y, w-1, ckSeg{t: sep, fg: pal.FgMute}, ckSeg{t: strconv.Itoa(counts[s]) + " " + s, fg: ink})
	}
	ry := y + 1
	barW := min(max(w/5, 10), 32)
	barX := max(w-1-barW-62, w/3)
	for gi, g := range groups {
		if ry >= y+rows {
			break
		}
		m.drawFilesCopyGroup(c, pal, g, gi, ry, w, barW, top)
		ry++
		if r := g.relay(); r != nil && ry < y+rows {
			host := printableTitle(r.Host)
			text := federation.RelaySentence(host, r.Via)
			if advice := " " + federation.RelayAdvice(host); ansi.StringWidth(text+advice) <= w-5 {
				text += advice
			}
			c.text(4, ry, w-1, ckSeg{t: text, fg: pal.FgDim})
			ry++
		}
		if g.job == nil || !e.jobOpen[g.job.id] || len(g.rows) < 2 {
			continue
		}
		for _, r := range g.rows {
			if ry >= y+rows {
				break
			}
			m.drawFilesCopyFile(c, pal, r, ry, w, barX, barW)
			ry++
		}
	}
}

func (m *OS) drawFilesCopyGroup(c *ckCanvas, pal *chromekit.Palette, g filesCopyJob, gi, y, w, barW, top int) {
	e := &m.explorer
	state := g.state()
	glyph, ink := filesStateGlyph(state, pal)
	srcHost, srcDir, dstHost, dstDir := "", "", "", ""
	if g.job != nil {
		srcHost, srcDir, dstHost, dstDir = g.job.srcHost, g.job.srcDir, g.job.dstHost, g.job.dstDir
	} else {
		r := g.rows[0]
		srcHost, srcDir, dstHost, dstDir = r.Src.Host, r.Src.Path, r.Dst.Host, r.Dst.Path
	}
	var controls []ckSeg
	pauseWord := "pause"
	if state == "paused" || state == "waiting" {
		pauseWord = "go on"
	}
	switch state {
	case "running", "paused", "asks", "queued", "waiting":
		controls = []ckSeg{{t: pauseWord, fg: pal.AccentBright}, {t: "   "}, {t: "cancel", fg: pal.AccentBright}}
	}
	cw := ckWidth(controls...)
	right := w - 1
	if cw > 0 {
		cx := right - cw
		c.text(cx, y, right, controls...)
		e.copyHits = append(e.copyHits,
			filesCopyHit{y: top + y, x0: cx, x1: cx + ansi.StringWidth(pauseWord), what: "pause", group: gi},
			filesCopyHit{y: top + y, x0: right - len("cancel"), x1: right, what: "cancel", group: gi})
		right = cx - 3
	}
	done, size, rate, left := g.totals()
	pct := 0.0
	if size > 0 {
		pct = float64(done) * 100 / float64(size)
	}
	var tail []ckSeg
	switch state {
	case "running":
		percent := strconv.Itoa(int(pct)) + "%"
		speed := ""
		if rate > 0 {
			speed = "  " + units.Bytes(int64(rate)) + "/s"
		}
		detail := "  " + units.Bytes(done) + " of " + units.Bytes(size) + speed
		if left > 0 {
			detail += " · " + units.Duration(left) + " left"
		}
		if right-ansi.StringWidth(percent+detail)-barW < 30 {
			detail = speed
		}
		tail = []ckSeg{{t: percent, fg: pal.AccentBright, attrs: ckBold}, {t: detail, fg: pal.FgDim}}
	case "paused":
		tail = []ckSeg{{t: strconv.Itoa(int(pct)) + "%", fg: pal.Warning}, {t: "  paused", fg: pal.FgDim}}
	case "asks":
		name := g.rows[0].Name
		reason := " is there and is different"
		for _, r := range g.rows {
			if r.State == "conflict" {
				name = r.Name
				if len(r.Conflicts) > 0 && r.Conflicts[0].Protected {
					reason = " needs your permission"
					break
				}
			}
		}
		tail = []ckSeg{{t: printableTitle(name) + reason, fg: pal.Warning}}
	case "waiting":
		tail = []ckSeg{{t: "Waiting to reconnect", fg: pal.Warning}}
	case "queued":
		tail = []ckSeg{{t: "Queued", fg: pal.FgDim}}
	case "cancelled", "pending", "partial", "skipped":
		tail = []ckSeg{{t: state, fg: ink}}
	case "done":
		tail = []ckSeg{{t: g.doneText(), fg: pal.Success}}
	case "failed":
		tail = []ckSeg{{t: "stopped", fg: pal.Warn}}
	}
	tw := ckWidth(tail...)
	c.textR(right, y, tail...)
	right -= tw + 2
	if state == "running" || state == "paused" {
		barInk := pal.Accent
		if state == "paused" {
			barInk = pal.Warning
		}
		barW = min(barW, max(4, right-24))
		bx := right - barW
		filesBar(c, pal, bx, y, barW, pct, barInk)
		right = bx - 2
	}
	if right <= 3 {
		return
	}
	x := c.text(1, y, right, ckSeg{t: glyph + " ", fg: ink})
	src := printableTitle(m.filesShortOn(srcHost, srcDir))
	dst := printableTitle(m.filesShortOn(dstHost, dstDir))
	route := []ckSeg{
		{t: transferPlaceShort(srcHost), fg: pal.Fg, attrs: ckBold}, {fg: pal.FgDim},
		{t: " " + transferArrow() + " ", fg: pal.FgMute},
		{t: transferPlaceShort(dstHost), fg: pal.Fg, attrs: ckBold}, {fg: pal.FgDim},
	}
	room := right - x - ckWidth(route...)
	if room < ansi.StringWidth(path.Base(src))+2 {
		route = []ckSeg{{t: filesCopyPath(src, right-x), fg: pal.Fg}}
	} else {
		srcW := room - 1
		if room >= ansi.StringWidth(path.Base(src))+ansi.StringWidth(path.Base(dst))+4 {
			srcW = max(ansi.StringWidth(path.Base(src))+1, min(room/2-1, room-3-ansi.StringWidth(path.Base(dst))))
			route[4].t = ":" + filesCopyPath(dst, room-2-min(srcW, ansi.StringWidth(src)))
		}
		route[1].t = ":" + filesCopyPath(src, srcW)
	}
	end := c.text(x, y, right, route...)
	e.copyHits = append(e.copyHits, filesCopyHit{y: top + y, x0: 0, x1: end, what: "open", group: gi})
}

func filesCopyPath(s string, width int) string {
	full := ansi.StringWidth(s)
	if full <= width {
		return s
	}
	dots := chromekit.Ellipsis()
	keep := width - ansi.StringWidth(dots)
	if keep <= 0 {
		return ansi.Truncate(dots, width, "")
	}
	head := min(keep/2, max(0, keep-ansi.StringWidth(path.Base(s))-1))
	tail := ansi.TruncateLeft(s, full-keep+head, "")
	if ansi.StringWidth(tail) > keep {
		tail = ansi.TruncateLeft(s, full-keep+1, "")
	}
	return ansi.Truncate(s, keep-ansi.StringWidth(tail), "") + dots + tail
}

func (m *OS) drawFilesCopyFile(c *ckCanvas, pal *chromekit.Palette, r session.TransferRow, y, w, barX, barW int) {
	result := filesCopyResult(r)
	state, nameInk := result, pal.Fg
	switch state {
	case "running", "verifying":
		state = "running"
	case "done", "paused", "partial", "skipped":
	case "failed", "cancelled":
		nameInk = pal.FgDim
	default:
		state, nameInk = "queued", pal.FgDim
	}
	glyph, ink := filesStateGlyph(state, pal)

	size := units.Bytes(r.Size)
	if r.State == "running" || r.State == "paused" {
		size = units.Bytes(r.Done) + " of " + units.Bytes(r.Size)
	}
	end := barX - 2
	if end-ansi.StringWidth(size) >= 18 {
		end = c.textR(end, y, ckSeg{t: size, fg: pal.FgMute}) - 2
	}
	x := c.text(4, y, end, ckSeg{t: glyph + " ", fg: ink})
	if x < end {
		c.text(x, y, end, ckSeg{t: filesCopyPath(printableTitle(r.Name), end-x), fg: nameInk})
	}
	switch result {
	case "partial", "skipped":
		c.textR(w-1, y, ckSeg{t: state, fg: ink})
	case "done":
		t := "done"
		if r.Verified {
			t = "sha256 matches"
		}
		c.textR(w-1, y, ckSeg{t: t, fg: pal.Success})
	case "running", "verifying":
		pct := float64(transferPercent(r.Done, r.Size))
		filesBar(c, pal, barX, y, barW, pct, pal.Accent)
		if r.Rate > 0 {
			c.textR(w-1, y, ckSeg{t: units.Bytes(int64(r.Rate)) + "/s", fg: pal.FgDim})
		}
	case "paused":
		filesBar(c, pal, barX, y, barW, float64(transferPercent(r.Done, r.Size)), pal.Warning)
		c.textR(w-1, y, ckSeg{t: "paused", fg: pal.FgDim})
	case "failed":
		c.textR(w-1, y, ckSeg{t: "stopped", fg: pal.Warn})
	case "cancelled":
		c.textR(w-1, y, ckSeg{t: "cancelled", fg: pal.FgDim})
	default:
		c.textR(w-1, y, ckSeg{t: "waits", fg: pal.FgMute})
	}
}

func (m *OS) filesCopyPress(i int) tea.Cmd {
	e := &m.explorer
	if i < len(e.copyHits) {
		h := e.copyHits[i]
		groups := m.filesCopyJobs()
		if h.group >= len(groups) {
			return nil
		}
		g := groups[h.group]
		e.gen++
		switch h.what {
		case "open":
			if g.job != nil {
				e.jobOpen[g.job.id] = !e.jobOpen[g.job.id]
			}
			return nil
		case "pause", "cancel":
			verb := "transfer-cancel"
			if h.what == "pause" {
				verb = "transfer-pause"
				if s := g.state(); s == "paused" || s == "waiting" {
					verb = "transfer-resume"
				}
			}
			var cmds []tea.Cmd
			for _, r := range g.rows {
				if !transferEnded(r.State) {
					cmds = append(cmds, m.transferCallCmd(verb, r.Name, map[string]any{"id": r.ID}))
				}
			}
			return tea.Sequence(cmds...)
		}
	}
	return nil
}

func filesStateGlyph(state string, pal *chromekit.Palette) (string, color.Color) {
	glyph, ascii, ink := "▸", ">", pal.AccentBright
	switch state {
	case "paused":
		glyph, ascii, ink = "‖", "=", pal.Warning
	case "asks":
		glyph, ascii, ink = "?", "?", pal.Warning
	case "queued", "waiting", "skipped", "pending":
		glyph, ascii, ink = "·", ".", pal.FgDim
	case "partial":
		glyph, ascii, ink = "!", "!", pal.Warning
	case "done":
		glyph, ascii, ink = "✓", "+", pal.Success
	case "failed":
		glyph, ascii, ink = "✕", "x", pal.Warn
	case "cancelled":
		glyph, ascii, ink = "✕", "x", pal.FgDim
	}
	if chromekit.UseASCII() {
		return ascii, ink
	}
	return glyph, ink
}
