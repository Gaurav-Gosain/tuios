package cli

import (
	"errors"
	"path/filepath"

	"tuios.dev/tml"
	"tuios.dev/ui/cli/editor"
)

func (a *tmlApp) repair(what, ptr string) {
	for _, d := range a.data {
		if d.ptr != ptr {
			continue
		}
		if what == "pick" {
			p, err := editor.NewFilePicker(a.list, d.file)
			if err != nil {
				a.s.Say(err.Error())
				return
			}
			a.picker, a.pickAt = p, d
			return
		}
		if d.stop != nil && d.file != "" {
			if err := there(d.file); err != nil {
				why := err.Error()
				if s := filepath.Base(d.file); why == s+" is not there" {
					why = s + " is still not there"
				}
				a.post(d.ptr+"_error", why)
				a.apply()
				return
			}
		}
		a.again(d)
		return
	}
	a.s.Say("This app was started without its commands")
}

func (a *tmlApp) moved(name string) {
	d := a.pickAt
	a.pickAt = nil
	if name == "" || d == nil {
		return
	}
	was := d.file
	if err := a.keepFile(was, name); err != nil {
		a.s.Say("This works until you close the app. The app does not remember the new place.")
	}
	for i, o := range a.data {
		if o.file != was {
			continue
		}
		if o.stop != nil {
			o.stop()
		}
		d := &dataSource{ptr: o.ptr, cmd: editor.FileCommand(name), file: name, format: o.format, app: o.app, fields: o.fields, every: o.every, again: make(chan struct{}, 1)}
		a.known.add(commandKey([]string{"sh", "-c", d.cmd}))
		a.data[i] = d
		a.again(d)
	}
}

func (a *tmlApp) keepFile(was, name string) error {
	if a.file == "" {
		return errors.New("the app has no file")
	}
	f := &appFile{path: a.file}
	src, err := f.open()
	if err != nil {
		return err
	}
	if src == nil {
		return errors.New("the app has no file")
	}
	if src, err = editor.MoveFile(src, was, name); err != nil {
		return err
	}
	if _, _, err := tml.Check(src, nil); err != nil {
		return err
	}
	return f.write("", src)
}
