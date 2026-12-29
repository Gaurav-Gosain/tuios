package app

import (
	"slices"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/session"
)

func noticeTexts(m *OS) []string {
	var out []string
	for _, n := range m.Notifications {
		out = append(out, n.Message)
	}
	return out
}

func endedRow(id, kind string, change func(r *session.TransferRow)) session.TransferRow {
	r := session.TransferRow{ID: id, Name: "notes.md", Kind: kind, State: "done", Dst: session.Endpoint{Host: "build"}, Files: 1}
	change(&r)
	return r
}

// TestACopyThatWasSkippedSaysSo: a copy that left the file on the other
// machine as it is never says that it copied the file.
func TestACopyThatWasSkippedSaysSo(t *testing.T) {
	type rowOf = func(r *session.TransferRow)
	for name, c := range map[string]struct {
		kind, want string
		row        rowOf
	}{
		"skip":      {"file", "Skipped notes.md. It is already on build.", func(r *session.TransferRow) { r.ConflictsSkipped = 1 }},
		"left":      {"file", "Skipped notes.md. It is already on build.", func(r *session.TransferRow) { r.ConflictsLeft = 1 }},
		"same":      {"file", "Skipped notes.md. It is already on build.", func(r *session.TransferRow) { r.Same, r.FilesDone, r.Verified = 1, 1, true }},
		"copied":    {"file", "Copied notes.md to build. Checked.", func(r *session.TransferRow) { r.FilesDone, r.Verified = 1, true }},
		"some":      {"dir", "Copied 2 files of docs to build. Skipped 1 file that is already there. Check the destination.", func(r *session.TransferRow) { r.Files, r.FilesDone, r.ConflictsSkipped = 3, 2, 1 }},
		"some same": {"dir", "Copied 1 file of docs to build. Skipped 2 files that are already there. Check the destination.", func(r *session.TransferRow) { r.Files, r.FilesDone, r.Same, r.ConflictsSkipped = 3, 2, 1, 1 }},
		"all":       {"dir", "Skipped 3 files of docs. They are already on build.", func(r *session.TransferRow) { r.Files, r.ConflictsSkipped = 3, 3 }},
	} {
		m := newNarrowOS(t, 100, 30)
		row := endedRow("a", c.kind, c.row)
		if c.kind == "dir" {
			row.Name = "docs"
		}
		m.applyTransferRow(row, false)
		if got := noticeTexts(m); !slices.Contains(got, c.want) {
			t.Errorf("%s: the notices are %q, want %q", name, got, c.want)
		}
	}
}

// TestAJobSaysWhatItSkipped: the files view tells one end for all the files of
// a copy, with the number that it copied and the number that it skipped.
func TestAJobSaysWhatItSkipped(t *testing.T) {
	skip := func(r *session.TransferRow) { r.ConflictsSkipped = 1 }
	done := func(r *session.TransferRow) { r.FilesDone, r.Verified = 1, true }
	fail := func(r *session.TransferRow) { r.State, r.Error = "failed", "disk full" }
	for name, c := range map[string]struct {
		rows []func(r *session.TransferRow)
		want string
	}{
		"one":    {[]func(r *session.TransferRow){skip}, "Skipped a.md. It is already on build."},
		"some":   {[]func(r *session.TransferRow){done, skip, done}, "Copied 2 files to build. Checked. Skipped 1 file that is already there."},
		"all":    {[]func(r *session.TransferRow){skip, skip}, "Skipped 2 files. They are already on build."},
		"copied": {[]func(r *session.TransferRow){done, done}, "Copied 2 files to build. Checked."},
		"failed": {[]func(r *session.TransferRow){done, skip, fail}, "Copied 1 of 3 files to build. Skipped 1 file that is already there. The copy of c.md to build stopped: disk full."},
	} {
		m := newNarrowOS(t, 100, 30)
		names := []string{"a.md", "b.md", "c.md"}[:len(c.rows)]
		j := m.filesNewJob("", "/work", names, "build", "/srv", false)
		for i, set := range c.rows {
			row := endedRow(names[i], "file", set)
			row.Name = names[i]
			m.HandleFilesJobCall(filesJobCallMsg{job: j.id, call: transferCallMsg{Verb: "transfer-start", Name: names[i], Row: &row}})
		}
		if got := noticeTexts(m); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: the notices are %q, want %q", name, got, c.want)
		}
	}
}
