package session

import (
	"cmp"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/Gaurav-Gosain/tuios/internal/atomicfile"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/federation"
	"github.com/Gaurav-Gosain/tuios/internal/invisible"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/pathroot"
	"github.com/google/uuid"
)

const (
	outboxUploadBudget = 60 * time.Second
	outboxMaxReason    = 1000
	outboxMaxUploads   = 3
	outboxPauseWait    = 2 * time.Second
	outboxDropSettle   = 500 * time.Millisecond
)

var (
	errCopyTooLarge = errors.New("the file is over the 8 MB cap for a file that goes to another machine")
	errCopiesFull   = errors.New("the files that wait for other machines are at their cap of 256 MB. Wait for the link, or dismiss the outbox item in the Inbox")
)

func (s *stashStore) total() int64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for _, b := range s.boxes {
		n += b.bytes
	}
	return n
}

func farStashPath(path string, held bool) bool {
	name := filepath.Base(path)
	hash := name[:len(name)-len(filepath.Ext(name))]
	if len(hash) != 64 || filepath.Base(filepath.Dir(filepath.Dir(path))) != "stash" {
		return false
	}
	if held {
		return true
	}
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func (d *Daemon) heldFile(cs *connState, pa *paneAuth, path string) (*os.File, *verbError) {
	refused := hintedVerbError(ErrVerbForbidden, "attachment "+echoName(path)+": this caller cannot send that file to another machine", &VerbHint{
		Param:  "attachments",
		Detail: "Nothing was sent. A caller without the admin grant sends only files in its own folder or its session's stash.",
	})
	if cs.viaLink || cs.paneOnly {
		return nil, refused
	}
	dir, real := d.paneFolder(pa), realPath(filepath.Clean(path))
	if d.stash.owns(pa.sessionID, path) {
		real = filepath.Clean(path)
		dir = filepath.Dir(real)
	}
	rel, ok := pathroot.Within(dir, real)
	if dir == "" || !ok {
		return nil, refused
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, refused
	}
	defer func() { _ = root.Close() }()
	f, err := root.OpenFile(rel, os.O_RDONLY|openNoBlock, 0)
	if err != nil {
		return nil, refused
	}
	return f, nil
}

func (d *Daemon) copyAttachments(cs *connState, paths []string) ([]string, *verbError) {
	pa := d.paneAuthority(cs)
	held := cs != nil && (cs.viaLink || cs.paneOnly || pa != nil && !pa.grants.Has(GrantAdmin))
	box := uuid.NewString()
	var copies []string
	for _, path := range paths {
		if farStashPath(path, held) && !(held && pa != nil && d.stash.owns(pa.sessionID, path)) {
			copies = append(copies, "")
			continue
		}
		var res stashResult
		var err error
		if held {
			f, verr := d.heldFile(cs, pa, path)
			if verr != nil {
				d.outbox.files.forget(box)
				return nil, verr
			}
			res, err = d.outbox.files.putFile(box, path, f, nil)
			_ = f.Close()
		} else {
			res, err = d.outbox.files.put(box, path, nil)
		}
		switch {
		case err != nil:
		case res.Entry.Bytes > stashTransferMaxBytes:
			err = errCopyTooLarge
		case d.outbox.files.total() > stashMaxSessionBytes:
			err = errCopiesFull
		}
		if err != nil {
			d.outbox.files.forget(box)
			return nil, hintedVerbError(ErrVerbInvalidParams, "attachment "+echoName(path)+": "+err.Error(), &VerbHint{
				Param:  "attachments",
				Detail: "Nothing was sent. Name a regular file on this machine by its absolute path. A file for another machine is capped at 8 MB.",
			})
		}
		copies = append(copies, res.Entry.Path)
	}
	return copies, nil
}

func syncCopies(copies []string) {
	for _, path := range copies {
		if path == "" {
			continue
		}
		if err := atomicfile.Sync(path); err != nil {
			LogError("Failed to write %s to the disk: %v", path, err)
		}
		atomicfile.SyncDir(filepath.Dir(filepath.Dir(path)))
	}
}

func (o *hostOutbox) dropCopies(copies []string) {
	for _, path := range copies {
		o.files.forget(filepath.Base(filepath.Dir(path)))
	}
}

func (o *hostOutbox) dropSaved(copies []string, wait time.Duration) {
	if o.path == "" || o.file.savedBy(time.Now().Add(saveReplyWait)) {
		o.dropCopies(copies)
		return
	}
	time.AfterFunc(wait, func() {
		if o.d.ctx.Err() == nil {
			o.file.retry()
			o.dropSaved(copies, min(2*wait, outboxRetryMax))
		}
	})
}

func (o *hostOutbox) openFiles(path string) {
	keep := map[string]bool{}
	for _, e := range o.entries {
		for _, c := range e.Copies {
			keep[c] = true
		}
	}
	o.files.root = filepath.Join(filepath.Dir(path), "files")
	o.files.sweep(keep)
}

type uploadError struct {
	file, host, why string
	later           bool
}

func (e *uploadError) Error() string {
	return "The file " + e.file + " did not reach " + e.host + ": " + e.why
}

func tryLater(code string) bool {
	switch code {
	case ErrVerbHostUnreachable, ErrVerbHostRefused, ErrVerbBusy, ErrVerbTooManyConnections, ErrVerbDaemonUpgrading, ErrVerbUpgradeTryAgain:
		return true
	}
	return false
}

func refusedForGood(code string) bool {
	switch code {
	case ErrVerbForbidden, ErrVerbInvalidParams, ErrVerbInvalidRequest, ErrVerbSessionNotFound, ErrVerbUnknownVerb, ErrVerbUnknownHost:
		return true
	}
	return false
}

func (o *hostOutbox) nextLocked(host string) (*outboxEntry, time.Duration) {
	var next *outboxEntry
	var wait time.Duration
	for _, e := range o.entries {
		if e.Host != host {
			continue
		}
		left := time.Until(e.retryAt)
		if left <= 0 {
			if next == nil || e.tries < next.tries {
				next = &e
			}
			continue
		}
		if wait == 0 || left < wait {
			wait = left
		}
	}
	if next != nil {
		return next, 0
	}
	return nil, wait
}

func (o *hostOutbox) linkHeld(host string, drops int, up *uploadError) bool {
	if !up.later {
		time.Sleep(outboxDropSettle)
	}
	return o.hostUp(host) && drops == o.linkDrops(host)
}

func (o *hostOutbox) linkDrops(host string) int {
	if o.d.federation == nil {
		return 0
	}
	r, _ := o.d.federation.Report(host)
	return r.Drops
}

func (o *hostOutbox) setAside(sent outboxEntry, up *uploadError, linkHeld bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	for i := range o.entries {
		e := &o.entries[i]
		if e.ID != sent.ID {
			continue
		}
		if linkHeld && !up.later {
			e.Fails++
		}
		if e.Fails >= outboxMaxUploads {
			return &federation.RemoteError{Message: "The file " + up.file + " did not reach " + up.host + " in " + strconv.Itoa(e.Fails) + " tries. Copy it with tuios cp, then send a message that names its path there. Last error: " + up.why}
		}
		wait := min(outboxRetryMin<<min(e.tries, 5), outboxRetryMax)
		e.tries++
		e.retryAt, e.Reason = time.Now().Add(wait), up.Error()
		LogBasic("Queued message %d to %s waits aside for %s: %s", e.ID, e.Host, wait, e.Reason)
		o.saveLocked()
	}
	return nil
}

func (o *hostOutbox) sendNow(e outboxEntry) (json.RawMessage, error) {
	o.mu.Lock()
	uploads := o.uploads
	o.mu.Unlock()
	ctx, cancel := context.WithTimeout(uploads, outboxUploadBudget)
	defer cancel()
	return o.send(ctx, e)
}

func (o *hostOutbox) deferFinishes(e outboxEntry, later *leadBatch) bool {
	o.mu.Lock()
	for i := range e.News.Facts {
		f := &e.News.Facts[i]
		if later.newsAt(f.Window) >= 0 {
			f.Deferred = true
		}
	}
	persist := e.ID != 0 && o.path != ""
	requested := persist && o.saveLocked()
	o.mu.Unlock()
	return !persist || requested && o.file.savedBy(time.Now().Add(saveReplyWait))
}

func (o *hostOutbox) send(ctx context.Context, e outboxEntry) (json.RawMessage, error) {
	params := e.Params
	if e.News != nil {
		current, later := o.d.currentNews(e)
		var raw json.RawMessage
		var err error
		if current != nil {
			if later != nil && !o.deferFinishes(e, later) {
				return nil, errors.New("TUIOS could not save the deferred notices. It will retry delivery.")
			}
			raw, err = o.call(e.Host, current)
		}
		if err == nil && later != nil {
			for _, n := range later.news {
				o.d.ends.add(later.lead, time.Now(), nil, n)
			}
		}
		return raw, err
	}
	if strings.Join(e.Copies, "") != "" {
		var fields map[string]json.RawMessage
		var attachments []string
		_ = jsonx.Unmarshal(params, &fields)
		if err := jsonx.Unmarshal(fields["attachments"], &attachments); err != nil {
			return nil, err
		}
		for i, path := range attachments {
			if i >= len(e.Copies) || e.Copies[i] == "" {
				continue
			}
			var err error
			if attachments[i], err = o.upload(ctx, e, path, e.Copies[i]); err != nil {
				return nil, err
			}
		}
		fields["attachments"] = mustJSON(attachments)
		params = mustJSON(fields)
	}
	raw, err := o.call(e.Host, params)
	if err == nil && e.ReportAt != 0 {
		var res struct {
			To   string `json:"to"`
			Held bool   `json:"held"`
		}
		if jsonx.Unmarshal(raw, &res) == nil && !res.Held && res.To != "" {
			o.d.recordWorkerMail(e.Sender, e.Host, e.Session, res.To, e.ReportAt)
		}
	}
	return raw, err
}

func (o *hostOutbox) upload(ctx context.Context, e outboxEntry, source, path string) (string, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", &federation.RemoteError{Code: ErrVerbCommandFailed, Message: "the saved copy of " + echoName(source) + " is missing on this machine"}
	}
	if err != nil {
		return "", &uploadError{file: echoName(filepath.Base(source)), host: e.Host, why: err.Error()}
	}
	content := base64.StdEncoding.EncodeToString(data)
	start := time.Now()
	var res stashEntry
	err = fileEnd{d: o.d, host: e.Host}.callTimeout(ctx, "stash-put", map[string]string{
		"session": e.Session,
		"path":    config.ThisMachine() + ":" + source,
		"content": content,
	}, &res, largeLineTime(len(content))+largeLineDeadline)
	if err == nil {
		return res.Path, nil
	}
	far, answered := errors.AsType[*VerbCallError](err)
	if answered && refusedForGood(far.Code) {
		return "", &federation.RemoteError{Code: far.Code, Message: far.Message}
	}
	return "", &uploadError{
		file: echoName(filepath.Base(source)), host: e.Host,
		why:   "the upload ended after " + time.Since(start).Round(time.Second).String() + " (" + err.Error() + ")",
		later: answered && tryLater(far.Code),
	}
}

func (d *Daemon) mailRefused(e outboxEntry, reason string) {
	var p struct {
		Subject string `json:"subject"`
		Text    string `json:"text"`
	}
	_ = jsonx.Unmarshal(e.Params, &p)
	sess := d.sessionHoldingWindow(e.Sender)
	if sess == nil {
		return
	}
	w, ok := findWindowState(sess.GetState(), e.Sender)
	if !ok {
		return
	}
	reason, _ = invisible.StripHidden(reason)
	to := "session " + e.Session
	if e.To != "" {
		to = e.To + " in " + to
	}
	text := "Your message to " + to + " on " + e.Host + " was not delivered, and it does not wait any more.\n\n" +
		"Reason: " + printableClaim(reason, outboxMaxReason) + "\n\n" +
		"Correct the cause, then send it again. The message was:\n\n" + p.Text
	d.mailFromDaemon(sess, e.Sender, windowLabelOf(&w), "Not delivered to "+e.Host+": "+cmp.Or(p.Subject, to), text)
}
