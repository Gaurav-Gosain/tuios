package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"image/color"
	"io"
	"os"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"charm.land/lipgloss/v2"
	"github.com/Gaurav-Gosain/tuios/internal/chromekit"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/overlay"
	"github.com/Gaurav-Gosain/tuios/internal/plural"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/theme"
	"github.com/Gaurav-Gosain/tuios/internal/units"
	"github.com/charmbracelet/colorprofile"
	"golang.org/x/term"
)

type copyRow struct {
	Move             bool `json:"move"`
	progressAt       time.Time
	ID               string                 `json:"id"`
	Name             string                 `json:"name"`
	Src              session.Endpoint       `json:"src"`
	Dst              session.Endpoint       `json:"dst"`
	Final            string                 `json:"final"`
	Target           string                 `json:"target"`
	Kind             string                 `json:"kind"`
	State            string                 `json:"state"`
	Size             int64                  `json:"size"`
	Done             int64                  `json:"done"`
	Wire             int64                  `json:"wire"`
	Rate             float64                `json:"rate"`
	ETAms            int64                  `json:"eta_ms"`
	Files            int                    `json:"files"`
	FilesDone        int                    `json:"files_done"`
	Current          string                 `json:"current"`
	CurrentDone      int64                  `json:"current_done"`
	CurrentSize      int64                  `json:"current_size"`
	Error            string                 `json:"error"`
	Code             string                 `json:"code"`
	SHA256           string                 `json:"sha256"`
	Verified         bool                   `json:"verified"`
	RetryInMs        int64                  `json:"retry_in_ms"`
	Skipped          int                    `json:"skipped"`
	SkippedItems     []session.SkippedItem  `json:"skipped_items"`
	Denied           int                    `json:"denied"`
	Same             int                    `json:"same"`
	ConflictsSkipped int                    `json:"conflicts_skipped"`
	ConflictsLeft    int                    `json:"conflicts_left"`
	Conflicts        []session.ConflictItem `json:"conflicts"`
	ConflictCount    int                    `json:"conflict_count"`
	FailedFiles      int                    `json:"failed_files"`
	Created          int64                  `json:"created"`
	Pane             string                 `json:"pane"`
	Relay            *session.TransferRelay `json:"relay"`
}

const copyQuietAfter = 3 * time.Second

func (r *copyRow) progressNote() string {
	if r.State != "running" || r.host() == "" || r.progressAt.IsZero() {
		return ""
	}
	if d := time.Since(r.progressAt); d >= copyQuietAfter {
		return fmt.Sprintf("No progress for %d seconds. The copy is still running.", int(d.Seconds()))
	}
	return ""
}

func (r *copyRow) ended() bool {
	return r.State == "done" || r.State == "failed" || r.State == "cancelled"
}

func (r *copyRow) shownName() string { return shown(r.Name) }

func (r *copyRow) shownWhere() string { return shown(r.where()) }

func (r *copyRow) where() string {
	p := r.Final
	if p == "" {
		p = r.Target
	}
	if p == "" {
		p = r.Dst.Path
	}
	if r.Dst.Host == "" {
		return p
	}
	return r.Dst.Host + ":" + p
}

func (r *copyRow) host() string {
	if r.Src.Host != "" {
		return r.Src.Host
	}
	return r.Dst.Host
}

const (
	exitCopyFailed    = 1
	exitCopyUsage     = 2
	exitCopyPartial   = 3
	exitCopyRefused   = 4
	exitCopyNoHost    = 5
	exitCopyCheck     = 6
	exitCopyCancelled = 130
)

func exitForCode(code string) int {
	switch code {
	case session.ErrVerbForbidden, session.ErrVerbHeld, session.ErrVerbStaleHold:
		return exitCopyRefused
	case session.ErrVerbHostUnreachable, session.ErrVerbHostRefused:
		return exitCopyNoHost
	case session.ErrVerbHashMismatch, session.ErrVerbSourceChanged:
		return exitCopyCheck
	case session.ErrVerbUnknownHost, session.ErrVerbInvalidParams:
		return exitCopyUsage
	}
	return exitCopyFailed
}

func rowExit(r *copyRow, explicit bool) int {
	switch r.State {
	case "done":
		if r.Skipped > 0 || r.Denied > 0 || r.ConflictsLeft > 0 || (!explicit && r.ConflictsSkipped > 0) {
			return exitCopyPartial
		}
		return 0
	case "cancelled":
		return exitCopyCancelled
	}
	return exitForCode(r.Code)
}

