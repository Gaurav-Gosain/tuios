package phone_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/Gaurav-Gosain/mygo/v2/ui"

	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/files"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phone"
	"github.com/Gaurav-Gosain/tuios/cmd/tuios-mobile/phonetest"
	"github.com/Gaurav-Gosain/tuios/internal/appui"
	"github.com/Gaurav-Gosain/tuios/internal/session"
)

const (
	plusName  = "Add pictures or files"
	filesName = "Files, All kinds, up to 256 MB in a message"
	fromName  = "From devbox, A file or a folder. Only its path goes."
)

type plusRig struct {
	*rig
	d   device
	h   phone.Hooks
	got *phonetest.Files
}

func plusAt(t *testing.T, d device, h phone.Hooks, prep ...func(*phonetest.Backend)) *plusRig {
	t.Helper()
	b := phonetest.New()
	b.AnswerStarts()
	b.Talks["w4"] = appui.Page{Entries: phonetest.DoneTalk(), Cursor: "c1"}
	b.On["queue-prompt"] = func(string, map[string]any) (any, error) { return map[string]any{"Images": true}, nil }
	for _, fn := range prep {
		fn(b)
	}
	store := kept()
	h.Keep, h.Kept = store.Keep, store.Kept
	p := &plusRig{rig: &rig{t: t, b: b}, d: d, h: h, got: phonetest.NewFiles()}
	p.got.Picked = []files.Taken{{Name: "crash report.log", Path: "/tmp/1", Size: 48_000}, {Name: "../../plan & notes.pdf", Path: "/tmp/2", Size: 2_400_000}}
	const api = "/home/me/src/api"
	p.got.Tree[api] = []files.Entry{phonetest.Entry(api+"/docs", -1, time.Hour), phonetest.Entry(api+"/token.go", 1920, time.Hour), phonetest.Entry(api+"/"+phonetest.Unbroken[0]+".go", 10, time.Hour)}
	p.start()
	return p
}

func (p *plusRig) start() {
	p.t.Helper()
	h := p.h
	h.Files = p.got
	p.a = phone.New(p.b, h, phone.Settings{})
	p.got.Moved = p.a.FilesChanged
	p.Tester = ui.NewTesterWith(p.a.ClockView, p.d.w, p.d.h, ui.TesterOptions{Dark: true, Now: phonetest.Now})
	p.t.Cleanup(p.Tester.Close)
	p.SetInsets(p.d.top, p.d.right, p.d.bottom, p.d.left)
	p.settle()
}

func (p *plusRig) talk() {
	p.t.Helper()
	p.a.OpenAlert(phone.BuildInbox(p.b.Machines, "").Working[0])
	p.settle()
	p.until("the message box", func() bool { return p.named(plusName) })
}

func (p *plusRig) asked(what string) []string {
	return slices.DeleteFunc(slices.Clone(p.got.Calls()), func(c string) bool { return !strings.HasPrefix(c, what+" ") && c != what })
}

func (p *plusRig) queued() []string {
	return slices.DeleteFunc(p.b.Calls(), func(c string) bool { return !strings.HasPrefix(c, "queue ") })
}

// TestPlusShowsOnlyWhatWorks: the menu has a line for each thing that this
// device can do now.
func TestPlusShowsOnlyWhatWorks(t *testing.T) {
	pick := func(int) ([][]byte, error) { return nil, nil }
	shoot := func() ([]byte, error) { return nil, nil }
	paste := func() ([][]byte, []files.Taken, error) { return nil, nil, nil }
	clip := func(k phone.ClipKind) func() phone.ClipKind { return func() phone.ClipKind { return k } }
	camera := func(s phone.CameraState) func() phone.CameraState { return func() phone.CameraState { return s } }
	for name, c := range map[string]struct {
		h    phone.Hooks
		want []string
		away bool
	}{
		"a device with files only":     {phone.Hooks{}, []string{filesName, fromName}, false},
		"a phone":                      {phone.Hooks{Pick: pick, Shoot: shoot, Clip: clip(phone.ClipNone), Paste: paste}, []string{"Photos", "Camera", filesName, fromName}, false},
		"a phone without a camera":     {phone.Hooks{Pick: pick, Shoot: shoot, Camera: camera(phone.CameraNone)}, []string{"Photos", filesName, fromName}, false},
		"a picture in the clipboard":   {phone.Hooks{Pick: pick, Clip: clip(phone.ClipPicture), Paste: paste}, []string{"Photos", filesName, "Paste the picture", fromName}, false},
		"a file in the clipboard":      {phone.Hooks{Pick: pick, Clip: clip(phone.ClipFile), Paste: paste}, []string{"Photos", filesName, "Paste the file", fromName}, false},
		"a machine that does not call": {phone.Hooks{Pick: pick}, []string{"Photos", filesName}, true},
	} {
		t.Run(name, func(t *testing.T) {
			p := plusAt(t, aPhone, c.h)
			p.talk()
			if c.away {
				p.b.Change(func() { p.b.Machines[0].Status.State = "down" })
				p.a.Redraw()
				p.settle()
			}
			p.tap(plusName)
			for _, w := range c.want {
				p.until(w, func() bool { return p.named(w) })
			}
			for _, w := range []string{"Photos", "Camera", filesName, "Paste the picture", "Paste the file", fromName} {
				if !slices.Contains(c.want, w) && p.named(w) {
					t.Errorf("%q shows", w)
				}
			}
		})
	}
}

