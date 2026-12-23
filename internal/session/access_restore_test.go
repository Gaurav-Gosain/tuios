package session

import (
	"errors"
	"os"
	"testing"

	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
)

func TestOlderDaemonChangesGrants(t *testing.T) {
	f := newAccessFixture(t)
	a, b := f.pane("a", GrantRead), f.pane("b", GrantRead)
	id := f.always(a, "write")
	if !f.d.waitSaves() {
		t.Fatal("seed")
	}
	s := &f.d.access
	old := &accessRecord{ID: id, State: AccessAllowed, Kind: AccessPane, Access: "write", Scope: AccessAlways, Window: a}
	added := &accessRecord{ID: "legacy-b", State: AccessAllowed, Kind: AccessPane, Access: "write", Scope: AccessAlways, Window: b}
	reload := func(records ...*accessRecord) {
		t.Helper()
		if !f.d.waitSaves() {
			t.Fatal("save")
		}
		if err := os.WriteFile(s.path, mustJSON(records), 0600); err != nil {
			t.Fatal(err)
		}
		s.mu.Lock()
		s.records = nil
		f.d.setExtraLocked(a)
		f.d.setExtraLocked(b)
		s.mu.Unlock()
		f.d.readAccess(false)
	}
	reload(old, added)
	if !f.holds(a, GrantWrite) || !f.holds(b, GrantWrite) {
		t.Fatal("the older daemon added a grant that did not survive")
	}
	reload(added)
	if f.holds(a, GrantWrite) || !f.holds(b, GrantWrite) {
		t.Fatal("the older daemon removed a grant that returned")
	}
}

func TestRevokeSurvivesFailedAccessFiles(t *testing.T) {
	f := newAccessFixture(t)
	pane := f.pane("worker", GrantRead)
	id := f.always(pane, "write")
	if !f.d.waitSaves() {
		t.Fatal("seed")
	}
	s := &f.d.access
	for _, file := range []*fileSaver{&s.file, &s.allowed} {
		file.mu.Lock()
		file.write = func(string, []byte) error { return errors.New("disk full") }
		file.mu.Unlock()
	}
	res := result(t, f.person("remove-access", map[string]any{"id": id}))
	if res["warning"] == nil || f.holds(pane, GrantWrite) {
		t.Fatal("missing warning or access still active")
	}
	s.file.wait()
	s.allowed.wait()
	data, err := os.ReadFile(s.path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	var legacy []*accessRecord
	if err == nil && jsonx.Unmarshal(data, &legacy) != nil {
		t.Fatal("invalid legacy file")
	}
	for _, r := range legacy {
		if r.ID == id && r.State == AccessAllowed {
			t.Error("an older daemon would restore the revoked grant")
		}
	}
	f.d.readAccess(false)
	if f.holds(pane, GrantWrite) {
		t.Fatal("reloading restored the revoked grant")
	}
}

func TestRevocationWhenTheOldFileCannotMove(t *testing.T) {
	f := newAccessFixture(t)
	worker := f.pane("worker", GrantRead)
	id := f.always(worker, "write")
	if !f.d.waitSaves() {
		t.Fatal("seed")
	}
	s := &f.d.access
	if err := os.Mkdir(s.path+".revoked", 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []*fileSaver{&s.file, &s.allowed} {
		file.mu.Lock()
		file.write = func(string, []byte) error { return errors.New("read only") }
		file.mu.Unlock()
	}
	res := result(t, f.person("remove-access", map[string]any{"id": id}))
	if res["warning"] == nil {
		t.Fatal("missing warning")
	}
	f.d.readAccess(false)
	if f.holds(worker, GrantWrite) {
		t.Fatal("the runtime record did not prevent stale access")
	}
}
