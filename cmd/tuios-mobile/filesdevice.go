package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo"
	"github.com/Gaurav-Gosain/mygo/plugins/imagepicker"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

const sharedTogether = 300 * time.Millisecond

var errSystemFile = errors.New("The system did not give the file. Try again.")

type fileDevice struct {
	store   *files.Store
	private string
}

func (d fileDevice) pickFiles() ([]files.Taken, error) {
	return d.took(mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose files", Multiple: true}))
}

func (d fileDevice) takePhoto() ([]files.Taken, error) {
	p, err := imagepicker.Capture(context.Background())
	if err != nil || p == "" {
		return nil, err
	}
	named := filepath.Join(filepath.Dir(p), time.Now().Format("Photo 2006-01-02 15.04.05")+filepath.Ext(p))
	if os.Rename(p, named) == nil {
		p = named
	}
	return d.took([]string{p}, nil)
}

func (d fileDevice) took(paths []string, err error) ([]files.Taken, error) {
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	return d.store.Take(d.private, paths...)
}

func (d fileDevice) save(c files.Copy) (saved bool, err error) {
	p, err := d.store.Pack(c)
	if err != nil {
		return false, err
	}
	to, err := mygo.Dialog.SaveCopy(p, filepath.Base(p))
	if err != nil || to == "" {
		return false, err
	}
	d.store.MarkTaken(c.ID)
	return true, nil
}

func (d fileDevice) share(c files.Copy) error {
	p, err := d.store.Pack(c)
	if err != nil {
		return err
	}
	if err := mygo.Share(mygo.ShareOptions{Files: []string{p}}); err != nil {
		return err
	}
	d.store.MarkTaken(c.ID)
	return nil
}

type incoming struct {
	take func(paths ...string) ([]files.Taken, error)
	show func([]files.Taken, error)

	mu    sync.Mutex
	paths []string
	timer *time.Timer
}

func (d fileDevice) incoming(show func([]files.Taken, error)) *incoming {
	return &incoming{show: show, take: func(paths ...string) ([]files.Taken, error) {
		return d.store.Take(d.private, paths...)
	}}
}

func (in *incoming) add(p string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.paths = append(in.paths, p)
	if in.timer != nil {
		in.timer.Stop()
	}
	in.timer = time.AfterFunc(sharedTogether, in.flush)
}

func (in *incoming) flush() {
	in.mu.Lock()
	paths := in.paths
	in.paths = nil
	in.mu.Unlock()
	if len(paths) == 0 {
		return
	}
	got, err := in.take(paths...)
	if errors.Is(err, os.ErrNotExist) {
		err = errSystemFile
	}
	in.show(got, err)
}