// TestFilesGoWithTheMessage: files show as chips. They go to the machine when the
// person sends, the line over the box says how far they are, and the message
// names their paths once they are there.
func TestFilesGoWithTheMessage(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.talk()
	p.tap(plusName)
	p.tap(filesName)
	p.until("the chips", func() bool { return p.named("Remove crash report.log") })
	p.sees("48 KB")
	p.sees("2.4 MB")
	if n := len(p.asked("carry")); n != 0 {
		t.Fatal("the files left the device before the person sent them")
	}
	p.write("Add a message", "Why does it stop?")
	p.tap("Send")
	p.until("the copies", func() bool { return len(p.asked("carry")) == 1 })
	p.got.Copied(0.4, "running", "")
	p.until("how far they are", func() bool { return p.HasText("Sending 2 files, 40%") })
	if q := p.queued(); len(q) != 0 {
		t.Fatalf("the message left before its files: %q", q)
	}
	p.got.Copied(1, "done", "")
	p.until("the message", func() bool { return len(p.queued()) == 1 })
	for _, w := range []string{"Why does it stop?\n", "/run/user/1000/tuios/drop/1/crash report.log\n", "plan & notes.pdf"} {
		if !strings.Contains(p.queued()[0], w) {
			t.Errorf("the message has no %q: %q", w, p.queued()[0])
		}
	}
	p.until("an empty box", func() bool { return !p.named("Remove crash report.log") && len(p.asked("carried")) == 1 })
}

// TestFilesThatFailSayWhy: a copy that stops keeps the message, says why, and
// goes again with one touch.
func TestFilesThatFailSayWhy(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.talk()
	p.tap(plusName)
	p.tap(filesName)
	p.until("the chips", func() bool { return p.named("Remove crash report.log") })
	p.tap("Send")
	p.until("the copies", func() bool { return len(p.asked("carry")) == 1 })
	p.got.Copied(0.5, "failed", session.ErrVerbDiskFull)
	p.until("the reason", func() bool { return p.HasText("Not sent. The disk is full. Free some room, then try again.") })
	p.tap("1 message waits")
	p.tap("Try again: 2 files")
	p.until("the copies again", func() bool { return len(p.asked("carry")) == 2 })
	p.got.Copied(1, "done", "")
	p.until("the message", func() bool { return len(p.queued()) == 1 })
	if q := p.queued()[0]; !strings.Contains(q, "Look at these files:\n/run/") {
		t.Errorf("the message is %q", q)
	}
}

// TestFilesSurviveARestart: what waits in the box is there again, and what was on
// its way goes on.
func TestFilesSurviveARestart(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.talk()
	p.tap(plusName)
	p.tap(filesName)
	p.until("the chips", func() bool { return p.named("Remove crash report.log") })
	p.tap("Remove crash report.log")
	p.until("one chip", func() bool { return !p.named("Remove crash report.log") && len(p.asked("drop")) == 1 })
	p.start()
	if got := p.asked("keeps"); !strings.Contains(got[len(got)-1], "notes.pdf") || strings.Contains(got[len(got)-1], "crash") {
		t.Fatalf("the app keeps %q", got)
	}
	p.talk()
	p.until("the chip after the restart", func() bool { return p.HasText("2.4 MB") })
	p.tap("Send")
	p.until("the copy", func() bool { return len(p.asked("carry")) == 1 })
	p.start()
	p.until("the copy after the restart", func() bool { return len(p.asked("carry")) == 2 })
	p.got.Copied(1, "done", "")
	p.until("the message", func() bool { return len(p.queued()) == 1 })
}