func worseExit(a, b int) int {
	rank := func(c int) int {
		switch c {
		case 0:
			return 0
		case exitCopyPartial:
			return 1
		case exitCopyCancelled:
			return 3
		}
		return 2
	}
	if rank(b) > rank(a) {
		return b
	}
	return a
}

type copyOutput int

const (
	outTerminal copyOutput = iota
	outPlain
	outJSON
	outQuiet
)

type follower struct {
	ctl      *session.VerbClient
	dial     func() (*session.VerbClient, error)
	ids      []string
	rows     map[string]*copyRow
	lost     map[string]error
	away     time.Time
	heard    time.Time
	out      copyOutput
	stdout   io.Writer
	stderr   io.Writer
	explicit bool
	files    map[string][]fileNote
	ask      func(r *copyRow) bool

	mu        sync.Mutex
	events    chan json.RawMessage
	polling   bool
	drawn     int
	lastDraw  time.Time
	lastPlain map[string]time.Time
	lastState map[string]string
	lastJSON  map[string]time.Time
	asked     map[string]bool
	said      map[string]bool
	ratesEMA  map[string]float64
	screen    sync.Mutex
	paused    atomic.Bool
	pal       *chromekit.Palette
	width     int
	status    *transferStatus
}

type fileNote struct {
	rel, state, code, msg string
}

func newFollower(ctl *session.VerbClient, out copyOutput, explicit bool) *follower {
	f := &follower{
		ctl: ctl, dial: dialVerb, rows: map[string]*copyRow{}, lost: map[string]error{}, out: out, explicit: explicit,
		stdout: os.Stdout, stderr: os.Stderr,
		files: map[string][]fileNote{}, lastPlain: map[string]time.Time{}, lastState: map[string]string{},
		lastJSON: map[string]time.Time{}, asked: map[string]bool{}, said: map[string]bool{}, ratesEMA: map[string]float64{},
		events: make(chan json.RawMessage, 256), width: 80, status: newTransferStatus(),
	}
	if out == outTerminal || out == outPlain {
		p := colorprofile.Detect(os.Stderr, os.Environ())
		theme.SetColorProfile(p)
		f.pal = theme.UIPtr()
		f.stderr = &colorprofile.Writer{Forward: os.Stderr, Profile: p}
		if w, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && w > 20 {
			f.width = w
		}
	}
	return f
}

func (f *follower) subscribe() {
	ev, err := dialVerb()
	if err == nil {
		_, err = ev.Call("subscribe", map[string]any{"types": []string{"transfer", "transfer-progress", "transfer-file"}})
	}
	if err != nil {
		if ev != nil {
			_ = ev.Close()
		}
		f.polling = true
		return
	}
	go func() {
		defer func() { _ = ev.Close() }()
		for {
			line, err := ev.ReadEventLine(0)
			if err != nil {
				close(f.events)
				return
			}
			f.events <- json.RawMessage(line)
		}
	}()
}

func (f *follower) add(r *copyRow) {
	f.mu.Lock()
	r.progressAt = time.Now()
	f.ids = append(f.ids, r.ID)
	f.rows[r.ID] = r
	f.mu.Unlock()
	if f.out == outJSON {
		f.emit(map[string]any{"event": "started", "id": r.ID, "src": r.Src, "dst": r.Dst, "files": r.Files, "bytes": r.Size})
	}
}

func (f *follower) emit(v map[string]any) {
	line, _ := jsonx.Marshal(v)
	_, _ = fmt.Fprintln(f.stdout, jsonSafe(string(line)))
}

func jsonSafe(line string) string {
	if !strings.ContainsFunc(line, func(r rune) bool { return r == 0x7f || (r >= 0x80 && r <= 0x9f) }) {
		return line
	}
	var b strings.Builder
	for _, r := range line {
		if r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			fmt.Fprintf(&b, `\u%04x`, r)
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func shown(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r == utf8.RuneError || unsafeRune(r) }) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n <= 1:
			fmt.Fprintf(&b, `\x%02x`, s[i])
		case r < 0x80 && unsafeRune(r):
			fmt.Fprintf(&b, `\x%02x`, r)
		case unsafeRune(r):
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteString(s[i : i+n])
		}
		i += n
	}
	return b.String()
}

