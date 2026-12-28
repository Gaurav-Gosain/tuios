package phone

import (
	"cmp"
	"errors"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	s "github.com/Gaurav-Gosain/mygo/v2/style"
	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
)

// sentFile is a file that goes with a message. The app copies a file of this
// device to the machine of the agent when the message goes. Of a file that is on
// that machine already, only the path goes.
type sentFile struct {
	Name string `json:"name"`
	// Path is where the file is: on this device, or on Machine when that is set.
	Path    string `json:"path"`
	Size    int64  `json:"size,omitempty"`
	Machine string `json:"machine,omitempty"`
	Folder  bool   `json:"folder,omitempty"`
	// There is the path of the copy on the machine of the agent, and At when the
	// app saw that it was complete.
	There string `json:"there,omitempty"`
	At    int64  `json:"at,omitempty"`
}

// trustThere is how long the app names a copy on a machine without a new one. The
// machine removes such copies after a day.
const trustThere = 20 * time.Hour

// here reports whether the file must be copied from this device first.
func (f sentFile) here() bool { return f.Machine == "" }

func (f sentFile) taken() files.Taken { return files.Taken{Name: f.Name, Path: f.Path, Size: f.Size} }

func (f sentFile) row() fileRow { return fileRow{Path: f.Path, Name: f.Name, Folder: f.Folder} }

func (f sentFile) line() string {
	switch {
	case !f.here():
		return "On " + f.Machine
	case f.Size == 0:
		return "Empty"
	}
	return sizeWords(f.Size)
}

func takenOf(list []sentFile) []files.Taken {
	var out []files.Taken
	for _, f := range list {
		if f.here() {
			out = append(out, f.taken())
		}
	}
	return out
}

func sizeOf(list []sentFile) (n int64) {
	for _, f := range takenOf(list) {
		n += f.Size
	}
	return n
}

// filesWords names the files of a message in a few words.
func filesWords(list []sentFile) string {
	if len(list) == 1 {
		return list[0].Name
	}
	return countOf(len(list), "file", "files")
}

var errFileName = errors.New("The name of this file has a character that a message cannot carry. Rename it first.")

// plainPath reports whether p stays one line of a message.
func plainPath(p string) bool {
	return !strings.ContainsFunc(p, func(r rune) bool {
		return r < ' ' || r >= 0x7f && r < 0xa0 || r == 0x2028 || r == 0x2029
	})
}

// whole is the message with the paths of its files.
func (u Unsent) whole() string {
	if len(u.Files) == 0 {
		return u.message()
	}
	var paths []string
	for _, f := range u.Files {
		if f.here() {
			paths = append(paths, f.There)
		} else {
			paths = append(paths, f.Path)
		}
	}
	return pathWords(u.message(), paths)
}

// needsCopies reports whether files of u are not on its machine yet, or are
// there for so long that the machine can have removed them.
func (u Unsent) needsCopies(now time.Time) bool {
	return slices.ContainsFunc(u.Files, func(f sentFile) bool {
		return f.here() && (f.There == "" || now.Sub(time.Unix(0, f.At)) > trustThere)
	})
}

// carryStep is how far the app is with the copies of a message.
type carryStep int

const (
	// carryAsks is while the app asks the machine where the files go.
	carryAsks carryStep = iota + 1
	// carryBegun is once the copies are on their way.
	carryBegun
)

// copiesOf reports the copies of the files of u: their paths on the machine by
// their paths here, how much is there, and why one stopped.
func (a *App) copiesOf(u Unsent) (there map[string]string, done float64, why string, begun bool) {
	there = map[string]string{}
	var size, moved int64
	for _, c := range a.Hooks.Files.Copies() {
		if c.For != files.ToMessage || c.Group != u.ID {
			continue
		}
		begun = true
		size, moved = size+c.Size, moved+c.Done
		switch c.State {
		case "done":
			there[c.Src.Path] = cmp.Or(c.Final, c.Target, c.Dst.Path)
		case "failed", "cancelled", "conflict":
			why = files.Why(c).Text
		}
	}
	if size > 0 {
		done = min(float64(moved)/float64(size), 1)
	}
	return there, done, why, begun
}

// carry brings the files of u to its machine before the message goes. It
// reports whether the message can go now.
func (a *App) carry(u Unsent) (Unsent, bool) {
	if !u.needsCopies(a.now()) {
		return u, true
	}
	f := a.Hooks.Files
	refuse := func(why string) (Unsent, bool) {
		delete(a.sends.carry, u.ID)
		a.out.settle(u.ID, func(v *Unsent) { v.State, v.Why = sendRefused, why })
		a.redraw()
		return u, false
	}
	if f == nil {
		return refuse("This device cannot open its files now.")
	}
	switch a.sends.carry[u.ID] {
	case carryAsks:
		return u, false
	case carryBegun:
		there, _, why, _ := a.copiesOf(u)
		if why != "" {
			return refuse(why)
		}
		list := slices.Clone(u.Files)
		for i, x := range list {
			if !x.here() {
				continue
			}
			p := there[f.Local(x.Path)]
			if p == "" {
				return u, false
			}
			list[i].There, list[i].At = p, a.now().UnixNano()
		}
		delete(a.sends.carry, u.ID)
		u.Files = list
		a.out.settle(u.ID, func(v *Unsent) { v.Files = list })
		return u, true
	}
	if a.sends.carry == nil {
		a.sends.carry = map[string]carryStep{}
	}
	a.sends.carry[u.ID] = carryAsks
	release := func() {}
	if a.Hooks.KeepRunning != nil {
		release = a.Hooks.KeepRunning("Sending files")
	}
	go func() {
		defer release()
		err := f.Carry(files.Agent{Machine: u.Machine, Session: u.Session, Window: u.Window, Name: u.Title, Harness: u.Harness, Talk: u.Talk}, u.ID, takenOf(u.Files))
		a.later(func() {
			if err == nil {
				a.sends.carry[u.ID] = carryBegun
				return
			}
			if m := a.machineOf(u.Machine); m == nil || !m.Up() {
				delete(a.sends.carry, u.ID)
				a.sends.after[u.ID] = a.now().Add(sendAgain)
				return
			}
			refuse(files.Explain(u.Machine, err).Text)
		})
	}()
	return u, false
}