// TestOnlyThePathOfAFileOfTheMachineGoes: a file that is there already is not
// copied.
func TestOnlyThePathOfAFileOfTheMachineGoes(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.talk()
	p.tap(plusName)
	p.tap(fromName)
	p.until("the folder", func() bool { return p.named("Add folder") })
	p.write("Find by name", "token")
	p.until("the file", func() bool { return p.HasText("token.go") })
	for _, i := range p.AccessAll() {
		if strings.HasPrefix(i.Name, "token.go") && i.Role == ui.RoleButton {
			p.tap(i.Name)
			break
		}
	}
	p.until("the chip", func() bool { return p.named("Remove token.go") })
	p.sees("On devbox")
	p.tap("Send")
	p.until("the message", func() bool { return len(p.queued()) == 1 })
	if q := p.queued()[0]; !strings.Contains(q, "Look at this file:\n/") || !strings.HasSuffix(strings.TrimSpace(q), "/token.go") {
		t.Errorf("the message is %q", q)
	}
	if n := len(p.asked("carry")); n != 0 {
		t.Error("the file was copied")
	}
}

// TestLimitedPairingGetsNoFiles: a device without the right for files gets the
// way to allow it, and no chooser.
func TestLimitedPairingGetsNoFiles(t *testing.T) {
	for _, name := range []string{filesName, fromName} {
		p := plusAt(t, aPhone, phone.Hooks{}, func(b *phonetest.Backend) { b.Machines[0].Rights = allows("list", "write", "transcripts") })
		p.talk()
		p.tap(plusName)
		p.tap(name)
		p.until("how to allow it", func() bool { return p.HasText("OK") || p.named("OK") })
		if len(p.asked("pick")) != 0 || p.named("Find by name") {
			t.Errorf("%s opens for a device without the right", name)
		}
	}
}

// TestTheLimitIsSaidBeforeTheUpload: too much for one message never leaves.
func TestTheLimitIsSaidBeforeTheUpload(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.got.Picked = []files.Taken{{Name: "disk.img", Path: "/tmp/1", Size: 300 << 20}}
	p.talk()
	p.tap(plusName)
	p.tap(filesName)
	p.until("the limit", func() bool {
		return p.HasText("Not added. A message takes up to 256 MB of files, and this makes 315 MB.")
	})
	if len(p.asked("drop")) != 1 || len(p.asked("keep")) != 0 || p.named("Remove disk.img") {
		t.Errorf("the calls are %q", p.got.Calls())
	}
}

// TestCameraAsksAtTheFirstTouch: the system asks when the person touches Camera,
// and not before. The picture comes after a yes, and words after a no.
func TestCameraAsksAtTheFirstTouch(t *testing.T) {
	for name, answer := range map[string]phone.CameraState{"yes": phone.CameraOn, "no": phone.CameraOff} {
		t.Run(name, func(t *testing.T) {
			state, asked, shots := phone.CameraAsk, 0, 0
			p := plusAt(t, aPhone, phone.Hooks{
				Camera: func() phone.CameraState { return state }, AskCamera: func() { asked++ },
				Shoot: func() ([]byte, error) { shots++; return pngOf(t, 300, 400), nil },
			})
			p.talk()
			p.tap(plusName)
			if asked != 0 {
				t.Fatal("the menu alone asks for the camera")
			}
			p.tap("Camera")
			if asked != 1 || shots != 0 {
				t.Fatalf("asked %d times, %d pictures", asked, shots)
			}
			state = answer
			p.a.Redraw()
			p.settle()
			if answer == phone.CameraOff {
				p.sees("tuios is not allowed to use the camera. Allow it in the device settings.")
				if shots != 0 {
					t.Error("the camera opened")
				}
				return
			}
			p.until("the picture", func() bool { return p.named("Remove the picture") })
		})
	}
}

