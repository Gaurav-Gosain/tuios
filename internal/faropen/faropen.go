// Package faropen opens a file of another machine here, as a copy in a private
// cache. The terminal client and guios use it, so both ask the same questions,
// keep the same limits and refuse the same programs.
package faropen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/jsonx"
	"github.com/Gaurav-Gosain/tuios/internal/openedcopy"
	"github.com/Gaurav-Gosain/tuios/internal/session"
	"github.com/Gaurav-Gosain/tuios/internal/units"
)

const startTimeout = 15 * time.Second

// Ask is a file or a folder of the machine Host that the person wants to open.
type Ask struct {
	_ [0]func()

	Host, Path, Name string
	// Dir marks a folder. Big tells that the person agreed to a large copy.
	Dir, Big bool
	// Guard refuses programs and scripts, unless the config allows them.
	Guard bool
	// ReplaceLocal is the fingerprint of the edited copy that the person
	// agreed to replace.
	ReplaceLocal string
}

// HostCall runs a verb on a machine.
type HostCall func(host, verb string, params map[string]any) (json.RawMessage, error)

// Call runs a verb on the daemon that copies files here.
type Call func(verb string, params map[string]any, timeout time.Duration) (json.RawMessage, error)

// Job is a copy that has started. Finish opens the way to it when it ends.
type Job struct {
	Ask   Ask
	Place openedcopy.Place
	Far   string
}

// Prepared is what Prepare found. One of Ask, Open, Row and Note is set.
type Prepared struct {
	// Ask is a question for the person, in Text. Prepare runs again with it
	// when the person agrees.
	Ask  *Ask
	Text string
	// Note says why nothing opens. Level is its kind: info, warning or error.
	Note, Level string
	// Open is the path of a copy that is ready.
	Open string
	// Row is the transfer of a copy that has started, for Job.
	Row *session.TransferRow
	Job Job
}

type farStat struct {
	Exists bool             `json:"exists"`
	Info   session.FileInfo `json:"info"`
}

type farWalk struct {
	Entries []session.WalkEntry `json:"entries"`
	Bytes   int64               `json:"bytes"`
}

