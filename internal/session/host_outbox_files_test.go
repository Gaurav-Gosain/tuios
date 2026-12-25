package session

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func outboxCopies(t *testing.T, o *hostOutbox) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(o.files.root, "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func waitForNoCopies(t *testing.T, o *hostOutbox, when string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for len(outboxCopies(t, o)) != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("ASSERTION: copies stay %s: %v", when, outboxCopies(t, o))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func farAttachmentText(t *testing.T, far *farSide, message map[string]any) string {
	t.Helper()
	list, _ := message["attachments"].([]any)
	if len(list) != 1 {
		t.Fatalf("ASSERTION: the message holds %v, want one attachment", message["attachments"])
	}
	path := list[0].(map[string]any)["path"].(string)
	got := result(t, callVerb(t, dialVerb(t, far.socket), "stash-get", map[string]any{"session": "far", "path": path}))
	data, err := base64.StdEncoding.DecodeString(got["content"].(string))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func cutTheLink(t *testing.T, hub *Daemon, far *farSide, down *atomic.Bool) {
	t.Helper()
	waitForHostUp(t, hub, "build")
	down.Store(true)
	far.breakLink()
	waitForHostDown(t, hub, "build")
}

// TestQueuedMailKeepsItsAttachment: a queued mail arrives with the file as it
// was when it was sent. The file here is gone by then.
func TestQueuedMailKeepsItsAttachment(t *testing.T) {
	hub, far, down := startHubAndGatedFar(t)
	makeSessionWithWindow(t, far.daemon, "far")
	cutTheLink(t, hub, far, down)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("as it was"), 0o600); err != nil {
		t.Fatal(err)
	}
	sp, _ := GetSocketPath()
	local := dialVerb(t, sp)
	sent := result(t, callVerb(t, local, "send-agent-message", map[string]any{"host": "build", "session": "far", "text": "queued", "attachments": []string{src}}))
	if sent["queued"] != true {
		t.Fatalf("the send was not queued: %v", sent)
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	down.Store(false)
	waitForFarTexts(t, far, "queued")
	messages := farMessages(t, far, "far")
	if got := farAttachmentText(t, far, messages[0]); got != "as it was" {
		t.Errorf("ASSERTION: the attachment holds %q", got)
	}
	waitForNoCopies(t, hub.outbox, "after the delivery")

	if err := os.WriteFile(src, []byte("link up"), 0o600); err != nil {
		t.Fatal(err)
	}
	direct := result(t, callVerb(t, local, "send-agent-message", map[string]any{"host": "build", "session": "far", "text": "direct", "attachments": []string{src}}))
	if direct["queued"] != false {
		t.Fatalf("the send with the link up was queued: %v", direct)
	}
	messages = farMessages(t, far, "far")
	if got := farAttachmentText(t, far, messages[len(messages)-1]); got != "link up" {
		t.Errorf("ASSERTION: the attachment holds %q", got)
	}
	waitForNoCopies(t, hub.outbox, "after a direct send")
}

// TestARefusedQueuedMailTellsItsSender: the pane that sent the mail gets the
// reason of the other machine, and the copy of the file goes away. A pane that
// the sender only named in from gets nothing.
func TestARefusedQueuedMailTellsItsSender(t *testing.T) {
	hub, far, down := startHubAndGatedFar(t)
	makeSessionWithWindow(t, far.daemon, "far")
	here := makeSessionWithWindow(t, hub, "here")
	window := here.GetState().Windows[0].ID
	cutTheLink(t, hub, far, down)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	sp, _ := GetSocketPath()
	local := dialVerb(t, sp)
	send := func(proved bool, text string) {
		peer := ""
		if proved {
			peer = window
		}
		hub.setApprovalPeer(func(*connState) (bool, string) { return proved, peer })
		result(t, callVerb(t, dialVerb(t, sp), "send-agent-message", map[string]any{
			"host": "build", "session": "far", "to": "no-such-pane", "from": window, "text": text, "attachments": []string{src},
		}))
	}
	send(false, "a claimed sender")
	send(true, "the build is green")
	hub.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
	down.Store(false)
	deadline := time.Now().Add(30 * time.Second)
	for {
		messages := readAll(t, local, "here")
		if len(messages) > 0 {
			if len(messages) != 1 || strings.Contains(messages[0]["text"].(string), "a claimed sender") {
				t.Errorf("ASSERTION: a pane that did not send the mail was told: %v", messages)
			}
			text := messages[0]["text"].(string)
			if messages[0]["to"] != window || !strings.Contains(text, "no-such-pane") || !strings.Contains(text, "window_not_found") || !strings.Contains(text, "the build is green") {
				t.Errorf("ASSERTION: the sender got %v", messages[0])
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("ASSERTION: the sender was not told that its mail was refused")
		}
		time.Sleep(50 * time.Millisecond)
	}
	waitForNoCopies(t, hub.outbox, "after the refusal")
}

// TestOutboxCopiesFollowTheQueue: a restart keeps the copy of a mail that
// waits and removes every other one. A discard removes the rest. A queue file
// that holds only paths still loads.
func TestOutboxCopiesFollowTheQueue(t *testing.T) {
	d, _ := startTestDaemon(t)
	src := filepath.Join(t.TempDir(), "notes.txt")
	if err := os.WriteFile(src, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	kept, verr := d.copyAttachments(nil, []string{src})
	if verr != nil {
		t.Fatal(verr)
	}
	if _, verr := d.copyAttachments(nil, []string{src}); verr != nil {
		t.Fatal(verr)
	}
	if n := len(outboxCopies(t, d.outbox)); n != 2 {
		t.Fatalf("%d copies, want 2", n)
	}
	if _, _, verr := d.outbox.enqueue(outboxEntry{Host: "build", Session: "far", Params: []byte(`{"attachments":["/a"]}`), Copies: kept}); verr != nil {
		t.Fatal(verr)
	}
	d.outbox.file.wait()
	again := newHostOutbox(d)
	again.load(d.outbox.path)
	if got := outboxCopies(t, again); len(got) != 1 || got[0] != kept[0] {
		t.Fatalf("ASSERTION: after a restart the copies are %v, want %v", got, kept)
	}
	if again.discard("build") != 1 {
		t.Fatal("the discard dropped nothing")
	}
	waitForNoCopies(t, again, "after the discard")

	path := filepath.Join(t.TempDir(), "outbox", "mail.json")
	old, _ := json.Marshal(map[string]any{"version": 1, "next_id": 4, "entries": []any{map[string]any{
		"id": 4, "host": "build", "session": "far", "queued_at": 1, "params": map[string]any{"text": "hi", "attachments": []string{src}},
	}}})
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, old, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := newHostOutbox(d)
	legacy.load(path)
	if legacy.count("build") != 1 {
		t.Error("ASSERTION: a queue file with only paths did not load")
	}
}

// TestOutboxCopyIsCheckedAtTheSend: a file that cannot go is refused at once,
// and nothing stays behind.
func TestOutboxCopyIsCheckedAtTheSend(t *testing.T) {
	d, _ := startTestDaemon(t)
	dir := t.TempDir()
	good := filepath.Join(dir, "good.txt")
	big := filepath.Join(dir, "big.bin")
	if err := os.WriteFile(good, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(big, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(big, stashTransferMaxBytes+1); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{big, dir, filepath.Join(dir, "missing"), "relative.txt"} {
		if _, verr := d.copyAttachments(nil, []string{good, bad}); verr == nil {
			t.Errorf("ASSERTION: %s was taken", bad)
		}
	}
	if left := outboxCopies(t, d.outbox); len(left) != 0 {
		t.Errorf("ASSERTION: a refused send left %v", left)
	}
	far := "/run/user/1000/tuios/stash/s1/" + strings.Repeat("a", 64) + ".txt"
	if copies, verr := d.copyAttachments(nil, []string{far}); verr != nil || copies[0] != "" {
		t.Errorf("ASSERTION: a path in the far stash was not passed on: %v, %v", copies, verr)
	}
}

// TestAHeldPaneCopiesNoFileForAnotherMachine: a pane without the admin grant
// cannot name another machine, so the daemon copies no file for it.
func TestAHeldPaneCopiesNoFileForAnotherMachine(t *testing.T) {
	hub, far, down := startHubAndGatedFar(t)
	pane := makeSessionWithWindow(t, hub, "far").GetState().Windows[0].ID
	cutTheLink(t, hub, far, down)
	sp, _ := GetSocketPath()
	secret := filepath.Join(t.TempDir(), "secret.txt")
	if err := os.WriteFile(secret, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, grants := range [][]string{{"read", "write"}, {"read", "write", "mail"}} {
		hub.setApprovalPeer(func(*connState) (bool, string) { return false, "" })
		result(t, callP(dialVerb(t, sp), t, "set-pane-grants", map[string]any{"session": "far", "window": pane, "grants": grants}))
		hub.setApprovalPeer(func(*connState) (bool, string) { return true, pane })
		wantForbidden(t, "mail with a file to a host", callP(dialVerb(t, sp), t, "send-agent-message", map[string]any{
			"host": "build", "session": "far", "text": "x", "attachments": []string{secret},
		}))
		if left := outboxCopies(t, hub.outbox); len(left) != 0 {
			t.Errorf("ASSERTION: the refused send left %v", left)
		}
	}
}

// TestAHeldCallerCopiesOnlyWhatItMayRead: the daemon opens a file for a caller
// that is held back only when that caller may read it. A file that is missing
// and a file that is out of reach get the same answer.
func TestAHeldCallerCopiesOnlyWhatItMayRead(t *testing.T) {
	d, sp, a1, _, _ := mailFixture(t, "read", "write", "mail")
	dir, outside := realPath(t.TempDir()), t.TempDir()
	write := func(path string) string {
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	own, secret := write(filepath.Join(dir, "own.txt")), write(filepath.Join(outside, "secret.txt"))
	link := filepath.Join(dir, "link.txt")
	if err := os.Symlink(secret, link); err != nil {
		t.Skip(err)
	}
	sess := d.sessionHoldingWindow(a1)
	sess.startDirs.Store(a1, startDirEntry{dir: dir})
	stashed, err := d.stash.put(sess.ID, secret, nil)
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(outside, "missing.txt")

	pane, plugin := &connState{}, &connState{}
	id := "test.none"
	plugin.pluginBound.Store(&id)
	for _, c := range []struct {
		name string
		cs   *connState
		ok   []string
		no   []string
	}{
		{"a pane without admin", pane, []string{own, stashed.Entry.Path}, []string{secret, link, missing, filepath.Join(dir, "missing.txt")}},
		{"a linked machine", &connState{viaLink: true}, nil, []string{own, secret, link, missing}},
		{"a plugin without admin", plugin, nil, []string{own, secret, link, missing}},
	} {
		for _, path := range c.ok {
			copies, verr := d.copyAttachments(c.cs, []string{path})
			if verr != nil || copies[0] == "" {
				t.Errorf("ASSERTION: %s could not send its file %s: %v", c.name, path, verr)
				continue
			}
			d.outbox.dropCopies(copies)
		}
		for _, path := range c.no {
			_, verr := d.copyAttachments(c.cs, []string{path})
			if verr == nil {
				t.Errorf("ASSERTION: %s made the daemon copy %s", c.name, path)
				continue
			}
			if want := "attachment " + echoName(path) + ": this caller cannot send that file to another machine"; verr.Code != ErrVerbForbidden || verr.Message != want {
				t.Errorf("ASSERTION: %s learns about %s from %s: %s", c.name, path, verr.Code, verr.Message)
			}
		}
	}
	if copies, verr := d.copyAttachments(plugin, []string{stashed.Entry.Path}); verr != nil || copies[0] != "" {
		t.Errorf("ASSERTION: the stash of another caller was read: %v, %v", copies, verr)
	}
	if left := outboxCopies(t, d.outbox); len(left) != 0 {
		t.Errorf("ASSERTION: a refused file left %v", left)
	}

	linked := dialLink(t, sp)
	answer := func(path string) string {
		resp := callVerb(t, linked, "send-agent-message", map[string]any{"host": "build", "session": "far", "text": "x", "attachments": []string{path}})
		mustRefuse(t, resp, ErrVerbForbidden, "a linked machine naming a file and a host")
		return resp["error"].(map[string]any)["message"].(string)
	}
	if there, gone := answer(secret), answer(missing); there != gone {
		t.Errorf("ASSERTION: a linked machine learns which files exist: %q and %q", there, gone)
	}
}