func unsafeRune(r rune) bool {
	switch {
	case r < 0x20, r >= 0x7f && r <= 0x9f:
		return true
	case r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069, r == 0x200e, r == 0x200f, r == 0x061c:
		return true
	}
	return false
}

func (f *follower) allEnded() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.ids {
		if !f.rows[id].ended() && f.lost[id] == nil {
			return false
		}
	}
	return true
}

func (f *follower) event(line json.RawMessage) {
	var ev struct {
		Type     string                `json:"type"`
		Transfer *copyRow              `json:"transfer"`
		File     *session.TransferFile `json:"file"`
	}
	if jsonx.Unmarshal(line, &ev) != nil {
		return
	}
	switch {
	case ev.Transfer != nil:
		f.update(ev.Transfer)
	case ev.File != nil:
		f.mu.Lock()
		_, mine := f.rows[ev.File.ID]
		if mine && ev.File.State != "done" && ev.File.State != "same" {
			if len(f.files[ev.File.ID]) < 1000 {
				f.files[ev.File.ID] = append(f.files[ev.File.ID], fileNote{ev.File.Rel, ev.File.State, ev.File.Code, ev.File.Error})
			}
		}
		f.mu.Unlock()
		if mine && f.out == outJSON {
			v := map[string]any{"event": "file", "id": ev.File.ID, "rel": ev.File.Rel, "state": ev.File.State}
			if ev.File.SHA256 != "" {
				v["sha256"] = ev.File.SHA256
			}
			if ev.File.Code != "" {
				v["code"] = ev.File.Code
			}
			f.emit(v)
		}
	}
}

func (f *follower) update(r *copyRow) {
	f.mu.Lock()
	old, mine := f.rows[r.ID]
	if !mine || (old.ended() && !r.ended()) {
		f.mu.Unlock()
		return
	}
	f.heard = time.Now()
	if old.State == r.State && old.Done == r.Done && old.Wire == r.Wire &&
		old.FilesDone == r.FilesDone && old.Current == r.Current && old.CurrentDone == r.CurrentDone {
		r.progressAt = old.progressAt
	} else {
		r.progressAt = f.heard
	}
	if len(old.Conflicts) > 0 && old.Conflicts[0].Protected && (r.State != "conflict" || len(r.Conflicts) == 0 || r.Conflicts[0].Path != old.Conflicts[0].Path) {
		delete(f.asked, r.ID+"\x00"+old.Conflicts[0].Rel)
	}
	f.rows[r.ID] = r
	was := f.lastState[r.ID]
	f.lastState[r.ID] = r.State
	if r.Rate > 0 {
		if e := f.ratesEMA[r.ID]; e > 0 {
			f.ratesEMA[r.ID] = e*0.7 + r.Rate*0.3
		} else {
			f.ratesEMA[r.ID] = r.Rate
		}
	}
	f.mu.Unlock()
	switch f.out {
	case outJSON:
		f.jsonRow(r, was)
	case outPlain:
		f.plainRow(r, was)
	}
}

func (f *follower) jsonRow(r *copyRow, was string) {
	switch {
	case r.State != was && r.State == "waiting":
		f.emit(map[string]any{"event": "waiting", "id": r.ID, "host": r.host(), "retry_in_ms": r.RetryInMs, "message": r.Error})
	case r.State != was && r.State == "conflict":
		for _, c := range r.Conflicts {
			f.emit(map[string]any{"event": "conflict", "id": r.ID, "rel": c.Rel, "path": c.Path, "src_size": c.SrcSize, "src_mtime": c.SrcMTime, "dst_size": c.DstSize, "dst_mtime": c.DstMTime})
		}
	case r.State == "done":
		if was == "done" {
			return
		}
		f.emit(withRelay(r, map[string]any{"event": "done", "id": r.ID, "dst": r.where(), "files": r.Files, "files_done": r.FilesDone, "bytes": r.Size, "wire_bytes": r.Wire, "same": r.Same, "conflicts_skipped": r.ConflictsSkipped, "conflicts_left": r.ConflictsLeft, "skipped": r.Skipped, "denied": r.Denied, "verified": r.Verified, "sha256": r.SHA256, "exit": rowExit(r, f.explicit)}))
		return
	case r.State == "failed" || r.State == "cancelled":
		if was == r.State {
			return
		}
		f.emit(map[string]any{"event": r.State, "id": r.ID, "code": r.Code, "message": r.Error, "exit": rowExit(r, f.explicit)})
		return
	}
	if r.State == "running" || r.State == "verifying" {
		f.mu.Lock()
		due := time.Since(f.lastJSON[r.ID]) >= 250*time.Millisecond
		if due {
			f.lastJSON[r.ID] = time.Now()
		}
		f.mu.Unlock()
		if due {
			ev := map[string]any{"event": "progress", "id": r.ID, "state": r.State, "done": r.Done, "size": r.Size, "rate": r.Rate, "eta_ms": r.ETAms, "files": r.Files, "files_done": r.FilesDone, "current": r.Current, "wire_bytes": r.Wire}
			if note := r.progressNote(); note != "" {
				ev["message"] = note
				ev["rate"], ev["eta_ms"] = 0, 0
			}
			f.emit(withRelay(r, ev))
		}
	}
}