// TestPasteFillsTheBox: a picture of the clipboard gets its small copy, and a file
// its chip.
func TestPasteFillsTheBox(t *testing.T) {
	kind := phone.ClipPicture
	var bad error
	p := plusAt(t, aPhone, phone.Hooks{Clip: func() phone.ClipKind { return kind }, Paste: func() ([][]byte, []files.Taken, error) {
		if kind == phone.ClipPicture {
			return [][]byte{pngOf(t, 300, 400)}, nil, bad
		}
		return nil, []files.Taken{{Name: "sheet.csv", Path: "/tmp/3", Size: 900}}, bad
	}})
	p.talk()
	p.tap(plusName)
	p.until("the line", func() bool { return p.named("Paste the picture") })
	p.tap("Paste the picture")
	p.until("the picture", func() bool { return p.named("Remove the picture") })
	kind = phone.ClipFile
	p.tap(plusName)
	p.until("the line", func() bool { return p.named("Paste the file") })
	p.tap("Paste the file")
	p.until("the file", func() bool { return p.named("Remove sheet.csv") && p.named("Remove the picture") })
	bad = errors.New("gone")
	p.tap(plusName)
	p.until("the line", func() bool { return p.named("Paste the file") })
	p.tap("Paste the file")
	p.until("the reason", func() bool { return p.HasText("The app could not read the clipboard. Copy it again.") })
	if !p.named("Remove sheet.csv") {
		t.Error("the box lost what it had")
	}
}

// TestNewAgentGetsFiles: the box of New has the same choices. A file of a machine
// leaves the box when the agent starts on another one.
func TestNewAgentGetsFiles(t *testing.T) {
	p := plusAt(t, aPhone, phone.Hooks{})
	p.tap("New")
	p.shows("web")
	p.write(newField, "Read these")
	p.tap(plusName)
	p.tap(filesName)
	p.until("the chips", func() bool { return p.named("Remove crash report.log") })
	p.tap("Start")
	p.until("the copies", func() bool { return len(p.asked("carry")) == 1 })
	p.got.Copied(1, "done", "")
	p.until("the message", func() bool { return len(p.queued()) == 1 })
	if q := p.queued()[0]; !strings.Contains(q, "Read these\n/run/") {
		t.Errorf("the message is %q", q)
	}
}

// TestPlusFits: each part of the menu, of the list of files and of the chips is
// inside the screen.
func TestPlusFits(t *testing.T) {
	pick := func(int) ([][]byte, error) { return nil, nil }
	eachSize(t, "plus", func(t *testing.T, d device, page *phonetest.Page, size func(*rig)) {
		p := plusAt(t, d, phone.Hooks{Pick: pick, Shoot: func() ([]byte, error) { return nil, nil }, Camera: func() phone.CameraState { return phone.CameraOff }})
		p.got.Picked = []files.Taken{{Name: phonetest.Unbroken[0] + ".txt", Path: "/tmp/1", Size: 1}, {Name: "a.md", Path: "/tmp/2", Size: 1}}
		size(p.rig)
		p.talk()
		p.tap(plusName)
		p.rig.inside(page, d)
		p.tap(filesName)
		p.until("the chips", func() bool { return p.named("Remove a.md") })
		p.rig.inside(page, d)
		p.tap(plusName)
		p.tap(fromName)
		p.until("the folder", func() bool { return p.named("Add folder") })
		p.rig.inside(page, d)
	})
}

func TestPicturesWaitForTheMachineCheck(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		pic := pngOf(t, 2400, 900)
		answers := make(chan bool, 2)
		defer close(answers)
		p := plusAt(t, aPhone, phone.Hooks{Pick: func(int) ([][]byte, error) { return [][]byte{pic}, nil }}, func(b *phonetest.Backend) {
			b.On["queue-prompt"] = func(string, map[string]any) (any, error) {
				return map[string]any{"Images": <-answers}, nil
			}
		})
		p.talk()
		p.tap(plusName)
		p.tap("Photos")
		synctest.Wait()
		p.until("the picture check", func() bool { return len(p.called("queue-prompt")) > 0 })
		p.settle()
		send, ok := p.AccessNamed("Send")
		answers <- false
		if !ok || !send.Disabled {
			t.Error("Send was available before the machine confirmed picture support.")
		}
		p.shows("This machine cannot confirm picture support. Check the connection and the tuios version.")
		if !p.named("Remove the picture") || !p.named("Try again") {
			t.Fatal("The app did not keep the picture for another try.")
		}
		answers <- true
		p.tap("Try again")
		p.until("the machine enables Send", func() bool {
			send, ok := p.AccessNamed("Send")
			return ok && !send.Disabled
		})
	})
}