// Prepare looks at the file or folder that ask names on its machine and finds
// what to do next: open the copy that is here, ask the person first, wait for
// a copy that it started, or say why nothing opens. hint is a sentence that
// tells how to copy the file by hand. It waits on the network.
func Prepare(ask Ask, files config.FilesConfig, hint string, onHost HostCall, call Call) *Prepared {
	fill := func(text, more string) string {
		return strings.NewReplacer("{name}", printable(ask.Name), "{host}", printable(ask.Host), "{more}", more).Replace(text)
	}
	note := func(level, text, more string) *Prepared { return &Prepared{Note: fill(text, more), Level: level} }
	root, err := openedcopy.Root()
	if err != nil {
		return note("error", "tuios has no cache folder to copy {name} into.", "")
	}
	_, _ = openedcopy.Sweep(root, files.OpenCopyKeep(), time.Now())
	if ask.Guard && ask.Host != "" && !files.RemoteAllows(ask.Host, config.RemoteOpenSystem) {
		return note("info", "Open with the system app is off for files on other machines. Turn on files.remote.open_system.", "")
	}

	raw, err := onHost(ask.Host, "file-stat", map[string]any{"path": ask.Path})
	if err != nil {
		return note("error", "tuios could not reach {name} on {host}: {more}.", reason(err))
	}
	var st farStat
	if jsonx.Unmarshal(raw, &st) != nil || !st.Exists {
		return note("warning", "{name} is gone from {host}. tuios did not open it.", "")
	}
	var size int64
	count := 1
	var far string
	switch st.Info.Kind {
	case "file":
		if why := ProgramNote(ask.Name, false, st.Info.Perm, files); ask.Guard && why != "" {
			return note("warning", "{more}", why)
		}
		size = st.Info.Size
		far = openedcopy.FileFingerprint(st.Info.Size, st.Info.MTime)
	case "dir":
		if why := ProgramNote(ask.Name, true, 0, files); ask.Guard && why != "" {
			return note("warning", "{more}", why)
		}
		raw, err := onHost(ask.Host, "file-walk", map[string]any{"path": ask.Path})
		if session.VerbErrCode(err) == session.ErrVerbInvalidParams {
			return note("warning", "{name} on {host} holds more than "+strconv.Itoa(config.OpenCopyMaxFiles)+
				" files. tuios does not open a copy of it.{more}", hint)
		}
		if err != nil {
			return note("error", "tuios could not list {name} on {host}: {more}.", reason(err))
		}
		var w farWalk
		if err := jsonx.Unmarshal(raw, &w); err != nil {
			return note("error", "tuios could not read the list of {name} on {host}.", "")
		}
		size, count = w.Bytes, 0
		entries := make([]openedcopy.Entry, len(w.Entries))
		for i, e := range w.Entries {
			entries[i] = openedcopy.Entry{Rel: e.Rel, Size: e.Size, MTime: e.MTime, Dir: e.Dir}
			if !e.Dir {
				count++
			}
		}
		far = openedcopy.TreeFingerprint(entries)
		ask.Dir = true
	default:
		return note("warning", "{name} on {host} is a link. tuios does not copy links. Open the file it names.", "")
	}

	place, err := openedcopy.PlaceFor(root, ask.Host, ask.Path, ask.Name)
	if err != nil {
		return note("error", "tuios did not open {name}: {more}.", err.Error())
	}
	if rec, ok := openedcopy.ReadRecord(place.Record); ok {
		if local, err := openedcopy.LocalFingerprint(place.Path, rec.Dir); err == nil {
			switch {
			case rec.Far == far:
				openedcopy.Touch(place.Record)
				_ = openedcopy.SetReadOnly(place.Path, files.RemoteReadOnly())
				return &Prepared{Open: place.Path}
			case local != rec.Local && ask.ReplaceLocal != local:
				openedcopy.Touch(place.Record)
				ask.ReplaceLocal = local
				return &Prepared{Ask: &ask, Text: fill("{name} changed on {host}. Replace your edited copy? Click to discard your edits and copy this file again.", "")}
			}
		}
	}
	switch {
	case size > files.OpenCopyMaxBytes() || count > config.OpenCopyMaxFiles:
		return note("warning", "{name} on {host} is "+sizeText(size, count, ask.Dir)+". That is over the limit of "+
			units.Bytes(files.OpenCopyMaxBytes())+" for a copy to open.{more}", hint)
	case !ask.Big && (size > files.OpenCopyAskBytes() || count > config.OpenCopyAskFiles):
		ask.Big = true
		return &Prepared{Ask: &ask, Text: fill("{name} on {host} is {more}. Click to copy it here and open it.", sizeText(size, count, ask.Dir))}
	}

	if size > files.RemoteCacheBytes() {
		return note("warning", "{name} on {host} is "+units.Bytes(size)+". That is over the cache limit of {more}. "+
			"Change files.remote.cache_mb, or copy it to a folder here.", units.Bytes(files.RemoteCacheBytes()))
	}
	if entries, err := os.ReadDir(place.Dir); err == nil && len(entries) > 0 {
		rec, ok := openedcopy.ReadRecord(place.Record)
		local, err := openedcopy.LocalFingerprint(place.Path, rec.Dir)
		if !ok || err != nil || len(entries) != 1 || entries[0].Type()&os.ModeSymlink != 0 || (local != rec.Local && local != ask.ReplaceLocal) {
			return note("warning", "The local copy changed. Save your edits and open the file again.", "")
		}
	} else if err != nil && !os.IsNotExist(err) {
		return note("error", "Cannot check the local copy. Check the folder permissions.", "")
	}
	_, _ = openedcopy.Trim(root, files.RemoteCacheBytes()-size, place.Dir)
	_ = os.Remove(place.Record)
	if err := openedcopy.Remove(place.Dir); err != nil {
		return note("error", "tuios could not remove the old copy of {name}: {more}.", err.Error())
	}
	if err := os.MkdirAll(place.Dir, 0o700); err != nil {
		return note("error", "tuios could not make the folder for {name}: {more}.", err.Error())
	}
	params := map[string]any{
		"src":       map[string]any{"host": ask.Host, "path": ask.Path},
		"dst":       map[string]any{"path": place.Path},
		"conflict":  "replace",
		"keep_from": false,
	}
	if ask.Dir {
		params["conflict"], params["each"] = "merge", "replace"
	}
	raw, err = call("transfer-start", params, startTimeout)
	if err != nil {
		return note("error", "tuios could not start the copy of {name}: {more}.", reason(err))
	}
	var row session.TransferRow
	if jsonx.Unmarshal(raw, &row) != nil || row.ID == "" {
		return note("error", "tuios could not start the copy of {name}.", "")
	}
	return &Prepared{Row: &row, Job: Job{Ask: ask, Place: place, Far: far}}
}