func withRelay(r *copyRow, ev map[string]any) map[string]any {
	if r.Relay != nil {
		ev["relay"] = r.Relay
	}
	return ev
}

func (f *follower) sayRelay(r *copyRow, said bool) {
	if r.Relay == nil || said {
		return
	}
	for _, l := range relayNote(r, 0) {
		_, _ = fmt.Fprintln(f.stderr, l)
	}
}

func (f *follower) plainRow(r *copyRow, was string) {
	if r.State != was && !r.ended() && r.State != "queued" && r.State != "verifying" {
		f.mu.Lock()
		key := r.ID + "\x00" + r.State
		said := r.State == "running" && f.said[key]
		f.said[key] = true
		f.mu.Unlock()
		if !said {
			_, _ = fmt.Fprintf(f.stderr, "%s: %s\n", r.shownName(), stateWords(r))
		}
	}
	if r.State == "running" && r.Relay != nil {
		f.mu.Lock()
		said := f.said[r.ID+"\x00relay"]
		f.said[r.ID+"\x00relay"] = true
		f.mu.Unlock()
		f.sayRelay(r, said)
	}
	if r.State == "running" {
		f.mu.Lock()
		note := r.progressNote()
		due := time.Since(f.lastPlain[r.ID]) >= 10*time.Second || (note != "" && !f.lastPlain[r.ID].After(r.progressAt))
		if due {
			f.lastPlain[r.ID] = time.Now()
		}
		f.mu.Unlock()
		if due && note != "" {
			_, _ = fmt.Fprintf(f.stderr, "%s: %s\n", r.shownName(), note)
		} else if due && r.Size > 0 {
			_, _ = fmt.Fprintf(f.stderr, "%s: %s of %s (%d%%)%s\n", r.shownName(), units.Bytes(r.Done), units.Bytes(r.Size), percent(r.Done, r.Size), f.rateText(r))
		}
	}
}

func stateWords(r *copyRow) string {
	switch r.State {
	case "queued":
		return "waits for its turn"
	case "running":
		return "copies"
	case "verifying":
		return "checks"
	case "waiting":
		if h := r.host(); h != "" {
			return h + " is not reachable. The copy continues when it comes back."
		}
		return "waits"
	case "paused":
		return "is paused. Resume it with: tuios transfers resume " + r.ID
	case "conflict":
		n := r.ConflictCount
		return fmt.Sprintf("waits for an answer about %d %s that %s there and %s", n, plural.Word(n, "file", "files"), plural.Word(n, "is", "are"), plural.Word(n, "differs", "differ"))
	}
	return r.State
}

func (f *follower) rateText(r *copyRow) string {
	f.mu.Lock()
	rate := f.ratesEMA[r.ID]
	f.mu.Unlock()
	if rate <= 0 {
		return ""
	}
	s := ", " + units.Bytes(int64(rate)) + "/s"
	if r.ETAms > 0 && rate > 0 {
		left := time.Duration(float64(r.Size-r.Done)/rate) * time.Second
		s += ", " + units.Duration(left) + " left"
	}
	return s
}

func (f *follower) run(stop <-chan struct{}) {
	defer f.reportStatus(true)
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	poll := time.NewTicker(500 * time.Millisecond)
	defer poll.Stop()
	f.refresh()
	for !f.allEnded() {
		f.answerConflicts()
		select {
		case line, ok := <-f.events:
			if !ok {
				f.polling = true
				f.events = nil
				f.refresh()
				continue
			}
			f.event(line)
		case <-poll.C:
			if f.polling || f.quiet() {
				f.refresh()
			}
		case <-tick.C:
			f.draw(false)
			f.reportStatus(false)
		case <-stop:
			return
		}
	}
	for {
		select {
		case line, ok := <-f.events:
			if !ok {
				f.draw(true)
				return
			}
			f.event(line)
			continue
		case <-time.After(50 * time.Millisecond):
		}
		break
	}
	f.draw(true)
}

