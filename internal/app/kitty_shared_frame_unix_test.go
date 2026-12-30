//go:build unix

package app

import (
	"encoding/base64"
	"fmt"
	"os"
	"testing"
)

func shmFrameStream(name string, w, h int) []byte {
	return fmt.Appendf(nil, "\x1b_Ga=T,i=1,f=32,s=%d,v=%d,t=s,q=2,C=1;%s\x1b\\",
		w, h, base64.StdEncoding.EncodeToString([]byte(name)))
}

func shmFrameFile(t *testing.T) (name, path string) {
	t.Helper()
	if !kittyShmHasPath() {
		t.Skip("shared memory has no path here")
	}
	name = fmt.Sprintf("tuios-shared-frame-%d-%s", os.Getpid(), t.Name())
	path = "/dev/shm/" + name
	t.Cleanup(func() { _ = os.Remove(path) })
	return name, path
}

// A guest that streams into one shared memory object can write frame 3 before
// tuios reads the command of frame 2. Both commands then show the pixels of
// frame 3. tuios took the second for a repeat and deleted the object, so every
// later command named an object that was gone and the pane froze for good.
func TestStreamGoesOnAfterTwoCommandsShowOneFrame(t *testing.T) {
	const w, h, frames = 400, 300, 20
	r := newPaneRig(t, 121, 33, 1)
	name, path := shmFrameFile(t)

	writeFrame(t, path, w, h, 1)
	r.frame(shmFrameStream(name, w, h))

	writeFrame(t, path, w, h, 3)
	r.frame(shmFrameStream(name, w, h))
	r.frame(shmFrameStream(name, w, h))
	if _, err := os.Lstat(path); err != nil {
		t.Errorf("tuios deleted the object it had just told the host to read: %v", err)
	}

	object, err := os.OpenFile(path, os.O_WRONLY, 0)
	if err != nil {
		t.Fatalf("the guest lost its object, so the stream stops here: %v", err)
	}
	defer func() { _ = object.Close() }()
	sent := 0
	for i := range frames {
		if _, err := object.WriteAt([]byte{byte(100 + i)}, 0); err != nil {
			t.Fatal(err)
		}
		tx, _ := graphicsKinds(r.frame(shmFrameStream(name, w, h)))
		sent += tx
	}
	if sent != frames {
		t.Errorf("%d of %d frames after the repeat reached the host", sent, frames)
	}
}

// The host never hears of a repeat in a new object, so nobody but tuios can
// delete that object.
func TestRepeatInANewObjectIsDeleted(t *testing.T) {
	const w, h = 400, 300
	r := newPaneRig(t, 121, 33, 1)
	name, path := shmFrameFile(t)

	writeFrame(t, path, w, h, 1)
	r.frame(shmFrameStream(name, w, h))

	next := path + "-next"
	t.Cleanup(func() { _ = os.Remove(next) })
	writeFrame(t, next, w, h, 1)
	if tx, _ := graphicsKinds(r.frame(shmFrameStream(name+"-next", w, h))); tx != 0 {
		t.Fatalf("the host was sent %d repeats, want none", tx)
	}
	if _, err := os.Lstat(next); err == nil {
		t.Error("the object of a frame the host was not sent stays in shared memory")
	}
}