// carryWords says how far the files of u are, or nothing once they are there.
func (a *App) carryWords(u Unsent) string {
	if a.Hooks.Files == nil || !u.needsCopies(a.now()) {
		return ""
	}
	_, done, _, begun := a.copiesOf(u)
	if !begun {
		return "Sending " + filesWords(u.Files)
	}
	return "Sending " + filesWords(u.Files) + ", " + strconv.Itoa(int(done*100)) + "%"
}

// endFiles removes the files of a message that is sent from this device.
func (a *App) endFiles(u Unsent) {
	delete(a.sends.carry, u.ID)
	if list := takenOf(u.Files); len(list) > 0 && a.Hooks.Files != nil {
		go a.Hooks.Files.Carried(u.ID, list)
	}
}

// stopFiles stops the copies of a message that the person deleted. The files
// stay on this device for Undo, until the app starts again.
func (a *App) stopFiles(u Unsent) {
	delete(a.sends.carry, u.ID)
	if a.Hooks.Files == nil || len(u.Files) == 0 {
		return
	}
	go func() {
		for _, c := range a.Hooks.Files.Copies() {
			if c.For == files.ToMessage && c.Group == u.ID && !c.Ended() {
				_ = a.Hooks.Files.Cancel(c.ID)
			}
		}
	}()
}

// boxFill is the part of the page that the pictures and files of a message box
// take at most. Then they scroll.
const boxFill = 0.3

// boxFillLeast is one row of them.
const boxFillLeast = 84

// fileChips are the files of a message that is not sent, each with its kind, its
// name and its size. open gives what a touch on a file does, or nil.
func (a *App) fileChips(list func() []sentFile, open func(sentFile) func(), remove func(i int)) {
	all := ui.NewMemoFunc(func() []sentFile {
		a.on()
		return slices.Clone(list())
	}, slices.Equal)
	ui.Show(func() bool { return len(all.Get()) > 0 }, func() {
		row(s.Wrap(true), s.Gap(8), s.PaddingBottom(10)).Children(func() {
			ui.Dynamic(func() {
				for i, f := range all.Get() {
					fileChip(f, open(f), func() { remove(i) })
				}
			})
		})
	})
}

func fileChip(f sentFile, open, remove func()) {
	row(s.MinHeight(56), s.MinWidth(0), s.MaxWidth(s.Percent(100)), s.NoShrink(true), s.Radius(14), s.Background(tone.Fill), s.PaddingLeft(6)).Children(func() {
		face := func() {
			Icon(f.row().icon(), 20, tone.Text2)
			column(s.Shrink(1), s.MinWidth(0), s.MaxWidth(220)).Children(func() {
				line(f.Name, font.Line, tone.Text).Style(s.SingleLine(true))
				line(f.line(), font.Small, tone.Text2).Style(s.SingleLine(true))
			})
		}
		shape := s.Of(s.Direction(s.Horizontal), s.Align(s.Center), s.Gap(10), s.PaddingX(8), s.PaddingY(6), s.MinHeight(48), s.Shrink(1), s.MinWidth(0), s.Radius(10))
		words := f.Name + ", " + f.line()
		if open == nil {
			readsAs(row(shape), words).Children(face)
		} else {
			tap(words+". Open", open).Style(shape).Children(face)
		}
		tap("Remove "+f.Name, remove).Style(s.Size(s.Px(48)), s.NoShrink(true), s.Radius(24), s.Align(s.Center), s.Justify(s.Center)).Children(func() { Icon("x", 16, tone.Text2) })
	})
}

// opensFile is what a touch on the chip of f does, or nil. page says that a page
// of the app can open over the box.
func (a *App) opensFile(f sentFile, page bool) func() {
	switch {
	case !f.here() && !page:
		return nil
	case !f.here() && f.Folder:
		return func() { a.openFiles(f.Machine, f.Path) }
	case !f.here():
		return func() {
			a.Open(Route{Kind: routeFile, Machine: f.Machine, Label: f.Path, Title: path.Base(f.Path)}, false)
		}
	case !a.Hooks.CanOpen || a.Hooks.Files == nil:
		return nil
	}
	return func() {
		go func() {
			c := files.Copy{For: files.ToOpen}
			c.Name, c.Dst.Path = f.Name, a.Hooks.Files.Local(f.Path)
			if err := a.Hooks.Files.OpenWith(c); err != nil {
				a.Toast("No app opens this file. " + err.Error())
			}
		}()
	}
}