func (f *follower) refresh() {
	f.mu.Lock()
	ids := slices.DeleteFunc(slices.Clone(f.ids), func(id string) bool { return f.rows[id].ended() || f.lost[id] != nil })
	f.mu.Unlock()
	for _, id := range ids {
		raw, err := f.ctl.Call("transfer-list", map[string]any{"id": id})
		if err != nil {
			f.noteLost(id, err)
			continue
		}
		f.away = time.Time{}
		var out struct {
			Transfers []copyRow `json:"transfers"`
		}
		if jsonx.Unmarshal(raw, &out) == nil && len(out.Transfers) == 1 {
			f.update(&out.Transfers[0])
		}
	}
}

func (f *follower) client() *session.VerbClient {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.ctl
}

func (f *follower) quiet() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return time.Since(f.heard) >= followQuiet
}

const (
	daemonAwayLimit = time.Minute
	followQuiet     = 2 * time.Second
)

func (f *follower) noteLost(id string, err error) {
	switch errCode(err) {
	case session.ErrVerbUpgradeTryAgain, session.ErrVerbTooManyConnections, session.ErrVerbBusy:
		return
	case "":
		if f.away.IsZero() {
			f.away = time.Now()
		}
		if next, dialErr := f.dial(); dialErr == nil {
			f.mu.Lock()
			_ = f.ctl.Close()
			f.ctl = next
			f.mu.Unlock()
			return
		}
		if time.Since(f.away) < daemonAwayLimit {
			return
		}
	}
	f.mu.Lock()
	f.lost[id] = err
	r := f.rows[id]
	f.mu.Unlock()
	if f.out == outJSON {
		f.emit(map[string]any{"event": "lost", "id": id, "code": errCode(err), "message": lostText(r, err), "exit": exitForCode(errCode(err))})
	}
}

func lostText(r *copyRow, err error) string {
	head := "tuios cannot follow the copy of " + r.shownName() + " to " + r.shownWhere() + " any more. "
	switch errCode(err) {
	case session.ErrVerbForbidden:
		return head + "The access of this pane changed during the copy. The copy goes on in the daemon. The person can see it with: tuios transfers"
	case session.ErrVerbNoTransfer:
		return head + "The daemon does not have this copy in its list now. Check the file at the destination, and copy it again if it is not there."
	case "":
		return head + "The daemon does not answer. Start tuios, then look for the copy with: tuios transfers"
	}
	return head + "The daemon refused the question: " + shown(err.Error())
}

func (f *follower) answerConflicts() {
	if f.ask == nil {
		return
	}
	f.mu.Lock()
	var waiting []*copyRow
	for _, id := range f.ids {
		if r := f.rows[id]; r.State == "conflict" && len(r.Conflicts) > 0 {
			key := r.ID + "\x00" + r.Conflicts[0].Rel
			if !f.asked[key] {
				f.asked[key] = true
				waiting = append(waiting, r)
			}
		}
	}
	f.mu.Unlock()
	for _, r := range waiting {
		f.pause()
		answered := f.ask(r)
		f.resume()
		if answered {
			if raw, err := f.ctl.Call("transfer-list", map[string]any{"id": r.ID}); err == nil {
				var out struct {
					Transfers []copyRow `json:"transfers"`
				}
				if jsonx.Unmarshal(raw, &out) == nil && len(out.Transfers) == 1 {
					f.update(&out.Transfers[0])
				}
			}
		}
	}
}

func (f *follower) pause() {
	f.screen.Lock()
	defer f.screen.Unlock()
	f.paused.Store(true)
	f.clear()
}

func (f *follower) resume() { f.paused.Store(false) }

func (f *follower) clear() {
	if f.out != outTerminal || f.drawn == 0 {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "\r\x1b[%dA", f.drawn)
	for range f.drawn {
		b.WriteString("\x1b[2K\n")
	}
	fmt.Fprintf(&b, "\x1b[%dA", f.drawn)
	_, _ = io.WriteString(f.stderr, b.String())
	f.drawn = 0
}

