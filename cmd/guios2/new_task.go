package main

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Gaurav-Gosain/mygo/v2/transfer"

	"github.com/Gaurav-Gosain/tuios/cmd/guios2/newtask"
	"github.com/Gaurav-Gosain/tuios/internal/config"
	"github.com/Gaurav-Gosain/tuios/internal/guios/client"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"
)

const taskImageMax = 32 << 20

var taskImageTypes = map[transfer.Format]string{transfer.PNG: ".png", "image/jpeg": ".jpg", "image/gif": ".gif", "image/webp": ".webp"}

func (a *app) wireNewTask() {
	a.ch.newTask = newtask.New(newtask.Deps{
		Where: a.taskPlace,
		Call: func(host string) (newtask.Caller, error) {
			cl, err := a.clientOn(host)
			if err != nil {
				return nil, err
			}
			return cl, nil
		},
		Hosts:     a.otherHosts,
		ReposRoot: config.HostReposRoot,
		Image:     a.pastedImage,
		Notify:    a.notify,
		Post:      a.postUI,
	})
	a.ch.reg.Handle(a.ch.newTask.Show, "prefix_new_task")
}

func (a *app) taskPlace() (newtask.Place, bool) {
	ss := a.st.Active()
	if ss == nil {
		return newtask.Place{}, false
	}
	data := ss.Data.Peek()
	at := newtask.Place{Session: a.selectedSessionName(), Host: ss.Host, Window: ss.Focus.Peek(), Dir: data.WorkDir()}
	if at.Dir == "" {
		at.Dir = proto.Home()
	}
	return at, at.Session != ""
}

func (a *app) clientOn(host string) (*client.Client, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	cl := a.localClient
	if host != "" {
		cl = a.remoteClients[host]
	}
	switch {
	case cl != nil:
		return cl, nil
	case host != "":
		return nil, errors.New(host + " is not connected")
	}
	return nil, errNoDaemon
}

func (a *app) otherHosts() []string {
	if a.hm == nil {
		return nil
	}
	var out []string
	for _, r := range a.hm.Reports.Peek() {
		if r.Host != "" && !slices.Contains(out, r.Host) {
			out = append(out, r.Host)
		}
	}
	return out
}

func (a *app) pastedImage(text string) (newtask.Image, bool) {
	if text = strings.Trim(strings.TrimSpace(text), "'\""); text != "" {
		name := filepath.Base(text)
		ext := strings.ToLower(filepath.Ext(name))
		if !filepath.IsAbs(text) || !slices.Contains([]string{".png", ".jpg", ".jpeg", ".gif", ".webp"}, ext) {
			return newtask.Image{}, false
		}
		info, err := os.Stat(text)
		if err != nil || !info.Mode().IsRegular() || info.Size() > taskImageMax {
			return newtask.Image{}, false
		}
		data, err := os.ReadFile(text)
		return newtask.Image{Name: name, Data: data}, err == nil && len(data) > 0
	}
	if a.uiCtx == nil {
		return newtask.Image{}, false
	}
	d := a.uiCtx.Clipboard().Data()
	for _, f := range d.Formats() {
		if _, ok := taskImageTypes[f]; ok {
			data, err := d.Read(f)
			return newtask.Image{Data: data}, err == nil && len(data) > 0
		}
	}
	return newtask.Image{}, false
}
