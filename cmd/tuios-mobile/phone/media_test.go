//go:build mygo0

package phone

import (
	"bytes"
	"encoding/json"
	"errors"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	dc "github.com/Gaurav-Gosain/tuios/internal/daemonclient"
)

func samplePicture(t *testing.T, n uint8) []byte {
	t.Helper()
	var b bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	img.Set(0, 0, color.RGBA{n, 0, 0, 255})
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func allowPictures(verb string, p map[string]any, out any) error {
	if verb != "queue-prompt" || p["check_images"] != true || len(p) != 3 {
		return errors.New("unexpected request")
	}
	return json.Unmarshal([]byte(`{"images":true}`), out)
}

func TestPicturesStayWithDraft(t *testing.T) {
	r := safeApp(t, 800, 1280)
	first, second := samplePicture(t, 1), samplePicture(t, 2)
	r.b.changes = allowPictures
	r.a.Hooks.Pick = func(int) ([][]byte, error) { return [][]byte{first, second}, nil }
	d := r.openReader(t)
	const caption = "  Compare this screenshot.\n"
	*d = caption
	frames(r.tt)
	click(t, r.tt, "Add pictures")
	until(t, r.tt, "two pictures", func() bool { _, ok := r.tt.Access("Remove picture 2"); return ok })
	click(t, r.tt, "Remove picture 1")
	until(t, r.tt, "the removal did not finish", func() bool { return len(r.a.mediaFor(*r.a.top()).images) == 1 })
	r.tt.SetSize(1280, 800)
	frames(r.tt)
	r.pass(time.Second)
	r.start()
	d = r.openReader(t)
	m := r.a.mediaFor(*r.a.top())
	until(t, r.tt, "the picture check", func() bool { return m.check != nil && m.check.ready })
	if *d != caption || len(m.images) != 1 || !bytes.Equal(m.images[0], second) {
		t.Fatal("the restored draft changed")
	}
	r.b.mu.Lock()
	r.b.dropAck = true
	r.b.mu.Unlock()
	click(t, r.tt, "Send")
	click(t, r.tt, "Send")
	until(t, r.tt, "lost confirmation", func() bool { l := r.a.out.all(); return len(l) == 1 && l[0].State == sendUnsure })
	r.pass(6 * time.Second)
	until(t, r.tt, "retry", func() bool { return len(r.a.out.all()) == 0 })
	r.b.mu.Lock()
	defer r.b.mu.Unlock()
	if len(r.b.queued) != 1 || r.b.queued[0] != caption || len(r.b.images[0]) != 1 || !bytes.Equal(r.b.images[0][0], second) || *d != "" {
		t.Fatal("wrong delivery")
	}
}

func TestPictureRefusal(t *testing.T) {
	r := safeApp(t, 390, 844)
	r.b.changes = func(string, map[string]any, any) error { return &dc.VerbCallError{Code: "forbidden"} }
	pic := samplePicture(t, 3)
	r.a.Hooks.Pick = func(int) ([][]byte, error) { return [][]byte{pic}, nil }
	d := r.openReader(t)
	*d = "caption"
	click(t, r.tt, "Add pictures")
	until(t, r.tt, "refusal", func() bool { _, ok := r.tt.Access("Retry"); return ok })
	click(t, r.tt, "Send")
	r.pass(10 * time.Second)
	if *d != "caption" || len(r.a.out.all()) != 0 || len(r.a.out.records()) != 1 || !r.b.read(func() bool { return r.b.sends == 0 })() {
		t.Fatal("refusal lost the draft or sent a message")
	}
	r.b.mu.Lock()
	r.b.changes = allowPictures
	r.b.mu.Unlock()
	click(t, r.tt, "Retry")
	m := r.a.mediaFor(*r.a.top())
	until(t, r.tt, "retry", func() bool { return m.check != nil && m.check.ready })
	r.disk.mu.Lock()
	r.disk.full = true
	r.disk.mu.Unlock()
	click(t, r.tt, "Send")
	if *d != "caption" || len(m.images) != 1 || len(r.a.out.all()) != 0 {
		t.Fatal("disk failure lost the draft")
	}
}

func TestSpeechEditsOnly(t *testing.T) {
	r := safeApp(t, 390, 844)
	reply := make(chan string, 1)
	r.a.Hooks.Dictate = func() (string, error) { return <-reply, nil }
	d := r.openReader(t)
	*d = "Please"
	frames(r.tt)
	click(t, r.tt, "Dictate")
	click(t, r.tt, "Speak")
	*d = "Please also"
	reply <- "run checks"
	until(t, r.tt, "dictated text", func() bool { return *d == "Please also run checks" })
	*d = "run tests"
	frames(r.tt)
	click(t, r.tt, "Dictate")
	click(t, r.tt, "Speak")
	reply <- ""
	until(t, r.tt, "refused microphone", func() bool { return r.tt.HasText("No speech recorded. Type instead.") })
	r.pass(10 * time.Second)
	if *d != "run tests" || !r.b.read(func() bool { return r.b.sends == 0 })() {
		t.Fatal("speech sent or changed text")
	}
	click(t, r.tt, "Send")
	until(t, r.tt, "edited message", r.b.read(func() bool { return r.b.sends == 1 && r.b.queued[0] == "run tests" }))
}

func TestPicturesCheckAgainBeforeUpload(t *testing.T) {
	r := safeApp(t, 390, 844)
	r.b.changes = allowPictures
	pic := samplePicture(t, 6)
	r.a.Hooks.Pick = func(int) ([][]byte, error) { return [][]byte{pic}, nil }
	d := r.openReader(t)
	m := r.a.mediaFor(*r.a.top())
	*d = "Original text"
	click(t, r.tt, "Add pictures")
	until(t, r.tt, "initial check", func() bool { return m.check != nil && m.check.ready })
	r.b.mu.Lock()
	r.b.changes = func(string, map[string]any, any) error { return &dc.VerbCallError{Code: "forbidden"} }
	r.b.mu.Unlock()
	click(t, r.tt, "Send")
	until(t, r.tt, "restored draft", func() bool { return m.check != nil && m.check.why != "" })
	if *d != "Original text" || len(m.images) != 1 || !r.b.read(func() bool { return r.b.sends == 0 })() {
		t.Fatal("revoked access lost a draft or sent a picture")
	}
}

func TestPictureSaveDoesNotBlockTyping(t *testing.T) {
	r := safeApp(t, 390, 844)
	pic := samplePicture(t, 1)
	r.a.Hooks.Pick = func(int) ([][]byte, error) { return [][]byte{pic}, nil }
	r.b.changes = allowPictures
	d := r.openReader(t)
	started, release := make(chan struct{}), make(chan struct{})
	r.a.out.keep = func([]byte) error {
		close(started)
		select {
		case <-release:
			return nil
		case <-time.After(3 * time.Second):
			return errors.New("save blocked the view")
		}
	}
	click(t, r.tt, "Add pictures")
	until(t, r.tt, "save did not start", func() bool {
		select {
		case <-started:
			return true
		default:
			return false
		}
	})
	click(t, r.tt, "Message reader")
	r.tt.Type("Keep typing")
	frames(r.tt)
	if *d != "Keep typing" || len(r.a.out.records()) != 0 {
		t.Fatal("the draft changed before the write finished")
	}
	close(release)
	until(t, r.tt, "no thumbnail", func() bool { _, ok := r.tt.Access("Remove picture 1"); return ok })
	if len(r.a.out.records()) != 1 || *d != "Keep typing" {
		t.Fatal("the draft did not survive the save")
	}
}