func (f *follower) draw(final bool) {
	if f.out != outTerminal {
		return
	}
	f.screen.Lock()
	defer f.screen.Unlock()
	if f.paused.Load() {
		return
	}
	if final {
		f.clear()
		return
	}
	if time.Since(f.lastDraw) < 100*time.Millisecond {
		return
	}
	f.lastDraw = time.Now()
	if w, _, err := term.GetSize(int(os.Stderr.Fd())); err == nil && w > 20 {
		f.width = w
	}
	f.mu.Lock()
	var rows []*copyRow
	waiting := 0
	for _, id := range f.ids {
		r := f.rows[id]
		if r.ended() || f.lost[id] != nil {
			continue
		}
		if len(rows) == 3 {
			waiting++
			continue
		}
		rows = append(rows, r)
	}
	f.mu.Unlock()
	var lines []string
	for _, r := range rows {
		lines = append(lines, f.block(r)...)
	}
	if waiting > 0 {
		lines = append(lines, f.dim(fmt.Sprintf("  %d more %s %s.", waiting, plural.Word(waiting, "copy", "copies"), plural.Word(waiting, "waits", "wait"))))
	}
	for i, l := range lines {
		lines[i] = overlay.Truncate(l, f.width-1)
	}
	var b strings.Builder
	if f.drawn > 0 {
		fmt.Fprintf(&b, "\r\x1b[%dA", f.drawn)
	}
	for _, l := range lines {
		b.WriteString("\x1b[2K")
		b.WriteString(l)
		b.WriteString("\n")
	}
	for i := len(lines); i < f.drawn; i++ {
		b.WriteString("\x1b[2K\n")
	}
	if extra := f.drawn - len(lines); extra > 0 {
		fmt.Fprintf(&b, "\x1b[%dA", extra)
	}
	f.drawn = len(lines)
	_, _ = io.WriteString(f.stderr, b.String())
}

func (f *follower) paint(c color.Color, s string) string {
	if c == nil {
		return lipgloss.NewStyle().Render(s)
	}
	return lipgloss.NewStyle().Foreground(c).Render(s)
}

func (f *follower) dim(s string) string { return f.paint(f.pal.FgDim, s) }

func (f *follower) block(r *copyRow) []string {
	pal := f.pal
	name := r.shownName()
	if r.Kind == "dir" {
		name += "/"
	}
	head := lipgloss.NewStyle().Bold(true).Render(name) + "  to " + r.shownWhere()
	lines := []string{head}
	barW := max(min(f.width-66, 44), 10)
	switch r.State {
	case "waiting":
		return append(lines, "  "+f.paint(pal.Warning, stateWords(r)))
	case "paused", "queued":
		return append(lines, "  "+f.dim(capitalize(stateWords(r))+"."))
	case "conflict":
		return append(lines, "  "+f.paint(pal.Warning, capitalize(stateWords(r))+"."))
	}
	if note := r.progressNote(); note != "" {
		lines = append(lines, "  "+f.paint(pal.Warning, note))
	}
	if r.Kind == "dir" {
		now := ""
		if r.Current != "" {
			now = "  now: " + shown(r.Current)
		}
		lines = append(lines, "  "+fmt.Sprintf("%s of %s files", commas(r.FilesDone), commas(r.Files))+f.dim(now))
		if r.CurrentSize > 0 {
			lines = append(lines, "  "+f.dim("file ")+" "+f.bar(r.CurrentDone, r.CurrentSize, barW)+fmt.Sprintf("  %3d%%  %s of %s", percent(r.CurrentDone, r.CurrentSize), units.Bytes(r.CurrentDone), units.Bytes(r.CurrentSize)))
		}
		lines = append(lines, "  "+f.dim("total")+" "+f.bar(r.Done, r.Size, barW)+fmt.Sprintf("  %3d%%  %s of %s", percent(r.Done, r.Size), units.Bytes(r.Done), units.Bytes(r.Size))+f.rateLine(r))
		return append(lines, f.relayLines(r)...)
	}
	lines = append(lines, fmt.Sprintf("  %s of %s  %d%%", units.Bytes(r.Done), units.Bytes(r.Size), percent(r.Done, r.Size))+f.rateLine(r))
	return append(append(lines, "  "+f.bar(r.Done, r.Size, barW)), f.relayLines(r)...)
}

func (f *follower) relayLines(r *copyRow) []string {
	lines := relayNote(r, max(f.width-3, 10))
	for i, l := range lines {
		lines[i] = "  " + l
	}
	return lines
}

