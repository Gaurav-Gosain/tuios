package phone

import (
	"cmp"
	"context"
	"path"
	"slices"
	"strconv"
	"strings"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

// ClipKind is what the clipboard holds for a message, besides words.
type ClipKind int

// The kinds of the clipboard.
const (
	ClipNone ClipKind = iota
	ClipPicture
	ClipFile
)

// plusBox is a message box that takes pictures and files.
type plusBox struct {
	pics  func() []picture
	files func() []sentFile
	// from is the machine that gets the message, and the folder of its work.
	from func() (machine, dir string)
	busy func() bool
	// begin shows that something is on its way into the box. end takes the new
	// content, and what the person must know.
	begin func(words string)
	end   func(pics []picture, list []sentFile, note string)
}

// hasPlus reports whether this device can put something into a message.
func (a *App) hasPlus() bool { return a.Hooks.Pick != nil || a.Hooks.Files != nil }

// plus opens the menu of what can go into the box.
func (a *App) plus(b plusBox) {
	if ui.Untrack(b.busy) {
		return
	}
	machine, dir := "", ""
	ui.Untrack(func() bool { machine, dir = b.from(); return true })
	clip := a.clipNow()
	a.fs.show(&fileMenu{title: "Add to the message", lines: 5, body: func() {
		column(s.MarginLeft(-14)).Children(func() {
			a.plusRows(b, machine, dir, clip, a.fs.rowsOf)
		})
	}})
}

// clipNow reads what the clipboard holds, off the main thread.
func (a *App) clipNow() *ui.Signal[ClipKind] {
	clip := ui.NewSignal(ClipNone)
	if a.Hooks.Clip != nil {
		go func() {
			if k := a.Hooks.Clip(); k != ClipNone {
				a.later(func() { clip.Set(k) })
			}
		}()
	}
	return clip
}

// plusRows shows the choices that work now, and follows the camera, the
// clipboard and the machine.
func (a *App) plusRows(b plusBox, machine, dir string, clip *ui.Signal[ClipKind], show func([]fileChoice)) {
	type shape struct {
		cam  CameraState
		clip ClipKind
		up   bool
	}
	ui.DynamicOn(func() shape { a.on(); return shape{a.cameraFor(), clip.Get(), a.isUp(machine)} }, func(is shape) {
		show(a.plusChoices(b, machine, dir, is.clip))
	})
}

func (a *App) plusChoices(b plusBox, machine, dir string, clip ClipKind) []fileChoice {
	var list []fileChoice
	if a.Hooks.Pick != nil {
		list = append(list, fileChoice{"image", "Photos", "", func() { a.addPhotos(b) }})
	}
	if cam := a.cameraFor(); a.Hooks.Shoot != nil && cam != CameraNone {
		c := fileChoice{"camera", "Camera", "", func() { a.withCamera(func() { a.addShot(b) }) }}
		if cam == CameraOff {
			c.line = "tuios is not allowed to use the camera. Opens the device settings."
		}
		list = append(list, c)
	}
	if a.Hooks.Files != nil {
		list = append(list, fileChoice{"file-text", "Files", "All kinds, up to " + strconv.Itoa(files.MostBytes>>20) + " MB in a message", func() {
			if a.mayFiles(machine) {
				a.addFiles(b, "Adding files", a.Hooks.Files.PickFiles)
			}
		}})
	}
	if clip != ClipNone && a.Hooks.Paste != nil {
		name := "Paste the picture"
		if clip == ClipFile {
			name = "Paste the file"
		}
		list = append(list, fileChoice{"clipboard-paste", name, "", func() { a.addPasted(b, machine) }})
	}
	if a.Hooks.Files != nil && machine != "" && a.isUp(machine) {
		list = append(list, fileChoice{"laptop", "From " + machine, "A file or a folder. Only its path goes.", func() {
			if a.mayFiles(machine) {
				a.fs.show(a.machineFiles(machine, dir, func(f sentFile) { a.addNamed(b, f) }))
			}
		}})
	}
	return list
}

// mayFiles reports whether machine lets this device use files. When it does
// not, the app says how to allow it.
func (a *App) mayFiles(machine string) bool { return machine == "" || a.may(machine, "files") }

func (a *App) cameraFor() CameraState {
	if a.Hooks.Camera == nil {
		return CameraOn
	}
	return a.Hooks.Camera()
}

// withCamera runs fn once the system lets the app use the camera. The system
// asks the person at the first use, and not again.
func (a *App) withCamera(fn func()) {
	switch a.cameraFor() {
	case CameraAsk:
		if a.Hooks.AskCamera == nil {
			fn()
			return
		}
		a.fs.camera = fn
		a.Hooks.AskCamera()
	case CameraOff:
		if a.Hooks.CameraSettings != nil {
			a.Hooks.CameraSettings()
			return
		}
		a.say("tuios is not allowed to use the camera. Allow it in the device settings.", nil)
	case CameraOn:
		fn()
	}
}

// followCamera goes on after the person answered the question of the system.
func (f *filing) followCamera() {
	ui.Watch(func() CameraState { f.a.on(); return f.a.cameraFor() }, func(now, _ CameraState) {
		fn := f.camera
		if fn == nil || now == CameraAsk {
			return
		}
		f.camera = nil
		if now == CameraOn {
			fn()
			return
		}
		f.a.say("tuios is not allowed to use the camera. Allow it in the device settings.", nil)
	})
}

func (a *App) addPhotos(b plusBox) {
	b.begin("Adding pictures")
	a.pickPictures(b.pics(), func(list []picture, why string) { b.end(list, b.files(), why) })
}

const (
	fullOfPictures = "Remove a picture before you add another. Each message takes up to eight."
	noPictureCame  = "The app could not add the picture. Try again."
)

// withPictures puts images behind have.
func withPictures(have []picture, images [][]byte) []picture {
	next := 0
	for _, p := range have {
		next = max(next, p.id+1)
	}
	list := slices.Clone(have)
	for i, data := range images {
		thumb, _ := ui.DecodeBitmapScaled(data, thumbSide*3)
		list = append(list, picture{next + i, data, thumb})
	}
	return list
}

func (a *App) addShot(b plusBox) {
	if len(b.pics()) >= maxPictures {
		b.end(b.pics(), b.files(), fullOfPictures)
		return
	}
	b.begin("Adding a picture")
	have := b.pics()
	go func() {
		data, err := a.Hooks.Shoot()
		var list []picture
		if err == nil && len(data) > 0 {
			list = withPictures(have, [][]byte{data})
		}
		a.later(func() {
			switch {
			case err != nil:
				b.end(b.pics(), b.files(), noPictureCame)
			case list == nil:
				b.end(b.pics(), b.files(), "")
			default:
				b.end(list, b.files(), "")
			}
		})
	}()
}

func (a *App) addPasted(b plusBox, machine string) {
	b.begin("Reading the clipboard")
	have := b.pics()
	go func() {
		images, taken, err := a.Hooks.Paste()
		pics := have
		if err == nil && len(images) > 0 && len(have)+len(images) <= maxPictures {
			pics = withPictures(have, images)
		}
		a.later(func() {
			switch {
			case err != nil:
				b.end(b.pics(), b.files(), "The app could not read the clipboard. Copy it again.")
			case len(taken) > 0 && !a.mayFiles(machine):
				go a.Hooks.Files.Drop(taken)
				b.end(b.pics(), b.files(), "")
			case len(taken) > 0:
				a.keepFiles(b, taken)
			case len(images) > 0 && len(pics) == len(have):
				b.end(b.pics(), b.files(), fullOfPictures)
			case len(images) == 0:
				b.end(b.pics(), b.files(), "The clipboard has no picture and no file now.")
			default:
				b.end(pics, b.files(), "")
			}
		})
	}()
}

func (a *App) addFiles(b plusBox, words string, pick func() ([]files.Taken, error)) {
	b.begin(words)
	go func() {
		got, err := pick()
		a.later(func() {
			switch {
			case err != nil:
				b.end(b.pics(), b.files(), "No file came. "+err.Error())
			case len(got) == 0:
				b.end(b.pics(), b.files(), "")
			default:
				a.keepFiles(b, got)
			}
		})
	}()
}

// keepFiles puts files that came into the app into the box, when a message can
// take them.
func (a *App) keepFiles(b plusBox, got []files.Taken) {
	var size int64
	for _, f := range got {
		size += f.Size
	}
	if all := size + sizeOf(b.files()); all > files.MostBytes {
		go a.Hooks.Files.Drop(got)
		b.end(b.pics(), b.files(), "Not added. A message takes up to "+strconv.Itoa(files.MostBytes>>20)+" MB of files, and this makes "+sizeWords(all)+".")
		return
	}
	go func() {
		kept, err := a.Hooks.Files.Keep(got)
		if err != nil {
			a.Hooks.Files.Drop(got)
		}
		a.later(func() {
			if err != nil {
				b.end(b.pics(), b.files(), "The device cannot keep this file. Free some space and try again.")
				return
			}
			list := slices.Clone(b.files())
			for _, f := range kept {
				list = append(list, sentFile{Name: f.Name, Path: f.Path, Size: f.Size})
			}
			b.end(b.pics(), list, "")
		})
	}()
}

// addNamed puts the path of a file of a machine into the box.
func (a *App) addNamed(b plusBox, f sentFile) {
	list := b.files()
	switch {
	case !plainPath(f.Path):
		b.end(b.pics(), list, errFileName.Error())
	case slices.ContainsFunc(list, func(o sentFile) bool { return o.Machine == f.Machine && o.Path == f.Path }):
	default:
		b.end(b.pics(), append(slices.Clone(list), f), "")
	}
}

// mostNamed is how many names the list of a folder shows. A search finds the
// others.
const mostNamed = 200

// machineFiles shows the files of a machine, from the folder dir on. A touch on
// one gives its path to add.
func (a *App) machineFiles(machine, dir string, add func(sentFile)) *fileMenu {
	pick := func(name, at string, folder bool) {
		a.fs.hide()
		add(sentFile{Name: name, Path: at, Machine: machine, Folder: folder})
	}
	return &fileMenu{title: "From " + machine, body: func() {
		type ask struct{ dir, query string }
		at, query := ui.NewSignal(dir), ui.NewSignal("")
		got := ui.NewAsync(func() ask { return ask{at.Get(), strings.TrimSpace(query.Get())} }, func(ctx context.Context, q ask) (listing, error) {
			if q.query == "" {
				return a.readList(ctx, machine, q.dir, listAsk{}), nil
			}
			return a.readList(ctx, machine, q.dir, listAsk{What: files.ByName, Query: q.query}), nil
		})
		field(query, "Find by name", "search").ReturnKey(ui.ReturnDone)
		ui.Loading(func() { txt("Reading the folder", font.Body, tone.Text2) }, func() {
			ui.Dynamic(func() {
				l := got.Get()
				if l.Problem.Text != "" {
					txt(l.Problem.Text, font.Line, tone.Err)
					button("Open the home folder", lookPlain, func() { query.Set(""); at.Set("") }).Style(s.AlignSelf(s.Start))
					return
				}
				if ui.Untrack(query.Get) == "" && l.Dir != "" {
					row(s.Gap(8)).Children(func() {
						if up := path.Dir(l.Dir); up != l.Dir {
							iconButton("arrow-left", "The folder above", func() { at.Set(up) }).Style(s.MarginLeft(-12))
						}
						column(s.Grow(1), s.Basis(0), s.MinWidth(0)).Children(func() {
							name := folderName(l.Dir)
							if l.Dir == l.Home {
								name = "Home folder"
							}
							line(name, font.Name, tone.Text)
							pathLine(a.fs.short(machine, l.Dir), font.Line, tone.Text2)
						})
						button("Add folder", lookPlain, func() { pick(path.Base(l.Dir), l.Dir, true) }).Style(s.NoShrink(true))
					})
				}
				if len(l.Rows) == 0 {
					txt(cmp.Or(l.Note, "No files here."), font.Line, tone.Text2)
					return
				}
				card(func() {
					for i, r := range l.Rows[:min(len(l.Rows), mostNamed)] {
						it := item{Icon: r.icon(), Name: fixed(r.Name), Line: fixed(r.Line), First: i == 0, NoChevron: !r.Folder, Tap: func() { pick(r.Name, r.Path, false) }}
						if r.Folder {
							it.Tap = func() { query.Set(""); at.Set(r.Path) }
						}
						it.show()
					}
				})
				switch {
				case len(l.Rows) > mostNamed:
					txt("This list shows "+strconv.Itoa(mostNamed)+" names. Type a name to find the others.", font.Line, tone.Text2)
				case l.Note != "":
					txt(l.Note, font.Line, tone.Text2)
				}
			})
		})
	}}
}