// ProgramNote says why the system app does not open the file or folder name, ""
// when it does. perm is its permission bits.
func ProgramNote(name string, dir bool, perm uint32, files config.FilesConfig) string {
	if files.Remote.OpenPrograms || (dir || perm&0o111 == 0) && !config.IsProgramName(name) {
		return ""
	}
	return printable(name) + " can run as a program. tuios does not open programs or scripts with the system app. Turn on files.remote.open_programs to allow it."
}

// TypeOf returns the type of file that the person allows once, as ".pdf".
func TypeOf(name string) string { return strings.ToLower(path.Ext(name)) }

// TypeAsk is the question before the system app opens the first file of a type.
// copied names what opens for a file of another machine, "" for a file here.
func TypeAsk(name, copied string) (ask, why string) {
	what := "this type of file"
	if t := TypeOf(name); t != "" {
		what = t + " files"
	}
	ask = "Open " + printable(name)
	if copied != "" {
		ask = "Open a " + copied + " of " + printable(name)
	}
	return ask + " with the system app?", "tuios asks once for " + what + "."
}

// CopyWord is what a file of another machine opens as.
func CopyWord(files config.FilesConfig) string {
	if files.RemoteReadOnly() {
		return "read-only copy"
	}
	return "copy"
}

// Finish makes the copy of a job that ended ready to open and returns its path.
// note says why it is not ready.
func Finish(job Job, readOnly bool) (at, note string) {
	if err := openedcopy.KeepLinksInside(job.Place.Path); err != nil {
		return "", "The copy of " + printable(job.Ask.Name) + " has a link that leads out of it. Nothing was opened."
	}
	if err := openedcopy.SetReadOnly(job.Place.Path, readOnly); err != nil {
		return "", "tuios could not make the copy of " + printable(job.Ask.Name) + " read-only. Nothing was opened."
	}
	local, err := openedcopy.LocalFingerprint(job.Place.Path, job.Ask.Dir)
	if err != nil {
		return "", "The copy of " + printable(job.Ask.Name) + " is gone. Nothing was opened."
	}
	_ = openedcopy.WriteRecord(job.Place.Record, openedcopy.Record{
		Host: job.Ask.Host, Path: job.Ask.Path, Dir: job.Ask.Dir, Far: job.Far, Local: local,
	})
	return job.Place.Path, ""
}

func sizeText(size int64, files int, dir bool) string {
	switch {
	case !dir:
		return units.Bytes(size)
	case files == 1:
		return "1 file, " + units.Bytes(size)
	}
	return fmt.Sprintf("%d files, %s", files, units.Bytes(size))
}

func reason(err error) string {
	var verr *session.VerbCallError
	if errors.As(err, &verr) && verr.Message != "" {
		return printable(verr.Message)
	}
	return printable(err.Error())
}

func printable(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return -1
		}
		return r
	}, s))
}