func (f *follower) rateLine(r *copyRow) string {
	if r.progressNote() != "" {
		return ""
	}
	if r.State == "verifying" {
		return "  " + f.dim("checks")
	}
	s := strings.ReplaceAll(strings.TrimPrefix(f.rateText(r), ", "), ", ", "  ")
	if s == "" {
		return ""
	}
	return "  " + s
}

func (f *follower) bar(done, size int64, width int) string {
	fill := 0
	if size > 0 {
		fill = int(float64(width) * float64(min(done, size)) / float64(size))
	} else {
		fill = width
	}
	return "[" + f.paint(f.pal.Accent, strings.Repeat("#", fill)) + f.paint(f.pal.FgMute, strings.Repeat("-", width-fill)) + "]"
}

func (f *follower) summary() int {
	code := 0
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, id := range f.ids {
		r := f.rows[id]
		if err := f.lost[id]; err != nil && !r.ended() {
			code = worseExit(code, exitForCode(errCode(err)))
			if f.out != outJSON {
				_, _ = fmt.Fprintln(f.stderr, lostText(r, err))
			}
			continue
		}
		code = worseExit(code, rowExit(r, f.explicit))
		if r.State == "done" && r.Skipped > 0 {
			for _, s := range r.SkippedItems {
				if s.Kind == "symlink" {
					message := "tuios skipped symbolic links because an older daemon cannot copy them."
					if r.Move {
						message = "tuios left symbolic links in the source folder."
					}
					_, _ = fmt.Fprintln(f.stderr, message)
					break
				}
			}
		}
		if f.out == outJSON {
			if r.ended() && f.lastState[id] == "" {
				f.jsonRow(r, "")
				f.lastState[id] = r.State
			}
			continue
		}
		switch r.State {
		case "done":
			if f.out != outQuiet {
				_, _ = fmt.Fprintln(f.stdout, doneLine(r))
				f.sayRelay(r, f.said[r.ID+"\x00relay"])
			}
		case "cancelled":
			_, _ = fmt.Fprintf(f.stderr, "The copy of %s to %s was cancelled. Nothing more is written.\n", r.shownName(), r.shownWhere())
		case "failed":
			_, _ = fmt.Fprintf(f.stderr, "The copy of %s to %s failed: %s\n", r.shownName(), r.shownWhere(), copyFailText(r))
		default:
			why := ""
			if r.Error != "" {
				why = " " + shown(r.Error)
			}
			_, _ = fmt.Fprintf(f.stderr, "The copy of %s to %s still waits in the daemon.%s\n", r.shownName(), r.shownWhere(), why)
			continue
		}
		if f.out == outQuiet && r.State == "done" {
			continue
		}
		f.notes(r)
	}
	return code
}

func (f *follower) notes(r *copyRow) {
	files := f.files[r.ID]
	var skipped, left, failed []fileNote
	for _, n := range files {
		switch n.state {
		case "skipped":
			skipped = append(skipped, n)
		case "conflict":
			left = append(left, n)
		case "failed":
			failed = append(failed, n)
		}
	}
	list := func(w io.Writer, head string, ns []fileNote, count int) {
		if count == 0 {
			return
		}
		_, _ = fmt.Fprintln(w, head)
		for i, n := range ns {
			if i == 20 {
				_, _ = fmt.Fprintf(w, "  and %d more\n", count-20)
				break
			}
			line := "  " + shown(n.rel)
			if n.msg != "" {
				line += ": " + shown(n.msg)
			}
			_, _ = fmt.Fprintln(w, line)
		}
	}
	if r.ConflictsSkipped > 0 {
		list(f.stdout, fmt.Sprintf("%s %s there and %s, so %s skipped:", commas(r.ConflictsSkipped), plural.Word(r.ConflictsSkipped, "file was", "files were"), plural.Word(r.ConflictsSkipped, "differs", "differ"), plural.Word(r.ConflictsSkipped, "it was", "they were")), skipped, r.ConflictsSkipped)
	}
	if r.ConflictsLeft > 0 {
		list(f.stdout, fmt.Sprintf("%s %s made there during the copy, or %s in the way. %s not replaced:", commas(r.ConflictsLeft), plural.Word(r.ConflictsLeft, "file was", "files were"), plural.Word(r.ConflictsLeft, "a folder is", "folders are"), plural.Word(r.ConflictsLeft, "It was", "They were")), left, r.ConflictsLeft)
	}
	if r.Skipped > 0 {
		items := make([]fileNote, 0, len(r.SkippedItems))
		for _, s := range r.SkippedItems {
			if s.Kind == "symlink" {
				continue
			}
			items = append(items, fileNote{rel: s.Rel + " (" + s.Kind + ")"})
		}
		if len(items) > 0 || len(r.SkippedItems) == 0 {
			list(f.stdout, "tuios skipped these items.", items, r.Skipped-len(r.SkippedItems)+len(items))
		}
	}
	if r.Denied > 0 {
		_, _ = fmt.Fprintf(f.stdout, "%s %s not copied. A linked machine may not read keys, credentials or shell start files.\n", commas(r.Denied), plural.Word(r.Denied, "item was", "items were"))
	}
	if len(failed) > 1 {
		list(f.stderr, "These files did not copy:", failed, max(r.FailedFiles, len(failed)))
	}
}

