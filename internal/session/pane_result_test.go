package session

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPaneResultLog(t *testing.T) {
	d, sp, w, other, _ := scopeFixture(t)
	s := d.manager.GetSession("a")
	p := s.GetPTY(ptyIDOfWindow(t, s, w))
	setStrict(d, "read", "files")
	dir := realPath(t.TempDir())
	s.startDirs.Delete(w)
	s.noteStartDir(w, dir)
	path := filepath.Join(dir, ".a  b.log")
	write := func(name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(path, "first\n")
	feedVT(t, p, receiptPrompt+"build"+receiptC)
	id := p.ID + ":1"
	params := map[string]any{"session": "a", "window": w, "command_id": id, "exit_code": 7, "duration_ms": 85, "log_path": path, "log_bytes": 6, "log_complete": true}
	d.setApprovalPeer(func(*connState) (bool, string) { return true, other })
	wantForbidden(t, "sibling", callP(dialVerb(t, sp), t, "report-result", params))
	d.setApprovalPeer(func(*connState) (bool, string) { return true, w })
	own := dialVerb(t, sp)
	res := result(t, callP(own, t, "report-result", params))
	if res["summary"] != "Exit 7 · 85 ms · 6 B" || res["result_id"] != id {
		t.Fatalf("summary %v", res)
	}
	feedVT(t, p, receiptD+";7\x07"+receiptPrompt)
	data, _ := json.Marshal(s.GetState())
	if strings.Contains(string(data), path) || strings.Contains(string(data), "first") || !strings.Contains(string(data), res["summary"].(string)) {
		t.Fatalf("state contains private data or lacks the summary")
	}
	save, _ := json.Marshal(s.ResurrectionState())
	if strings.Contains(string(save), res["summary"].(string)) {
		t.Fatal("saved a live reference")
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	view := dialVerb(t, sp)
	read := map[string]any{"session": "a", "window": w, "result_id": id, "human_nonce": "test"}
	mustRefuse(t, callP(view, t, "preview-result", read), ErrVerbNotHuman, "no attachment")
	read["human_nonce"] = attachTUI(t, sp, "a").HumanNonce()
	got := result(t, callP(view, t, "preview-result", read))
	if got["text"] != "first\n" {
		t.Fatal(got)
	}
	changed := func(why string) {
		t.Helper()
		mustRefuse(t, callP(view, t, "preview-result", read), ErrVerbConditionFailed, why)
	}
	setStrict(d, "read")
	changed("files grant removed")
	setStrict(d, "read", "files")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	write(path, "three\n")
	if err = os.Chtimes(path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	changed("same size and time")
	write(path, "first\nextra")
	changed("growth")
	write(path+".new", "first\n")
	if err = os.Rename(path+".new", path); err != nil {
		t.Fatal(err)
	}
	changed("replacement")
	if err = os.Remove(path); err != nil {
		t.Fatal(err)
	}
	changed("deletion")
	feedVT(t, p, "next"+receiptC)
	d.setApprovalPeer(func(*connState) (bool, string) { return true, w })
	own = dialVerb(t, sp)
	mustRefuse(t, callP(own, t, "report-result", params), ErrVerbConditionFailed, "late report")
	params["command_id"], params["exit_code"], params["log_complete"] = p.ID+":2", 0, false
	if got := result(t, callP(own, t, "report-result", params)); got["summary"] != "Exit 0 · 85 ms · 6 B · Log incomplete" {
		t.Fatal(got)
	}
	d.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	changed("new result")
}

func TestPaneResultFile(t *testing.T) {
	dir := realPath(t.TempDir())
	file := filepath.Join(dir, "log")
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dir, filepath.Join(dir, "parent")); err != nil {
		t.Fatal(err)
	}
	r := paneResult{dir: dir, path: file, size: 2}
	if b, _, err := r.read(dir); err != nil || string(b) != "ok" {
		t.Fatalf("regular file: %q %v", b, err)
	}
	if _, _, err := r.read(sub); err == nil {
		t.Fatal("changed root")
	}
	for _, path := range []string{"log", dir + "/sub/../log", sub, filepath.Join(dir, "link"), filepath.Join(dir, "parent", "log"), filepath.Join(filepath.Dir(dir), "outside")} {
		r.path = path
		if _, _, err := r.read(dir); err == nil {
			t.Errorf("accepted %s", path)
		}
	}
	r.path = file
	if err := os.Link(file, file+".hard"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.read(dir); err == nil {
		t.Fatal("hard link")
	}
}
