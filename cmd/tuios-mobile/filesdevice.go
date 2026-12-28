package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2"
	"github.com/Gaurav-Gosain/mygo/v2/plugins/imagepicker"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/media"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/viewer"
)

const sharedTogether = 300 * time.Millisecond

var errSystemFile = errors.New("The system did not give the file. Try again.")

type fileDevice struct {
	*files.Store
	private string
}

func (d fileDevice) PickFiles() ([]files.Taken, error) {
	return d.took(mygo.Dialog.Open(mygo.OpenDialogOptions{Title: "Choose files", Multiple: true}))
}

func (d fileDevice) TakePhoto() ([]files.Taken, error) {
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

func clipKind() phone.ClipKind {
	switch media.Clip() {
	case media.ClipPicture:
		return phone.ClipPicture
	case media.ClipFile:
		return phone.ClipFile
	}
	return phone.ClipNone
}

func (d fileDevice) paste() ([][]byte, []files.Taken, error) {
	picture := media.Clip() == media.ClipPicture
	paths, err := media.Paste()
	if err != nil || len(paths) == 0 {
		return nil, nil, err
	}
	if picture {
		images, err := media.Pictures(paths)
		return images, nil, err
	}
	taken, err := d.took(paths, nil)
	return nil, taken, err
}

func (d fileDevice) took(paths []string, err error) ([]files.Taken, error) {
	if err != nil || len(paths) == 0 {
		return nil, err
	}
	return d.Take(d.private, paths...)
}

func (d fileDevice) Save(c files.Copy) (saved bool, err error) {
	p, err := d.Pack(c)
	if err != nil {
		return false, err
	}
	to, err := mygo.Dialog.SaveCopy(p, filepath.Base(p))
	if err != nil || to == "" {
		return false, err
	}
	d.MarkTaken(c.ID)
	return true, nil
}

func (d fileDevice) Share(c files.Copy) error {
	p, err := d.Pack(c)
	if err != nil {
		return err
	}
	if err := mygo.Share(mygo.ShareOptions{Files: []string{p}}); err != nil {
		return err
	}
	d.MarkTaken(c.ID)
	return nil
}

func (d fileDevice) OpenWith(c files.Copy) error {
	p, err := d.Pack(c)
	if err != nil {
		return err
	}
	if err := viewer.Open(p); err != nil {
		return err
	}
	d.MarkTaken(c.ID)
	return nil
}

func (d fileDevice) savePicture(name string, data []byte) (bool, error) {
	p, err := d.Hold(name, data)
	if err != nil {
		return false, err
	}
	defer os.RemoveAll(filepath.Dir(p))
	to, err := mygo.Dialog.SaveCopy(p, filepath.Base(p))
	return to != "", err
}

func (d fileDevice) sharePicture(name string, data []byte) error {
	p, err := d.Hold(name, data)
	if err != nil {
		return err
	}
	return mygo.Share(mygo.ShareOptions{Files: []string{p}})
}

type incoming struct {
	mu    sync.Mutex
	d     *fileDevice
	show  func([]files.Taken, error)
	say   func(string)
	paths []string
	text  string
	timer *time.Timer
}

func (in *incoming) ready(d fileDevice, show func([]files.Taken, error), say func(string)) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.d, in.show, in.say = &d, show, say
	in.soonLocked()
}

func (in *incoming) add(p string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.paths = append(in.paths, p)
	in.soonLocked()
}

func (in *incoming) words(text string) {
	in.mu.Lock()
	defer in.mu.Unlock()
	in.text = text
	in.soonLocked()
}

func (in *incoming) soonLocked() {
	if in.d == nil || len(in.paths) == 0 && in.text == "" {
		return
	}
	if in.timer != nil {
		in.timer.Stop()
	}
	in.timer = time.AfterFunc(sharedTogether, in.flush)
}

func (in *incoming) flush() {
	in.mu.Lock()
	paths, text := in.paths, in.text
	in.paths, in.text = nil, ""
	d, show, say := in.d, in.show, in.say
	in.mu.Unlock()
	if len(paths) == 0 {
		if text != "" {
			say(text)
		}
		return
	}
	got, err := d.Take(d.private, paths...)
	if errors.Is(err, os.ErrNotExist) {
		err = errSystemFile
	}
	show(got, err)
}
