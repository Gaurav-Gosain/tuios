package session

import (
	"encoding/json"
	"testing"
)

// TestAnAnsweredFileIsNotAskedAgain: the reply to an answer names only the
// files that still wait, so a client does not show the same question twice.
func TestAnAnsweredFileIsNotAskedAgain(t *testing.T) {
	for params, want := range map[string]int{
		`{"id":"a","choice":"skip","rel":"one.txt"}`: 1,
		`{"id":"a","choice":"skip","all":true}`:      0,
	} {
		d := &Daemon{}
		d.transfers = newTransferManager(d, 0)
		j := newJob("a", Endpoint{Path: "/work/docs"}, Endpoint{Host: "build", Path: "/srv/docs"}, transferOptions{})
		j.state, j.pending = transferConflict, []ConflictItem{{Rel: "one.txt"}, {Rel: "two.txt"}}
		d.transfers.jobs["a"] = j
		got, verr := d.verbTransferAnswer(&connState{}, json.RawMessage(params))
		if verr != nil {
			t.Fatal(verr)
		}
		row := got.(TransferRow)
		if row.ConflictCount != want || len(row.Conflicts) != want {
			t.Errorf("%s: %d files wait, want %d", params, row.ConflictCount, want)
		}
		if want == 1 && row.Conflicts[0].Rel != "two.txt" {
			t.Errorf("%s: the reply still asks about %s", params, row.Conflicts[0].Rel)
		}
	}
}
