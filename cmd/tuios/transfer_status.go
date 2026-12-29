package main

import (
	"io"
	"os"
	"strconv"
	"time"

	"tuios.dev/progstatus"
)

const transferStatusID = "tuios-cp"

type transferStatus struct {
	w    io.Writer
	sent string
	at   time.Time
}

func newTransferStatus() *transferStatus {
	if os.Getenv("REX_BLOCK") == "" || !isTerminal(os.Stderr) {
		return nil
	}
	return &transferStatus{w: os.Stderr}
}

func transferReport(rows []*copyRow, explicit bool) progstatus.Report {
	r := progstatus.Report{ID: transferStatusID, App: "tuios", Title: "tuios cp", Progress: progstatus.NoProgress}
	var size, done int64
	ended, failed := 0, 0
	partial, unchanged := false, false
	for _, row := range rows {
		size += row.Size
		done += row.Done
		if row.ended() {
			ended++
		}
		if row.State == "failed" || row.State == "cancelled" {
			failed++
		}
		partial = partial || rowExit(row, explicit) == exitCopyPartial
		unchanged = unchanged || row.Same > 0 || row.ConflictsSkipped > 0
	}
	what := ""
	if len(rows) == 1 {
		what = rows[0].shownName() + " to " + rows[0].shownWhere()
	} else {
		what = strconv.Itoa(len(rows)) + " copies"
	}
	switch {
	case len(rows) == 0:
		return progstatus.Report{ID: transferStatusID, State: progstatus.Clear}
	case ended == len(rows) && failed > 0:
		r.State = progstatus.Error
		r.Msg = "The copy of " + what + " did not finish."
	case ended == len(rows) && partial:
		r.State = progstatus.Error
		r.Msg = "The copy skipped some files. Check the copy report."
	case ended == len(rows) && unchanged:
		r.State = progstatus.Done
		r.Msg = "The copy finished. Some files did not change."
	case ended == len(rows):
		r.State = progstatus.Done
		r.Msg = "Copied " + what + "."
	default:
		r.State = progstatus.Working
		if size > 0 {
			r.Progress = percent(done, size)
		}
		r.Msg = "Copying " + what + "."
	}
	r.Msg = paneStatusText(r.Msg, progstatus.MaxMsgDecoded)
	return r
}

func (s *transferStatus) report(r progstatus.Report, final bool) {
	if s == nil {
		return
	}
	if final && r.State == progstatus.Working {
		r.State = progstatus.Error
		r.Progress = progstatus.NoProgress
		r.Msg = "TUIOS could not confirm the copy. Check the result with tuios transfers."
	}
	seq := progstatus.Sequence(r)
	if seq == s.sent || (!final && time.Since(s.at) < 250*time.Millisecond) {
		return
	}
	s.sent, s.at = seq, time.Now()
	_, _ = io.WriteString(s.w, seq)
}

func (f *follower) reportStatus(final bool) {
	if f.status == nil {
		return
	}
	f.mu.Lock()
	rows := make([]*copyRow, 0, len(f.ids))
	for _, id := range f.ids {
		rows = append(rows, f.rows[id])
	}
	f.mu.Unlock()
	f.status.report(transferReport(rows, f.explicit), final)
}
