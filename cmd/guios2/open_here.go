package main

import (
	"encoding/json"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"time"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/actions"
	"github.com/Gaurav-Gosain/tuios/cmd/guios2/dialog"
	"github.com/Gaurav-Gosain/tuios/internal/faropen"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	copyPoll = 250 * time.Millisecond
	copyWait = 30 * time.Second
)

type opener struct {
	types map[string]bool
	jobs  map[string]bool
	start func(argv []string) error
	url   func(link string)
}

func newOpener() opener {
	return opener{types: map[string]bool{}, jobs: map[string]bool{}, start: func(argv []string) error {
		cmd := exec.Command(argv[0], argv[1:]...)
		if err := cmd.Start(); err != nil {
			return err
		}
		go func() { _ = cmd.Wait() }()
		return nil
	}}
}

func (a *app) openPathHere(id, link string) {
	at, ok := a.outputPath(id, link)
	if !ok {
		return
	}
	ask := faropen.Ask{Host: at.host, Path: at.path, Name: path.Base(filepath.ToSlash(at.path)), Guard: true}
	copied := faropen.CopyWord(a.cfg.Files)
	if at.host == "" {
		copied = ""
		info, err := os.Stat(at.path)
		if err != nil {
			a.notify(ask.Name + " is not on this machine. Check the path.")
			return
		}
		ask.Dir = info.IsDir()
		if why := faropen.ProgramNote(ask.Name, ask.Dir, uint32(info.Mode().Perm()), a.cfg.Files); why != "" {
			a.notify(why)
			return
		}
	}
	kind := faropen.TypeOf(ask.Name)
	if ask.Dir || a.opens.types[kind] || a.cfg.Files.Remote.OpenTypeAllowed(ask.Name) {
		a.openAsked(ask)
		return
	}
	question, why := faropen.TypeAsk(ask.Name, copied)
	a.ch.asker.Ask(dialog.Ask{Title: question, Subtitle: at.path, Detail: why, Action: "Open", Run: func() {
		a.opens.types[kind] = true
		a.openAsked(ask)
	}})
}

func (a *app) openAsked(ask faropen.Ask) {
	if ask.Host == "" {
		if a.openSystem(ask.Path, ask.Dir) {
			a.notify("Opened " + ask.Name + ".")
		}
		return
	}
	key := ask.Host + ":" + ask.Path
	if a.opens.jobs[key] {
		a.notify("The copy of " + ask.Name + " has not ended yet. It opens when it ends.")
		return
	}
	a.opens.jobs[key] = true
	files := a.cfg.Files
	word := faropen.CopyWord(files)
	verb := func(host, name string, params map[string]any, wait time.Duration) (json.RawMessage, error) {
		cl, err := a.clientOn(host)
		if err != nil {
			return nil, err
		}
		return cl.LongVerb(name, params, wait)
	}
	here := func(name string, params map[string]any, wait time.Duration) (json.RawMessage, error) {
		return verb("", name, params, wait)
	}
	end := func(note, at string) {
		a.postUI(func() {
			delete(a.opens.jobs, key)
			switch {
			case at == "":
				if note != "" {
					a.notify(note)
				}
			case a.openSystem(at, ask.Dir):
				a.notify("Opened a " + word + " of " + ask.Name + " from " + ask.Host + ".")
			}
		})
	}
	go func() {
		got := faropen.Prepare(ask, files, "", func(host, name string, params map[string]any) (json.RawMessage, error) {
			return verb(host, name, params, copyWait)
		}, here)
		switch {
		case got.Ask != nil:
			a.postUI(func() {
				delete(a.opens.jobs, key)
				q := dialog.Ask{Title: "Open a " + word + " of " + ask.Name + "?", Subtitle: ask.Host, Detail: got.Text, Action: "Open", Run: func() { a.openAsked(*got.Ask) }}
				if got.Ask.ReplaceLocal != "" {
					q.Action = "Replace my copy"
				}
				a.ch.asker.Ask(q)
			})
		case got.Row != nil:
			a.postUI(func() {
				a.notify("Copying " + ask.Name + " from " + ask.Host + ". It opens as a " + word + " when the copy ends.")
			})
			row := waitCopy(*got.Row, here)
			switch row.State {
			case "done":
				at, note := faropen.Finish(got.Job, files.RemoteReadOnly())
				end(note, at)
			case "failed":
				end("The copy of "+ask.Name+" stopped. "+plainText(row.Error)+"Nothing was opened.", "")
			case "cancelled":
				end("", "")
			default:
				end("tuios lost the copy of "+ask.Name+". Nothing was opened.", "")
			}
		default:
			end(got.Note, got.Open)
		}
	}()
}

func plainText(why string) string {
	if why == "" {
		return ""
	}
	return actions.PlainErr(errText(why)) + " "
}

type errText string

func (e errText) Error() string { return string(e) }

func waitCopy(row session.TransferRow, call faropen.Call) session.TransferRow {
	for misses := 0; misses < 20; {
		switch row.State {
		case "done", "failed", "cancelled":
			return row
		}
		time.Sleep(copyPoll)
		raw, err := call("transfer-list", map[string]any{}, copyWait)
		var list struct {
			Transfers []session.TransferRow `json:"transfers"`
		}
		if err != nil || json.Unmarshal(raw, &list) != nil {
			misses++
			continue
		}
		found := false
		for _, t := range list.Transfers {
			if t.ID == row.ID {
				row, found = t, true
			}
		}
		if !found {
			misses++
		}
	}
	return session.TransferRow{ID: row.ID, Name: row.Name, State: "lost"}
}

func (a *app) openSystem(at string, dir bool) bool {
	if argv := a.cfg.Files.OpenArgv(at, dir); argv != nil {
		if err := a.opens.start(argv); err != nil {
			a.notify("tuios could not start " + filepath.Base(argv[0]) + ". Check that it is installed.")
			return false
		}
		return true
	}
	link := url.URL{Scheme: "file", Path: filepath.ToSlash(at)}
	if runtime.GOOS == "windows" {
		link.Path = "/" + link.Path
	}
	if a.opens.url != nil {
		a.opens.url(link.String())
	} else {
		a.uiCtx.OpenURL(link.String())
	}
	return true
}
