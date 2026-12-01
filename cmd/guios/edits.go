package main

import (
	"strings"
	"time"

	"github.com/Gaurav-Gosain/mygo/ui"
	"github.com/Gaurav-Gosain/mygo/ui/editor"

	"github.com/Gaurav-Gosain/tuios/internal/guios/git"
	"github.com/Gaurav-Gosain/tuios/internal/guios/proto"

	"github.com/Gaurav-Gosain/tuios/cmd/guios/locales"
)

type edited struct {
	saving bool
}

type editTarget struct {
	kind   string
	name   string
	pane   string
	path   string
	hash   *string
	buf    *editor.Buffer
	edits  *edited
	reload func()
}

func (t editTarget) dirty() bool { return t.buf != nil && t.buf.Modified() }

func (a *App) fileTarget(fv *fileView) editTarget {
	t := editTarget{kind: sideFiles, name: pathBase(fv.rel), pane: fv.pane, path: fv.path, hash: &fv.hash, edits: &fv.edits,
		reload: func() { fv.fetched = time.Time{} }}
	if fv.st != nil {
		t.buf = fv.st.Buffer
	}
	return t
}

func (a *App) diffTarget(sf *sideFile) editTarget {
	t := editTarget{kind: sideChanges, name: pathBase(sf.f.Path), pane: sf.pane, path: a.hostOf(sf.pane).joinPath(sf.root, sf.f.Path),
		hash: &sf.hash, edits: &sf.edits, reload: func() { a.fetchFile(sf, "") }}
	if sf.d != nil && !sf.patch {
		t.buf = sf.d.New
	}
	return t
}

func pathBase(p string) string { return p[strings.LastIndexAny(p, `/\`)+1:] }

func (a *App) viewTargets(v *sideView) []editTarget {
	var ts []editTarget
	if v.kind == sideFiles {
		if v.file != nil {
			if t := a.fileTarget(v.file); t.dirty() {
				ts = append(ts, t)
			}
		}
		return ts
	}
	for _, sf := range a.side.changes.files {
		if t := a.diffTarget(sf); t.dirty() {
			ts = append(ts, t)
		}
	}
	return ts
}

func (a *App) allTargets() []editTarget {
	var ts []editTarget
	for _, v := range a.side.views {
		if v.file != nil {
			if t := a.fileTarget(v.file); t.dirty() {
				ts = append(ts, t)
			}
		}
	}
	for _, sf := range a.side.changes.files {
		if t := a.diffTarget(sf); t.dirty() {
			ts = append(ts, t)
		}
	}
	return ts
}

func (a *App) saveFocused(v *sideView) {
	var t editTarget
	if v.kind == sideFiles && v.file != nil {
		t = a.fileTarget(v.file)
	} else if sf := a.side.changes.focus; sf != nil {
		t = a.diffTarget(sf)
	}
	if t.dirty() && !t.edits.saving {
		a.saveTargets([]editTarget{t}, nil)
	}
}

func (a *App) saveTargets(ts []editTarget, then func()) {
	left, failed := len(ts), false
	for _, t := range ts {
		a.saveText(t, false, func(ok bool) {
			failed = failed || !ok
			if left--; left == 0 && !failed && then != nil {
				then()
			}
		})
	}
}

func (a *App) saveText(t editTarget, force bool, done func(ok bool)) {
	cl := a.hostOf(t.pane).cl
	if cl == nil || t.buf == nil {
		done(false)
		return
	}
	text, v := bufferText(t.buf), t.buf.Version()
	t.edits.saving = true
	go func() {
		var written string
		err := cl.Call("fs.write", proto.FSWriteParams{Path: t.path, Hash: *t.hash, Text: text, Force: force}, &written)
		a.update(func() {
			t.edits.saving = false
			switch {
			case err != nil && strings.Contains(err.Error(), git.ErrChanged.Error()):
				a.askOverwrite(t, done)
			case err != nil:
				a.toast(locales.ViewerSaveFailed(t.name, err.Error()))
				done(false)
			default:
				*t.hash = written
				if t.buf.Version() == v {
					t.buf.MarkSaved()
				}
				done(true)
			}
		})
	}()
}

func (a *App) askOverwrite(t editTarget, done func(ok bool)) {
	if a.confirm != nil {
		a.toast(locales.ViewerConflictTitle(t.name))
		done(false)
		return
	}
	a.confirm = &confirmation{
		open:    true,
		title:   locales.ViewerConflictTitle(t.name),
		detail:  locales.ViewerConflictDetail(),
		action:  locales.ViewerOverwrite(),
		destroy: true,
		run:     func() { a.saveText(t, true, done) },
		alt:     locales.ViewerDiscard(),
		altRun: func() {
			discard(t)
			done(false)
		},
		altDestroy: true,
	}
}

func discard(t editTarget) {
	t.buf.MarkSaved()
	t.reload()
}

func (a *App) askToSave(ts []editTarget, then func()) {
	if len(ts) == 0 {
		then()
		return
	}
	title := locales.ViewerSaveMany(len(ts))
	if len(ts) == 1 {
		title = locales.ViewerSaveOne(ts[0].name)
	}
	a.confirm = &confirmation{
		open:   true,
		title:  title,
		detail: locales.ViewerSaveDetail(),
		action: locales.ViewerSave(),
		run:    func() { a.saveTargets(ts, then) },
		alt:    locales.ViewerDontSave(),
		altRun: func() {
			for _, t := range ts {
				discard(t)
			}
			then()
		},
		altDestroy: true,
	}
}

func closeButton(c *ui.Context, pal *palette, label string, dirty bool, fn func()) {
	if dirty {
		label = locales.ViewerUnsaved() + ". " + label
	}
	b := ui.ButtonBase(c.Key("close-side")).Size(hControl, 26).Radius(rRow).Center().Shrink(0).TextColor(pal.textMuted).Label(label).Tooltip(label)
	hovered := b.Hovered() || b.Pressed()
	if b.Pressed() {
		b.Background(pal.rowHover.Alpha(0.12))
	} else if hovered {
		b.Background(pal.rowHover).TextColor(pal.text)
	}
	b.Children(func() {
		if dirty && !hovered {
			ui.Box(c).Size(8, 8).Radius(4).Background(pal.textMuted)
			return
		}
		ui.Icon(c, closeIcon).Size(16, 16)
	})
	if b.Clicked() {
		fn()
	}
}

func bufferText(b *editor.Buffer) string {
	var sb strings.Builder
	_, _ = b.WriteTo(&sb)
	return sb.String()
}