func doneLine(r *copyRow) string {
	copied := r.FilesDone - r.Same
	check := ""
	if r.Verified || (r.Kind == "dir" && copied > 0) {
		check = " (checked)"
	}
	if r.Kind != "dir" {
		switch {
		case r.Same > 0:
			return fmt.Sprintf("%s is on %s already, with the same bytes. Nothing was copied.", r.shownName(), r.shownWhere())
		case r.ConflictsSkipped > 0 || r.ConflictsLeft > 0:
			return fmt.Sprintf("%s was not copied: %s is there and differs.", r.shownName(), r.shownWhere())
		}
		return fmt.Sprintf("Copied %s, %s, to %s%s.", r.shownName(), units.Bytes(r.Size), r.shownWhere(), check)
	}
	if copied <= 0 && r.Same > 0 {
		return fmt.Sprintf("The %s %s of %s %s on %s already, with the same bytes. Nothing was copied.", commas(r.Same), plural.Word(r.Same, "file", "files"), r.shownName(), plural.Word(r.Same, "is", "are"), r.shownWhere())
	}
	line := fmt.Sprintf("Copied %s %s, %s, to %s%s.", commas(copied), plural.Word(copied, "file", "files"), units.Bytes(r.Size), r.shownWhere(), check)
	if r.Same > 0 {
		line += fmt.Sprintf(" %s %s the same already.", commas(r.Same), plural.Word(r.Same, "file was", "files were"))
	}
	return line
}

func copyFailText(r *copyRow) string {
	msg := shown(r.Error)
	if msg == "" {
		msg = shown(r.Code)
	}
	switch r.Code {
	case session.ErrVerbForbidden:
		if r.Dst.Host != "" {
			if _, rest, ok := strings.Cut(msg, " lets other machines write only to "); ok {
				if folders, _, ok := strings.Cut(rest, ". To allow "); ok {
					return "Choose a folder the receiver allows, such as " + folders + "."
				}
			}
			if strings.HasSuffix(msg, "Choose a project folder.") || strings.HasSuffix(msg, "Drop the file on a pane.") {
				return msg
			}
		}
		if h := r.host(); h != "" && farRefusal(r.Error) {
			return msg + "\nThat is the decision of the person who set up " + h + ". Ask them, or copy to a folder it allows."
		}
		return msg + "\nThat is the decision of the person who set the pane's grants. Ask them, or copy to a folder they allow."
	case session.ErrVerbDiskFull:
		return msg + "\nMake space on " + machineName(r.Dst.Host) + ", then run: tuios transfers resume " + r.ID
	case session.ErrVerbHashMismatch, session.ErrVerbSourceChanged:
		return msg
	}
	if r.FailedFiles > 0 {
		return msg + "\nTry the files that failed again with: tuios transfers resume " + r.ID
	}
	return msg
}

func farRefusal(msg string) bool {
	for _, w := range []string{"files_roots", "files_read_roots", "linked machine", "other machines", "another machine"} {
		if strings.Contains(msg, w) {
			return true
		}
	}
	return false
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func percent(done, size int64) int {
	if size <= 0 {
		return 100
	}
	return int(min(done, size) * 100 / size)
}

func commas(n int) string {
	s := fmt.Sprint(n)
	if n < 0 {
		return s
	}
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func errCode(err error) string {
	if call, ok := errors.AsType[*session.VerbCallError](err); ok {
		return call.Code
	}
	return ""
}
